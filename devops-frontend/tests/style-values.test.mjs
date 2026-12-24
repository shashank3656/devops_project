import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { count, grown, saved, valuesIn } from '../scripts/style-values.mjs';

const MOVED = [
  'pages/approval-center.tsx', 'pages/incidents.tsx', 'pages/incidents/new.tsx', 'pages/incidents/[id]/index.tsx',
  'components/ApprovalEvidence.tsx', 'components/ApprovalsSectionNav.tsx', 'components/RecentDecisions.tsx', 'components/RequestReviewPanel.tsx',
  'components/RecordBrief.tsx', 'components/IncidentRecentChanges.tsx', 'components/IncidentSimilar.tsx', 'components/DescribeRequest.tsx',
  'components/incident/IncidentField.tsx', 'components/incident/IncidentReview.tsx', 'components/incident/IncidentTimeline.tsx',
];

test('no colour or font size is added outside tokens.css', () => {
  assert.deepEqual(grown(saved(), count()), [], 'Use a value from shared-ui/tokens.css instead.');
});

test('a new value is found in styles and in pages', () => {
  assert.deepEqual(valuesIn('#add-me { color: #AbC; font-size: 15.5px } /* #fff */ a { font-size: var(--x) }', true), ['#abc', 'font-size 15.5px']);
  assert.deepEqual(valuesIn(`<a href="#top" style={{ color: '#12ab34', fontSize: 11 }}>#123</a>`, false), ['#12ab34', 'font-size 11']);
  assert.deepEqual(grown({ '#abc': 1 }, { '#abc': 2, '#def': 1 }), ['#abc: 1 before, 2 now', '#def: 0 before, 1 now']);
});

test('the Approvals and incident pages use only the shared parts', () => {
  for (const file of MOVED) {
    const text = readFileSync(new URL(`../${file}`, import.meta.url), 'utf8');
    assert.doesNotMatch(text, /<button[\s>]|<label[\s>]|<dialog[\s>]|className="[^"]*\bbtn\b|<(?:section|div|article|form)\s[^>]*className="portal-surface[ "]|className="portal-page__header"|role="tab/, file);
  }
});
