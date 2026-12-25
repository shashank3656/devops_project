import { useEffect, useRef, useState } from 'react';
import { Button, ButtonLink, CostCheckCard, EvidenceCard, Field, PlanReviewCard, PolicyChecksCard, RequestPRImpact, Status, type StatusLevel } from '@infragate/ui';
import { evidenceStateLabel, evidenceStateTone, newReasons, planCounts, riskLabel } from '../lib/approvalEvidence';
import { formatDateOnly, formatStatus } from '../lib/requestReview';
import type { RequestReview } from '../lib/useRequestReview';
import RecordBrief from './RecordBrief';
import RequestReviewPanel, { MergeNotice } from './RequestReviewPanel';

export const RISK_LEVELS: Record<string, StatusLevel> = { high: 'critical', medium: 'warning', low: 'healthy' };

/** One request on one screen: what is asked, the evidence, one question worth asking, and the decision (SHA-96). */
export default function ApprovalReview({
  apiUrl,
  token,
  review,
  outsideScope,
  pendingLabel,
  onDecide,
}: {
  apiUrl: string;
  token: string | null;
  review: RequestReview;
  outsideScope: boolean;
  pendingLabel?: string;
  onDecide: (action: 'approve' | 'reject') => void;
}) {
  const { detailRequest: request, detailLoading, detailError, detailNotice, rejectReason, setRejectReason, ackHighRiskMerge, ackReasons, acknowledgePlan } = review;
  const [problem, setProblem] = useState('');
  const [restOpen, setRestOpen] = useState(false);
  const reasonRef = useRef<HTMLTextAreaElement>(null);
  const id = request?.id || 0;

  useEffect(() => {
    setProblem('');
    setRestOpen(false);
  }, [id]);

  if (!request) {
    return detailError ? <div className="alert alert-error" role="alert">{detailError}</div> : <p className="approval-review__note" role="status">{detailLoading ? 'Loading request…' : 'This request could not be shown.'}</p>;
  }

  const waiting = request.status === 'pending_devops_approval';
  const canAct = waiting && !outsideScope;
  const mergeRisk = Boolean(request.high_risk_merge?.required);
  const evidence = request.evidence;
  const plan = request.plan_review;
  const counts = planCounts(plan);
  const planBlocks = Boolean(plan?.requires_ack && !plan.acknowledged);
  const reasons = evidence ? newReasons(evidence) : [];

  const reject = () => {
    if (!rejectReason.trim()) {
      setProblem('Write a reason first. The person who asked will read it.');
      reasonRef.current?.focus();
      return;
    }
    setProblem('');
    onDecide('reject');
  };

  const askQuestion = () => {
    setRestOpen(true);
    window.requestAnimationFrame(() => {
      const box = document.getElementById('devops-comment-body');
      box?.scrollIntoView({ block: 'center' });
      box?.focus({ preventScroll: true });
    });
  };

  return (
    <div className="ask">
      <p id="request-summary" tabIndex={-1} className="ask__who">
        Asked for by {request.created_by_username?.split('@')[0] || 'an unknown person'} in {request.project_name || 'an unknown project'}, {request.env || 'unknown environment'}.{' '}
        {request.due_date ? `Due ${formatDateOnly(request.due_date)}${request.due_status === 'overdue' ? ', overdue' : ''}.` : 'No due date.'}
      </p>
      {outsideScope ? <div className="alert" role="status">This request is outside the current project or environment. Approvals stay off until it is back in the list.</div> : null}
      {!waiting ? <div className="alert" role="status">This request is no longer waiting for approval. Its status is {formatStatus(request.status)}.</div> : null}
      {detailError ? <div className="alert alert-error" role="alert">{detailError}</div> : null}
      {detailNotice ? <div className="alert" role="status">{detailNotice}</div> : null}
      {reasons.length ? <ul className="ask__reasons" aria-label="Also worth knowing">{reasons.map((reason) => <li key={reason}>{reason}</li>)}</ul> : null}

      {evidence ? (
        <section className="approval-evidence" aria-label="Evidence">
          <div className="approval-evidence__cards">
            {evidence.cards.map((card) => (
              <EvidenceCard key={card.key} id={`evidence-${card.key}`} title={card.title} state={evidenceStateLabel(card.state)} tone={evidenceStateTone(card.state)} summary={card.summary} />
            ))}
          </div>
        </section>
      ) : (
        <p className="approval-review__note">Risk and evidence are unknown for this request.</p>
      )}

      <dl className="ask__counts" aria-label="What the plan does">
        {counts.map(([label, count]) => (
          <div key={label} className={count && (label === 'Delete' || label === 'Replace') ? 'is-loss' : undefined}>
            <dt>{label}</dt>
            <dd>{count ?? 'Unknown'}</dd>
          </div>
        ))}
      </dl>

      <div className="ask__more">
        <details open={planBlocks || undefined}>
          <summary>The plan{planBlocks ? ', needs your acknowledgement' : ''}</summary>
          <PlanReviewCard review={plan} env={request.env} onAcknowledge={acknowledgePlan} />
          {request.terraform_plan_output ? <pre className="devops-approval-workspace__code">{request.terraform_plan_output}</pre> : null}
        </details>
        <details>
          <summary>Policy checks</summary>
          <PolicyChecksCard summary={request.policy_checks} />
        </details>
        <details>
          <summary>Cost</summary>
          {request.cost_check ? <CostCheckCard check={request.cost_check} /> : <p className="approval-review__note">Unknown. No cost estimate has arrived.</p>}
        </details>
      </div>

      {evidence ? (
        <RecordBrief
          key={`brief-${id}`}
          kind="request"
          id={id}
          title="Worth asking first"
          questionFirst
          home="request-summary"
          planHash={plan?.plan_hash || ''}
          changed={JSON.stringify([request.updated_at, request.status, plan?.plan_hash, evidence])}
          onReload={() => void review.load(id)}
        />
      ) : null}

      <MergeNotice request={request} review={review} canAct={canAct} />

      <details className="ask__rest" open={restOpen} onToggle={(event) => setRestOpen(event.currentTarget.open)}>
        <summary>Request details, discussion and activity</summary>
        <div className="ask__links">
          {request.pr_url ? <ButtonLink small href={request.pr_url} target="_blank" rel="noopener noreferrer">Open pull request</ButtonLink> : null}
          <RequestPRImpact compact apiUrl={apiUrl} token={token} requestId={id} />
          <ButtonLink small href="/incidents">Incidents</ButtonLink>
          <ButtonLink small href="/runbooks">Runbooks</ButtonLink>
        </div>
        <RequestReviewPanel apiUrl={apiUrl} token={token} review={review} outsideScope={false} onDecide={onDecide} rest />
      </details>

      {waiting ? (
        <section className="ask__decide" aria-label="Decision">
          <Field htmlFor="devops-reject-reason" label="Reason, needed to reject" />
          <textarea ref={reasonRef} id="devops-reject-reason" className="input" rows={1} value={rejectReason} aria-invalid={Boolean(problem)} aria-describedby={problem ? 'reject-problem' : undefined} onChange={(event) => { setRejectReason(event.target.value); setProblem(''); }} />
          {problem ? <p id="reject-problem" className="ask__problem" role="alert">{problem}</p> : null}
          <div className="ask__buttons">
            <Button look="primary" disabled={!canAct || Boolean(pendingLabel) || (mergeRisk && (!ackHighRiskMerge || !ackReasons.trim()))} onClick={() => onDecide('approve')}>Approve</Button>
            <Button disabled={!canAct || Boolean(pendingLabel)} onClick={reject}>Reject</Button>
            <Button look="ghost" onClick={askQuestion}>Ask a question</Button>
          </div>
          {canAct && mergeRisk && (!ackHighRiskMerge || !ackReasons.trim()) ? <p className="ask__hint">To approve, acknowledge the risks above and say why.</p> : null}
        </section>
      ) : null}
    </div>
  );
}

export function RiskMark({ level }: { level?: string }) {
  return <Status level={RISK_LEVELS[level || ''] || 'unknown'}>{riskLabel(level)}</Status>;
}
