import assert from 'node:assert/strict';
import { test } from 'node:test';
import { canActFromQueue, queueActionLabel } from '../../shared-ui/queueActions.ts';

const item = (fields) => ({ id: '1', title: 'Item', meta: '', href: '/', ...fields });

test('approvals and changes open the evidence', () => {
  for (const fields of [
    { kind: 'approval', action: 'Review' },
    { kind: 'approval', action: 'Approve' },
    { kind: 'approval' },
    { kind: 'change', action: 'Review' },
    { kind: 'change', action: 'Approve' },
  ]) {
    assert.equal(queueActionLabel(item(fields)), 'Review');
    assert.equal(canActFromQueue(item(fields)), false);
  }
});

test('an incident is acknowledged in one click', () => {
  assert.equal(queueActionLabel(item({ kind: 'incident', action: 'Open' })), 'Ack');
  assert.equal(canActFromQueue(item({ kind: 'incident' })), true);
});

test('other items keep their own action', () => {
  assert.equal(queueActionLabel(item({ kind: 'handover', action: 'Accept' })), 'Accept');
  assert.equal(queueActionLabel(item({ kind: 'coverage' })), 'Open');
  assert.equal(canActFromQueue(item({ kind: 'handover', action: 'Track package' })), false);
});
