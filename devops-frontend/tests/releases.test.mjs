import assert from 'node:assert/strict';
import test from 'node:test';
import { mergedPullRequests, promotionOrder, promotionStep, releasedChanges, repositoriesWithMerges } from '../lib/releases.ts';

const gate = (more) => ({ request_id: 1, next_environment: 'prod', gate: { status: 'ready', can_promote: true, requires_acknowledgement: false, checks: [{ key: 'incidents' }], ...more } });

test('only changes that started to go out are releases, newest first', () => {
  const list = releasedChanges([
    { id: 1, status: 'new' }, { id: 2, status: 'monitoring', updated_at: '2026-12-01T00:00:00Z' }, { id: 3, status: 'cancelled' }, { id: 4, status: 'failed', updated_at: '2026-12-02T00:00:00Z' }, { id: 5, status: 'scheduled' }, { id: 6, status: 'closed' },
  ]);
  assert.deepEqual(list.map(({ id }) => id), [4, 2, 6]);
});

test('a promotion says what it needs, and checks that were not read are Unknown', () => {
  assert.equal(promotionStep(gate()).kind, 'ready');
  assert.equal(promotionStep(gate({ requires_acknowledgement: true })).kind, 'approval');
  assert.equal(promotionStep(gate({ status: 'blocked', can_promote: false })).kind, 'blocked');
  assert.equal(promotionStep(gate({ checks: [] })).label, 'No checks set');
  assert.equal(promotionStep({ ...gate(), gate: null }).label, 'Checks Unknown');
  assert.equal(promotionStep({ ...gate(), next_environment: '' }).kind, 'last');
});

test('what somebody can act on comes first', () => {
  const list = [{ ...gate({ status: 'blocked' }), request_id: 9 }, { ...gate({ requires_acknowledgement: true }), request_id: 2 }, { ...gate(), request_id: 3 }];
  assert.deepEqual(list.sort(promotionOrder).map((item) => item.request_id), [3, 2, 9]);
});

test('merges are read from the repositories that have some', () => {
  const repos = [{ owner: 'a', name: 'old', merge_count: 1, last_merged_at: '2026-01-01T00:00:00Z' }, { owner: 'a', name: 'none', merge_count: 0 }, { owner: 'a', name: 'new', merge_count: 2, last_merged_at: '2026-12-01T00:00:00Z' }];
  assert.deepEqual(repositoriesWithMerges(repos).map(({ name }) => name), ['new', 'old']);
  assert.deepEqual(repositoriesWithMerges(undefined), []);
});

test('a merge link opens only a safe address', () => {
  assert.equal(mergedPullRequests([{ pr_url: 'javascript:alert(1)' }])[0].url, '');
  assert.equal(mergedPullRequests([{ pr_url: 'https://github.com/a/b/pull/1' }])[0].url, 'https://github.com/a/b/pull/1');
});
