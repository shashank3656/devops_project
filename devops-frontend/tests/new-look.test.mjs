import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';

const read = (path) => readFileSync(join(import.meta.dirname, '..', path), 'utf8');
const tokens = read('../shared-ui/tokens.css').replace(/\/\*[\s\S]*?\*\//g, '');
const block = (selector) => {
  const start = tokens.indexOf(`${selector} {`);
  assert.notEqual(start, -1, selector);
  return Object.fromEntries([...tokens.slice(start, tokens.indexOf('\n}', start)).matchAll(/(--[\w-]+): ([^;]+);/g)].map(([, name, value]) => [name, value]));
};
const light = block("html[data-look='new']");
const looks = { light, dark: { ...light, ...block("html[data-look='new'][data-theme='dark']") } };

const lightness = (hex) => {
  const [r, g, b] = [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16) / 255).map((part) => (part <= 0.03928 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (one, two) => {
  const [low, high] = [lightness(one), lightness(two)].sort((a, b) => a - b);
  return (high + 0.05) / (low + 0.05);
};

test('text in the new look can be read on every background, in light and dark', () => {
  const pairs = ['--ig-text', '--ig-text-2', '--ig-muted', '--ig-faint', '--ig-accent-text'].flatMap((text) => ['--ig-bg', '--ig-bg-subtle', '--ig-surface', '--ig-surface-2', '--ig-surface-3', '--ig-accent-soft'].map((under) => [text, under]));
  for (const status of ['success', 'warning', 'danger', 'info']) pairs.push([`--ig-${status}`, `--ig-${status}-soft`], [`--ig-${status}`, '--ig-surface']);
  for (const [theme, look] of Object.entries(looks)) {
    for (const [text, under] of pairs) assert.ok(contrast(look[text], look[under]) >= 4.5, `${theme}: ${text} on ${under} is ${contrast(look[text], look[under]).toFixed(2)}`);
    for (const under of ['--ig-accent', '--ig-accent-hover']) assert.ok(contrast('#ffffff', look[under]) >= 4.5, `${theme}: white on ${under}`);
  }
});

test('the new look applies only when it is chosen, and dark replaces every light surface', () => {
  const theme = read('../shared-ui/theme.css');
  assert.doesNotMatch(theme, /html\[data-theme='(light|dark)'\] \.devops-layout \{\s*--ig-bg/);
  for (const name of Object.keys(light)) if (/^--ig-(bg|surface|border|text|muted|faint|accent|success|warning|danger|info|overlay|shadow|focus)/.test(name) && !/^--ig-text-(xs|sm|md|lg|xl|2xl|3xl)$/.test(name)) assert.notEqual(looks.dark[name], light[name], name);
});

test('the page start and the switch agree on the look people get first', () => {
  const [, chosen] = read('lib/lookChoice.ts').match(/DEFAULT_LOOK: LookChoice = '(\w+)'/);
  const [, boot] = read('public/theme-boot.js').match(/getItem\('opstrellis-look'\) \|\| '(\w+)'/);
  assert.equal(boot, chosen);
  const [, server] = read('../shared-ui/useNewLook.ts').match(/=== 'new', \(\) => (\w+)\)/);
  assert.equal(server === 'true' ? 'new' : 'today', chosen);
});

test('fonts come from our own files', () => {
  for (const [, address] of tokens.matchAll(/url\('([^']+)'\)/g)) {
    assert.match(address, /^\.\/fonts\//);
    assert.equal(readFileSync(join(import.meta.dirname, '../../shared-ui', address)).subarray(0, 4).toString(), 'wOF2');
  }
});
