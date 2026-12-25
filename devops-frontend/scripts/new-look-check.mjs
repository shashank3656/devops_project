#!/usr/bin/env node
/** Uses the new look as a person would: filters, the Overview, an incident and an approval, at every width (SHA-89 to SHA-96). */
import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
import { openPortal, startPortal, SITE } from './portal-browser.mjs';

const SHOTS = process.env.A11Y_SHOTS || '';
if (SHOTS) mkdirSync(SHOTS, { recursive: true });
const { browser, stop } = await startPortal();
const PHONE = { width: 375, height: 812 };
const LAPTOP = { width: 1440, height: 900 };
let failed = 0;

async function step(name, options, run) {
  const { page, state, close } = await openPortal(browser, { look: 'new', ...options });
  try {
    await run(page, state);
    assert.deepEqual(state.errors, []);
    console.log(`[new look] ${name}: ok`);
  } catch (error) {
    failed += 1;
    console.error(`[new look] ${name}: ${error.message}`);
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/failed-new-look-${failed}.png` }).catch(() => {});
  }
  await close();
}
const rows = (page) => page.locator('.ig-table tbody tr');
const onScreen = async (page, locator) => {
  const box = await locator.boundingBox();
  const { height } = page.viewportSize();
  return Boolean(box) && box.y >= 0 && box.y + box.height <= height;
};

const PAGES = [['/dashboard', 'Last 24 hours'], ['/incidents', 'Late emails'], ['/incidents/4', 'Where things stand'], ['/approval-center?id=41', 'Worth asking first'], ['/tickets', 'sample-queue'], ['/changes', 'Raise checkout pool size'], ['/services', 'Registered services'], ['/alert-suggestions?alert=40', 'Would still fire']];

const steps = [
  ...PAGES.map(([path, ready]) => [`${path} fits every width`, LAPTOP, async (page) => {
    await page.goto(`${SITE}${path}`);
    await page.getByText(ready).first().waitFor({ timeout: 20000 });
    for (const width of [1440, 1280, 980, 768, 375]) {
      await page.setViewportSize({ width, height: 900 });
      await page.waitForTimeout(250);
      const found = await page.evaluate(() => {
        const bar = [...document.querySelectorAll('.devops-navbar button, .devops-navbar a, .devops-navbar input')].map((node) => node.getBoundingClientRect()).filter((box) => box.width && box.height);
        const overlap = bar.some((a, i) => bar.slice(i + 1).some((b) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 2 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 2 && !(a.left <= b.left && a.right >= b.right) && !(b.left <= a.left && b.right >= a.right)));
        return { sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth, overlap, controls: bar.length };
      });
      assert.ok(found.controls > 2, `the top bar was not found at ${width}`);
      assert.ok(found.sideways <= 0, `the page scrolls sideways at ${width}`);
      assert.equal(found.overlap, false, `controls in the top bar overlap at ${width}`);
      if (width >= 768) {
        const wrapped = await page.evaluate(() => [...document.querySelectorAll('.ig-table .ig-status')].filter((node) => node.getClientRects().length > 1 || node.scrollWidth > node.clientWidth + 1 || node.getBoundingClientRect().height > 30).map((node) => node.textContent));
        assert.deepEqual(wrapped, [], `status words wrap or are cut at ${width}`);
      }
    }
  }]),

  ['an old link, a filter by keyboard, and which filter to remove', LAPTOP, async (page) => {
    await page.goto(`${SITE}/incidents?severity=p2&environment=prod`);
    await page.getByText('2 of 4 incidents').waitFor({ timeout: 20000 });
    assert.equal(await rows(page).count(), 2);
    await page.getByRole('button', { name: 'Add filter' }).focus();
    await page.keyboard.press('Enter');
    await page.getByRole('dialog').waitFor();
    await page.keyboard.press('Escape');
    await page.getByRole('dialog').waitFor({ state: 'detached' });
    assert.match(await page.evaluate(() => document.activeElement?.textContent || ''), /Add filter/, 'focus goes back to the button');
    assert.ok(await onScreen(page, rows(page).first()), 'the first incident is on the first screen');
  }],

  ['the menu fits a laptop, and its incident number is the one in the heading', LAPTOP, async (page) => {
    await page.setViewportSize({ width: 1440, height: 820 });
    await page.goto(`${SITE}/incidents`);
    const entry = page.getByRole('navigation', { name: 'Primary' }).getByRole('link', { name: /^Incidents \d+ open/ });
    await entry.waitFor({ timeout: 20000 });
    const heading = await page.getByRole('heading', { level: 1, name: /open incident/ }).textContent();
    assert.equal(parseInt(heading, 10), Number((await entry.textContent()).match(/\d+/)[0]));
    const menu = await page.evaluate(() => { const nav = document.querySelector('.devops-sidebar-new__nav'); return nav.scrollHeight - nav.clientHeight; });
    assert.ok(menu <= 0, `the menu is ${menu}px too long`);
    const drawings = await page.evaluate(() => [...document.querySelectorAll('.devops-sidebar-new__icon')].map((icon) => icon.innerHTML));
    assert.equal(new Set(drawings).size, drawings.length, 'two menu entries have the same icon');
    await page.getByRole('button', { name: /account menu/ }).click();
    for (const name of ['Profile settings', 'Help & guides', 'Log out']) await page.getByRole('menuitem', { name }).waitFor();
  }],

  ['an empty list names the filter to remove', LAPTOP, async (page) => {
    await page.goto(`${SITE}/incidents?severity=p2&status=on_hold`);
    await page.locator('.nothing-found').waitFor();
    assert.match(await page.locator('.nothing-found').innerText(), /Remove Status is On Hold \(shows 2\)/, 'the empty list names the filter to remove');
  }],

  ['a phone sets filters in one sheet', PHONE, async (page) => {
    await page.goto(`${SITE}/incidents`);
    await page.getByText('Late emails').first().waitFor({ timeout: 20000 });
    await page.getByRole('button', { name: /^Filters/ }).click();
    await page.getByRole('dialog').waitFor();
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/new-look-filter-sheet.png` });
    const small = await page.evaluate(() => [...document.querySelectorAll('nav button, nav a')].filter((node) => { const box = node.getBoundingClientRect(); return box.width && box.height < 44 && box.top > innerHeight - 90 && getComputedStyle(node.closest('nav')).position === 'fixed'; }).map((node) => node.textContent));
    assert.deepEqual(small, [], 'the bottom bar is easy to press');
  }],

  ['the Overview counts the work and only says what came first', LAPTOP, async (page) => {
    await page.goto(`${SITE}/dashboard`);
    await page.getByRole('heading', { level: 1, name: 'One thing needs you' }).waitFor({ timeout: 20000 });
    await page.getByText('CHG0000007 went out 14 minutes before it started.').waitFor();
    await page.getByText('3 of 24').waitFor();
    assert.equal(await page.locator('.gaps').getByText('Unknown').count(), 1);
    assert.ok(await page.locator('.day__when').first().textContent(), 'each record has its time in words');
  }],

  ['taking ownership of a new incident', LAPTOP, async (page, state) => {
    Object.assign(state.incident, { status: 'open', owner_user_id: 0, owner_username: '', sla: { respond_minutes: 30, resolve_minutes: 480, response_remaining: '6m left', resolve_remaining: '7h left' } });
    await page.goto(`${SITE}/incidents/4`);
    await page.getByText('Response due in 6m').waitFor({ timeout: 20000 });
    await page.getByText('What is suspected').waitFor();
    for (const name of ['What is suspected', 'Assignment group']) assert.ok(await onScreen(page, page.getByText(name).first()), `${name} is on the first screen`);
    await page.getByRole('button', { name: 'Take ownership' }).click();
    await page.getByText('You own this incident now').waitFor();
    assert.equal(state.incident.owner_username, 'sample.person');
  }],

  ['an incident on a phone', PHONE, async (page, state) => {
    Object.assign(state.incident, { status: 'open', owner_user_id: 0, owner_username: '' });
    await page.goto(`${SITE}/incidents/4`);
    await page.getByText('What is suspected').waitFor({ timeout: 20000 });
    for (const name of ['Take ownership', 'Resolve']) {
      const button = page.getByRole('button', { name, exact: true });
      assert.ok(await onScreen(page, button), `${name} is on the first screen`);
      assert.ok((await button.boundingBox()).height >= 48, `${name} is large`);
    }
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/new-look-incident-phone.png` });
  }],

  ['a person who may only read an incident', LAPTOP, async (page, state) => {
    state.readOnly = true;
    await page.goto(`${SITE}/incidents/4`);
    await page.getByText('What is suspected').waitFor({ timeout: 20000 });
    for (const name of [/^Take ownership$/, /^Resolve$/, /^Edit/, /^Post note$/, /^Not the cause$/]) assert.equal(await page.getByRole('button', { name }).count(), 0, `${name} should not be shown`);
  }],

  ['decide one request, and the next one opens', LAPTOP, async (page, state) => {
    state.twoWaiting = true;
    await page.goto(`${SITE}/approval-center`);
    await page.getByRole('heading', { level: 1, name: '2 approvals are waiting' }).waitFor({ timeout: 20000 });
    await page.getByRole('heading', { level: 2, name: /sample-queue/ }).waitFor();
    await page.getByRole('heading', { name: 'Worth asking first' }).waitFor();
    for (const name of ['Approve', 'Reject']) assert.ok(await onScreen(page, page.getByRole('button', { name, exact: true })), `${name} is on the first screen`);
    await page.getByRole('button', { name: 'Reject', exact: true }).click();
    await page.getByRole('alert').filter({ hasText: 'Write a reason first' }).waitFor();
    assert.equal(await page.evaluate(() => document.activeElement?.id), 'devops-reject-reason');
    assert.deepEqual(state.decided, []);
    await page.getByLabel('Reason, needed to reject').fill('Something still reads it.');
    await page.getByRole('button', { name: 'Reject', exact: true }).click();
    await page.getByRole('heading', { level: 2, name: /mail-queue/ }).waitFor();
    await page.getByRole('status').filter({ hasText: 'REQ0000041 rejected. Next: REQ0000042.' }).waitFor({ state: 'attached' });
    assert.equal(await page.locator('.ask__counts').getByText('Unknown').count(), 4, 'without a plan every number is unknown');
    await page.getByRole('button', { name: 'Apply now' }).click();
    await page.getByRole('heading', { level: 1, name: '1 approval is waiting' }).waitFor();
    assert.deepEqual(state.decided, [{ id: 41, action: 'reject', reason: 'Something still reads it.' }]);
    assert.equal(await page.getByLabel('Reason, needed to reject').inputValue(), '', 'the reason does not move to the next request');
  }],

  ['an alert change is copied, turned down with a reason and offered again', LAPTOP, async (page, state) => {
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], { origin: SITE });
    await page.goto(`${SITE}/alert-suggestions`);
    await page.getByRole('heading', { level: 1, name: '1 alert could be quieter' }).waitFor({ timeout: 20000 });
    await page.getByRole('button', { name: 'Copy the change' }).click();
    await page.getByRole('status').filter({ hasText: 'Copied the change' }).waitFor();
    assert.match(await page.evaluate(() => navigator.clipboard.readText()), /Prometheus: add 5m[^]*Real incidents missed: 0/);
    await page.getByRole('button', { name: 'Turn down' }).click();
    const dialog = page.getByRole('dialog');
    assert.ok(await dialog.getByRole('button', { name: 'Turn down' }).isDisabled(), 'a reason is needed');
    await dialog.getByLabel('Reason').fill('We need to know at once.');
    await dialog.getByRole('button', { name: 'Turn down' }).click();
    await page.getByRole('heading', { name: 'Turned down' }).waitFor();
    assert.equal(state.turnedDown.reason, 'We need to know at once.');
    await page.getByRole('button', { name: 'Offer the change for High latency on checkout again' }).click();
    await page.getByRole('button', { name: 'Copy the change' }).waitFor();
    state.alerts = false;
    await page.reload();
    await page.getByText('No alert reached the portal in the last 90 days.').waitFor();
  }],

  ['On-call says coverage is unknown when the roster cannot be loaded, then recovers', LAPTOP, async (page) => {
    await page.route(/\/api\/oncall\/days/, (route) => route.abort());
    await page.goto(`${SITE}/on-call`);
    await page.getByText('The roster could not be loaded, so coverage is unknown.').waitFor({ timeout: 20000 });
    assert.equal(await page.getByText(/No teams match|Gaps in the next|On call today/).count(), 0, 'a failed load is not an empty roster');
    await page.unroute(/\/api\/oncall\/days/);
    await page.getByRole('button', { name: 'Retry' }).click();
    await page.getByRole('heading', { level: 2, name: /On call today/ }).waitFor();
    await page.getByText(/Gaps in the next/).waitFor();
  }],

  ['Vulnerabilities opens on what to patch, and a list that did not load is Unknown', LAPTOP, async (page) => {
    await page.goto(`${SITE}/security/vulnerabilities`);
    await rows(page).first().waitFor();
    assert.deepEqual((await rows(page).locator('.ig-cell-title').allTextContents()), ['lodash', 'express', 'jsonwebtoken', 'left-over-parser'], 'used in attacks first, then urgent');
    await page.goto(`${SITE}/security/vulnerabilities?tab=campaigns`);
    await page.getByRole('button', { name: 'By advisory', pressed: true }).waitFor();
    await page.route(/\/api\/devops\/security\/(findings|overview)$/, (route) => route.fulfill({ status: 500, json: { error: 'internal' } }));
    await page.goto(`${SITE}/security/vulnerabilities`);
    await page.getByText('This list did not load').waitFor();
    assert.equal(await page.locator('.ig-counts').getByText('Unknown').count(), 6, 'no total may read as zero');
  }],

  ['Releases sends one approval with its reasons, and never promotes by itself', LAPTOP, async (page) => {
    const sent = [];
    await page.route(/\/promotions\/\d+\//, (route) => {
      if (route.request().method() !== 'POST') return route.fallback();
      sent.push([new URL(route.request().url()).pathname, route.request().postDataJSON()]);
      return route.fulfill({ headers: { 'access-control-allow-origin': '*' }, json: { status: 'ok', gate: { status: 'ready', can_promote: true, approved: true, summary: 'Approved', checks: [], approval_history: [] } } });
    });
    await page.goto(`${SITE}/promotions`);
    await page.getByRole('link', { name: 'Change payment retry rules' }).waitFor();
    await page.getByRole('button', { name: 'Approve request 40' }).click();
    const box = page.getByRole('dialog');
    const approve = box.getByRole('button', { name: 'Approve' });
    assert.equal(await approve.isDisabled(), true, 'the risk and the reason come first');
    await box.getByRole('checkbox').check();
    await box.getByLabel('Why this can go ahead').fill('Tested twice');
    assert.equal(await approve.isDisabled(), true, 'production needs a reason');
    await box.getByLabel('Reason', { exact: false }).last().fill('Needed today');
    await approve.click();
    await page.getByText('Request #40 is approved.').waitFor();
    assert.deepEqual(sent, [['/api/devops/promotions/40/approve-gate', { note: 'Needed today', expires_in_hours: 24, ack_reasons: ['Tested twice'] }]]);
  }],
];

try {
  // Four at a time: each step has its own browser context and its own sample records.
  await Promise.all(Array.from({ length: 4 }, async () => {
    while (steps.length) await step(...steps.shift());
  }));
} finally {
  await stop();
}
process.exit(failed ? 1 : 0);
