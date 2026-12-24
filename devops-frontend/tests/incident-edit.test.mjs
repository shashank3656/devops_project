import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fieldChange, incidentAddress, readConflicts, readDraft, readTimeline, timelineActor, writeDraft } from '../lib/incidentEdit.ts';

test('a save carries what the person saw as well as what they want', () => {
  assert.deepEqual(fieldChange('severity', 'high', 'p1'), { changes: { severity: { from: 'high', to: 'p1' } } });
});

test('old edit and workspace addresses open the same incident at the right section', () => {
  assert.equal(incidentAddress('12', 'details'), '/incidents/12#details');
  assert.equal(incidentAddress(['12'], 'details', '#incident-journal'), '/incidents/12#timeline');
  assert.equal(incidentAddress('12', 'review'), '/incidents/12#review');
  for (const bad of ['', undefined, 'abc', '0', '1/../../login']) assert.equal(incidentAddress(bad, 'details'), '/incidents');
});

test('the timeline is in order and names who acted without an address', () => {
  const rows = readTimeline([
    { at: '2026-03-01T12:30:00Z', kind: 'note', title: 'Work note', actor: 'priya.k@example.com' },
    { at: '2026-03-01T12:00:00Z', kind: 'alert', title: 'Alert fired' },
    null,
    { at: '2026-03-01T12:10:00Z', kind: 'state', title: 'State changed' },
  ]);
  assert.deepEqual(rows.map((row) => row.kind), ['alert', 'state', 'note']);
  assert.deepEqual(rows.map(timelineActor), ['Recorded automatically', '', 'priya.k']);
});

test('an unsent note survives a refresh and is cleared once sent', () => {
  const items = new Map();
  const store = { getItem: (key) => items.get(key) ?? null, setItem: (key, value) => items.set(key, value), removeItem: (key) => items.delete(key) };
  writeDraft(store, 4, 'note', 'Restarted the pods');
  assert.equal(readDraft(store, 4, 'note'), 'Restarted the pods');
  assert.equal(readDraft(store, 5, 'note'), '');
  writeDraft(store, 4, 'note', '');
  assert.equal(items.size, 0);
  const refused = { getItem: () => { throw new Error('blocked'); }, setItem: () => { throw new Error('blocked'); }, removeItem: () => {} };
  writeDraft(refused, 4, 'note', 'x');
  assert.equal(readDraft(refused, 4, 'note'), '');
});

test('conflicts are read safely', () => {
  assert.deepEqual(readConflicts([{ field: 'severity', label: 'Priority', current: 'high' }, 4, {}]), [{ field: 'severity', label: 'Priority', current: 'high' }]);
  assert.deepEqual(readConflicts(null), []);
});
