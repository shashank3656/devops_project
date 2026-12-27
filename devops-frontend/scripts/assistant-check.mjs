#!/usr/bin/env node
/** Asks the assistant about an open record in the built portal, with sample answers (SHA-73, SHA-74). */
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
    console.log(`[assistant] ${name}: ok`);
  } catch (error) {
    failed += 1;
    console.error(`[assistant] ${name}: ${error.message}`);
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/assistant-failed-${failed}.png` }).catch(() => {});
  }
  await close();
}
const openIncident = async (page) => {
  await page.goto(`${SITE}/incidents/4`);
  await page.getByText('Error rate is rising.').first().waitFor({ timeout: 20000 });
  await page.getByRole('button', { name: 'Ask about this incident' }).click();
};
const send = async (page, question) => {
  await page.getByRole('textbox', { name: 'Your question' }).fill(question);
  await page.keyboard.press('Enter');
};

try {
  await step('uses the open record and remembers the conversation', {}, async (page, state) => {
    await openIncident(page);
    await page.getByRole('button', { name: 'Why did this start?' }).click();
    const panel = page.getByRole('dialog');
    await panel.getByText('Suspected, not confirmed').waitFor();
    assert.deepEqual(state.asked[0].record, { kind: 'incident', id: 4 }, 'the open record was not sent');
    assert.equal(await panel.getByText('Not cited, so never shown.').count(), 0, 'a statement without a record was shown');
    await panel.getByRole('heading', { name: 'Ask about INC0000004' }).waitFor();

    await send(page, 'And who approved it?');
    await panel.getByText('dev.one approved it').waitFor();
    assert.deepEqual(state.asked[1].history, [{ question: 'Why did this start?', records: [{ kind: 'change', id: 7 }] }]);
    assert.ok(!JSON.stringify(state.asked[1]).includes('Suspected'), 'an earlier answer was sent back');

    await panel.getByRole('button', { name: 'Close' }).click();
    await page.getByRole('button', { name: 'Ask about this incident' }).click();
    await panel.getByText('dev.one approved it').waitFor();
    await panel.getByRole('button', { name: 'Start again' }).click();
    assert.equal(await panel.getByText('dev.one approved it').count(), 0);
  });

  await step('a link opens the record it names', {}, async (page) => {
    await openIncident(page);
    await page.getByRole('button', { name: 'Why did this start?' }).click();
    await page.getByRole('link', { name: 'Review recent changes' }).click();
    await page.waitForFunction(() => document.activeElement?.id === 'recent-changes');
    await page.getByRole('button', { name: 'Ask about this incident' }).click();
    await page.getByRole('dialog').getByRole('link', { name: 'CHG0000007' }).click();
    await page.waitForURL(`${SITE}/changes/7`);
    await page.getByRole('button', { name: 'Ask about this change' }).waitFor();
  });

  await step('rating an answer', {}, async (page, state) => {
    await openIncident(page);
    await page.getByRole('button', { name: 'Why did this start?' }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Not right' }).click();
    await page.getByRole('textbox', { name: 'What was wrong?' }).fill('Wrong change');
    await page.getByRole('button', { name: 'Send reason' }).click();
    await page.getByText('Your feedback is saved').waitFor();
    assert.deepEqual(state.rated.at(-1), { answer_id: 1, rating: 'not_right', reason: 'Wrong change' });
  });

  await step('says when there is no written answer, and when it fails', {}, async (page, state) => {
    await openIncident(page);
    await send(page, 'Have we seen this before?');
    await page.getByText('The written answer is unavailable right now').waitFor();
    await page.getByRole('dialog').getByRole('link', { name: 'INC0000004' }).waitFor();
    state.assistantDown = true;
    await send(page, 'Why did it start?');
    await page.getByText('The assistant could not answer').waitFor();
    state.assistantDown = false;
    await page.getByRole('button', { name: 'Try again' }).click();
    await page.getByRole('dialog').getByText('Suspected, not confirmed').waitFor();
    assert.equal(await page.getByText('The assistant could not answer').count(), 0);
    assert.equal(state.asked.at(-1).history.length, 1, 'the retried question must not count as an earlier one');
  });

  await step('questions about the portal are answered from the guides', {}, async (page, state) => {
    await page.goto(`${SITE}/dashboard`);
    await page.getByRole('button', { name: /account menu/ }).click();
    await page.getByRole('menuitem', { name: 'Help & guides' }).click();
    await page.getByRole('tab', { name: 'Ask' }).click();
    await page.getByRole('button', { name: 'How do promotions and gate approvals work?' }).click();
    await page.getByText('From the help guides, not from your records.').waitFor();
    assert.equal(state.asked.length, 0);
  });

  await step('a portal manager turns written answers off', {}, async (page, state) => {
    await page.goto(`${SITE}/assistant-settings`);
    await page.getByRole('checkbox', { name: /^Written answers/ }).uncheck();
    const limit = page.getByLabel(/per person, per hour/);
    assert.ok(await limit.evaluate((box) => box.clientWidth - parseFloat(getComputedStyle(box).paddingLeft) - parseFloat(getComputedStyle(box).paddingRight) >= 24), 'the limit is too narrow to read');
    await limit.fill('0');
    assert.ok(await page.getByRole('button', { name: 'Save', exact: true }).isDisabled(), 'a limit of 0 was accepted');
    await page.getByLabel(/per person, per hour/).fill('12');
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await page.getByText('Assistant settings saved.').waitFor();
    assert.deepEqual(state.assistant, { enabled: false, hourly_limit: 12, written_briefs: false });
    await page.getByText('75% of 8').waitFor();
    await page.getByText('Not rated yet').waitFor();
  });

  await step('the incident summary follows the record', {}, async (page, state) => {
    await page.goto(`${SITE}/incidents/4`);
    const summary = page.getByRole('region', { name: 'Where things stand' });
    await summary.getByText('Suspected, not confirmed: CHG0000007').waitFor({ timeout: 20000 });
    for (const part of ['What we know', 'What is suspected', 'Not known yet']) await summary.getByRole('heading', { name: part }).waitFor();

    await page.getByLabel('Add a note').fill('Restarted the pool');
    await page.getByRole('button', { name: 'Post note' }).click();
    await summary.getByText('Latest note: “Restarted the pool”').waitFor();

    await summary.getByRole('button', { name: 'CHG0000007 is not the cause' }).click();
    await summary.getByText('No change is suspected yet.').waitFor();
    const changes = page.locator('#recent-changes');
    await changes.getByText('Not the cause', { exact: true }).first().waitFor();
    await changes.getByRole('button', { name: 'Undo: CHG0000007 is not the cause' }).click();
    await summary.getByText('Suspected, not confirmed: CHG0000007').waitFor();

    await summary.getByRole('link', { name: 'INC0000004' }).nth(1).click();
    await page.waitForFunction(() => document.activeElement?.id === 'timeline');
    await summary.getByRole('button', { name: 'Useful' }).click();
    await summary.getByText('Your feedback is saved').waitFor();
    assert.deepEqual(state.rated.at(-1), { answer_id: 901, rating: 'useful', reason: '' });
  });

  await step('copying the summary fills a draft and saves nothing', {}, async (page, state) => {
    await page.goto(`${SITE}/incidents/4`);
    const summary = page.getByRole('region', { name: 'Where things stand' });
    await summary.getByRole('button', { name: 'Copy as update' }).click({ timeout: 20000 });
    const box = page.getByRole('textbox', { name: 'Status update' });
    await box.waitFor();
    const draft = await box.inputValue();
    assert.ok(draft.startsWith('What we know:\n- Checkout is slow.') && draft.includes('Suspected, not confirmed'), draft);
    assert.equal(await page.evaluate(() => document.activeElement?.tagName), 'TEXTAREA');
    assert.equal(state.incident.status_note, undefined, 'the update was saved without being asked');
    // Repeated, because text lost only now and then is still lost. The box fills just after the click.
    for (let turn = 1; turn <= 15; turn += 1) {
      const mine = `My own words ${turn}`;
      await box.fill(mine);
      await summary.getByRole('button', { name: 'Copy as update' }).click();
      const kept = await page
        .waitForFunction((words) => document.activeElement?.value?.startsWith(`${words}\n\nWhat we know:`), mine, { timeout: 5000 })
        .then(() => true, () => false);
      assert.ok(kept, `typed text was lost on turn ${turn}: ${JSON.stringify(await box.inputValue())}`);
    }
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/incident-update-draft.png`, fullPage: true });
  });

  await step('the approval brief comes after the evidence and marks an old plan', {}, async (page, state) => {
    state.briefDown = true;
    await page.goto(`${SITE}/approval-center?id=41`);
    const brief = page.getByRole('region', { name: 'Worth asking first' });
    await brief.getByText('Everything else on this page still works').waitFor({ timeout: 20000 });
    await page.getByRole('region', { name: 'Evidence' }).getByText('12 checks passed.').waitFor();
    state.briefDown = false;
    await brief.getByRole('button', { name: 'Try again' }).click();
    await brief.locator('summary').first().click();
    await brief.getByText('The plan deletes 1 resource').first().waitFor();
    assert.equal(await brief.getByText('No link, so never shown.').count(), 0);
    assert.ok(!/approve|reject/i.test(await brief.innerText()), 'the brief gave a decision');
    await brief.getByRole('link', { name: 'Plan' }).first().click();
    await page.waitForFunction(() => document.activeElement?.id === 'evidence-plan');

    // The plan the page shows is older than the one the brief was made from.
    state.planHash = 'plan-2';
    await page.reload();
    await brief.getByText('Out of date').waitFor({ timeout: 20000 });
    state.shownPlan = 'plan-2';
    await brief.getByRole('button', { name: 'Load the latest plan' }).click();
    await brief.getByText('Out of date').waitFor({ state: 'detached' });
  });

  await step('phone width', { width: 390, height: 844 }, async (page) => {
    await openIncident(page);
    await page.getByRole('button', { name: 'Why did this start?' }).click();
    await page.getByRole('dialog').getByText('Suspected, not confirmed').waitFor();
    const wide = await page.evaluate(() => [...document.querySelectorAll('.portal-assistant *')].filter((node) => node.getBoundingClientRect().right > document.documentElement.clientWidth + 1).map((node) => node.className));
    assert.deepEqual(wide, [], 'parts of the panel are cut off');
    assert.ok(await page.getByRole('button', { name: 'Send', exact: true }).isVisible());
    await page.keyboard.press('Escape');
    const cut = await page.evaluate(() => [...document.querySelectorAll('.record-brief *')].filter((node) => node.getBoundingClientRect().right > document.documentElement.clientWidth + 1).map((node) => node.className));
    assert.deepEqual(cut, [], 'parts of the summary are cut off');
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/assistant-phone.png` });
  });
} finally {
  await stop();
}
process.exit(failed ? 1 : 0);
