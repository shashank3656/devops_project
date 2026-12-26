#!/usr/bin/env node
/** Uses the review, handover and "since you were last here" drafts in the built portal and the described request (SHA-83, SHA-84, SHA-87). */
import assert from 'node:assert/strict';
import { openPortal, startPortal, SITE } from './portal-browser.mjs';

const { browser, stop } = await startPortal();
let failed = 0;

async function step(name, run, options = {}) {
  const { page, state, close } = await openPortal(browser, options);
  try {
    await run(page, state);
    assert.deepEqual(state.errors, []);
    console.log(`[drafts] ${name}: ok`);
  } catch (error) {
    failed += 1;
    console.error(`[drafts] ${name}: ${error.message}`);
  }
  await close();
}

try {
  await step('a review draft fills only empty fields and an action needs a person', async (page, state) => {
    await page.goto(`${SITE}/incidents/4#review`);
    const draft = page.getByRole('region', { name: 'Draft from the records' });
    await draft.getByText('No record states the impact').waitFor({ timeout: 20000 });
    assert.equal(state.actions.length, 0);
    const impact = page.locator('.incident-review__form textarea').first();
    await impact.fill('My own words');
    await draft.getByRole('button', { name: 'Use in the empty fields' }).click();
    await page.waitForFunction(() => [...document.querySelectorAll('.incident-review__form textarea')].some((box) => box.value.includes('Write a runbook for checkout.')));
    assert.equal(await impact.inputValue(), 'My own words');
    await draft.getByRole('button', { name: /^Add as action/ }).click();
    await draft.getByText('Added', { exact: true }).waitFor();
    assert.deepEqual(state.actions.map((item) => item.title), ['Write a runbook for checkout.']);
  });

  await step('an article is a draft until somebody publishes it', async (page, state) => {
    state.incident.status = 'resolved';
    await page.goto(`${SITE}/incidents/4#review`);
    await page.getByRole('button', { name: 'Write a knowledge article' }).click({ timeout: 20000 });
    await page.waitForURL(`${SITE}/knowledge/3`);
    await page.getByText('Nobody else sees it until you publish it').waitFor();
    assert.equal(state.article.published, false);
    await page.getByRole('button', { name: 'Publish' }).click();
    await page.getByText('It can now appear on similar incidents').waitFor();
    assert.equal(state.article.published, true);
  });

  await step('a published article shows on a similar incident', async (page) => {
    await page.goto(`${SITE}/incidents/4`);
    await page.getByRole('link', { name: 'KB0000003' }).waitFor({ timeout: 20000 });
  });

  await step('a handover needs a summary before it is submitted', async (page, state) => {
    await page.goto(`${SITE}/on-call/handovers/5`);
    const draft = page.getByRole('region', { name: 'Draft from the records' });
    await draft.getByText('Maintenance windows could not be read').waitFor({ timeout: 20000 });
    const submit = page.getByRole('button', { name: 'Submit', exact: true });
    assert.equal(await submit.isDisabled(), true, 'an empty summary was accepted');
    await draft.getByRole('button', { name: 'Use this draft' }).click();
    await page.getByText('Correct it before you submit').waitFor();
    assert.ok(state.handover.notes.includes('Critical: Checkout is slow.'));
    const summary = page.getByRole('textbox', { name: 'Summary for the next person' });
    await summary.fill('Watch checkout.');
    assert.equal(await submit.isDisabled(), true, 'unsaved words would have been lost');
    await page.getByRole('button', { name: 'Save draft' }).click();
    await page.getByText('Draft saved').waitFor();
    await submit.click();
    await page.getByText('Submitted.').waitFor();
    assert.equal(state.handover.notes, 'Watch checkout.');
    await draft.getByRole('link', { name: 'Handover' }).last().click();
    await page.getByText('Renew the certificate').first().waitFor();
    assert.ok(page.url().endsWith('#actions'));
  });

  await step('a described request fills the form and is raised only by the person', async (page, state) => {
    await page.goto(`${SITE}/requests/new`);
    const box = page.getByLabel('Describe what you need in your own words');
    await box.fill('the password is hunter2', { timeout: 20000 });
    await page.getByRole('button', { name: 'Fill in the form' }).click();
    await page.getByText('This looks like it holds a password').waitFor();
    await box.fill('something nice');
    await page.getByRole('button', { name: 'Fill in the form' }).click();
    await page.getByText('No approved template matches this.').waitFor();
    await box.fill('an urgent database for customer invoices');
    await page.getByRole('button', { name: 'Fill in the form' }).click();
    await page.getByRole('link', { name: 'invoices-db' }).waitFor();
    assert.equal(await page.locator('#catalogue-purpose').inputValue(), 'customer invoices');
    assert.equal(await page.locator('#catalogue-engine').inputValue(), '', 'an unknown engine was filled in');
    assert.equal(await page.locator('#request-env').inputValue(), '', 'an environment nobody named was filled in');
    assert.equal(await page.locator('#request-cloud').inputValue(), 'aws');
    assert.equal(await page.locator('#request-priority').inputValue(), 'high');
    assert.equal(state.raised.length, 0);
    await page.locator('#request-env').selectOption({ index: 1 });
    await page.locator('#catalogue-engine').fill('postgres');
    await page.getByRole('button', { name: 'Raise request' }).click();
    await page.waitForURL(`${SITE}/requests/41`);
    assert.equal(state.raised.length, 1);
    assert.equal(state.raised[0].service, 'rds');
  });

  await step('the menu can be switched, and back', async (page) => {
    const main = page.getByRole('navigation', { name: 'Primary' });
    await page.goto(`${SITE}/profile`);
    const choice = page.getByLabel('Use the menu grouped by work');
    await choice.waitFor({ timeout: 20000 });
    assert.ok(await choice.isChecked(), 'the menu grouped by work is the default');
    await main.getByRole('link', { name: 'Settings and access' }).waitFor();
    assert.equal(await main.getByRole('link').count(), 19);
    await main.getByRole('link', { name: 'Knowledge' }).click();
    await page.waitForURL(/\/knowledge/);
    const tabs = page.getByRole('navigation', { name: 'Pages in this section' });
    assert.equal(await tabs.getByRole('link', { name: 'Knowledge' }).getAttribute('aria-current'), 'page');
    await page.getByRole('button', { name: 'Create new' }).click();
    await page.getByRole('menuitem', { name: 'Create problem' }).waitFor();
    await page.setViewportSize({ width: 1280, height: 600 });
    await page.goto(`${SITE}/assistant-settings`);
    const open = main.getByRole('link', { name: 'Settings and access' });
    await open.waitFor();
    await page.waitForFunction(() => {
      const menu = document.querySelector('nav[aria-label="Primary"]');
      const link = menu?.querySelector('[aria-current="page"]');
      return link && link.getBoundingClientRect().bottom <= menu.getBoundingClientRect().bottom;
    }, null, { timeout: 5000 });
    await page.goto(`${SITE}/profile`);
    await choice.uncheck({ timeout: 20000 });
    await main.getByRole('button', { name: 'Daily' }).waitFor();
    await page.reload();
    await main.getByRole('button', { name: 'Daily' }).waitFor();
    assert.equal(await choice.isChecked(), false, 'the choice stays after a reload');
  });

  await step('a dialog keeps focus inside and gives it back', async (page) => {
    await page.goto(`${SITE}/ui-parts`);
    const open = page.getByRole('button', { name: 'Open the dialog' });
    await open.click({ timeout: 20000 });
    const inside = () => page.evaluate(() => Boolean(document.activeElement?.closest('[role="dialog"]')));
    await page.waitForFunction(() => document.activeElement?.closest('[role="dialog"]'));
    for (let press = 0; press < 3; press += 1) {
      await page.keyboard.press('Tab');
      assert.equal(await inside(), true);
    }
    await page.keyboard.press('Escape');
    await page.getByRole('dialog').waitFor({ state: 'detached' });
    assert.equal(await open.evaluate((node) => node === document.activeElement), true);
    await page.getByRole('tab', { name: 'First' }).focus();
    await page.keyboard.press('ArrowRight');
    await page.getByText('The second part is open.').waitFor();
  });

  await step('what changed while away can be dismissed', async (page) => {
    await page.goto(`${SITE}/dashboard`);
    const away = page.getByRole('region', { name: 'Since you were last here' });
    await away.getByText('Checkout is slow').waitFor({ timeout: 20000 });
    await away.getByRole('button', { name: 'Dismiss' }).click();
    await away.waitFor({ state: 'detached' });
    await page.reload();
    await page.getByText('Approve sample-queue').first().waitFor({ timeout: 20000 });
    assert.equal(await away.count(), 0);
  });
} finally {
  await stop();
}
process.exit(failed ? 1 : 0);
