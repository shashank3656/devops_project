import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

registerHooks({
  resolve(specifier, context, next) {
    return /^\.\.?\/[^.]+$/.test(specifier) ? next(`${specifier}.ts`, context) : next(specifier, context);
  },
});
const { submitRequestDecision } = await import('../lib/requestDecision.ts');
const { riskLabel, evidenceStateLabel } = await import('../lib/approvalEvidence.ts');

function server(status, replies) {
  const posts = [];
  const send = async (method, path, body) => {
    if (method === 'GET') return { status: 200, ok: true, data: { request: { status } } };
    posts.push({ path, body: { ...body } });
    const reply = replies.shift() || { status: 200, data: {} };
    return { ...reply, ok: reply.status < 400 };
  };
  return { posts, send };
}
const never = async () => assert.fail('must not ask');
const WAITING = 'pending_devops_approval';
const runbook = { status: 428, data: { runbook_required: true, error: 'Add a runbook.' } };
const highRisk = { status: 428, data: { high_risk_merge_required: true, error: 'High-risk merge.' } };

test('approves a waiting request once', async () => {
  const { posts, send } = server(WAITING, []);
  await submitRequestDecision({ id: 7, action: 'approve' }, send, never);
  assert.deepEqual(posts, [{ path: '/api/devops/requests/7/approve', body: {} }]);
});

test('sends the reject reason', async () => {
  const { posts, send } = server(WAITING, []);
  await submitRequestDecision({ id: 7, action: 'reject', reason: 'Too large' }, send, never);
  assert.deepEqual(posts, [{ path: '/api/devops/requests/7/reject', body: { reason: 'Too large' } }]);
});

test('says so and sends nothing when someone else decided first', async () => {
  for (const [status, message] of [['in_progress', /already approved/], ['rejected', /already rejected/], ['cancelled', /no longer waiting/]]) {
    const { posts, send } = server(status, []);
    await assert.rejects(submitRequestDecision({ id: 7, action: 'approve' }, send, never), message);
    assert.equal(posts.length, 0);
  }
});

test('declining the runbook or high-risk prompt leaves the request alone', async () => {
  for (const refusal of [runbook, highRisk]) {
    const { posts, send } = server(WAITING, [refusal]);
    await assert.rejects(submitRequestDecision({ id: 7, action: 'approve' }, send, async () => false), new RegExp(refusal.data.error));
    assert.equal(posts.length, 1);
  }
});

test('keeps the first acknowledgement when the server asks for the second', async () => {
  const { posts, send } = server(WAITING, [runbook, highRisk]);
  const asked = [];
  await submitRequestDecision({ id: 7, action: 'approve', ackReasons: ['Checked'] }, send, async ({ title }) => asked.push(title) > 0);
  assert.deepEqual(asked, ['Runbook acknowledgment', 'High-risk merge']);
  assert.deepEqual(posts.at(-1).body, { runbook_acknowledged: true, high_risk_merge_acknowledged: true, ack_reasons: ['Checked'] });
});

test('stops when the server refuses again after an acknowledgement', async () => {
  const { posts, send } = server(WAITING, [runbook, runbook]);
  await assert.rejects(submitRequestDecision({ id: 7, action: 'approve' }, send, async () => true), /Add a runbook/);
  assert.equal(posts.length, 2);
});

test('an unrecognised risk or evidence state never reads as safe', () => {
  assert.equal(riskLabel(undefined), 'Risk unknown');
  assert.equal(riskLabel('other'), 'Risk unknown');
  assert.equal(evidenceStateLabel('other'), 'Unknown');
});
