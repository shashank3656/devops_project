import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';
import { join, relative } from 'node:path';
import { test } from 'node:test';
import { PAGE_TITLES } from '../lib/pageTitles.ts';
import { pathAllowed, portalGrants } from '../lib/portalAccess.ts';
import { shownMenu, tabFor, WORK_MENU } from '../lib/workMenu.ts';

const PAGES = join(import.meta.dirname, '../pages');
const routes = readdirSync(PAGES, { recursive: true })
  .filter((file) => file.endsWith('.tsx') && !/(^|\/)_/.test(file))
  .map((file) => `/${relative('.', file).replace(/\.tsx$/, '').replace(/(^|\/)index$/, '')}`);

// Pages that need no menu entry, each with the reason.
const ELSEWHERE = {
  '/': 'sends to the overview', '/notifications': 'sends to requests', '/change-risk': 'sends to changes', '/project-dependencies': 'sends to projects',
  '/cost/anomalies': 'sends to budgets', '/security/code-scan': 'sends to vulnerabilities', '/external-status/providers': 'sends to external status',
  '/security/connect-github': 'GitHub sends people here', '/login': 'sign-in', '/forgot-password': 'sign-in', '/reset-password': 'sign-in', '/verify-required': 'sign-in',
  '/ui-parts': 'for people who build pages', '/workload': 'no group can open it', '/team': 'no group can open it', '/service-heatmap': 'no group can open it',
};
const tabs = WORK_MENU.flatMap((group) => group.entries.flatMap((entry) => entry.tabs));
const all = portalGrants({ role: 'admin' });

test('every page is in the menu, in a tab, or under one of them', () => {
  assert.ok(routes.length > 130);
  const lost = routes.filter((route) => !(route in ELSEWHERE) && !route.startsWith('/profile') && !route.startsWith('/requests/') && !tabFor(tabs, route));
  assert.deepEqual(lost, []);
});

test('every tab opens a page that exists, under its own name', () => {
  assert.deepEqual(tabs.filter(({ href }) => !routes.includes(href)), []);
  assert.deepEqual(tabs.filter(({ href, label }) => PAGE_TITLES[href] !== label), []);
  assert.equal(new Set(tabs.map(({ href }) => href)).size, tabs.length);
});

test('a page nobody can open today is listed as such', () => {
  for (const [route, why] of Object.entries(ELSEWHERE)) if (why === 'no group can open it') assert.equal(pathAllowed(route, all), false, route);
});

test('someone with full access sees 18 entries', () => {
  const groups = shownMenu((href) => pathAllowed(href, all), true, '/dashboard');
  assert.deepEqual(groups.map(({ title }) => title), ['', 'Work', 'Run', 'Deliver', 'Improve', 'Manage']);
  assert.equal(groups.flatMap(({ entries }) => entries).length, 18);
});

test('a person sees only what their grants allow, and no empty group', () => {
  const requester = portalGrants({ user_type: 'portal_user' });
  const groups = shownMenu((href) => pathAllowed(href, requester), false, '/requests/41');
  assert.deepEqual(groups.map(({ title, entries }) => [title, entries.map(({ label, href }) => `${label} ${href}`)]), [['Work', ['Requests /my-requests']], ['Deliver', ['Projects /my-projects']]]);
  assert.equal(groups[0].entries[0].active, true);
  const operator = portalGrants({ user_type: 'devops_user' });
  for (const { href } of shownMenu((href) => pathAllowed(href, operator), false, '/').flatMap(({ entries }) => entries.flatMap((entry) => entry.tabs))) assert.ok(pathAllowed(href, operator), href);
});

test('the entry and tab with the longest matching address are open', () => {
  const open = (path) => shownMenu(() => true, true, path).flatMap(({ entries }) => entries).filter(({ active }) => active).map(({ label }) => label);
  assert.deepEqual(open('/cost/kubernetes'), ['Kubernetes']);
  assert.deepEqual(open('/cost/projects/[id]'), ['Cost']);
  assert.deepEqual(open('/k8s-failures/[id]'), ['Kubernetes']);
  assert.deepEqual(open('/operations/webhooks/new'), ['Settings and access']);
  assert.deepEqual(open('/profile'), []);
  assert.equal(tabFor(tabs, '/on-call/handovers/[id]'), '/on-call/handovers');
});
