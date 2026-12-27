#!/usr/bin/env node
/** Uses the parts that draft, join and suggest in the built portal, and reads what they send (SHA-145 to SHA-150). */
import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
import { openPortal, startPortal, SITE } from './portal-browser.mjs';

const SHOTS = process.env.A11Y_SHOTS || '';
if (SHOTS) mkdirSync(SHOTS, { recursive: true });
const { browser, stop } = await startPortal();
let failed = 0;

async function step(name, options, run) {
  const { page, state, close } = await openPortal(browser, options);
  const sent = [];
  page.on('request', (request) => { if (['POST', 'PUT'].includes(request.method())) sent.push({ path: new URL(request.url()).pathname, body: request.postDataJSON() }); });
  const last = (path) => sent.filter((one) => one.path.endsWith(path)).at(-1)?.body;
  try {
    await run(page, last, sent);
    assert.deepEqual(state.errors, []);
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/helpers-${name.replace(/\W+/g, '-')}.png`, fullPage: true });
    console.log(`[helpers] ${name}: ok`);
  } catch (error) {
    failed += 1;
    console.error(`[helpers] ${name}: ${error.message}`);
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/failed-helpers-${failed}.png`, fullPage: true }).catch(() => {});
  }
  await close();
}
const press = (page, name) => page.getByRole('button', { name, exact: true }).first().click();

try {
  await step('joined alerts', {}, async (page, last) => {
    await page.goto(`${SITE}/incidents/4`);
    await page.getByText('Most likely start').waitFor({ timeout: 20000 });
    await page.getByText('This is a guess, not a proof.').waitFor();
    await press(page, 'Move out: Checkout is slow');
    await page.getByRole('link', { name: 'INC0000005' }).waitFor();
    await page.getByText('When alerts join').click();
    await page.getByLabel('Minutes between alerts').fill('0');
    await page.locator('details', { hasText: 'When alerts join' }).getByRole('button', { name: 'Save' }).click();
    await page.waitForTimeout(300);
    assert.deepEqual(last('/alert-groups'), { project_id: 1, minutes: 0 });
  });

  await step('a runbook from a finished incident', {}, async (page, last, sent) => {
    await page.goto(`${SITE}/incidents/4`);
    await page.getByRole('button', { name: 'Resolve', exact: true }).click();
    await page.getByLabel('How did the service recover?').fill('Rolled back.');
    await press(page, 'Resolve incident');
    await press(page, 'Make a draft');
    const steps = page.getByRole('textbox', { name: /^Steps/ });
    await steps.waitFor();
    assert.match(await steps.inputValue(), /^1\. Look at the pool\n\nFrom INC0000004:\n1\. Restart the search workers/, 'the old runbook keeps its text');
    assert.ok(!sent.some((one) => one.path.endsWith('/runbook-draft')), 'nothing is saved before Save');
    await page.getByLabel('Save as').selectOption({ label: 'A new runbook' });
    await steps.fill('1. Restart the workers');
    await press(page, 'Save the runbook');
    await page.getByText('The runbook is saved.').waitFor();
    assert.deepEqual(last('/runbook-draft'), { title: 'Runbook: Checkout is slow', content: '1. Restart the workers', runbook_id: 0, changed: true });
  });

  await step('a crash becomes a pull request', {}, async (page, last, sent) => {
    await page.goto(`${SITE}/k8s-failures/3`);
    await page.getByText('Raise the memory limit from 256Mi to 384Mi.').waitFor({ timeout: 20000 });
    await press(page, 'Show the change');
    await page.getByLabel('Changed lines in k8s/checkout.yaml').getByText('+ 21: memory: 384Mi').waitFor();
    assert.ok(!sent.some((one) => one.path.endsWith('/open')), 'nothing is opened before a person confirms the lines');
    await press(page, 'Open the pull request');
    await page.getByText('A person must review and merge it.').waitFor();
    assert.deepEqual(last('/open'), { source: 'crash_fix', failure_id: 3, repo_id: 9, file: 'k8s/checkout.yaml', check: 'abc' });
  });

  await step('a package update', {}, async (page, last) => {
    await page.goto(`${SITE}/security/check/problem?id=7`);
    await page.getByRole('heading', { name: 'Open a pull request' }).waitFor({ timeout: 20000 });
    assert.equal(await page.getByLabel('Repository', { exact: true }).count(), 0, 'only the repository of the problem can hold it');
    await press(page, 'Show the change');
    await page.waitForTimeout(300);
    assert.equal(last('/preview').repo_id, 10);
  });

  await step('an access request', {}, async (page, last) => {
    await page.goto(`${SITE}/iam/approvals`);
    await page.getByText('Approve it', { exact: true }).waitFor({ timeout: 20000 });
    await page.getByLabel('Reply to the person').fill('Which logs?');
    await press(page, 'Send as a question');
    await page.getByText('The question was sent.').waitFor();
    assert.deepEqual(last('/question'), { text: 'Which logs?' });
    await page.getByLabel('Reply to the person').fill('Here you go.');
    await press(page, 'Approve');
    await page.getByText('Approved. The grant is recorded.').waitFor();
    assert.deepEqual(last('/decision'), { decision: 'approved', versionHash: 'v1', comment: 'Here you go.' });
    await page.goto(`${SITE}/iam/requests`);
    await page.getByLabel('Your answer').fill('Until Friday');
    await press(page, 'Send the answer');
    await page.waitForTimeout(300);
    assert.deepEqual(last('/answer'), { text: 'Until Friday' });
  });

  await step('a Terraform difference', {}, async (page, last) => {
    await page.goto(`${SITE}/service-map`);
    await page.getByLabel('Terraform state file').setInputFiles({ name: 's.tfstate', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify({ resources: [{ mode: 'managed', type: 'aws_instance', name: 'web', instances: [{ attributes: { id: 'i-1', instance_type: 't3.small', user_data: 'do-not-send' } }] }] })) });
    await press(page, 'Compare');
    await press(page, 'Fix it: aws_instance.web');
    await page.getByRole('heading', { name: 'Keep the version of the cloud' }).waitFor();
    assert.deepEqual(last('/terraform'), { resource_id: 1, address: 'aws_instance.web', type: 't3.small', size_gb: 0 });
    await press(page, 'Show the steps');
    await page.getByText('Run terraform plan, and check').waitFor();
    await press(page, 'Fix it: vol-0002');
    await page.getByLabel('Import text').waitFor();
  });

  await step('settings and counts', {}, async (page, last) => {
    await page.goto(`${SITE}/security/check/setup`);
    await page.getByRole('heading', { name: 'Pull requests from suggestions' }).waitFor({ timeout: 20000 });
    await page.getByLabel('sample/checkout', { exact: true }).click();
    await page.waitForTimeout(300);
    assert.deepEqual(last('/repositories'), { repo_id: 9, on: false });
    await page.goto(`${SITE}/assistant-settings`);
    await page.getByText('Saved as drafted: 3. Thrown away: 1').waitFor({ timeout: 20000 });
  });
} finally {
  await stop();
}
if (failed) process.exit(1);
