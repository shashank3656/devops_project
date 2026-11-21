import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  CleanupActivityItem,
  CleanupCandidate,
  CleanupRetirementPlan,
  canManageCleanup,
  candidateHeadline,
  depLabel,
  depTone,
  formatCleanupCost,
  isConcreteCleanupEnvironment,
  planStatusTone,
  reviewStateLabel,
  reviewStateTone,
  scopeHref,
} from '../../lib/cleanup';

const TOKEN_KEY = 'devops_token';

function Badge({ tone, children }: { tone: string; children: ReactNode }) {
  return <span className={`crcl-badge crcl-badge--${tone}`}>{children}</span>;
}

export default function CleanupCandidateDetailPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const id = typeof router.query.id === 'string' ? Number(router.query.id) : 0;
  const [candidate, setCandidate] = useState<CleanupCandidate | null>(null);
  const [activity, setActivity] = useState<CleanupActivityItem[]>([]);
  const [linkedPlans, setLinkedPlans] = useState<CleanupRetirementPlan[]>([]);
  const [tab, setTab] = useState<'Overview' | 'Dependencies' | 'Activity evidence' | 'Retirement plan' | 'Audit'>('Overview');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [canManage, setCanManage] = useState(false);
  const [decision, setDecision] = useState('investigate');
  const [reason, setReason] = useState('');
  const [ownerName, setOwnerName] = useState('');
  const [reviewDays, setReviewDays] = useState('30');
  const [safetyConfirm, setSafetyConfirm] = useState(false);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : typeof router.query.environment === 'string'
      ? router.query.environment
      : '';

  useEffect(() => {
    setCanManage(canManageCleanup());
  }, []);

  const load = useCallback(async () => {
    if (!apiUrl || !id) return;
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/candidates/${id}`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Candidate could not be loaded.');
      setCandidate(data.candidate || null);
      setActivity(Array.isArray(data.activity) ? data.activity : []);
      setLinkedPlans(Array.isArray(data.linked_plans) ? data.linked_plans : []);
      if (data.candidate?.owner_name) setOwnerName(data.candidate.owner_name);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Candidate could not be loaded.');
    }
  }, [apiUrl, id]);

  useEffect(() => {
    load();
  }, [load]);

  const submitDecision = async () => {
    if (!apiUrl || !id) return;
    setBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/candidates/${id}/decision`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          decision,
          reason,
          owner_name: ownerName,
          review_days: decision === 'keep' ? Number(reviewDays) || 0 : 0,
          safety_confirmations:
            decision === 'retire' && safetyConfirm
              ? ['iac_unmanaged', 'activity_reviewed']
              : [],
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Decision failed.');
      setCandidate(data.candidate || null);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Decision failed.');
    } finally {
      setBusy(false);
    }
  };

  if (!candidate && !error) {
    return (
      <DevOpsLayout>
        <div className="crcl-page"><p className="crcl-muted">Loading</p></div>
      </DevOpsLayout>
    );
  }

  return (
    <DevOpsLayout>
      <Head>
        <title>{candidate?.display_name || 'Candidate'} — Cleanup</title>
      </Head>
      <div className="crcl-page">
        <header className="crcl-header">
          <div>
            <p className="crcl-eyebrow">
              <Link href={scopeHref('/cleanup', projectId, environment)}>Cleanup</Link>
            </p>
            <h1>{candidate?.display_name || 'Candidate'}</h1>
            <p className="crcl-subtitle">{candidate ? candidateHeadline(candidate) : ''}. Never labelled “Safe to delete”.</p>
          </div>
          <div className="crcl-header-actions">
            {candidate && (
              <Badge tone={reviewStateTone(candidate.review_state)}>{reviewStateLabel(candidate.review_state)}</Badge>
            )}
            <Link className="btn btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>Back</Link>
          </div>
        </header>

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}

        {candidate && (
          <>
            <div className="crcl-tabs" role="tablist">
              {(['Overview', 'Dependencies', 'Activity evidence', 'Retirement plan', 'Audit'] as const).map((item) => (
                <button
                  key={item}
                  type="button"
                  role="tab"
                  aria-selected={tab === item}
                  className={tab === item ? 'is-selected' : ''}
                  onClick={() => setTab(item)}
                >
                  {item}
                </button>
              ))}
            </div>

            {tab === 'Overview' && (
              <section className="crcl-section">
                <dl className="crcl-review">
                  <div><dt>Resource</dt><dd className="crcl-mono">{candidate.resource_id}</dd></div>
                  <div><dt>Type</dt><dd>{candidate.resource_type}</dd></div>
                  <div><dt>Account / region</dt><dd>{candidate.account_id} · {candidate.region}</dd></div>
                  <div>
                    <dt>Cloud account</dt>
                    <dd>{candidate.cloud_account_id ? `#${candidate.cloud_account_id}` : '—'}
                      {candidate.cloud_account_id ? (
                        <> · <Link href={`/cloud-accounts/${candidate.cloud_account_id}`}>Open account</Link></>
                      ) : null}
                    </dd>
                  </div>
                  <div>
                    <dt>Discovery run</dt>
                    <dd>
                      {candidate.cleanup_run_id ? (
                        <Link href={scopeHref(`/cleanup/runs/${candidate.cleanup_run_id}`, projectId, environment)}>
                          Run #{candidate.cleanup_run_id}
                        </Link>
                      ) : '—'}
                    </dd>
                  </div>
                  <div><dt>Owner</dt><dd>{candidate.owner_name || 'Unresolved'}</dd></div>
                  <div><dt>Rule</dt><dd>{candidate.rule_id} v{candidate.rule_version}</dd></div>
                  <div><dt>Evidence window</dt><dd>{candidate.evidence_window_days} days · {candidate.evidence_complete ? 'complete' : 'incomplete'}</dd></div>
                  <div><dt>Estimated cost</dt><dd>{formatCleanupCost(candidate.estimated_cost_monthly, candidate.cost_currency, candidate.cost_confidence)}</dd></div>
                  <div><dt>Reason</dt><dd>{candidate.reason}</dd></div>
                </dl>

                {canManage && (
                  <div className="crcl-form">
                    <h3>Owner review</h3>
                    <p className="crcl-helper">Owner silence never becomes consent. Keep requires an optional review date; expired exceptions return to review.</p>
                    <label>
                      <span className="crcl-label-text">Decision</span>
                      <select value={decision} onChange={(e) => setDecision(e.target.value)}>
                        <option value="investigate">Investigate</option>
                        <option value="assign">Assign owner</option>
                        <option value="keep">Keep</option>
                        <option value="retire">Propose retirement</option>
                      </select>
                    </label>
                    {(decision === 'assign' || decision === 'retire') && (
                      <label>
                        <span className="crcl-label-text">Owner name</span>
                        <input value={ownerName} onChange={(e) => setOwnerName(e.target.value)} placeholder="team or person" />
                      </label>
                    )}
                    {decision === 'keep' && (
                      <label>
                        <span className="crcl-label-text">Review again in (days)</span>
                        <input value={reviewDays} onChange={(e) => setReviewDays(e.target.value)} inputMode="numeric" />
                      </label>
                    )}
                    <label>
                      <span className="crcl-label-text">Reason</span>
                      <textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={3} />
                    </label>
                    {decision === 'retire' && (
                      <label className="crcl-check">
                        <input type="checkbox" checked={safetyConfirm} onChange={(e) => setSafetyConfirm(e.target.checked)} />
                        Confirm unmanaged IaC (or source-of-truth change) and reviewed activity evidence — required before execution.
                      </label>
                    )}
                    <button
                      type="button"
                      className="btn btn-primary"
                      disabled={busy || (decision === 'retire' && !safetyConfirm)}
                      onClick={submitDecision}
                    >
                      {busy ? 'Saving…' : 'Submit decision'}
                    </button>
                    {decision === 'retire' && (
                      <p className="crcl-helper">
                        After proposing retirement, create an immutable plan from{' '}
                        <Link href={scopeHref(`/cleanup/new?candidate_id=${candidate.id}`, projectId, environment)}>Propose retirement</Link>.
                      </p>
                    )}
                  </div>
                )}
              </section>
            )}

            {tab === 'Dependencies' && (
              <section className="crcl-section">
                <p className="crcl-helper">Dependency rows show Passed / Blocked / Unknown with source timestamp. Unknowns are recorded — not treated as absent.</p>
                <div className="crcl-table-wrap">
                  <table className="crcl-table">
                    <thead>
                      <tr>
                        <th>Check</th>
                        <th>Status</th>
                        <th>Detail</th>
                        <th>Source</th>
                        <th>Checked</th>
                      </tr>
                    </thead>
                    <tbody>
                      {(candidate.dependencies || []).map((dep) => (
                        <tr key={dep.id}>
                          <td>{dep.label}</td>
                          <td><Badge tone={depTone(dep.status)}>{depLabel(dep.status)}</Badge></td>
                          <td>{dep.detail}</td>
                          <td>{dep.source}</td>
                          <td>{new Date(dep.checked_at).toLocaleString()}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
            )}

            {tab === 'Activity evidence' && (
              <section className="crcl-section">
                <p>{candidate.evidence_summary}</p>
                <p className="crcl-muted">Scan gaps cannot establish continuous inactivity. Threshold is configurable, not automatic eligibility.</p>
              </section>
            )}

            {tab === 'Retirement plan' && (
              <section className="crcl-section">
                {linkedPlans.length === 0 ? (
                  <div className="crcl-empty">
                    <h3>No retirement plan yet</h3>
                    <p>Propose an immutable plan with exact resource IDs after owner review.</p>
                    {canManage && (
                      <Link className="btn btn-primary" href={scopeHref(`/cleanup/new?candidate_id=${candidate.id}`, projectId, environment)}>
                        Propose retirement
                      </Link>
                    )}
                  </div>
                ) : (
                  <div className="crcl-table-wrap">
                    <table className="crcl-table">
                      <thead>
                        <tr>
                          <th>Plan</th>
                          <th>Status</th>
                          <th>Savings</th>
                          <th>Updated</th>
                        </tr>
                      </thead>
                      <tbody>
                        {linkedPlans.map((plan) => (
                          <tr key={plan.id}>
                            <td>
                              <Link href={scopeHref(`/cleanup/plan/${plan.id}`, projectId, environment)}>{plan.title}</Link>
                            </td>
                            <td><Badge tone={planStatusTone(plan.status)}>{plan.status}</Badge></td>
                            <td>{plan.savings_state}</td>
                            <td>{new Date(plan.updated_at).toLocaleString()}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            )}

            {tab === 'Audit' && (
              <section className="crcl-section">
                <h3>Ownership decisions</h3>
                {(candidate.decisions || []).length === 0 ? (
                  <p className="crcl-muted">No ownership decisions recorded yet.</p>
                ) : (
                  <ul className="crcl-audit">
                    {candidate.decisions!.map((item) => (
                      <li key={item.id}>
                        <strong>{item.decision}</strong> — {item.reason || 'No reason'}
                        <div className="crcl-muted">{new Date(item.created_at).toLocaleString()}</div>
                      </li>
                    ))}
                  </ul>
                )}
                <h3>Activity</h3>
                {activity.length === 0 ? (
                  <p className="crcl-muted">No activity events yet.</p>
                ) : (
                  <ul className="crcl-audit">
                    {activity.map((item) => (
                      <li key={item.id}>
                        <strong>{item.action}</strong> — {item.summary || '—'}
                        <div className="crcl-muted">{new Date(item.created_at).toLocaleString()}</div>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            )}
          </>
        )}
      </div>
    </DevOpsLayout>
  );
}
