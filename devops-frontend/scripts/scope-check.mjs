#!/usr/bin/env node
/**
 * Opens pages of the built portal with a remembered project and environment. React must keep the
 * server's page (no error #418), and pages must ask for data in the right scope only.
 */
import assert from 'node:assert/strict';
import { openPortal, startPortal, SITE } from './portal-browser.mjs';

const KEY = 'opstrellis-workspace-scope';
const REMEMBERED = { projectId: '1', environment: 'prod' };
const AT_ONCE = 8;
const PAGES = [
  '/dashboard', '/activity', '/approval-center', '/changes', '/incidents', '/incidents/new', '/on-call', '/pipelines', '/services',
  '/cleanup', '/cleanup/runs/new', '/connectivity', '/connectivity/agents', '/integrations', '/k8s', '/k8s-failures', '/cost', '/operations/freezes',
];

const { browser, stop } = await startPortal();
let failed = 0;

async function step(name, run) {
  const { page, state, close } = await openPortal(browser);
  // Only storage is filled in, as for someone who chose a project before the cookie existed.
  await page.addInitScript(({ key, scope }) => {
    if (!localStorage.getItem(key)) localStorage.setItem(key, JSON.stringify(scope));
  }, { key: KEY, scope: REMEMBERED });
  const asked = [];
  page.on('request', (request) => {
    const { pathname, searchParams, origin } = new URL(request.url());
    if (origin === SITE || !pathname.startsWith('/api/') || request.method() !== 'GET') return;
    asked.push({ pathname, project: searchParams.get('project_id'), environment: searchParams.get('environment') });
  });
  const load = async (path) => {
    // Leave the old page first. On a slow machine it can still ask while the next page is on its way.
    await page.goto(`${SITE}/api/config`);
    asked.length = 0;
    await page.goto(`${SITE}${path}`);
    await page.waitForLoadState('networkidle');
  };
  try {
    await run({ page, asked, load });
    assert.deepEqual(state.errors, [], 'React or the page reported an error');
    console.log(`[scope] ${name}: ok`);
  } catch (error) {
    failed += 1;
    console.error(`[scope] ${name}: ${error.message}`);
  }
  await close();
}

/** Every request that names a scope names this one, and none was also sent without it. */
function askedOnlyFor(asked, projectId, environment) {
  const scoped = asked.filter((call) => call.project !== null || call.environment !== null);
  for (const call of scoped) {
    if (call.project !== null) assert.equal(call.project, projectId, `${call.pathname} asked for another project`);
    if (call.environment !== null) assert.equal(call.environment, environment, `${call.pathname} asked for another environment`);
  }
  // Some addresses are also read for every project by the page frame, whatever the scope.
  const everywhere = asked.filter((call) => call.project === null && call.environment === null && scoped.some((other) => other.pathname === call.pathname));
  assert.deepEqual(everywhere.map((call) => call.pathname), [], 'asked without the scope as well');
}

const steps = PAGES.map((path) => [`${path} twice with a remembered scope`, async ({ asked, load }) => {
  await load(path);
  await load(path);
  askedOnlyFor(asked, REMEMBERED.projectId, REMEMBERED.environment);
}]);

steps.push(['the server page already has the remembered scope', async ({ page, load }) => {
  await load('/dashboard');
  const served = await (await page.request.get(`${SITE}/dashboard`)).text();
  assert.match(served, /href="\/my-work\?project_id=1&amp;environment=prod"/);
  await load('/dashboard');
  assert.equal(await page.getByRole('link', { name: 'Open my work' }).getAttribute('href'), '/my-work?project_id=1&environment=prod');
}]);

steps.push(['a scope in the address wins and is remembered', async ({ page, asked, load }) => {
  await load('/dashboard');
  await load('/dashboard?project_id=2&environment=dev');
  askedOnlyFor(asked, '2', 'dev');
  assert.equal(await page.getByRole('link', { name: 'Open my work' }).getAttribute('href'), '/my-work?project_id=2&environment=dev');
  assert.deepEqual(await page.evaluate((key) => JSON.parse(localStorage.getItem(key)), KEY), { projectId: '2', environment: 'dev' });
  await load('/changes');
  askedOnlyFor(asked, '2', 'dev');
}]);

steps.push(['an address with only an environment keeps the remembered project', async ({ asked, load }) => {
  await load('/dashboard');
  await load('/dashboard?environment=dev');
  askedOnlyFor(asked, '1', 'dev');
}]);

try {
  await Promise.all(Array.from({ length: AT_ONCE }, async () => {
    for (let next = steps.shift(); next; next = steps.shift()) await step(...next);
  }));
} finally {
  await stop();
}
process.exit(failed ? 1 : 0);
