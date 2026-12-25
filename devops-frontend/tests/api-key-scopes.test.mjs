import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { API_KEY_CHOICES, apiKeyAccess } from '../../shared-ui/apiKeyScopes.ts';

test('the boxes for an API key are the scopes the API accepts', () => {
  const known = readFileSync(new URL('../../backend/auth.go', import.meta.url), 'utf8').match(/var apiKeyScopes = \[\]string\{(.+)\}/)[1].match(/[a-z]+:[a-z]+/g);
  assert.deepEqual(API_KEY_CHOICES.map((choice) => choice.value).sort(), known.sort());
});

test('a saved key says what it can do, and typed text the API does not know is not hidden', () => {
  assert.equal(apiKeyAccess('history:read, request:create'), 'Create requests and read request history');
  assert.equal(apiKeyAccess('history:read'), 'Read request history');
  assert.equal(apiKeyAccess('history:raed'), 'Not recognised: history:raed');
  assert.equal(apiKeyAccess(''), 'Unknown');
});
