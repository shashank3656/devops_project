#!/usr/bin/env node
/**
 * Counts every hex colour and font size written outside shared-ui/tokens.css (SHA-78).
 * tests/style-values.test.mjs fails when a value is new or used more often than in style-values.json.
 * After removing old styles, run "node scripts/style-values.mjs --lower" to keep the lower numbers.
 */
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = fileURLToPath(new URL('..', import.meta.url));
const SAVED = join(HERE, 'scripts/style-values.json');
const FOLDERS = [join(HERE, 'styles'), join(HERE, 'components'), join(HERE, 'pages'), join(HERE, '../shared-ui')];

function files(folder) {
  return readdirSync(folder, { withFileTypes: true }).flatMap((entry) => {
    if (entry.name === 'node_modules') return [];
    const path = join(folder, entry.name);
    return entry.isDirectory() ? files(path) : /\.(css|tsx)$/.test(entry.name) && entry.name !== 'tokens.css' ? [path] : [];
  });
}

export function valuesIn(text, css) {
  const found = [];
  const clean = text.replace(/\/\*[\s\S]*?\*\//g, '');
  if (css) {
    for (const [, body] of clean.matchAll(/:([^;{}]*)/g)) for (const [hex] of body.matchAll(/#[0-9a-f]{3,8}\b/gi)) found.push(hex.toLowerCase());
    for (const [, size] of clean.matchAll(/font-size:\s*([^;}]+)/g)) if (!/^(var\(|inherit)/.test(size.trim())) found.push(`font-size ${size.replace('!important', '').trim()}`);
  } else {
    for (const [, hex] of clean.matchAll(/['"](#[0-9a-f]{3,8})['"]/gi)) found.push(hex.toLowerCase());
    for (const [, size] of clean.matchAll(/fontSize:\s*['"]?([\d.]+[a-z%]*)/g)) found.push(`font-size ${size}`);
  }
  return found;
}

export function count() {
  const totals = {};
  for (const path of FOLDERS.flatMap(files)) {
    for (const value of valuesIn(readFileSync(path, 'utf8'), path.endsWith('.css'))) totals[value] = (totals[value] || 0) + 1;
  }
  return Object.fromEntries(Object.entries(totals).sort(([a], [b]) => (a < b ? -1 : 1)));
}

export const saved = () => JSON.parse(readFileSync(SAVED, 'utf8'));

export function grown(before, now) {
  return Object.entries(now)
    .filter(([value, times]) => times > (before[value] || 0))
    .map(([value, times]) => `${value}: ${before[value] || 0} before, ${times} now`);
}

if (process.argv[2] === '--lower') {
  const now = count();
  const more = grown(saved(), now);
  if (more.length) {
    console.error(`Use a value from shared-ui/tokens.css instead:\n${more.join('\n')}`);
    process.exit(1);
  }
  writeFileSync(SAVED, `${JSON.stringify(now, null, 1)}\n`);
  console.log(`Saved ${Object.keys(now).length} values.`);
}
