import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// The two date helpers of the shared parts are not needed here.
registerHooks({
  resolve: (name, context, next) => (name === '@infragate/ui' ? { url: 'data:text/javascript,export const exactTimeTitle = String; export const formatShortTime = String;', shortCircuit: true } : next(name, context)),
});
const { appsOf, appState, fixesOf, highestVersion, incidentHref, inView, addressProblem, checkState, openProblem, problemMatches, resultWords, severityLevel, severityName, updateCommand, whereIs } = await import('../lib/appCheck.ts');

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
  const none = { words: '', part: '', state: '' };
  const match = (more) => problemMatches(problem, { ...none, ...more });
  assert.ok(match({}) && match({ part: 'secret,web' }) && match({ words: 'APP.JS' }));
  assert.ok(!match({ part: 'web' }) && !match({ words: 'orders' }) && !match({ state: 'review' }));
  assert.equal(openProblem({ status: 'risk_accepted' }), false);
  assert.equal(whereIs(problem), 'app.js:3');
});

test('an address is checked before it is sent', () => {
  assert.equal(addressProblem('shop.example.com'), '');
  for (const wrong of ['', 'localhost', 'https://', 'not a site']) assert.notEqual(addressProblem(wrong), '');
});

const row = (id, more) => ({ id, project_id: 1, place: 'org/shop', service: '', rule: 'secret.a', title: 'Saved key', severity: 'critical', state: 'proven', status: 'open', file: `.env${id}`, line: 1, internet: 'yes', used_in_attacks: false, fix: 'Replace it.', proof: 'sk_part', package: '', fixed_version: '', incident: null, ...more });

test('problems that one action solves are one thing to do', () => {
  const pack = { package: 'crypto', file: 'go.mod', internet: 'unknown', rule: 'CVE' };
  const fixes = fixesOf([row(1), row(2), row(3, { ...pack, severity: 'medium', fixed_version: '0.9.0' }), row(4, { ...pack, fixed_version: '0.35.0' }), row(5, { status: 'fixed' })]);
  assert.deepEqual(fixes.map((one) => [one.title, one.problems.length, one.severity, one.suggested]), [['Saved key', 2, 'critical', true], ['Update crypto', 2, 'critical', false], ['Saved key', 1, 'critical', false]]);
  assert.match(fixes[1].detail, /Version 0\.35\.0 or later solves all of them/);
  assert.deepEqual(['now', 'later', 'incidents', 'closed'].map((view) => fixes.filter((one) => inView(one, view)).length), [2, 0, 0, 1]);
  assert.equal(highestVersion(['1.2.0', '']), '');
  assert.equal(highestVersion(['1.10.0', '1.9.9']), '1.10.0');
  assert.equal(highestVersion(['0.52.0', '0.58.1-0.20261009181718-2f1f834330b2', '0.58.0']), '0.58.1-0.20261009181718-2f1f834330b2');
  assert.equal(highestVersion(['2.0.0-rc.1', '2.0.0']), '2.0.0');
  assert.equal(highestVersion(['2.0.0', 'newest']), '');
});

test('an open incident is shown, and a closed one does not hide the need for one', () => {
  const [open] = fixesOf([row(1, { incident: { id: 4, number: 'INC4', open: true } })]);
  assert.ok(inView(open, 'incidents') && !open.suggested);
  const [closed] = fixesOf([row(1, { incident: { id: 4, number: 'INC4', open: false } })]);
  assert.ok(!inView(closed, 'incidents') && closed.suggested);
  const query = new URL(incidentHref({ title: 'Saved key', problems: [row(1), row(2)] }, '/security/check'), 'https://x.example').searchParams;
  assert.equal(query.get('problem_ids'), '1,2');
  assert.ok(![...query.values()].some((value) => value.includes('sk_part')), 'what was found stays out of the address');
});

test('a package that is only for development does not call for an incident', () => {
  const vite = { package: 'vite', file: 'package-lock.json', internet: 'unknown', used_in_attacks: true };
  assert.equal(fixesOf([row(1, vite)])[0].suggested, true);
  const [fix] = fixesOf([row(1, { ...vite, dev_only: true })]);
  assert.ok(!fix.suggested && inView(fix, 'now'), 'it stays in the list of what to fix now');
});

test('a site and a repository of one service are one app', () => {
  const check = (id, place, more) => ({ id, project_id: 1, place, service: 'shop', state: 'done', not_checked: [], ...more });
  const apps = appsOf([check(2, 'shop.example.com'), check(1, 'org/shop'), check(3, 'org/other', { service: '' })], [row(1)]);
  assert.deepEqual(apps.map((one) => [one.name, one.places.length, one.now]), [['shop', 2, 1], ['org/other', 1, 0]]);
  assert.equal(appState(apps[1]).level, 'healthy');
  assert.notEqual(appState({ now: 0, later: 0, last: [check(4, 'a', { not_checked: ['b'] })] }).level, 'healthy');
  assert.notEqual(appState({ now: 0, later: 0, last: [check(5, 'b'), check(4, 'a', { state: 'failed' })] }).level, 'healthy', 'a clean site does not hide a failed check of its code');
  assert.equal(appState({ now: 0, later: 0, last: [] }).level, 'unknown');
});

test('an update command is shown only when it surely works', () => {
  assert.equal(updateCommand({ package: 'vite', fixed_version: '6.4.6', file: 'frontend/package-lock.json', direct: true, dev_only: true }), 'cd frontend && npm install --save-dev vite@6.4.6');
  assert.equal(updateCommand({ package: 'nanoid', fixed_version: '3.3.18', file: 'package-lock.json' }), 'npm update nanoid');
  assert.equal(updateCommand({ package: 'golang.org/x/text', fixed_version: '0.41.0', file: 'backend/go.mod', direct: true }), 'cd backend && go get golang.org/x/text@v0.41.0 && go mod tidy');
  for (const odd of [{ package: 'x; rm', fixed_version: '1.0.0', file: 'go.mod' }, { package: 'x', fixed_version: '', file: 'go.mod' }, { package: 'x', fixed_version: '1.0.0', file: 'a b/go.mod' }, { package: 'x', fixed_version: '1.0.0', file: 'Gemfile.lock' }, {}]) assert.equal(updateCommand(odd), '');
});
