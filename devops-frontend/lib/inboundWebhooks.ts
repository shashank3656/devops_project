export const WEBHOOK_USES = [
  { id: 'change', label: 'Change request', path: '/api/webhooks/change', hint: 'Your pipeline opens a change after a merge.' },
  { id: 'alert', label: 'Incident', path: '/api/webhooks/alerts', hint: 'Any tool that can post an alert.' },
  { id: 'grafana', label: 'Grafana', path: '/api/webhooks/alerts', hint: 'Grafana alert rules.' },
  { id: 'alertmanager', label: 'Alertmanager', path: '/api/webhooks/alerts', hint: 'Prometheus Alertmanager.' },
  { id: 'generic_log', label: 'Logs', path: '/api/webhooks/alerts', hint: 'A log tool that posts when it finds a problem.' },
  { id: 'zenduty', label: 'Zenduty', path: '/api/webhooks/zenduty', hint: 'Incidents raised in Zenduty.' },
] as const;

export type WebhookUse = (typeof WEBHOOK_USES)[number]['id'];

export function webhookOrigin(apiUrl: string) {
  return apiUrl.replace(/\/$/, '').replace(/\/api\/webhooks\/(?:change|alerts)$/, '');
}

/** A saved webhook keeps its uses as one list: "change,grafana". */
export function webhookUses(kind: string): string[] {
  return kind.split(',').map((use) => use.trim()).filter(Boolean);
}

export function webhookUseLabel(kind: string) {
  return webhookUses(kind).map((use) => WEBHOOK_USES.find((item) => item.id === use)?.label || use).join(', ');
}

/** One entry for each address the webhook can post to, with the use that explains it. */
export function webhookAddresses(kind: string): { path: string; use: string }[] {
  const found: { path: string; use: string }[] = [];
  webhookUses(kind).forEach((use) => {
    const path = WEBHOOK_USES.find((item) => item.id === use)?.path || '/api/webhooks/alerts';
    if (!found.some((item) => item.path === path)) found.push({ path, use });
  });
  return found;
}

export function webhookSample(kind: string) {
  if (kind === 'change') return WEBHOOK_CHANGE_SAMPLE;
  if (kind === 'zenduty') return WEBHOOK_ZENDUTY_SAMPLE;
  return WEBHOOK_INCIDENT_SAMPLE;
}

export const WEBHOOK_CHANGE_SAMPLE = `{
  "repo": "org/checkout",
  "sha": "abc123def456",
  "service": "checkout",
  "title": "Deploy main",
  "summary": "Ship the checkout fix",
  "author": "ci",
  "status": "implemented",
  "change_type": "standard",
  "environment": "prod"
}`;

export const WEBHOOK_INCIDENT_SAMPLE = `{
  "title": "Checkout error rate",
  "message": "Error rate stayed above 5% for 5 minutes",
  "service": "checkout",
  "environment": "prod",
  "severity": "high",
  "status": "firing",
  "project_code": "checkout"
}`;

export const WEBHOOK_ZENDUTY_SAMPLE = `{
  "payload": { "event_type": "create" },
  "incident": {
    "unique_id": "inc_sample",
    "title": "Checkout error rate",
    "status": 0,
    "service": { "name": "checkout" }
  }
}`;
