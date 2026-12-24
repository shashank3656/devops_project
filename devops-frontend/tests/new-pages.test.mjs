import assert from 'node:assert/strict';
import { test } from 'node:test';
import { newReasons, planCounts } from '../lib/approvalEvidence.ts';
import { slaWords } from '../lib/itsm.ts';
import { dayPosition, dayRows, daySentence, NOW_AT, overviewHeading, readOverviewDay } from '../lib/overviewDay.ts';

const NOW = Date.parse('2026-12-25T12:00:00Z');
const at = (hours) => new Date(NOW - hours * 3_600_000).toISOString();
const incident = (id, more) => ({ id, number: `INC${id}`, title: 'Checkout is slow', service: 'checkout', environment: 'prod', severity: 'high', open: true, started_at: at(2), ended_at: null, ...more });
const release = (id, more) => ({ id, number: `CHG${id}`, title: '', service: 'checkout', environment: 'prod', at: at(2.25), ...more });
const day = (more) => ({ since: at(24), now: at(0), incidents: [], releases: [], unavailable: [], partial: false, ...more });

test('the heading counts what needs the person, and does not guess', () => {
  assert.equal(overviewHeading(4), 'Four things need you');
  assert.equal(overviewHeading(1), 'One thing needs you');
  assert.equal(overviewHeading(12), '12 things need you');
  assert.equal(overviewHeading(0), 'Nothing needs you now');
  assert.equal(overviewHeading(null), 'Overview');
});

test('the sentence says what came first and never what caused it', () => {
  const text = daySentence(day({ incidents: [incident(4)], releases: [release(7), release(8, { at: at(1) }), release(9, { service: 'mail', at: at(2.1) }), release(6, { environment: 'dev', at: at(2.1) })] }));
  assert.equal(text, 'Checkout is slow: open for 2 hours. CHG7 went out 15 minutes before it started.');
  assert.doesNotMatch(text, /cause|because|due to/i);
  assert.equal(daySentence(day({ incidents: [incident(4, { service: '' })], releases: [release(7, { service: '' })] })), 'Checkout is slow: open for 2 hours.');
});

test('what could not be read is unknown, not none', () => {
  assert.equal(readOverviewDay({ error: 'x' }), null);
  assert.match(daySentence(null), /unknown/);
  assert.match(daySentence(day({ unavailable: ['incidents'] })), /unknown/);
  assert.match(daySentence(day({ unavailable: ['releases'] })), /Releases could not be loaded/);
  assert.equal(daySentence(day()), 'No incident is open.');
});

test('each service has one row, with the most serious first', () => {
  const rows = dayRows(day({
    incidents: [incident(1, { service: 'mail', severity: 'critical', open: false }), incident(2, { service: 'orders', severity: 'low' }), incident(3)],
    releases: [release(7, { service: 'Checkout' }), release(8, { service: 'search' }), release(9, { service: ' ' })],
  }));
  assert.deepEqual(rows.map((row) => row.service), ['checkout', 'orders', 'mail', 'search', 'Service unknown']);
  assert.equal(rows[0].releases.length, 1);
  assert.equal(dayPosition(day(), at(0)), NOW_AT);
  assert.equal(dayPosition(day(), at(40)), 0);
});

test('an approval shows unknown numbers without a plan, and no fact twice', () => {
  assert.deepEqual(planCounts(null).map(([, count]) => count), [null, null, null, null]);
  assert.deepEqual(planCounts({ has_plan: true, add: 3, change: 1, replace: 2, destroy_only: 0 }), [['Create', 1], ['Update', 1], ['Replace', 2], ['Delete', 0]]);
  const card = (state, summary) => ({ key: summary, title: '', state, summary, details: [] });
  const risk = { level: 'high', reasons: ['Deletes 1 resource', 'Changes production'], missing: ['No cost estimate'] };
  assert.deepEqual(newReasons({ risk, cards: [card('review', 'Deletes 1 resource.'), card('unknown', 'No estimate has been posted.')] }), ['Changes production']);
  assert.deepEqual(newReasons({ risk, cards: [card('clear', 'Fine.')] }), ['Deletes 1 resource', 'Changes production', 'No cost estimate']);
});

test('the time left on an incident is said in words', () => {
  assert.equal(slaWords({ response_remaining: '6m left' }), 'Response due in 6m');
  assert.equal(slaWords({ response_remaining: 'breached 5m ago', response_breached: true }), 'Response overdue');
  assert.equal(slaWords({ responded_at: at(1), resolve_remaining: '6h left' }), 'Resolution due in 6h');
  assert.equal(slaWords(null), 'Response time unknown');
});
