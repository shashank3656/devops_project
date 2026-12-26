import assert from 'node:assert/strict';
import test from 'node:test';
import { amountText, isOpenSaving, nextStep } from '../lib/cutCost.ts';

test('an unknown amount is never zero', () => {
  assert.equal(amountText(null, 'USD'), 'Unknown');
  assert.equal(amountText(undefined, 'USD'), 'Unknown');
  assert.equal(amountText(0, 'USD'), '$0.00');
  assert.equal(amountText(1234.5, 'USD'), '$1,235');
});

test('a saving needs another person before it is changed', () => {
  assert.equal(nextStep({ state: 'found', can_approve: false }).action, 'plan');
  assert.ok(nextStep({ state: 'planned', can_approve: false }).blocked);
  assert.equal(nextStep({ state: 'planned', can_approve: true }).blocked, undefined);
  assert.equal(nextStep({ state: 'approved', can_approve: false }).action, 'changed');
  assert.equal(nextStep({ state: 'proven', can_approve: true }), null);
  assert.equal(isOpenSaving({ state: 'dismissed' }), false);
});
