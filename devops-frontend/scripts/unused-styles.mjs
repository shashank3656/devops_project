#!/usr/bin/env node
/**
 * Finds styles that no page uses (SHA-86). A class counts as used when its name is anywhere in the
 * source, or when the source builds names that could give it, such as `badge--${state}`.
 *
 * node scripts/unused-styles.mjs            lists them
 * node scripts/unused-styles.mjs --remove   deletes them
 */
import { readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import postcss from 'postcss';

const APP = join(dirname(fileURLToPath(import.meta.url)), '..');
const SOURCE = ['components', 'context', 'lib', 'pages', 'public', '../shared-ui'];
export const STYLES = ['styles/globals.css', '../shared-ui/workspace.css', '../shared-ui/theme.css', '../shared-ui/new-look.css'];

function sources(folder, out = []) {
  for (const entry of readdirSync(folder, { withFileTypes: true })) {
    const path = join(folder, entry.name);
    if (entry.isDirectory()) {
      if (entry.name !== 'node_modules' && entry.name !== '.next') sources(path, out);
    } else if (/\.(tsx?|m?js|html)$/.test(entry.name)) out.push(readFileSync(path, 'utf8'));
  }
  return out;
}

export function usage(text) {
  const words = new Set(text.match(/[A-Za-z_][\w-]*/g));
  const starts = new Set();
  const ends = new Set();
  // Keys, ids and file names are built the same way as class names, but they are none.
  text = text.replace(/(?:\bkey|\bid|Id|aria-[a-z]+|\.download|Idempotency-Key')\s*[=:]\s*\{?[^`{}\n]{0,40}`[^`]*`/g, '').replace(/\$\{id\}-[\w-]+/g, '');
  // `name--${x}` and 'name--' + x: every class that starts this way may be used.
  for (const [, start] of text.matchAll(/([A-Za-z_][\w-]*[-_])(?:\$\{|['"`]\s*\+)/g)) starts.add(start);
  // `name${x}` where x may be '-open' or ' open'.
  for (const [, start] of text.matchAll(/([A-Za-z][\w-]*[A-Za-z0-9])\$\{/g)) starts.add(`${start}-`).add(`${start}_`);
  // `${block}__title`: every class that ends this way may be used.
  for (const [, end] of text.matchAll(/\}([-_]{1,2}[A-Za-z][\w-]*)/g)) ends.add(end);
  return (name) => words.has(name) || [...starts].some((start) => name.startsWith(start)) || [...ends].some((end) => name.endsWith(end));
}

const classes = (selector) => [...selector.replace(/\\./g, '_').matchAll(/\.(-?[A-Za-z_][\w-]*)/g)].map((match) => match[1]);

/**
 * A value set again later by the same selector under the same conditions can never apply. Takes the
 * files in the order the page loads them. Values a browser may not know are left alone.
 */
export function removeReplaced(sheets) {
  const roots = sheets.map((css) => postcss.parse(css));
  const later = new Set();
  let count = 0;
  for (const root of [...roots].reverse()) {
    const rules = [];
    root.walkRules((rule) => void rules.push(rule));
    for (const rule of rules.reverse()) {
      const place = [];
      for (let up = rule.parent; up && up.type !== 'root'; up = up.parent) place.unshift(`@${up.name} ${up.params}`);
      if (place.some((name) => /keyframes|font-face/.test(name))) continue;
      const here = [];
      for (const item of [...rule.nodes].reverse()) {
        if (item.type !== 'decl') continue;
        const key = (selector, important) => [...place, selector.replace(/\s+/g, ' '), item.prop, important].join('|');
        const gone = rule.selectors.every((selector) => later.has(key(selector, true)) || (!item.important && later.has(key(selector, false))));
        if (gone) {
          item.remove();
          count += 1;
        } else if (/^[\w\s.%#(),+*/'"-]+$/.test(item.value) && !/(-webkit-|-moz-|color-mix|dvh|svh|lvh|clamp|min\(|max\(|fit-content|clip$)/.test(item.value)) {
          for (const selector of rule.selectors) here.push(key(selector, item.important === true));
        }
      }
      for (const name of here) later.add(name);
      if (!rule.nodes.some((node) => node.type === 'decl')) rule.remove();
    }
  }
  return { sheets: roots.map((root) => root.toString()), count };
}

/** The part of a selector that must match. Names inside :not() and :is(a, b) prove nothing. */
function needed(selector) {
  let out = '';
  let depth = 0;
  for (const letter of selector) {
    if (letter === '(') depth += 1;
    if (depth === 0) out += letter;
    if (letter === ')') depth -= 1;
  }
  return out;
}

export function removeUnused(css, isUsed) {
  const root = postcss.parse(css);
  const removed = new Set();
  root.walkRules((rule) => {
    if (rule.parent?.type === 'atrule' && /keyframes$/.test(rule.parent.name)) return;
    const kept = rule.selectors.filter((selector) => {
      const unused = classes(needed(selector)).filter((name) => !isUsed(name));
      unused.forEach((name) => removed.add(name));
      return unused.length === 0;
    });
    if (kept.length === 0) rule.remove();
    else if (kept.length < rule.selectors.length) rule.selectors = kept;
  });
  let empty = true;
  while (empty) {
    empty = false;
    root.walkAtRules((rule) => {
      if (rule.nodes && !rule.nodes.some((node) => node.type !== 'comment')) {
        rule.remove();
        empty = true;
      }
    });
  }
  const text = root.toString();
  root.walkAtRules(/keyframes$/, (rule) => {
    if (!new RegExp(`animation[^;}]*\\b${rule.params}\\b`).test(text)) rule.remove();
  });
  return { css: root.toString(), removed: [...removed].sort() };
}

export function findUnused() {
  const isUsed = usage(SOURCE.flatMap((folder) => sources(join(APP, folder))).join('\n'));
  return STYLES.map((file) => {
    const before = readFileSync(join(APP, file), 'utf8');
    return { file, before, ...removeUnused(before, isUsed) };
  });
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  for (const { file, before, css, removed } of findUnused()) {
    const lines = (text) => text.split('\n').length;
    console.log(`${relative('..', file)}: ${removed.length} unused names, ${lines(before) - lines(css)} of ${lines(before)} lines`);
    if (process.argv.includes('--remove')) writeFileSync(join(APP, file), css);
    else if (removed.length) console.log(`  ${removed.join(' ')}`);
  }
}
