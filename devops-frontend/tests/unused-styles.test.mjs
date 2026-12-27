import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { findUnused, removeReplaced, removeUnused, STYLES, usage } from '../scripts/unused-styles.mjs';

test('every style belongs to a page (SHA-86)', () => {
  const unused = findUnused().flatMap(({ file, removed }) => removed.map((name) => `${file}: .${name}`));
  assert.deepEqual(unused, [], 'delete these with "node scripts/unused-styles.mjs --remove"');
});

test('the style files do not grow again (SHA-154)', () => {
  const lines = STYLES.reduce((sum, file) => sum + readFileSync(new URL(`../${file}`, import.meta.url), 'utf8').split('\n').length, 0);
  assert.ok(lines <= 18_450, `${lines} lines. Use the shared parts instead of new styles.`);
});

test('a name the source builds counts as used', () => {
  const isUsed = usage("className={`badge--${state}`} 'row-' + kind `${block}__title` `card${open ? '-open' : ''}` key={`gate-${id}`}");
  for (const name of ['badge--ok', 'row-new', 'panel__title', 'card-open']) assert.ok(isUsed(name), name);
  for (const name of ['badges', 'panel__body', 'gone', 'gate-approvals']) assert.ok(!isUsed(name), name);
});

test('only what can never apply is removed', () => {
  const isUsed = (name) => name !== 'gone';
  assert.equal(removeUnused('.a, .gone { color: red }\n.gone .a { x: y }\n@media print { .gone { x: y } }\n.a:not(.gone) { x: y }', isUsed).css, '.a { color: red }\n.a:not(.gone) { x: y }');
  const css = '.a { color: red; margin: 0 !important }\n.b { color: blue }\n.a { color: green }';
  assert.equal(removeReplaced([css]).sheets[0], '.a { margin: 0 !important }\n.b { color: blue }\n.a { color: green }');
  const kept = ['.a { color: red }\n@media print { .a { color: green } }', '.a { height: 100vh }\n.a { height: 100dvh }', '.a, .b { color: red }\n.a { color: green }'];
  for (const text of kept) assert.equal(removeReplaced([text]).sheets[0], text);
});
