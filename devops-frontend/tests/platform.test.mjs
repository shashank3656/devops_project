import assert from 'node:assert/strict';
import test from 'node:test';
import { actionsFor, aloneBlocked, beforeText, changeText, minutesText, numberText, riskOf, stepState } from '../lib/platform.ts';

const actions = [{ id: 'tell', risk: 'low', kinds: null }, { id: 'pause', risk: 'high', kinds: null }, { id: 'back', risk: 'low', kinds: ['release_failed'] }];

test('what is not known is said in words', () => {
  assert.equal(minutesText(null), 'Unknown');
  assert.equal(minutesText(14.25), '14 min');
  assert.equal(numberText({ value: null, money: true, unit: 'USD' }), 'Unknown');
  assert.equal(numberText({ value: 0, money: false, unit: '' }), '0');
  assert.equal(beforeText(null), 'Time unknown');
  assert.equal(beforeText(90), '2 h before');
  assert.equal(riskOf('odd').text, 'Unknown');
  assert.equal(changeText({ value: 3, before: null }), '');
  assert.equal(changeText({ value: 3, before: 5 }), '2 fewer than the week before');
});

test('a workflow runs alone only with low risk and enough clean runs', () => {
  assert.match(aloneBlocked({ actions: ['tell', 'pause'], clean_runs: 40, can_run_alone: false }, actions, 20), /always needs a person/);
  assert.match(aloneBlocked({ actions: ['tell'], clean_runs: 4, can_run_alone: false }, actions, 20), /4 of 20/);
  assert.equal(aloneBlocked({ actions: ['tell'], clean_runs: 20, can_run_alone: true }, actions, 20), '');
});

test('only actions that fit the event are offered', () => {
  assert.deepEqual(actionsFor(actions, 'spending_jump').map(({ id }) => id), ['tell', 'pause']);
  assert.equal(actionsFor(actions, 'release_failed').length, 3);
  assert.equal(stepState('waiting').text, 'Not started');
});
