import assert from 'node:assert/strict';
import { test } from 'node:test';
import { asksHowThePortalWorks, chatHistory, findGuide, readReply } from '../../shared-ui/assistantChat.ts';
import { assistantRecordFor } from '../lib/assistantRecord.ts';
import { answerTime, usefulShare } from '../lib/assistantUsage.ts';

test('the open record comes from the page address', () => {
  assert.deepEqual(assistantRecordFor('/incidents/4#timeline'), { kind: 'incident', id: 4 });
  assert.deepEqual(assistantRecordFor('/changes/7?project_id=1'), { kind: 'change', id: 7 });
  assert.deepEqual(assistantRecordFor('/approval-center?id=41'), { kind: 'request', id: 41 });
  assert.deepEqual(assistantRecordFor('/tickets?id=41&project_id=2'), { kind: 'request', id: 41 });
  for (const address of ['/incidents', '/incidents/new', '/incidents/[id]', '/changes/7x', '/tickets?id=0', '/tickets?id=abc', '/problems/3', '/services?id=4', '/']) assert.equal(assistantRecordFor(address), null, address);
});

const cite = (kind, id) => ({ kind, id, number: `${kind}-${id}`, href: `/${kind}/${id}` });

test('a statement without a record is never shown', () => {
  const reply = readReply({ answer_id: 3, mode: 'answer', statements: [{ text: 'Kept', citations: [cite('change', 7)] }, { text: 'Dropped', citations: [] }, null], links: [{ label: 'Out', href: 'https://example.com' }, { label: 'In', href: '/changes/7' }] });
  assert.deepEqual(reply.statements.map(({ text }) => text), ['Kept']);
  assert.deepEqual(reply.links.map(({ label }) => label), ['In']);
  assert.equal(readReply(null).mode, 'none');
});

test('follow-ups send earlier questions and record links, never the answers', () => {
  const reply = readReply({ mode: 'answer', statements: [{ text: 'Private answer', citations: [cite('change', 7), cite('change', 7), cite('cost_calculation', 0)] }] });
  const history = chatHistory([{ id: 1, question: 'Why?' }, { id: 2, reply }, { id: 3, question: 'Who?' }]);
  assert.deepEqual(history, [{ question: 'Why?', records: [{ kind: 'change', id: 7 }] }, { question: 'Who?', records: [] }]);
  assert.equal(chatHistory(Array.from({ length: 9 }, (_, id) => ({ id, question: `Q${id}` }))).length, 6);
});

test('guides answer questions about the portal only', () => {
  const guide = { id: 'gates', category: '', title: 'Gates', summary: '', content: '', keywords: ['promotion', 'gate'], routePrefixes: [], actions: [] };
  assert.equal(findGuide('How do promotions and gate approvals work?', [guide]), guide);
  assert.equal(findGuide('Why is the gate red?', [guide]), null);
  assert.ok(asksHowThePortalWorks('Where should I look for Kubernetes issues?'));
  assert.ok(!asksHowThePortalWorks('Why did checkout fail?'));
});

test('an unrated week is not shown as zero', () => {
  assert.equal(usefulShare({ useful: 0, not_right: 0 }), 'Not rated yet');
  assert.equal(usefulShare({ useful: 3, not_right: 1 }), '75% of 4');
  assert.equal(answerTime(0), 'Unknown');
});
