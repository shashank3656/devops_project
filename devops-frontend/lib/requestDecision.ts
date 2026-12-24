import { asRecord, getString } from './payload';

export interface DecisionResponse {
  status: number;
  ok: boolean;
  data: Record<string, unknown>;
}

export interface DecisionConfirm {
  title: string;
  message: string;
  confirmLabel: string;
}

export interface RequestDecision {
  id: number;
  action: 'approve' | 'reject';
  reason?: string;
  highRiskAcknowledged?: boolean;
  ackReasons?: string[];
}

/** What to say when a request stopped waiting before the decision was sent. */
export function decidedMessage(status: string): string {
  if (status === 'in_progress' || status === 'completed') return 'This request was already approved. Your decision was not applied.';
  if (status === 'rejected') return 'This request was already rejected. Your decision was not applied.';
  const label = status.replace(/_/g, ' ');
  return `This request is no longer waiting for approval${label ? ` (${label})` : ''}. Your decision was not applied.`;
}

/**
 * Rechecks a request, then sends the decision. The server can ask for a runbook or high-risk
 * acknowledgement; each one is put to the person, and declining leaves the request unchanged.
 */
export async function submitRequestDecision(
  decision: RequestDecision,
  send: (method: 'GET' | 'POST', path: string, body?: unknown) => Promise<DecisionResponse>,
  confirm: (options: DecisionConfirm) => Promise<boolean>,
): Promise<void> {
  const path = `/api/devops/requests/${decision.id}`;
  const fresh = await send('GET', path);
  if (!fresh.ok) throw new Error(getString(fresh.data.error, 'This request could not be rechecked. The decision was not applied.'));
  const status = getString(asRecord(fresh.data.request).status);
  if (status !== 'pending_devops_approval') throw new Error(decidedMessage(status));

  const body: Record<string, unknown> = {};
  if (decision.action === 'reject') body.reason = decision.reason || '';
  if (decision.action === 'approve' && decision.highRiskAcknowledged) {
    body.high_risk_merge_acknowledged = true;
    body.ack_reasons = decision.ackReasons || [];
  }
  for (;;) {
    const result = await send('POST', `${path}/${decision.action}`, body);
    if (result.ok) return;
    const reason = getString(result.data.error, `Request failed (${result.status})`);
    if (result.status === 428 && result.data.runbook_required && !body.runbook_acknowledged) {
      const ok = await confirm({
        title: 'Runbook acknowledgment',
        message: `${reason}\n\nAcknowledge that the production runbook is linked (or add one under Runbooks) and approve anyway?`,
        confirmLabel: 'Approve anyway',
      });
      if (!ok) throw new Error(reason);
      body.runbook_acknowledged = true;
      continue;
    }
    if (result.status === 428 && result.data.high_risk_merge_required && !body.high_risk_merge_acknowledged) {
      const headline = getString(asRecord(result.data.change_brief).headline);
      const ok = await confirm({
        title: 'High-risk merge',
        message: `${reason}${headline ? `\n\nChanging: ${headline}` : ''}\n\nAcknowledge the high-risk merge change brief and approve anyway?`,
        confirmLabel: 'Approve anyway',
      });
      if (!ok) throw new Error(reason);
      body.high_risk_merge_acknowledged = true;
      body.ack_reasons = decision.ackReasons || [];
      continue;
    }
    throw new Error(reason);
  }
}
