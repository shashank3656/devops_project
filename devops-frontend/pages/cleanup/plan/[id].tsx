import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  CleanupActivityItem,
  CleanupExecutionAttempt,
  CleanupRetirementPlan,
  activityActionLabel,
  canManageCleanup,
  depLabel,
  executionStatusLabel,
  formatCleanupCost,
  isConcreteCleanupEnvironment,
  attemptStatusLabel,
  executionModeLabel,
  planStatusLabel,
  planStatusTone,
  resourceTypeLabel,
  savingsStateLabel,
  scopeHref,
} from '../../../lib/cleanup';
import { forgetAttempt, outcomeForFailedSubmit, rememberAttempt } from '../../../lib/submitAttempt';
import { useUnsavedChanges } from '../../../lib/useUnsavedChanges';

const TOKEN_KEY = 'devops_token';
const EXEC_ATTEMPT_KEY = 'opstrellis-cleanup-exec';

function Badge({ tone, children }: { tone: string; children: ReactNode }) {
  return <span className={`crcl-badge crcl-badge--${tone}`}>{children}</span>;
}

export default function CleanupPlanDetailPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const id = typeof router.query.id === 'string' ? Number(router.query.id) : 0;
  const [plan, setPlan] = useState<CleanupRetirementPlan | null>(null);
  const [preflight, setPreflight] = useState<Record<string, unknown> | null>(null);
  const [attempts, setAttempts] = useState<CleanupExecutionAttempt[]>([]);
  const [activity, setActivity] = useState<CleanupActivityItem[]>([]);
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [confirmPhrase, setConfirmPhrase] = useState('');
  const [verifiedMonthly, setVerifiedMonthly] = useState('');
  const [savingsEvidence, setSavingsEvidence] = useState('');
  const [executionDisabled, setExecutionDisabled] = useState(true);
  const [executionMode, setExecutionMode] = useState('simulate');
  const [canManage, setCanManage] = useState(false);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : typeof router.query.environment === 'string'
      ? router.query.environment
      : '';

  useUnsavedChanges(Boolean(confirmPhrase.trim() || verifiedMonthly.trim() || savingsEvidence.trim()));

  const load = useCallback(async () => {
    if (!apiUrl || !id) return;
    const response = await fetch(`${apiUrl}/api/cleanup/plans/${id}`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data.error || 'Plan could not be loaded.');
    setPlan(data.plan || null);
    setExecutionDisabled(Boolean(data.execution_disabled ?? data.plan?.execution_disabled ?? true));
    setExecutionMode(String(data.plan?.execution_mode || data.execution_mode || 'simulate'));
    setAttempts(Array.isArray(data.plan?.execution_attempts) ? data.plan.execution_attempts : []);
    setActivity(Array.isArray(data.activity) ? data.activity : []);
    if (data.plan?.preflight_json && data.plan.preflight_json !== '{}') {
      try {
        const parsed = JSON.parse(data.plan.preflight_json);
        setPreflight(parsed && typeof parsed === 'object' && 'ready_for_approval' in parsed ? parsed : null);
      } catch {
        setPreflight(null);
      }
    } else {
      setPreflight(null);
    }
  }, [apiUrl, id]);

  useEffect(() => {
    setCanManage(canManageCleanup());
  }, []);

  useEffect(() => {
    load().catch((err) => setError(err instanceof Error ? err.message : 'Plan could not be loaded.'));
  }, [load]);

  const runPreflight = async () => {
    if (!apiUrl || !id || !canManage) return;
    setBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/plans/${id}/preflight`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Preflight failed.');
      setPlan(data.plan || null);
      setPreflight(data.preflight || null);
      setExecutionDisabled(Boolean(data.execution_disabled));
      setExecutionMode(String(data.preflight?.execution_mode || executionMode));
      const nextBlockers = Array.isArray(data.preflight?.blockers) ? (data.preflight.blockers as string[]) : [];
      if (nextBlockers.length > 0) {
        setNote(`Preflight blocked this plan: ${nextBlockers[0]}${nextBlockers.length > 1 ? ` (+${nextBlockers.length - 1} more)` : ''}`);
      } else {
        setNote('Preflight clear. Approval stays separate from execution.');
      }
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Preflight failed.');
    } finally {
      setBusy(false);
    }
  };

  const cancelPlan = async () => {
    if (!apiUrl || !id) return;
    setBusy(true);
    setError('');
    setNote('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/plans/${id}/cancel`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Cancel failed.');
      setPlan(data.plan || null);
      setNote('Plan cancelled. History is preserved.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Cancel failed.');
    } finally {
      setBusy(false);
    }
  };

  const approve = async () => {
    if (!apiUrl || !id) return;
    setBusy(true);
    setError('');
    setNote('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/plans/${id}/approve`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Approval failed.');
      setPlan(data.plan || null);
      setNote('Plan approved. A separate approver is required when that policy is enabled.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Approval failed.');
    } finally {
      setBusy(false);
    }
  };

  const execute = async () => {
    if (!apiUrl || !id) return;
    setBusy(true);
    setError('');
    setNote('');
    const payload = JSON.stringify({ confirm_phrase: confirmPhrase, plan_id: id });
    const attemptKey = rememberAttempt(`${EXEC_ATTEMPT_KEY}-${id}`, payload);
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/plans/${id}/execute`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
          'Idempotency-Key': attemptKey,
        },
        body: JSON.stringify({ confirm_phrase: confirmPhrase }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) {
        const outcome = outcomeForFailedSubmit(response.status, data.error || 'Execution failed.');
        if (!outcome.keepAttempt) forgetAttempt(`${EXEC_ATTEMPT_KEY}-${id}`);
        throw new Error(outcome.message);
      }
      forgetAttempt(`${EXEC_ATTEMPT_KEY}-${id}`);
      setPlan(data.plan || null);
      setAttempts(Array.isArray(data.attempts) ? data.attempts : data.plan?.execution_attempts || []);
      setNote(`Execution finished (${data.execution_mode || executionMode}). Verified savings stay separate.`);
      setConfirmPhrase('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Execution failed.');
    } finally {
      setBusy(false);
    }
  };

  const verifySavings = async () => {
    if (!apiUrl || !id) return;
    setBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/plans/${id}/verify-savings`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          verified_monthly: Number(verifiedMonthly),
          evidence: savingsEvidence,
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Savings verification failed.');
      setPlan(data.plan || null);
      setNote('Bill-verified savings recorded. Deletion and savings remain separate labels.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Savings verification failed.');
    } finally {
      setBusy(false);
    }
  };

  const blockers = Array.isArray(preflight?.blockers) ? (preflight?.blockers as string[]) : [];
  const preflightReady = preflight?.ready_for_approval === true && Array.isArray(preflight?.blockers);
  const canApprove = canManage && plan?.status === 'awaiting_approval' && preflightReady && blockers.length === 0;
  const canCancel =
    canManage &&
    plan &&
    !['completed', 'cancelled', 'executing'].includes(String(plan.status));
  const canExecute =
    canManage &&
    !executionDisabled &&
    (plan?.status === 'approved' || plan?.status === 'scheduled' || plan?.status === 'partial');
  const hasLiveVerifiedSuccess = attempts.some(
    (att) => att.status === 'succeeded' && Boolean(att.verified_absent),
  );
  const canVerify =
    canManage
    && (plan?.status === 'completed' || plan?.status === 'partial')
    && plan?.savings_state !== 'verified'
    && hasLiveVerifiedSuccess;
  const simulateOnlyComplete =
    canManage
    && (plan?.status === 'completed' || plan?.status === 'partial')
    && plan?.savings_state !== 'verified'
    && attempts.length > 0
    && !hasLiveVerifiedSuccess;

  return (
    <DevOpsLayout>
      <Head>
        <title>{plan?.title || 'Retirement plan'} — Cleanup</title>
      </Head>
      <div className="crcl-page">
        <header className="crcl-header">
          <div>
            <p className="crcl-eyebrow"><Link href={scopeHref('/cleanup', projectId, environment)}>Cleanup</Link></p>
            <h1>{plan?.title || 'Retirement plan'}</h1>
            <p className="crcl-subtitle">
              Immutable target list bound by plan hash. Recheck before execution. Partial batch failure stops remaining actions.
            </p>
          </div>
          <div className="crcl-header-actions">
            {plan && <Badge tone={planStatusTone(plan.status)}>{planStatusLabel(plan.status)}</Badge>}
            {canManage && (
              <button type="button" className="btn btn-secondary crcl-btn-secondary" disabled={busy} onClick={runPreflight}>
                {busy ? 'Checking…' : 'Run preflight'}
              </button>
            )}
            <Link className="btn btn-secondary crcl-btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>Back</Link>
          </div>
        </header>

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}
        {note && <div className="crcl-notice crcl-notice--info" role="status">{note}</div>}

        {plan && (
          <>
            <section className="crcl-section">
              <dl className="crcl-review">
                <div><dt>Plan hash</dt><dd className="crcl-mono">{plan.plan_hash}</dd></div>
                <div><dt>Environment</dt><dd>{plan.environment || '—'}</dd></div>
                <div><dt>Estimated monthly</dt><dd>{formatCleanupCost(plan.estimated_monthly, plan.cost_currency)}</dd></div>
                <div>
                  <dt>Savings state</dt>
                  <dd>
                    {savingsStateLabel(plan.savings_state)}
                    {plan.verified_monthly != null ? ` · verified ${formatCleanupCost(plan.verified_monthly, plan.cost_currency)}` : ''}
                    {' '}(verified savings are separate from deletion)
                  </dd>
                </div>
                <div><dt>Expires</dt><dd>{plan.expires_at ? new Date(plan.expires_at).toLocaleString() : '—'}</dd></div>
                <div>
                  <dt>Execution</dt>
                  <dd>{executionStatusLabel(executionDisabled, executionMode)}</dd>
                </div>
              </dl>
              <p>{plan.rationale}</p>
              {plan.backup_refs && <p className="crcl-muted">Backup refs: {plan.backup_refs}</p>}
              <p className="crcl-muted">Dependency evidence: {plan.dependency_evidence || '—'}</p>
              {plan.recovery_limits && (
                <div className="crcl-notice crcl-notice--warning">
                  <p><strong>Recovery limits</strong></p>
                  <p>{plan.recovery_limits}</p>
                </div>
              )}
            </section>

            <section className="crcl-section">
              <h2>Exact targets</h2>
              <div className="crcl-table-wrap">
                <table className="crcl-table">
                  <thead>
                    <tr>
                      <th>Resource</th>
                      <th>Type</th>
                      <th>Account / region</th>
                      <th>Dependencies</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(plan.candidates || []).map((c) => (
                      <tr key={c.id}>
                        <td>
                          <Link href={scopeHref(`/cleanup/${c.id}`, projectId, environment)}>
                            <span className="crcl-mono">{c.display_name || c.resource_id}</span>
                          </Link>
                        </td>
                        <td>{resourceTypeLabel(c.resource_type)}</td>
                        <td>
                          <div className="crcl-stack-cell">
                            <span className="crcl-mono">{c.account_id || '—'}</span>
                            <span className="crcl-region">{c.region || '—'}</span>
                          </div>
                        </td>
                        <td>{depLabel(c.dependency_coverage)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>

            {preflight && (
              <section className="crcl-section">
                <h2>Preflight</h2>
                <div className="crcl-notice crcl-notice--info">
                  <p>{String(preflight.summary || '')}</p>
                  {blockers.length > 0 && (
                    <>
                      <p><strong>Blockers</strong></p>
                      <ul>{blockers.map((b) => <li key={b}>{b}</li>)}</ul>
                    </>
                  )}
                  {Array.isArray(preflight.warnings) && (preflight.warnings as string[]).length > 0 && (
                    <>
                      <p><strong>Warnings</strong></p>
                      <ul>{(preflight.warnings as string[]).map((b) => <li key={b}>{b}</li>)}</ul>
                    </>
                  )}
                </div>
              </section>
            )}

            <section className="crcl-section crcl-form">
              <h2>Approval & execution</h2>
              <p className="crcl-helper">
                Quarantine is not offered for pilot volume/address adapters (no reversible restore path).
                Never treat this screen as “Safe to delete”.
              </p>
              {canApprove && (
                <button type="button" className="btn btn-primary" disabled={busy} onClick={approve}>
                  Approve plan
                </button>
              )}
              {canManage && plan?.status === 'awaiting_approval' && !preflightReady && (
                <p className="crcl-helper">Run preflight before approval. Approval stays locked until a clear preflight result is recorded.</p>
              )}
              {canManage && plan?.status === 'awaiting_approval' && preflightReady && blockers.length > 0 && (
                <p className="crcl-helper">Resolve preflight blockers before approval.</p>
              )}
              {canCancel && (
                <button type="button" className="btn btn-secondary crcl-btn-secondary" disabled={busy} onClick={cancelPlan}>
                  Cancel plan
                </button>
              )}
              {canExecute && (
                <div className="crcl-form">
                  <label>
                    <span className="crcl-label-text">Type DELETE to confirm irreversible execution</span>
                    <input value={confirmPhrase} onChange={(e) => setConfirmPhrase(e.target.value)} placeholder="DELETE" />
                  </label>
                  <button
                    type="button"
                    className="btn btn-danger"
                    disabled={busy || confirmPhrase !== 'DELETE'}
                    onClick={execute}
                  >
                    {busy ? 'Executing…' : `Execute (${executionMode === 'live' ? 'live' : 'simulation'})`}
                  </button>
                </div>
              )}
              {executionDisabled && (
                <button
                  type="button"
                  className="btn btn-danger"
                  disabled
                  title="Execution is turned off until operators enable it in configuration after recovery drills"
                >
                  Execute (disabled)
                </button>
              )}
            </section>

            {activity.length > 0 && (
              <section className="crcl-section">
                <h2>Audit</h2>
                <p className="crcl-helper">Includes plan invalidation and recheck reasons when evidence changes after approval.</p>
                <ul className="crcl-audit">
                  {activity.map((item) => (
                    <li key={item.id}>
                      <strong>{activityActionLabel(item.action)}</strong>
                      {' · '}
                      {item.summary || '—'}
                      {' · '}
                      <span className="crcl-muted">{new Date(item.created_at).toLocaleString()}</span>
                    </li>
                  ))}
                </ul>
              </section>
            )}

            {attempts.length > 0 && (
              <section className="crcl-section">
                <h2>Execution attempts</h2>
                <div className="crcl-table-wrap">
                  <table className="crcl-table">
                    <thead>
                      <tr>
                        <th>Resource</th>
                        <th>Status</th>
                        <th>Mode</th>
                        <th>Provider op</th>
                        <th>Verified absent</th>
                        <th>Error</th>
                      </tr>
                    </thead>
                    <tbody>
                      {attempts.map((att) => (
                        <tr key={att.id}>
                          <td className="crcl-mono">{att.resource_id}</td>
                          <td>{attemptStatusLabel(att.status)}</td>
                          <td>{executionModeLabel(att.mode)}</td>
                          <td className="crcl-mono">{att.provider_op_id || '—'}</td>
                          <td>{att.verified_absent ? 'Yes' : 'No'}</td>
                          <td>{att.error || '—'}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
            )}

            {simulateOnlyComplete && (
              <section className="crcl-section">
                <h2>Verify savings</h2>
                <div className="crcl-notice crcl-notice--info" role="status">
                  Simulation drills do not create verified savings. Record bill impact only after a live provider-verified deletion.
                </div>
              </section>
            )}

            {canVerify && (
              <section className="crcl-section crcl-form">
                <h2>Verify savings</h2>
                <p className="crcl-helper">Provider-verified deletion and bill-verified savings are different states.</p>
                <label>
                  <span className="crcl-label-text">Verified monthly ({plan.cost_currency})</span>
                  <input value={verifiedMonthly} onChange={(e) => setVerifiedMonthly(e.target.value)} inputMode="decimal" />
                </label>
                <label>
                  <span className="crcl-label-text">Evidence note</span>
                  <textarea value={savingsEvidence} onChange={(e) => setSavingsEvidence(e.target.value)} rows={3} />
                </label>
                <button type="button" className="btn btn-secondary crcl-btn-secondary" disabled={busy || !verifiedMonthly} onClick={verifySavings}>
                  Record verified savings
                </button>
              </section>
            )}
          </>
        )}
      </div>
    </DevOpsLayout>
  );
}
