import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import test from 'node:test';

const files = ['../pages', '../components', '../lib', '../../shared-ui'].flatMap((folder) => {
  const root = new URL(`${folder}/`, import.meta.url);
  return readdirSync(root, { recursive: true }).filter((name) => /\.tsx?$/.test(name) && !name.includes('node_modules') && name !== 'supportContent.ts').map((name) => new URL(name.split('/').map(encodeURIComponent).join('/'), root));
});
// Help (supportContent.ts) is the one place that explains how the product counts.
const lines = files.flatMap((file) => readFileSync(file, 'utf8').split('\n').map((text, index) => ({ text, at: `${decodeURIComponent(file.pathname)}:${index + 1}` })).filter(({ text }) => !/^\s*(\/\/|\/?\*)/.test(text)));
const find = (pattern) => lines.filter(({ text }) => pattern.test(text)).map(({ at }) => at);

test('texts tell people what to do, not how the product counts', () => {
  assert.ok(files.length > 200);
  assert.deepEqual(find(/stays? (Unknown|Inconclusive)|(never|not) (a )?(Healthy|Secure)\b|never \$0|not a (secure label|health signal)/), []);
});

test('waiting texts use one character for the dots', () => {
  assert.deepEqual(find(/[A-Za-z]\.\.\.['"`<]/), []);
});
