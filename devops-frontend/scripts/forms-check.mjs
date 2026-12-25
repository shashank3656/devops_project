#!/usr/bin/env node
/** Fills in the short forms in the built portal and reads what they send, folded fields included (SHA-97). */
import assert from 'node:assert/strict';
import { openPortal, startPortal, SITE } from './portal-browser.mjs';

const { browser, stop } = await startPortal();
let failed = 0;

const PROJECT = { id: 1, name: 'Sample shop', code: 'SHOP', team: 'Payments', cloud: 'aws', environments: ['dev', 'prod'], clouds: ['aws'], k8s_access: 'write' };
const SERVICE = { id: 9, service: 'checkout', repo: 'acme/checkout', environment: 'prod', project_id: 1, project_name: 'Sample shop' };

/** Answers the lists a form needs and keeps what it sends. */
async function answer(page, lists) {
  const sent = [];
  await page.route('**/api/**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    const headers = { 'access-control-allow-origin': '*' };
    if (request.method() === 'POST' && lists.post === path) {
      sent.push(request.postDataJSON());
      return route.fulfill({ status: 400, headers, json: { error: 'Kept for the check.' } });
    }
    if (request.method() === 'GET' && lists[path]) return route.fulfill({ headers, json: lists[path] });
    return route.fallback();
  });
  return sent;
}

async function step(name, run) {
  const { page, close } = await openPortal(browser, {});
  try {
    page.setDefaultTimeout(12000);
    await run(page);
    console.log(`[forms] ${name}: ok`);
  } catch (error) {
    failed += 1;
    console.error(`[forms] ${name}: ${error.message}`);
  }
  await close();
}

const field = (page, name) => page.getByLabel(name, { exact: true });
const more = (page) => page.locator('details', { has: page.locator('summary', { hasText: 'More details' }) });
const isOpen = (page) => more(page).evaluate((box) => box.open);
const waitSent = async (page, sent) => {
  await page.getByText('Kept for the check.').first().waitFor();
  assert.equal(sent.length, 1);
  return sent[0];
};
const holds = (body, wanted) => assert.deepEqual(Object.fromEntries(Object.keys(wanted).map((key) => [key, body[key]])), wanted);

try {
  await step('a change shows a folded field that is not accepted, then sends every field', async (page) => {
    const sent = await answer(page, {
      '/api/devops/projects': { projects: [PROJECT] },
      '/api/devops/services': { services: [SERVICE] },
      '/api/devops/users': { users: [{ id: 5, username: 'dev.one', email: '' }] },
      post: '/api/devops/changes',
    });
    await page.goto(`${SITE}/changes/new`);
    await page.locator('#change-title').fill('Raise the pool', { timeout: 20000 });
    assert.equal(await isOpen(page), false);
    await page.getByLabel('Pull request Optional').fill('18');
    await page.locator('#change-project').selectOption('1');
    await page.locator('#change-service').selectOption('9');
    await page.locator('#change-environment').selectOption('prod');
    await page.locator('#change-assignee option[value="5"]').waitFor({ state: 'attached' });
    await page.locator('#change-assignee').selectOption('5');
    await page.locator('#change-impact').fill('Checkout');
    await page.locator('#change-test-plan').fill('Load test');
    await page.locator('#change-rollback').fill('Revert');
    await more(page).locator('summary').click();
    await field(page, 'Watch minutes').fill('5');
    await field(page, 'Commit SHA').fill('abc1234');
    await field(page, 'Summary').fill('More room');
    await more(page).locator('summary').click();
    assert.equal(await isOpen(page), false);
    await page.getByRole('button', { name: 'Create change request' }).click();
    await page.waitForFunction(() => document.querySelector('.onboard-advanced')?.open && document.activeElement?.getAttribute('type') === 'number');
    assert.equal(sent.length, 0, 'a value that is not accepted was sent');
    await field(page, 'Watch minutes').fill('30');
    await page.getByRole('button', { name: 'Create change request' }).click();
    holds(await waitSent(page, sent), { title: 'Raise the pool', pr_number: 18, project_id: 1, service: 'checkout', environment: 'prod', repo: 'acme/checkout', assignee_user_id: 5, impact: 'Checkout', backout_plan: 'Revert', summary: 'More room\n\nTest plan: Load test', sha: 'abc1234', watch_minutes: 30, priority: 'p3', risk_level: 'medium' });
  });

  await step('a resolved incident still asks for its recovery note and sends every field', async (page) => {
    const sent = await answer(page, { post: '/api/devops/incidents' });
    await page.goto(`${SITE}/incidents/new`);
    await page.locator('#incident-summary').fill('Checkout is slow', { timeout: 20000 });
    await page.locator('#incident-project').selectOption('cross');
    assert.equal(await isOpen(page), false);
    await more(page).locator('summary').click();
    await more(page).locator('select').first().selectOption('resolved');
    await page.getByPlaceholder('Visible update for the caller').fill('It works again');
    assert.equal(await page.getByRole('button', { name: 'Submit Incident' }).isDisabled(), true, 'no recovery note was asked for');
    await page.locator('#incident-recovery-note').fill('Restarted');
    await page.getByRole('button', { name: 'Submit Incident' }).click();
    holds(await waitSent(page, sent), { summary: 'Checkout is slow', status: 'resolved', notes: 'Restarted', comment: 'It works again', escalation_level: 'monitoring', category: 'software', project_id: 0 });
  });

  await step('a service sends its folded monitoring and support fields', async (page) => {
    const sent = await answer(page, { '/api/devops/projects': { projects: [PROJECT] }, post: '/api/devops/services' });
    await page.goto(`${SITE}/services/new?project_id=1`);
    await page.getByPlaceholder('payments-api', { exact: true }).fill('checkout', { timeout: 20000 });
    await more(page).locator('summary').click();
    await field(page, 'Dashboard URL').fill('https://dash.example/1');
    await field(page, 'PromQL').fill('up');
    await field(page, 'Runbook URL').fill('https://wiki.example/r');
    await page.getByRole('button', { name: 'Create active service' }).click();
    holds(await waitSent(page, sent), { service: 'checkout', project_id: 1, dashboard_url: 'https://dash.example/1', promql: 'up', runbook_url: 'https://wiki.example/r', criticality: 'unclassified' });
  });

  await step('a request sends its priority, date and note', async (page) => {
    const sent = await answer(page, {
      '/api/me/teams': { teams: [{ id: 2, name: 'Payments', slug: 'payments' }] },
      '/api/devops/projects': { projects: [PROJECT] },
      post: '/api/request',
    });
    await page.goto(`${SITE}/requests/new?project_id=1&environment=prod`);
    await page.locator('input[name="request-service"]').first().check({ timeout: 20000 });
    await page.locator('#request-note').fill('For invoices');
    await more(page).locator('summary').click();
    await page.locator('#request-priority').selectOption('high');
    await page.locator('#request-due').fill('2030-01-02');
    await page.getByRole('button', { name: 'Raise request' }).click();
    holds(await waitSent(page, sent), { team: 'payments', project_id: 1, env: 'prod', cloud: 'aws', priority: 'high', due_date: '2030-01-02', initial_comment: 'For invoices' });
  });

  await step('a cluster sends its folded region', async (page) => {
    const modes = ['eks_iam', 'secret_ref'];
    const sent = await answer(page, {
      '/api/devops/k8s-connections': { data: { projects: [PROJECT], connections: [], auth_modes: modes, auth_modes_by_cloud: { aws: modes } } },
      post: '/api/devops/k8s-connections',
    });
    await page.goto(`${SITE}/k8s/onboard/new`);
    await page.getByPlaceholder('payments-eks-prod').fill('shop-prod', { timeout: 20000 });
    await page.getByPlaceholder(/^https:/).fill('https://cluster.example');
    await page.getByPlaceholder(/^arn:/).fill('arn:aws:iam::111122223333:role/Sample');
    await more(page).locator('summary').click();
    await field(page, 'Region').fill('eu-west-1');
    await page.getByRole('button', { name: 'Save cluster' }).click();
    const body = await waitSent(page, sent);
    holds(body, { cluster_name: 'shop-prod', project_id: 1, environment: 'dev' });
    assert.equal(JSON.parse(body.auth_credential).region, 'eu-west-1');
  });

  // The forms with several steps share one step bar and one footer.
  const bar = (page) => page.getByRole('list', { name: 'Progress' });
  const at = async (page, label, count) => {
    await bar(page).locator('[aria-current="step"]', { hasText: label }).waitFor();
    await page.getByText(count, { exact: true }).waitFor();
    const footers = await page.locator('.onboard-footer').evaluateAll((all) => all.map((one) => [...one.querySelectorAll('button, a')].at(-1).className.includes('btn-primary')));
    assert.deepEqual(footers, [true], 'the main button is not last in one footer');
  };
  const next = (page) => page.getByRole('button', { name: 'Continue' }).click();

  await step('a cleanup scan asks for each step and sends every choice', async (page) => {
    const sent = await answer(page, {
      '/api/cleanup/accounts': { accounts: [{ id: 3, display_name: 'Sample account', account_id: '111122223333', provider: 'aws', status: 'connected', environments: ['prod'], regions: ['eu-west-1', 'us-east-1'] }] },
      post: '/api/cleanup/runs',
    });
    await page.goto(`${SITE}/cleanup/runs/new?project_id=1&environment=prod`);
    await page.getByText('Step 1 of 4').waitFor({ timeout: 20000 });
    await next(page);
    await page.getByText('Choose at least one cloud account.').waitFor();
    assert.equal(await page.getByRole('button', { name: 'Back' }).count(), 0, 'Back is shown on the first step');
    await page.getByLabel('Select Sample account').check();
    await next(page);
    await at(page, 'Regions', 'Step 2 of 4');
    await page.waitForFunction(() => document.activeElement?.classList.contains('ig-stepper'));
    await page.getByLabel('eu-west-1').check();
    await next(page);
    await at(page, 'Rules', 'Step 3 of 4');
    await next(page);
    await at(page, 'Review', 'Step 4 of 4');
    await bar(page).getByRole('button', { name: 'Regions' }).click();
    assert.equal(await page.getByLabel('eu-west-1').isChecked(), true, 'going back lost a choice');
    await next(page);
    await next(page);
    await page.getByRole('button', { name: 'Start scan' }).click();
    holds(await waitSent(page, sent), { project_id: 1, cloud_account_ids: [3], regions: ['eu-west-1'], rules: ['unattached_volume', 'unassociated_static_address'], evidence_window_days: 14 });
  });

  await step('a connectivity check keeps its entries between steps', async (page) => {
    const sent = await answer(page, {
      '/api/devops/projects': { projects: [PROJECT] },
      '/api/devops/environment-catalog': { environments: [{ name: 'prod' }] },
      '/api/connectivity/agents': { agents: [{ id: 6, name: 'Sample agent', status: 'healthy' }] },
      '/api/connectivity/endpoints': { endpoints: [] },
      '/api/connectivity/capabilities': { capabilities: [] },
      post: '/api/connectivity/previews',
    });
    await page.goto(`${SITE}/connectivity/new?project_id=1&environment=prod&host=shop.example.com`);
    await page.getByText('Step 1 of 4').waitFor({ timeout: 20000 });
    await next(page);
    await at(page, 'Method', 'Step 2 of 4');
    await next(page);
    await at(page, 'Source and destination', 'Step 3 of 4');
    await page.getByRole('button', { name: 'Preview' }).click();
    await page.getByText('Select a registered probe agent for live checks.').waitFor();
    await page.getByRole('button', { name: 'Back' }).click();
    assert.equal(await page.getByText('Fix the following:').count(), 0, 'an old message stayed after going back');
    await next(page);
    await page.getByLabel(/^Probe agent/).selectOption('6');
    await page.getByRole('button', { name: 'Preview' }).click();
    holds(await waitSent(page, sent), { project_id: 1, environment: 'prod', source_agent_id: 6, destination_host: 'shop.example.com', port: 443, protocol: 'tls', mode: 'live' });
  });

  await step('a saved collector moves on to installing, then to connected', async (page) => {
    const collector = { id: 8, lifecycle_status: 'awaiting_collector', coverage_state: 'unknown' };
    const lists = {
      '/api/devops/environment-catalog': { environments: [{ name: 'prod' }] },
      '/api/devops/k8s-failures/collectors/8': { collector },
    };
    await answer(page, lists);
    await page.route('**/api/devops/k8s-failures/collectors', (route) => (route.request().method() === 'POST'
      ? route.fulfill({ headers: { 'access-control-allow-origin': '*' }, json: { collector, collector_token: 'sample-value' } })
      : route.fallback()));
    await page.route(/\/api\/.*teams/, (route) => route.fulfill({ headers: { 'access-control-allow-origin': '*' }, json: { teams: [{ id: 2, name: 'Payments', slug: 'payments' }] } }));
    await page.goto(`${SITE}/k8s-failures/connect?project_id=1&environment=prod`);
    await page.getByText('Step 1 of 3').waitFor({ timeout: 20000 });
    await page.getByRole('button', { name: 'Manual registration', exact: true }).click();
    await page.getByLabel(/^Cluster UID/).fill('sample-uid');
    await page.getByLabel(/^Cluster name/).fill('shop-prod');
    await page.getByLabel(/^Namespace scope/).fill('payments');
    await page.getByLabel(/^Owner team/).selectOption({ label: 'Payments' });
    await page.getByRole('button', { name: 'Save policy and continue to install' }).click();
    await at(page, 'Install the collector', 'Step 2 of 3');
    await page.getByText('sample-value').waitFor();
    collector.lifecycle_status = 'connected';
    await page.getByRole('button', { name: 'Check connection status' }).click();
    await page.getByRole('link', { name: 'Open Kubernetes failures' }).waitFor();
    assert.equal(await bar(page).locator('.ig-stepper__step--done').count(), 3);
  });

  await step('a project stays on a step until it is complete', async (page) => {
    await answer(page, {});
    await page.goto(`${SITE}/projects/new`);
    await page.getByText('Step 1 of 6').waitFor({ timeout: 20000 });
    await next(page);
    await page.getByText('Enter a project name and key.').waitFor();
    await at(page, 'Team', 'Step 1 of 6');
  });

  await step('a change shows each action once and sends the one that is pressed', async (page) => {
    const sent = await answer(page, { post: '/api/devops/changes/7/close' });
    await page.goto(`${SITE}/changes/7`);
    const close = page.getByRole('button', { name: 'Close', exact: true });
    await close.waitFor({ timeout: 20000 });
    for (const name of ['Resolve', 'Close', 'Cancel', 'Mark failed']) assert.equal(await page.getByRole('button', { name, exact: true }).count(), 1, `${name} is not shown once`);
    assert.equal(await page.getByRole('list', { name: 'Change lifecycle' }).count(), 1, 'the stages are not shown once');
    await close.click();
    await waitSent(page, sent);
  });

  await step('the report and automation forms send the chosen project', async (page) => {
    const sent = [];
    await page.route('**/api/automation/**', (route) => {
      if (route.request().method() !== 'POST') return route.fallback();
      sent.push(route.request().postDataJSON());
      return route.fulfill({ status: 400, headers: { 'access-control-allow-origin': '*' }, json: {} });
    });
    const failure = page.getByText('automation request failed');
    await page.goto(`${SITE}/reports-automation?project_id=1&environment=prod`);
    await page.getByRole('button', { name: 'Save rule' }).click({ timeout: 20000 });
    await failure.first().waitFor();
    await page.getByText('Record a notification').click();
    await page.getByLabel('Source id').fill('12');
    await page.getByRole('button', { name: 'Record notification' }).click();
    for (let tries = 0; tries < 50 && sent.length < 2; tries += 1) await page.waitForTimeout(100);
    assert.equal(sent.length, 2);
    holds(sent[0], { project_id: 1, environment: 'prod', trigger: 'assignment', action: 'notify' });
    holds(sent[1], { project_id: 1, source_kind: 'finding', source_id: '12', result: 'delivered', depth: 0 });
  });

  for (const path of ['/my-work', '/reports-automation']) {
    await step(`${path} settles on one address while a project is chosen`, async (page) => {
      await page.goto(`${SITE}${path}?project_id=1&environment=prod`);
      await page.locator('h1').waitFor();
      await page.goto(`${SITE}${path}#waiting-on-you`);
      await page.waitForURL(/project_id=1/);
      await page.waitForTimeout(500);
      let changes = 0;
      page.on('framenavigated', () => { changes += 1; });
      await page.waitForTimeout(1500);
      assert.equal(changes, 0, 'the address keeps changing');
      const address = new URL(page.url());
      assert.equal(address.search, '?project_id=1&environment=prod');
      assert.equal(address.hash, '#waiting-on-you');
    });
  }
} finally {
  await stop();
}
process.exit(failed ? 1 : 0);
