#!/usr/bin/env node
/**
 * Opens every page in one look and reports serious accessibility problems in light and dark, script
 * errors, more than one main button, and pages that scroll sideways on a phone (SHA-97). Pages without sample records show their
 * empty or error state. LOOK=today checks the other look. PART=1/3 checks a third of the
 * pages, and naming pages checks only those: node scripts/every-page.mjs /iam /on-call
 */
import { readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import axe from 'axe-core';
import { openPortal, startPortal, SITE } from './portal-browser.mjs';

const PAGES = join(dirname(fileURLToPath(import.meta.url)), '../pages');
const LOOK = process.env.LOOK === 'today' ? 'today' : 'new';
const [part, parts] = (process.env.PART || '1/1').split('/').map(Number);
const SAMPLES = { '/changes/[id]': '/changes/7', '/on-call/handovers/[id]': '/on-call/handovers/5', '/knowledge/[id]': '/knowledge/3', '/incidents/[id]': '/incidents/4', '/security/check/run': '/security/check/run?id=7', '/security/check/problem': '/security/check/problem?id=2', '/security/check/site': '/security/check/site?id=3' };
const SIGNED_OUT = ['/login', '/forgot-password', '/reset-password', '/verify-required'];

const routes = readdirSync(PAGES, { recursive: true })
  .filter((file) => file.endsWith('.tsx') && !/(^|\/)_|^api\//.test(file))
  .map((file) => `/${file.replace(/(\/?index)?\.tsx$/, '')}`)
  .filter((route) => process.argv.length < 3 || process.argv.includes(route))
  .sort()
  .filter((_, index) => index % parts === part - 1);

const { browser, stop } = await startPortal();
let failed = 0;
const total = routes.length;

async function check(route) {
  const { page, state, close } = await openPortal(browser, { look: LOOK, signedIn: !SIGNED_OUT.includes(route) });
  const problems = new Set();
  try {
    await page.goto(SITE + (SAMPLES[route] || route.replace(/\[[^\]]+\]/g, '1')));
    await page.waitForTimeout(1200);
    await page.evaluate(axe.source);
    for (const theme of ['light', 'dark']) {
      await page.evaluate((wanted) => {
        document.documentElement.dataset.theme = wanted;
      }, theme);
      await page.waitForTimeout(350);
      const found = await page.evaluate(() => window.axe.run(document, { resultTypes: ['violations'], runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'] } }));
      for (const fault of found.violations.filter((one) => one.impact === 'serious' || one.impact === 'critical')) {
        for (const node of fault.nodes.slice(0, 5)) problems.add(`${theme} ${fault.id}: ${node.target.join(' ')} ${((node.any[0] || node.all[0] || node.none[0])?.message || '').slice(0, 150)}`);
      }
    }
    const main = await page.evaluate(() => [...document.querySelectorAll('main .btn-primary, .devops-main-new .btn-primary')]
      .filter((one) => one.getClientRects().length && !one.closest('[role="dialog"], .ig-bulkbar, .ext-status'))
      .map((one) => one.innerText.trim()));
    if (LOOK === 'new' && main.length > 1 && route !== '/ui-parts') problems.add(`more than one main button: ${main.join(' | ')}`);
    await page.setViewportSize({ width: 375, height: 812 });
    await page.waitForTimeout(250);
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    if (over > 0) problems.add(`scrolls ${over}px sideways on a phone`);
  } catch (error) {
    problems.add(`could not be checked: ${error.message.slice(0, 160)}`);
  }
  for (const error of state.errors) problems.add(`failed: ${error.slice(0, 160)}`);
  await close();
  if (!problems.size) return;
  failed += 1;
  console.error(`[every page] ${route}`);
  for (const problem of problems) console.error(`    - ${problem}`);
}

try {
  await Promise.all(Array.from({ length: 5 }, async () => {
    while (routes.length) await check(routes.shift());
  }));
} finally {
  await stop();
}
console.log(`[every page] ${total - failed} of ${total} pages have nothing to fix`);
process.exit(failed ? 1 : 0);
