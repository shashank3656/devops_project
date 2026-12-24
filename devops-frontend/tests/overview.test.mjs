import assert from 'node:assert/strict';
import { test } from 'node:test';
import { compareRankedItems } from '../../shared-ui/queueActions.ts';
import { readOverviewGaps } from '../lib/overviewGaps.ts';
import { readSimilarResult, resolveTimeLabel } from '../lib/similarIncidents.ts';

test('the action list sorts by risk, then deadline, then age', () => {
  const items = [
    { id: 'unranked', at: '2026-01-01T00:00:00Z' },
    { id: 'newer', rank: 2, at: '2026-12-02T00:00:00Z' },
    { id: 'older', rank: 2, at: '2026-12-01T00:00:00Z' },
    { id: 'due', rank: 2, due_at: '2026-12-30T00:00:00Z' },
    { id: 'high', rank: 1 },
  ];
  assert.deepEqual(items.sort(compareRankedItems).map((item) => item.id), ['high', 'due', 'older', 'newer', 'unranked']);
});

test('a gap that could not be checked is unknown, and zero stays zero', () => {
  assert.deepEqual(readOverviewGaps(null).map((gap) => gap.count), [null, null, null, null]);
  const gaps = readOverviewGaps({ gaps: [{ key: 'owner', count: 0, detail: 'Of 4 services' }, { key: 'slo', count: null, detail: 'Services could not be checked' }] });
  assert.equal(gaps[0].count, 0);
  assert.equal(gaps[1].count, null);
  assert.equal(gaps[1].detail, 'Services could not be checked');
});

test('similar incidents ignore broken rows and unknown times', () => {
  const result = readSimilarResult({ similar: [{ id: 4, why: 'Same alert' }, null, { why: 'no id' }], known_error: null, can_dismiss: 'yes' });
  assert.equal(result.similar.length, 1);
  assert.equal(result.similar[0].minutes_to_resolve, null);
  assert.equal(result.knownError, null);
  assert.equal(result.canDismiss, false);
  assert.deepEqual([null, 0, 45, 60, 95, 4320].map(resolveTimeLabel), ['Unknown', 'Under 1 min', '45 min', '1 hr', '1 hr 35 min', '3 days']);
});
