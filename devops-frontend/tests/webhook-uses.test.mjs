import assert from 'node:assert/strict';
import test from 'node:test';
import { webhookAddresses, webhookUseLabel, webhookUses } from '../lib/inboundWebhooks.ts';

test('a webhook with several uses names each one', () => {
  assert.deepEqual(webhookUses('change, grafana'), ['change', 'grafana']);
  assert.equal(webhookUseLabel('change,grafana'), 'Change request, Grafana');
  assert.equal(webhookUseLabel('pagerduty'), 'pagerduty');
});

test('each address is listed once, however many uses share it', () => {
  assert.deepEqual(webhookAddresses('change,alert,grafana,zenduty'), [
    { path: '/api/webhooks/change', use: 'change' },
    { path: '/api/webhooks/alerts', use: 'alert' },
    { path: '/api/webhooks/zenduty', use: 'zenduty' },
  ]);
});

test('outside status has one address for each cloud', () => {
  assert.deepEqual(webhookAddresses('status').map((item) => item.path), [
    '/api/devops/external-status/ingress/aws-health',
    '/api/devops/external-status/ingress/azure-service-health',
  ]);
});
