import assert from 'node:assert/strict';
import test from 'node:test';
import { addedTo, adviceOf, canUpdatePackage, changeState, isWaiting, packageRecord, stepsText } from '../lib/helpers.ts';

test('a new draft never replaces the text of an old runbook', () => {
  const steps = stepsText([{ text: 'Restart it' }, { text: 'Look again' }]);
  assert.equal(steps, '1. Restart it\n2. Look again');
  assert.equal(addedTo('1. Old step\n', 'INC4', steps), '1. Old step\n\nFrom INC4:\n1. Restart it\n2. Look again');
});

test('a package update is offered only when it can work', () => {
  const good = { package: 'left-pad', fixed_version: '1.3.4', direct: true, file: 'web/package-lock.json' };
  assert.ok(canUpdatePackage(good));
  for (const change of [{ direct: false }, { fixed_version: '' }, { file: 'go.mod' }, { file: 'my-package-lock.json' }]) assert.ok(!canUpdatePackage({ ...good, ...change }));
  assert.equal(packageRecord('web/package-lock.json', 'left-pad'), 'web/package.json left-pad');
  assert.equal(packageRecord('package-lock.json', 'left-pad'), 'package.json left-pad');
});

test('what is not known is called Unknown', () => {
  assert.equal(adviceOf('odd').text, 'Unknown');
  assert.equal(changeState('odd').text, 'Unknown');
  assert.ok(isWaiting({ state: 'opening' }) && isWaiting({ state: 'open' }) && !isWaiting({ state: 'merged' }));
});
