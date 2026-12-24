import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { PAGE_TITLES } from '../lib/pageTitles.ts';

const layout = readFileSync(join(import.meta.dirname, '../components/DevOpsLayout.tsx'), 'utf8');

// Every `{ href, label }` entry: the sidebar, its sub-entries, and the mobile tabs.
const menu = [...layout.matchAll(/href: (?:'([^']+)'|serviceDeskHref),\s*label: '([^']+)'/g)].map(
  ([, href = '/service-desk', label]) => ({ href, label }),
);
// Search results write the label first. Links with a query are actions, not pages.
const commands = layout.slice(layout.indexOf('<CommandPalette'), layout.indexOf('<SupportHub'));
const search = [...commands.matchAll(/label: '([^']+)', href: '([^'?]+)'/g)].map(([, label, href]) => ({ href, label }));

test('each page in the menu appears under its page title', () => {
  assert.ok(menu.length > 60);
  const labels = new Map();
  for (const { href, label } of menu) labels.set(href, [...(labels.get(href) || []), label]);
  // A group and its first entry share an address, so one of the two names the page and the other may name the view.
  const wrong = [...labels].filter(([href, names]) => !names.includes(PAGE_TITLES[href]));
  assert.deepEqual(wrong, []);
});

test('search uses the same page names', () => {
  assert.ok(search.length > 20);
  assert.deepEqual(search.filter(({ href, label }) => PAGE_TITLES[href] !== label), []);
});

test('Approvals is in the menu and in search', () => {
  assert.equal(PAGE_TITLES['/approval-center'], 'Approvals');
  assert.ok(menu.some(({ href }) => href === '/approval-center'));
  assert.ok(search.some(({ href }) => href === '/approval-center'));
});
