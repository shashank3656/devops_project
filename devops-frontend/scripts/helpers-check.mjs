#!/usr/bin/env node
/** Uses the parts that draft, join and suggest in the built portal, and reads what they send (SHA-145 to SHA-150). */
import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
import { openPortal, sampleProject, startPortal, SITE } from './portal-browser.mjs';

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

  await step('a restart needs a second person', {}, async (page, last, sent) => {
    await page.goto(`${SITE}/k8s/restarts`);
    await page.getByText('Waits for a second person').waitFor({ timeout: 20000 });
    await press(page, 'Approve and restart shop/checkout');
    await page.getByRole('alertdialog').getByText('A restart has no undo').waitFor();
    assert.ok(!sent.some((one) => one.path.endsWith('/approve')), 'nothing is sent before the last question');
    await page.getByRole('button', { name: 'Restart it' }).click();
    await page.waitForTimeout(300);
    assert.ok(sent.some((one) => one.path.endsWith('/k8s-restarts/3/approve')));
    await press(page, 'Turn all restarts off');
    await page.waitForTimeout(300);
    assert.deepEqual(last('/k8s-restarts/switch'), { on: false });
    await page.getByText('spare (prod)').click();
    const form = page.locator('details', { hasText: 'spare (prod)' });
    await form.getByLabel('Name of the server setting with the key').fill('RESTART_KEY_SPARE');
    await form.getByRole('button', { name: 'Allow restarts here' }).click();
    await page.waitForTimeout(300);
    assert.deepEqual(last('/k8s-restarts/clusters'), { connection_id: 2, on: true, key_name: 'RESTART_KEY_SPARE', most_per_hour: 2 });
  });

  for (const [name, path] of [['the logs of an incident', '/incidents/4'], ['the logs of a release', '/changes/7']]) {
    await step(name, {}, async (page, last) => {
      const views = [];
      page.on('request', (request) => { if (/\/logs\?/.test(request.url())) views.push(new URL(request.url()).search); });
      await page.goto(SITE + path);
      await page.getByRole('button', { name: 'Show the log lines' }).waitFor({ timeout: 20000 });
      assert.ok(views.every((one) => one === '?look=true'), 'no line is read before a person asks');
      await press(page, 'Show the log lines');
      const lines = page.getByLabel('Log lines, times in UTC');
      await lines.getByText('It started here').waitFor();
      await page.getByLabel('Only errors').check();
      assert.doesNotMatch(await lines.innerText(), /free connections/);
      await press(page, 'Show failed requests');
      await page.getByText('POST /pay').waitFor();
      await page.getByText('Connect a log tool').click();
      await page.getByLabel('Address for failed requests').fill('https://tempo.example.com');
      await page.getByLabel('Server setting with the key for failed requests').fill('LOG_KEY_TEMPO');
      await press(page, 'Save the log tool');
      await page.waitForTimeout(300);
      assert.equal(last('/log-source').traces_key, 'LOG_KEY_TEMPO');
    });
  }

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
  for (const [name, options] of [['', {}], [' in the dark', { theme: 'dark' }], [' on a phone', { width: 390, height: 844 }]]) {
    await step(`the project panel${name}`, options, async (page, last, sent) => {
      let saved = { ...sampleProject(), services: [...sampleProject().services, { cloud: 'gcp', service: 'dataflow' }] }; // Somebody added a service after the list loaded.
      const headers = { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' };
      const teams = { portal_teams: [{ id: 3, name: 'Payments', slug: 'payments' }, { id: 4, name: 'Search', slug: 'search' }], owner_teams: [{ id: 5, name: 'Platform', slug: 'platform' }, { id: 6, name: 'Data', slug: 'data' }] };
      await page.route(/\/api\/devops\/(projects(\/1)?|project-options)$/, async (route) => {
        const [asked, path] = [route.request(), new URL(route.request().url()).pathname];
        if (asked.method() === 'OPTIONS') return route.fulfill({ status: 204, headers });
        if (asked.method() === 'PUT') saved = { ...saved, ...asked.postDataJSON() };
        return route.fulfill({ headers, json: path.endsWith('/1') ? { project: saved } : { projects: [sampleProject()], ...teams } });
      });
      const shot = async (what) => { if (SHOTS) await page.screenshot({ path: `${SHOTS}/projects-${what}${name.replace(/ /g, '-')}.png` }); };
      await page.goto(`${SITE}/projects`);
      await page.getByText('1 project, 1 ready, 0 still onboarding').waitFor({ timeout: 20000 });
      await page.getByText('18 on Google Cloud').waitFor();
      await page.getByText('Manager for 2 of 3').waitFor();
      await shot('list');
      await page.getByRole('row', { name: /Sample shop/ }).focus();
      await page.keyboard.press('Enter');
      const panel = page.getByRole('dialog', { name: 'Project', exact: true });
      await panel.getByText('prod: Manager and DevOps').waitFor();
      await panel.getByText('Network · 4').waitFor();
      await shot('read');
      await panel.getByLabel('18 services').fill('big');
      assert.deepEqual(await panel.locator('.project-panel__group li').allTextContents(), ['BigQuery']);
      await page.keyboard.press('Escape');
      await panel.waitFor({ state: 'hidden' });
      await page.getByText('Sample shop').last().click();
      await press(panel, 'Edit');
      await panel.getByLabel('Project name').fill('Shop two');
      await page.keyboard.press('Escape');
      await panel.getByText('Discard your changes?').waitFor();
      await shot('discard');
      await press(panel, 'Keep editing');
      assert.equal(await panel.getByLabel('Project name').inputValue(), 'Shop two');
      await press(panel, 'Cancel');
      await press(panel, 'Discard changes');
      await panel.getByRole('heading', { name: 'Sample shop' }).waitFor();
      await press(panel, 'Edit');
      await panel.getByLabel('Project name').fill('Shop two');
      await panel.getByLabel('Owner team').selectOption({ label: 'Data' });
      await panel.getByRole('group', { name: 'Search' }).getByLabel('dev').check();
      await panel.getByRole('group', { name: 'dev', exact: true }).getByLabel('Manager').check();
      await panel.getByText('18 services chosen.').waitFor();
      await shot('edit');
      await panel.getByText('Network · 4 chosen').click();
      await panel.getByRole('group', { name: 'Google Cloud: Network' }).getByLabel('Cloud DNS').uncheck();
      await panel.getByLabel('Find a service to add or remove').fill('s3');
      await panel.getByRole('group', { name: 'AWS: Storage' }).getByLabel('Amazon S3', { exact: true }).check();
      await panel.getByText('18 services chosen.').waitFor();
      await page.waitForTimeout(500);
      await shot('services');
      await panel.getByLabel('Find a service to add or remove').fill('');
      assert.ok(!sent.some((one) => one.path.endsWith('/projects/1')), 'nothing is saved before Save');
      await press(panel, 'Save');
      await panel.getByText('Project saved.').waitFor();
      const body = last('/projects/1');
      assert.deepEqual([body.name, body.code, body.owner_team_id, body.services.length, body.clouds], ['Shop two', 'SHOP', 6, 19, ['gcp', 'aws']]);
      const has = (service) => body.services.some((one) => one.service === service);
      assert.deepEqual([has('dns'), has('s3'), has('dataflow')], [false, true, true], 'one out, one in, and the one of another person stays');
      assert.deepEqual(body.team_access, [{ team_id: 3, environments: ['dev', 'uat', 'prod'] }, { team_id: 4, environments: ['dev'] }]);
      assert.deepEqual(body.approval_rules.map((rule) => rule.require_manager_approval), [true, true, true]);
      await page.keyboard.press('Escape');
      await page.getByText('1 on AWS, 18 on Google Cloud').waitFor();
      await page.getByText('Manager for all').waitFor();
      await page.getByText('More', { exact: true }).and(page.locator('summary')).click();
      await page.getByRole('button', { name: 'Export CSV' }).waitFor();
      await shot('more');
      await press(page, 'Bulk import');
      await page.getByRole('heading', { name: 'Import multiple projects' }).waitFor();
      assert.ok(!(await page.getByRole('button', { name: 'Export CSV' }).isVisible()), 'the menu closes after a choice');
    });
  }
} finally {
  await stop();
}
if (failed) process.exit(1);
