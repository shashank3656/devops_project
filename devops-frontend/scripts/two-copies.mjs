#!/usr/bin/env node
/**
 * Checks a hosted test site that runs two copies of the server (SHA-155): both copies answer, a person
 * signed in on one is known by the other, and a person signed out on one is signed out on both.
 * It only signs a test account in and out. It refuses the live site.
 *
 *   TEST_SITE_API=https://… TEST_SITE_USER=… TEST_SITE_PASSWORD=… node scripts/two-copies.mjs
 */
import { pathToFileURL } from 'node:url';

const HEADER = 'x-server-copy';
const TEST_NAME = /(^|[.-])(test|testing|staging|stage|dev|qa|sandbox|preview|localhost)([.-]|$)/;

/** Why this address may not be used, or an empty text. */
export function refusal(address) {
  let url;
  try {
    url = new URL(address);
  } catch {
    return 'Set TEST_SITE_API to the full address of the test site.';
  }
  const local = ['localhost', '127.0.0.1'].includes(url.hostname);
  if (url.protocol !== 'https:' && !local) return 'The address must start with https://.';
  if (/prod/.test(url.hostname)) return 'This is the live site. Use the test site.';
  if (!local && !TEST_NAME.test(url.hostname)) return 'The name of the address must show that it is a test site, such as api-staging.example.com.';
  return '';
}

export async function checkTwoCopies({ address, user, password, tries = 60, say = console.log }) {
  const call = async (path, options = {}) => {
    // Without "close" one connection stays with one copy.
    const answer = await fetch(new URL(path, address), { ...options, redirect: 'error', signal: AbortSignal.timeout(10_000), headers: { 'Content-Type': 'application/json', Connection: 'close', ...options.headers } });
    return { status: answer.status, copy: answer.headers.get(HEADER) || '', body: await answer.json().catch(() => ({})) };
  };
  /** Asks until each copy in "wanted" has answered, or two copies when none are named. */
  const askAll = async (path, headers, wanted) => {
    const seen = new Map();
    for (let i = 0; i < tries && (wanted ? !wanted.every((name) => seen.has(name)) : seen.size < 2); i += 1) {
      const { status, copy } = await call(path, { headers });
      if (!copy) throw new Error('The server does not say which copy answered. Put the newest version on the test site.');
      if (!seen.has(copy) || seen.get(copy) === 200) seen.set(copy, status);
    }
    const missing = (wanted || []).filter((name) => !seen.has(name));
    if (missing.length || seen.size < 2) throw new Error(`Only ${seen.size} copy answered in ${tries} tries. Turn on two copies, then try again.`);
    return seen;
  };
  const expect = (seen, status, what) => {
    const wrong = [...seen].filter(([, got]) => got !== status);
    if (wrong.length) throw new Error(`${what}: ${wrong.map(([name, got]) => `copy ${name} answered ${got}`).join(', ')}.`);
    say(`OK  ${what}`);
  };

  const health = await askAll('/health');
  expect(health, 200, 'Both copies are healthy');
  const copies = [...health.keys()];
  const signedIn = await call('/api/auth/login', { method: 'POST', body: JSON.stringify({ username: user, password }) });
  const token = signedIn.body.token;
  if (signedIn.status !== 200 || !token) throw new Error(`The test account could not sign in (${signedIn.status}).`);
  const headers = { Authorization: `Bearer ${token}` };
  let out;
  try {
    expect(await askAll('/api/me', headers, copies), 200, 'Signed in on one copy, known by both');
  } finally {
    out = await call('/api/auth/logout', { method: 'POST', headers });
  }
  if (out.status !== 200) throw new Error(`Sign out failed (${out.status}).`);
  expect(await askAll('/api/me', headers, copies), 401, 'Signed out on one copy, signed out on both');
  return copies;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const { TEST_SITE_API: address = '', TEST_SITE_USER: user, TEST_SITE_PASSWORD: password } = process.env;
  const problem = refusal(address) || (!user || !password ? 'Set TEST_SITE_USER and TEST_SITE_PASSWORD to an account of the test site.' : '');
  try {
    if (problem) throw new Error(problem);
    await checkTwoCopies({ address, user, password });
    console.log('Two copies work together.');
  } catch (error) {
    console.error(`NOT OK  ${error.message}`);
    process.exitCode = 1;
  }
}
