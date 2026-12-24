import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addToDraft, briefAsUpdate, draftIntoReview, readBrief } from '../lib/recordBrief.ts';

const cite = { kind: 'change', id: 7, number: 'CHG0000007', href: '/changes/7' };

test('a statement or question without a record is never shown', () => {
  const brief = readBrief({ answer_id: 3, plan_hash: 'p1', sections: [{ key: 'known', title: 'What we know', statements: [{ text: 'Kept', citations: [cite] }, { text: 'Dropped', citations: [] }, null] }], question: { text: 'Why?', citations: [] } });
  assert.deepEqual(brief.sections[0].statements.map(({ text }) => text), ['Kept']);
  assert.equal(brief.question, null);
  assert.equal(brief.planHash, 'p1');
  assert.equal(readBrief({ status: 'ok' }), null);
  assert.equal(readBrief(null), null);
});

test('the copied update keeps the parts and leaves out empty ones', () => {
  const part = (title, ...texts) => ({ key: title, title, statements: texts.map((text) => ({ text, citations: [cite] })) });
  assert.equal(briefAsUpdate([part('What we know', 'One.', 'Two.'), part('What is suspected'), part('Not known yet', 'The cause.')]), 'What we know:\n- One.\n- Two.\n\nNot known yet:\n- The cause.');
});

test('typed text is kept above the summary', () => {
  assert.equal(addToDraft('  ', 'Summary'), 'Summary');
  assert.equal(addToDraft('Mine\n', 'Summary'), 'Mine\n\nSummary');
});

test('a draft goes only into empty review fields', () => {
  const part = (key, title, ...texts) => ({ key, title, statements: texts.map((text) => ({ text, citations: [cite] })) });
  const blank = { status: 'draft', impact_summary: 'Mine', root_cause: '', detection_summary: ' ', mitigation_summary: '', corrective_actions: '' };
  const { form, filled } = draftIntoReview(blank, [part('impact', 'Impact', 'Unknown.'), part('suspected', 'Suspected', 'A change.'), part('helped', 'What helped'), part('slowed', 'What slowed people down', 'No runbook.'), part('actions', 'Suggested actions', 'Write one.', 'Test it.')]);
  assert.deepEqual(form, { status: 'draft', impact_summary: 'Mine', root_cause: 'A change.', detection_summary: ' ', mitigation_summary: 'What slowed people down:\nNo runbook.', corrective_actions: 'Write one.\nTest it.' });
  assert.equal(filled, 3);
});
