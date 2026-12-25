import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';

const ROOT = new URL('..', import.meta.url).pathname;
const files = ['pages', 'components', '../shared-ui'].flatMap((folder) => readdirSync(join(ROOT, folder), { recursive: true })
  .filter((name) => name.endsWith('.tsx') && !name.includes('node_modules'))
  .map((name) => `${folder}/${name}`));

test('a tab or a switch that is on is not drawn as the main button', () => {
  const wrong = files.filter((file) => [...readFileSync(join(ROOT, file), 'utf8').matchAll(/<(?:button|Button)\b(?:=>|[^>])*>/g)]
    .some(([tag]) => /aria-(pressed|selected)/.test(tag) && /primary/.test(tag)));
  assert.deepEqual(wrong, [], 'use btn-secondary: aria-pressed or aria-selected already shades it');
});
