import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';

function sources(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === 'node_modules' ? [] : sources(path);
    return /\.tsx?$/.test(entry.name) ? [path] : [];
  });
}

// The server has no browser storage, so state read from it on the first render makes React discard the server page.
test('no component starts its state from browser storage behind a window check', () => {
  const root = join(import.meta.dirname, '..');
  const seeded = ['components', 'pages'].flatMap((dir) => sources(join(root, dir)))
    .filter((path) => /useState[^;\n]*typeof window[^;\n]*(localStorage|sessionStorage|readStored)/.test(readFileSync(path, 'utf8')));
  assert.deepEqual(seeded, []);
});
