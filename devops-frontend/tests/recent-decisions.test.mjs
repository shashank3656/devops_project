import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { readRecentDecisions } from '../lib/recentDecisions.ts';

test('recently decided leaves out drafts and requests still waiting', () => {
  const rows = ['draft', 'pending_devops_approval', 'in_progress', 'completed', 'rejected'].map((status, index) => ({ id: index + 1, status }));
  assert.deepEqual(readRecentDecisions({ requests: rows }).map((row) => row.id), [3, 4, 5]);
  assert.equal(readRecentDecisions({ requests: rows }, 2).length, 2);
});

test('a bad response is a failure, not an empty list', () => {
  assert.equal(readRecentDecisions({ error: 'no' }), null);
  assert.equal(readRecentDecisions(null), null);
  assert.deepEqual(readRecentDecisions({ requests: [] }), []);
});

test('a renewed token does not reload the approval lists', () => {
  for (const file of ['../pages/approval-center.tsx', '../components/RecentDecisions.tsx']) {
    const source = readFileSync(new URL(file, import.meta.url), 'utf8');
    const loader = source.match(/const load(?:Queue)? = useCallback\([\s\S]*?\n {2}\}, \[([^\]]*)\]\);/);
    assert.ok(loader, file);
    assert.doesNotMatch(loader[1], /token/, file);
  }
});
