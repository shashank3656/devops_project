#!/usr/bin/env node
/** Works one incident from start to finish in the built portal without leaving its page (SHA-76). */
import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
import { openPortal, startPortal, SITE } from './portal-browser.mjs';

const SHOTS = process.env.A11Y_SHOTS || '';
if (SHOTS) mkdirSync(SHOTS, { recursive: true });
const { browser, stop } = await startPortal();
let failed = 0;

async function step(name, options, run) {
  const { page, state, close } = await openPortal(browser, options);
  try {
    await run(page, state);
    assert.deepEqual(state.errors, []);
    console.log(`[incident] ${name}: ok`);
  } catch (error) {
    failed += 1;
    console.error(`[incident] ${name}: ${error.message}`);
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/failed-${failed}.png`, fullPage: true }).catch(() => {});
  }
  await close();
}
const open = async (page, path = '/incidents/4') => {
  await page.goto(`${SITE}${path}`);
  await page.getByText('Error rate is rising.').first().waitFor({ timeout: 20000 });
};

try {
  await step('assign, note, link and resolve on one page', {}, async (page) => {
    await open(page);
    await page.getByRole('button', { name: 'Edit owner' }).click();
    await page.getByLabel('Owner', { exact: true }).first().selectOption({ label: 'dev.one (member)' });
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await page.locator('.incident-field').filter({ hasText: 'Owner' }).first().getByText('dev.one').waitFor();
    assert.equal(await page.getByText('dev.one@example.com').count(), 0, 'an address was shown');
    assert.equal(await page.evaluate(() => document.activeElement?.getAttribute('aria-label')), 'Edit owner', 'focus should return to the edit button');

    await page.getByLabel('Add a note').fill('Restarted the pool');
    await page.getByRole('button', { name: 'Post note' }).click();
    await page.locator('.ig-activity-timeline').getByText('Restarted the pool').waitFor();
    assert.equal(await page.getByLabel('Add a note').inputValue(), '');

    await page.getByRole('button', { name: 'Link as cause' }).click();
    await page.getByText('Linked as cause').first().waitFor();

    await page.getByRole('button', { name: 'Resolve', exact: true }).click();
    await page.getByLabel('How did the service recover?').fill('Rolled back.');
    await page.getByRole('button', { name: 'Resolve incident' }).click();
    await page.getByRole('heading', { name: 'Post-incident review' }).waitFor();
    assert.equal(await page.locator('#review').getAttribute('open'), '', 'the review should open once resolved');
    assert.ok(page.url().includes('/incidents/4'));
  });

  await step('two people editing at once', {}, async (page, state) => {
    await open(page);
    await page.getByRole('button', { name: 'Edit summary' }).click();
    await page.getByRole('textbox', { name: 'Summary', exact: true }).fill('My wording');
    state.overtake = { summary: 'Their wording' };
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await page.getByText(/Someone else changed summary to “Their wording”/).waitFor();
    assert.equal(state.incident.summary, 'Their wording', 'their change must still be there');
    assert.equal(await page.getByRole('textbox', { name: 'Summary', exact: true }).inputValue(), 'My wording', 'my text must not be lost');
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await page.getByRole('heading', { level: 1, name: 'My wording' }).waitFor();
  });

  await step('an unsent note survives a refresh', {}, async (page) => {
    await open(page);
    await page.getByLabel('Add a note').fill('Half a thought');
    await page.reload();
    await page.getByLabel('Add a note').waitFor();
    await page.waitForFunction(() => document.querySelector('#incident-note-body')?.value === 'Half a thought');
  });

  for (const [from, to] of [
    ['/incidents/4/edit', '/incidents/4#details'],
    ['/incidents/4/edit#incident-journal', '/incidents/4#timeline'],
    ['/incident-workspace?incident_id=4', '/incidents/4#review'],
  ]) {
    await step(`old address ${from}`, {}, async (page) => {
      await open(page, from);
      await page.waitForURL(`${SITE}${to}`);
      const section = to.split('#')[1];
      await page.waitForFunction((id) => document.activeElement?.id === id, section);
    });
  }

  await step('phone width', { width: 390, height: 844 }, async (page) => {
    await open(page);
    const wide = await page.evaluate(() => {
      const limit = document.documentElement.clientWidth;
      const main = document.querySelector('.incident-page');
      return [...main.querySelectorAll('section, details, dl, form, nav')].filter((node) => node.getBoundingClientRect().right > limit + 1).map((node) => node.className);
    });
    assert.deepEqual(wide, [], 'parts of the page are cut off');
    await page.getByRole('link', { name: 'Details', exact: true }).click();
    await page.getByRole('button', { name: 'Edit priority' }).click();
    await page.getByLabel('Priority', { exact: true }).waitFor();
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/incident-phone.png`, fullPage: true });
  });
} finally {
  await stop();
}
process.exit(failed ? 1 : 0);
