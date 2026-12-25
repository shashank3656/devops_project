import assert from 'node:assert/strict';
import test from 'node:test';
import { changeTitle, checkedWords, evidenceRows, exportText, lengthWords, outcomeWords, pageHeading, readSuggestions, underNewRule } from '../lib/alertSuggestions.ts';

const item = { id: 1, title: 'High latency', service: 'orders', service_id: 2, environment: 'prod', change: 'wait', wait_minutes: 5, text: '', fired: 6, days: 11, recovered_alone: 5, incidents: 2, acted: 1, unknown: 1, quieted: 4, missed: 0, past: [], can_decide: true };

test('a suggestion shows every number it rests on', () => {
  assert.deepEqual(evidenceRows(item), [
    ['Fired', '6 times in 11 days'], ['Recovered with nobody acting', '5 of 6 (83%)'], ['Incidents it opened', '2, and somebody acted on 1'],
    ['Would not have fired', '4 of 6'], ['Real incidents missed', '0'], ['Length not recorded', '1 alert, counted as still firing'],
  ]);
});

test('the copied change says what to edit, the evidence and the cost', () => {
  const text = exportText(item);
  for (const part of ['Service: orders (prod)', 'Prometheus: add 5m', 'Real incidents missed: 0', 'reported 5 minutes later']) assert.ok(text.includes(part), part);
  const notice = exportText({ ...item, change: 'notice', wait_minutes: undefined });
  assert.ok(notice.includes('without an incident') && !notice.includes('undefined') && !notice.includes('Prometheus'));
});

test('missing data is Unknown and an empty page is not called healthy', () => {
  assert.equal(lengthWords(null), 'Unknown');
  assert.equal(lengthWords(0), 'Under 1 min');
  assert.equal(outcomeWords({ outcome: 'odd' }), 'Unknown');
  const empty = readSuggestions({});
  assert.equal(pageHeading(empty), 'Alert suggestions');
  assert.equal(checkedWords(empty), 'No alert reached the portal in the last 90 days.');
  assert.match(checkedWords({ ...empty, alerts: 3, too_little: 1, kept_as_is: 2 }), /1 has too little history.*2 have no safe change/);
  assert.equal(changeTitle(item), 'Wait 5 more minutes before alerting');
  assert.equal(underNewRule(item, { quiet: false }), 'Would still fire');
});
