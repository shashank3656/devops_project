import assert from 'node:assert/strict';
import { test } from 'node:test';
import { nextTab } from '../../shared-ui/tabKeys.ts';

const tabs = ['chat', 'docs', 'more'];

test('arrow keys move between tabs and wrap', () => {
  assert.equal(nextTab(tabs, 'chat', 'ArrowRight'), 'docs');
  assert.equal(nextTab(tabs, 'more', 'ArrowRight'), 'chat');
  assert.equal(nextTab(tabs, 'chat', 'ArrowLeft'), 'more');
});

test('Home and End go to the ends, and other keys do nothing', () => {
  assert.equal(nextTab(tabs, 'docs', 'Home'), 'chat');
  assert.equal(nextTab(tabs, 'docs', 'End'), 'more');
  for (const key of ['Tab', 'Enter', 'a']) assert.equal(nextTab(tabs, 'docs', key), null);
});
