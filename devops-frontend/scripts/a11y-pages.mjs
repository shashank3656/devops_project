#!/usr/bin/env node
/**
 * Accessibility check of the real, built pages (SHA-72). Each page is opened in light and dark
 * with sample data. Any serious or critical fault fails the build.
 */
import { mkdirSync } from 'node:fs';
import { createRequire } from 'node:module';
import { openPortal, startPortal, SITE } from './portal-browser.mjs';

const axe = createRequire(import.meta.url)('axe-core');
// A fault that cannot be fixed yet goes here with the Linear issue that will fix it.
const KNOWN = [
  // { page: 'overview', rule: 'color-contrast', issue: 'SHA-00' },
];
const SHOTS = process.env.A11Y_SHOTS || '';

const PAGES = [
  { name: 'sign-in', path: '/login', ready: 'Check the work', signedIn: false },
  { name: 'overview', path: '/dashboard', ready: 'Since you were last here' },
  { name: 'approvals', path: '/approval-center?id=41', ready: 'Worth asking' },
  { name: 'requests', path: '/tickets', ready: 'sample-queue' },
  { name: 'incident', path: '/incidents/4', ready: 'What is suspected' },
  { name: 'change', path: '/changes/7', ready: 'Raise checkout pool size' },
  { name: 'handover', path: '/on-call/handovers/5', ready: 'Risks for the next shift' },
  { name: 'knowledge-draft', path: '/knowledge/3', ready: 'Drafted from the incident records' },
  { name: 'incident-review', path: '/incidents/4#review', ready: 'What slowed people down' },
  {
    name: 'request-described',
    path: '/requests/new',
    ready: 'Describe what you need',
    then: async (page) => {
      await page.getByLabel('Describe what you need in your own words').fill('an urgent database for customer invoices');
      await page.getByRole('button', { name: 'Fill in the form' }).click();
      await page.getByText('Still needed from you').waitFor();
    },
  },
  { name: 'shared-parts', path: '/ui-parts', ready: 'Evidence card' },
  {
    name: 'shared-dialog',
    path: '/ui-parts',
    ready: 'Evidence card',
    then: async (page) => {
      await page.getByRole('button', { name: 'Open the dialog' }).click();
      await page.getByRole('dialog').getByText('Nothing is removed').waitFor();
    },
  },
  { name: 'incident-list', path: '/incidents', ready: 'Checkout is slow' },
  {
    name: 'alert-suggestions',
    path: '/alert-suggestions?alert=40',
    ready: 'Would still fire',
    then: async (page) => {
      await page.getByText('Put together from the records').waitFor();
    },
  },
  { name: 'incident-new', path: '/incidents/new', ready: 'Affected scope' },
  { name: 'long-menu', path: '/changes', ready: 'New change', menu: 'today' },
  { name: 'work-menu', path: '/changes', ready: 'Change calendar', menu: 'work' },
  { name: 'work-menu-settings', path: '/assistant-settings', ready: 'Alert analytics', menu: 'work' },
  { name: 'new-look-parts', path: '/ui-parts', ready: 'Evidence card', look: 'new' },
  { name: 'new-look-overview', path: '/dashboard', ready: 'Since you were last here', look: 'new' },
  { name: 'new-look-approvals', path: '/approval-center?id=41', ready: 'Worth asking', look: 'new' },
  { name: 'new-look-incidents', path: '/incidents', ready: 'Checkout is slow', look: 'new' },
  { name: 'new-look-requests', path: '/tickets', ready: 'sample-queue', look: 'new' },
  { name: 'new-look-alerts', path: '/alert-suggestions?alert=40', ready: 'Would still fire', look: 'new' },
  { name: 'new-look-changes', path: '/changes', ready: 'Raise checkout pool size', look: 'new' },
  {
    name: 'new-look-filter',
    path: '/incidents?severity=p2',
    ready: 'Checkout is slow',
    look: 'new',
    then: async (page) => {
      await page.getByRole('button', { name: 'Add filter' }).click();
      await page.getByRole('dialog').waitFor();
    },
  },
  { name: 'new-look-vulnerabilities', path: '/security/vulnerabilities', ready: 'left-over-parser', look: 'new' },
  {
    name: 'new-look-releases',
    path: '/promotions',
    ready: 'Change payment retry rules',
    look: 'new',
    then: async (page) => {
      await page.getByText('Checks and approvals').nth(2).click();
      await page.getByText('Recent high-risk merge').waitFor();
    },
  },
  { name: 'new-look-nothing-found', path: '/incidents?status=on_hold', ready: 'No incidents', look: 'new' },
  { name: 'new-look-incident', path: '/incidents/4', ready: 'What is suspected', look: 'new' },
  {
    name: 'new-look-settings',
    look: '',
    path: '/profile',
    ready: 'Use the new look',
    then: async (page) => {
      const look = () => page.evaluate(() => document.documentElement.dataset.look || 'today');
      if ((await look()) !== 'new') throw new Error('Somebody who chose nothing does not get the new look.');
      await page.getByRole('checkbox', { name: 'Use the new look' }).uncheck();
      if ((await look()) !== 'today') throw new Error('The switch did not bring the old look back.');
      // The first thing painted after a reload must already have the chosen look.
      await page.addInitScript(() => new PerformanceObserver(() => { window.firstLook ??= document.documentElement.dataset.look || 'today'; }).observe({ type: 'paint', buffered: true }));
      await page.reload();
      await page.getByText('Use the new look').waitFor();
      await page.waitForFunction(() => window.firstLook);
      if ((await page.evaluate(() => window.firstLook)) !== 'today') throw new Error('The new look showed first after a reload, although the old one was chosen.');
      await page.getByRole('checkbox', { name: 'Use the new look' }).check();
      await page.evaluate(() => document.fonts.ready);
      if (!(await page.evaluate(() => [...document.fonts].some((font) => font.family.includes('Geist') && font.status === 'loaded')))) throw new Error('The Geist font did not load.');
    },
  },
  { name: 'new-look-sign-in', path: '/login', ready: 'Check the work', look: 'new', signedIn: false },
  { name: 'settings', path: '/profile', ready: 'Use the menu grouped by work' },
  {
    name: 'new-look-api-keys',
    path: '/profile/api-keys',
    ready: 'Nightly report',
    look: 'new',
    then: async (page) => {
      const create = page.getByRole('button', { name: 'Create API key' });
      await page.getByLabel('Key name').fill('Nightly job');
      await page.getByRole('checkbox', { name: 'Create requests' }).uncheck();
      if (await create.isDisabled()) throw new Error('A key with one box ticked could not be created.');
      await page.getByRole('checkbox', { name: 'Read request history' }).uncheck();
      await page.getByText('Tick at least one.').waitFor();
      if (await create.isEnabled()) throw new Error('A key with nothing ticked could be created.');
      await page.getByText('Not recognised: history:raed').waitFor();
      await page.getByRole('button', { name: 'Project: All projects' }).click();
      await page.getByLabel('Find a project').waitFor();
    },
  },
  {
    name: 'new-look-create-webhook',
    path: '/operations/webhooks/new',
    ready: 'One webhook for each tool is safer',
    look: 'new',
    then: async (page) => {
      await page.getByRole('checkbox', { name: 'Grafana' }).check();
      const sent = page.waitForRequest((request) => request.method() === 'POST' && request.url().endsWith('/api/devops/inbound-sources'));
      await page.getByLabel('Name').fill('Checkout deploy');
      await page.getByRole('button', { name: 'Create webhook' }).click();
      const { kind } = (await sent).postDataJSON();
      if (kind !== 'change,grafana') throw new Error(`The webhook was sent with the uses "${kind}".`);
      await page.getByText('Webhook saved').waitFor();
    },
  },
  { name: 'new-look-webhooks', path: '/operations/webhooks', ready: 'Change request, Grafana', look: 'new', then: async (page) => page.getByRole('button', { name: 'Sample' }).first().click() },
  { name: 'new-look-outgoing-webhooks', path: '/operations/webhooks/outgoing', ready: 'Request approved', look: 'new', then: async (page) => page.getByRole('button', { name: 'Edit' }).first().click() },
  { name: 'assistant-settings', path: '/assistant-settings', ready: 'Use by week' },
  {
    name: 'assistant-answer',
    path: '/incidents/4',
    ready: 'Error rate is rising.',
    then: async (page) => {
      await page.getByRole('button', { name: 'Ask about this incident' }).click();
      await page.getByRole('button', { name: 'Why did this start?' }).click();
      await page.getByText('Suspected, not confirmed: the checkout pool').waitFor();
      await page.getByRole('textbox', { name: 'Your question' }).fill('Who approved it?');
      await page.keyboard.press('Enter');
      await page.getByText('No rollback step is recorded').waitFor();
      await page.getByRole('dialog').getByRole('button', { name: 'Not right' }).last().click();
      await page.getByRole('textbox', { name: 'What was wrong?' }).waitFor();
    },
  },
  {
    name: 'assistant',
    path: '/dashboard',
    ready: 'Approve sample-queue',
    then: async (page) => {
      await page.getByRole('button', { name: 'Help & guides' }).first().click();
      // The panel moves the focus inside itself just after it opens.
      await page.waitForFunction(() => document.activeElement?.closest('[role="dialog"]'));
      const docs = page.getByRole('tab', { selected: true });
      await docs.focus();
      const before = await docs.textContent();
      await page.keyboard.press('ArrowLeft');
      const after = await page.getByRole('tab', { selected: true }).textContent();
      if (before === after) throw new Error('The arrow keys did not move between the assistant tabs.');
    },
  },
];

async function check(browser, target, theme) {
  const { page, state, close } = await openPortal(browser, { theme, menu: target.menu, look: target.look, signedIn: target.signedIn !== false });
  const problems = [];
  try {
    await page.goto(`${SITE}${target.path}`);
    await page.getByText(target.ready).first().waitFor({ timeout: 20000 });
    if (target.then) await target.then(page);
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(400);
    // Evaluated by the browser tools, so the page's own content policy stays on.
    await page.evaluate(axe.source);
    const found = await page.evaluate(() => window.axe.run(document, { resultTypes: ['violations'], runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'] } }));
    for (const fault of found.violations) {
      if (fault.impact !== 'serious' && fault.impact !== 'critical') continue;
      const known = KNOWN.find((item) => item.page === target.name && item.rule === fault.id);
      const line = `${fault.id}: ${fault.help}\n${fault.nodes.slice(0, 40).map((node) => `      ${node.target.join(' ')}\n        ${(node.any[0] || node.all[0] || node.none[0])?.message || ''}`).join('\n')}`;
      if (known) console.log(`  known (${known.issue}) ${line}`);
      else problems.push(line);
    }
  } catch (error) {
    problems.push(`the page could not be checked: ${error.message}`);
  }
  if (state.errors.length) problems.push(`the page failed: ${state.errors.join('; ')}`);
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/${target.name}-${theme}.png`, fullPage: true }).catch(() => {});
  if (state.unknown.size) console.log(`  [${target.name}] no sample for ${[...state.unknown].join(', ')}`);
  await close();
  return problems;
}

if (SHOTS) mkdirSync(SHOTS, { recursive: true });
const { browser, stop } = await startPortal();
let failed = 0;
try {
  for (const target of PAGES) {
    const results = await Promise.all(['light', 'dark'].map((theme) => check(browser, target, theme)));
    results.forEach((problems, index) => {
      const theme = ['light', 'dark'][index];
      if (!problems.length) console.log(`[a11y] ${target.name} (${theme}): ok`);
      else {
        failed += 1;
        console.error(`[a11y] ${target.name} (${theme}): ${problems.length} to fix`);
        for (const problem of problems) console.error(`    - ${problem}`);
      }
    });
  }
} finally {
  await stop();
}
process.exit(failed ? 1 : 0);
