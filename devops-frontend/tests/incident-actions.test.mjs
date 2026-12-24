import assert from 'node:assert/strict';
import { test } from 'node:test';
import { incidentNextAction, personLabel } from '../lib/itsm.ts';

test('the main action follows the incident state', () => {
  for (const status of ['open', 'new']) assert.equal(incidentNextAction(status), 'acknowledge');
  for (const status of ['acknowledged', 'investigating', 'mitigating', 'on_hold', 'monitoring']) assert.equal(incidentNextAction(status), 'resolve');
  for (const status of ['draft', 'resolved', 'closed', 'cancelled']) assert.equal(incidentNextAction(status), '');
});

test('an owner is shown by name without an email address', () => {
  assert.equal(personLabel('priya', 'Unassigned'), 'priya');
  assert.equal(personLabel('priya.k@example.com', 'Unassigned'), 'priya.k');
  assert.equal(personLabel('', 'Unassigned'), 'Unassigned');
});
