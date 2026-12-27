import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseScope, scopeCookie, scopeFromCookies } from '../../shared-ui/scopeCookie.ts';

const NOTHING = { projectId: '', environment: '' };

test('the server reads back the scope the browser remembered', () => {
  for (const scope of [{ projectId: '12', environment: 'prod' }, { projectId: '', environment: 'pre prod; é=1' }, NOTHING]) {
    const sent = scopeCookie(scope, true).split('; ')[0];
    assert.deepEqual(scopeFromCookies(`theme=dark; ${sent}; other=1`), scope);
  }
});

test('a missing or damaged cookie counts as nothing remembered', () => {
  const name = 'opstrellis-workspace-scope';
  for (const header of [undefined, '', 'theme=dark', `x-${name}=%7B%7D`, `${name}=`, `${name}=%E0%A4%A`, `${name}=null`, `${name}=%7B%22projectId%22%3A4%7D`]) {
    assert.deepEqual(scopeFromCookies(header), NOTHING, String(header));
  }
  assert.deepEqual(parseScope('not json'), NOTHING);
});

test('the cookie is only sent over https when the portal is', () => {
  assert.match(scopeCookie(NOTHING, true), /; SameSite=Lax; Secure$/);
  assert.doesNotMatch(scopeCookie(NOTHING, false), /Secure/);
});
