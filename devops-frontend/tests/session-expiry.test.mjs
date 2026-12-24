import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { registerHooks } from 'node:module';
import { beforeEach, test } from 'node:test';

// Next resolves extensionless imports and supplies the router; plain Node needs both filled in.
registerHooks({
  resolve(specifier, context, next) {
    if (specifier === 'next/router') return { url: 'data:text/javascript,export default { push() {} };', shortCircuit: true };
    return /^\.\.?\/[^.]+$/.test(specifier) ? next(`${specifier}.ts`, context) : next(specifier, context);
  },
});

const storage = () => {
  const values = new Map();
  return {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, String(value)),
    removeItem: (key) => values.delete(key),
  };
};

beforeEach(() => {
  globalThis.sessionStorage = storage();
  globalThis.localStorage = storage();
  const location = { pathname: '/promotions', search: '', assign() {}, replace() {}, href: '' };
  globalThis.window = { location, sessionStorage, localStorage, dispatchEvent() {}, addEventListener() {}, removeEventListener() {} };
  localStorage.setItem('devops_token', 'token');
});

test('401 ends the session', async () => {
  const { expireIfUnauthorized } = await import('../lib/sessionExpiry.ts');
  assert.equal(expireIfUnauthorized(401), true);
  assert.equal(localStorage.getItem('devops_token'), null);
});

test('403 keeps the person signed in', async () => {
  const { expireIfUnauthorized } = await import('../lib/sessionExpiry.ts');
  for (const status of [200, 403, 404, 500]) assert.equal(expireIfUnauthorized(status), false);
  assert.equal(localStorage.getItem('devops_token'), 'token');
});

test('no page treats 403 as an expired session', () => {
  const root = join(import.meta.dirname, '..');
  const files = ['pages', 'components', 'lib', '../shared-ui'].flatMap((dir) =>
    readdirSync(join(root, dir), { recursive: true })
      .filter((name) => /\.tsx?$/.test(name))
      .map((name) => join(root, dir, name)),
  );
  assert.ok(files.length > 100);
  const paired = /401\s*(\|\||&&)[^;{\n]*403|403\s*(\|\||&&)[^;{\n]*401/;
  const offenders = files.filter((file) => paired.test(readFileSync(file, 'utf8')));
  assert.deepEqual(offenders, []);
});
