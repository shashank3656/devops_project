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
} finally {
  await stop();
}
process.exit(failed ? 1 : 0);
