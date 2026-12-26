import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// The two date helpers of the shared parts are not needed here.
registerHooks({
  resolve: (name, context, next) => (name === '@infragate/ui' ? { url: 'data:text/javascript,export const exactTimeTitle = String; export const formatShortTime = String;', shortCircuit: true } : next(name, context)),
});
const { addressProblem, checkState, openProblem, problemMatches, resultWords, severityLevel, severityName, whereIs } = await import('../lib/appCheck.ts');

test('a check that missed something is never shown as a clean result', () => {
  const done = { state: 'done', not_checked: ['/account needs a sign-in'], stop_asked: false, open_problems: 0, serious_problems: 0 };
  assert.equal(checkState(done).level, 'warning');
  assert.equal(resultWords(done), 'Nothing found in what was checked');
  assert.equal(checkState({ ...done, not_checked: [] }).level, 'healthy');
  assert.equal(resultWords({ ...done, state: 'failed' }), 'No result');
  assert.equal(checkState({ ...done, state: 'stopped' }).level, 'unknown');
  assert.equal(checkState({ ...done, state: 'running', stop_asked: true }).text, 'Stopping');
});

test('a severity nobody knows is unknown', () => {
  assert.equal(severityLevel(''), 'unknown');
  assert.equal(severityName('odd'), 'Unknown');
});

test('problems are filtered by words, part and state', () => {
  const problem = { title: 'Saved key', file: 'app.js', place: 'shop', owner: '', service: '', rule: '', severity: 'high', part: 'secret', state: 'proven', status: 'open', line: 3 };
  const none = { words: '', severity: '', part: '', state: '', status: '' };
  const match = (more) => problemMatches(problem, { ...none, ...more });
  assert.ok(match({}) && match({ severity: 'critical,high' }) && match({ words: 'APP.JS' }) && match({ status: 'all' }));
  assert.ok(!match({ severity: 'low' }) && !match({ part: 'web' }) && !match({ words: 'orders' }) && !match({ status: 'closed' }));
  assert.equal(openProblem({ status: 'risk_accepted' }), false);
  assert.equal(whereIs(problem), 'app.js:3');
});

test('an address is checked before it is sent', () => {
  assert.equal(addressProblem('shop.example.com'), '');
  for (const wrong of ['', 'localhost', 'https://', 'not a site']) assert.notEqual(addressProblem(wrong), '');
});
