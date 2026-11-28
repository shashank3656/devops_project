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
  canProposeCleanupRetirement,
  candidateSubtitle,
  depLabel,
  depTone,
  formatCleanupCost,
  isConcreteCleanupEnvironment,
  CleanupRetirementReadiness,
  activityActionLabel,
  cleanupRuleLabel,
  decisionLabel,
  planStatusLabel,
  planStatusTone,
  reviewStateLabel,
  reviewStateTone,
  isCleanupFixture,
  resourceTypeLabel,
  savingsStateLabel,
  scopeHref,
  sourceLabel,
} from '../../lib/cleanup';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';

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
  const [readiness, setReadiness] = useState<CleanupRetirementReadiness | null>(null);
  const [tab, setTab] = useState<'Overview' | 'Dependencies' | 'Activity evidence' | 'Retirement plan' | 'Audit'>('Overview');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [canManage, setCanManage] = useState(false);
  const [decision, setDecision] = useState('investigate');
  const [reason, setReason] = useState('');
  const [ownerName, setOwnerName] = useState('');
  const [reviewDays, setReviewDays] = useState('30');
  const [iacConfirm, setIacConfirm] = useState(false);
  const [activityConfirm, setActivityConfirm] = useState(false);
  const [irreversibleConfirm, setIrreversibleConfirm] = useState(false);
  const [ownerSuggestions, setOwnerSuggestions] = useState<string[]>([]);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : typeof router.query.environment === 'string'
      ? router.query.environment
      : '';

  useUnsavedChanges(
    Boolean(reason.trim() || ownerName.trim() || iacConfirm || activityConfirm || irreversibleConfirm || decision !== 'investigate'),
  );

  useEffect(() => {
    setCanManage(canManageCleanup());
  }, []);

  const load = useCallback(async () => {
    if (!apiUrl || !id) return;
    setError('');
    try {
      const headers = { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` };
      const response = await fetch(`${apiUrl}/api/cleanup/candidates/${id}`, { headers });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Candidate could not be loaded.');
      setCandidate(data.candidate || null);
      setActivity(Array.isArray(data.activity) ? data.activity : []);
      setLinkedPlans(Array.isArray(data.linked_plans) ? data.linked_plans : []);
      setReadiness(data.retirement_readiness || null);
      if (data.candidate?.owner_name) setOwnerName(data.candidate.owner_name);
      if (projectId) {
        const params = new URLSearchParams({ project_id: String(projectId) });
        if (environment) params.set('environment', environment);
        const listRes = await fetch(`${apiUrl}/api/cleanup/candidates?${params}`, { headers });
        const listData = await listRes.json().catch(() => ({}));
        if (listRes.ok && Array.isArray(listData.candidates)) {
          setOwnerSuggestions(Array.from(new Set(
            (listData.candidates as CleanupCandidate[]).map((c) => c.owner_name).filter(Boolean),
          )));
        }
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Candidate could not be loaded.');
    }
  }, [apiUrl, environment, id, projectId]);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    if (!candidate) return;
    if ((isCleanupFixture(candidate) || candidate.is_fixture) && decision === 'retire') {
      setDecision('investigate');
    }
  }, [candidate, decision]);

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
          expected_updated_at: candidate?.updated_at || undefined,
          safety_confirmations:
            decision === 'retire'
              ? [
                  ...(iacConfirm ? ['iac_unmanaged'] : []),
                  ...(activityConfirm ? ['activity_reviewed'] : []),
                  ...(irreversibleConfirm ? ['irreversible_effect'] : []),
                ]
              : [],
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) {
        if (response.status === 409) {
          await load();
        }
        throw new Error(data.error || 'Decision failed.');
      }
      setCandidate(data.candidate || null);
      if (data.retirement_readiness) setReadiness(data.retirement_readiness);
      setReason('');
      setIacConfirm(false);
      setActivityConfirm(false);
      setIrreversibleConfirm(false);
      setDecision('investigate');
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
            <p className="crcl-subtitle">{candidate ? candidateSubtitle(candidate) : ''}</p>
          </div>
          <div className="crcl-header-actions">
            {candidate && (
              <Badge tone={reviewStateTone(candidate.review_state)}>{reviewStateLabel(candidate.review_state)}</Badge>
            )}
            {candidate && (isCleanupFixture(candidate) || candidate.is_fixture) && (
              <Badge tone="warning">Sample resource</Badge>
            )}
            {candidate && !(isCleanupFixture(candidate) || candidate.is_fixture) && (
              <Badge tone={candidate.provenance === 'linked' ? 'success' : 'neutral'}>
                {candidate.provenance === 'linked' ? 'Linked scan' : 'Unlinked / legacy'}
              </Badge>
            )}
            <Link className="btn btn-secondary crcl-btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>Back</Link>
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
                {readiness && (
                  <div className="crcl-readiness">
                    <div className="crcl-section-head">
                      <h3>Retirement readiness</h3>
                      <span className="crcl-muted">{readiness.ready_count}/{readiness.total} ready</span>
                    </div>
                    <p className="crcl-helper">{readiness.summary}</p>
                    <ul className="crcl-readiness-list">
                      {(readiness.rows || []).map((row) => (
                        <li key={row.key} className={`crcl-readiness-item is-${row.status}`}>
                          <div>
                            <strong>{row.label}</strong>
                            <div className="crcl-muted">{row.detail}</div>
                          </div>
                          {row.action ? (
                            <button
                              type="button"
                              className="btn btn-secondary crcl-btn-secondary btn-sm"
                              onClick={() => {
                                if (row.key === 'owner') setDecision('assign');
                                if (row.tab) setTab(row.tab as typeof tab);
                              }}
                            >
                              {row.action}
                            </button>
                          ) : (
                            <Badge tone={row.status === 'ready' ? 'success' : row.status === 'pending' ? 'info' : 'warning'}>
                              {row.status === 'ready' ? 'Ready' : row.status === 'pending' ? 'Pending' : 'Blocked'}
                            </Badge>
                          )}
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
                <dl className="crcl-review">
                  <div><dt>Resource</dt><dd className="crcl-mono">{candidate.resource_id}</dd></div>
                  <div><dt>Type</dt><dd>{resourceTypeLabel(candidate.resource_type)}</dd></div>
                  <div>
                    <dt>Account</dt>
                    <dd className="crcl-mono">{candidate.account_id || '—'}</dd>
                  </div>
                  <div>
                    <dt>Region</dt>
                    <dd className="crcl-mono crcl-nowrap">{candidate.region || '—'}</dd>
                  </div>
                  <div>
                    <dt>Cloud account</dt>
                    <dd>
                      {candidate.cloud_account_id ? (
                        <>#{candidate.cloud_account_id} · <Link href={`/cloud-accounts/${candidate.cloud_account_id}`}>Open account</Link></>
                      ) : (isCleanupFixture(candidate) || candidate.is_fixture) ? (
                        <Badge tone="warning">Sample — not linked to an onboarded account</Badge>
                      ) : (
                        <Badge tone="neutral">Unlinked / legacy</Badge>
                      )}
                    </dd>
                  </div>
                  <div>
                    <dt>Discovery run</dt>
                    <dd>
                      {candidate.cleanup_run_id ? (
                        <Link href={scopeHref(`/cleanup/runs/${candidate.cleanup_run_id}`, projectId, environment)}>
                          Run #{candidate.cleanup_run_id}
                        </Link>
                      ) : (isCleanupFixture(candidate) || candidate.is_fixture) ? (
                        <Badge tone="warning">Sample import — no scan run</Badge>
                      ) : (
                        <Badge tone="neutral">Unlinked / legacy</Badge>
                      )}
                    </dd>
                  </div>
                  <div><dt>Owner</dt><dd>{candidate.owner_name || 'Unresolved'}</dd></div>
                  <div><dt>Rule</dt><dd>{cleanupRuleLabel(candidate.rule_id)} · v{candidate.rule_version}</dd></div>
                  <div>
                    <dt>Evidence coverage</dt>
                    <dd>
                      {candidate.evidence_window_days} days ·{' '}
                      <Badge tone={candidate.evidence_complete ? 'success' : 'warning'}>
                        {candidate.evidence_complete ? 'Complete' : 'Incomplete evidence'}
                      </Badge>
                    </dd>
                  </div>
                  <div><dt>Last checked</dt><dd>{new Date(candidate.updated_at).toLocaleString()}</dd></div>
                  <div><dt>Estimated cost</dt><dd>{formatCleanupCost(candidate.estimated_cost_monthly, candidate.cost_currency, candidate.cost_confidence)}</dd></div>
                  <div><dt>Reason</dt><dd>{candidate.reason}</dd></div>
                </dl>

                {canManage && (
                  <div className="crcl-form">
                    <h3>Owner review</h3>
                    <p className="crcl-helper">Owner silence never becomes consent. For Keep, you can set a date to review this resource again; expired exceptions return to review.</p>
                    <label>
                      <span className="crcl-label-text">Decision</span>
                      <select value={decision} onChange={(e) => setDecision(e.target.value)}>
                        <option value="investigate">Investigate</option>
                        <option value="assign">Assign owner</option>
                        <option value="keep">Keep</option>
                        {!(isCleanupFixture(candidate) || candidate.is_fixture) && (
                          <option value="retire">Propose retirement</option>
                        )}
                      </select>
                    </label>
                    {(decision === 'assign' || decision === 'retire') && (
                      <label>
                        <span className="crcl-label-text">Owner name <abbr title="required">*</abbr></span>
                        <input
                          value={ownerName}
                          onChange={(e) => setOwnerName(e.target.value)}
                          list="cleanup-detail-owner-suggestions"
                          placeholder="Search or type a known owner"
                        />
                        <datalist id="cleanup-detail-owner-suggestions">
                          {ownerSuggestions.map((name) => (
                            <option key={name} value={name} />
                          ))}
                        </datalist>
                      </label>
                    )}
                    {decision === 'keep' && (
                      <label>
                        <span className="crcl-label-text">Review again in (days)</span>
                        <input value={reviewDays} onChange={(e) => setReviewDays(e.target.value)} inputMode="numeric" />
                        <span className="crcl-helper">You can set a date to review this resource again.</span>
                      </label>
                    )}
                    <label>
                      <span className="crcl-label-text">Reason</span>
                      <textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={3} />
                    </label>
                    {decision === 'retire' && (
                      <fieldset className="crcl-ack-fieldset">
                        <legend>Safety acknowledgements <abbr title="required">*</abbr></legend>
                        <label className="crcl-check">
                          <input type="checkbox" checked={iacConfirm} onChange={(e) => setIacConfirm(e.target.checked)} />
                          IaC: not infrastructure-as-code managed, or change already applied in source of truth.
                        </label>
                        <label className="crcl-check">
                          <input type="checkbox" checked={activityConfirm} onChange={(e) => setActivityConfirm(e.target.checked)} />
                          Activity: evidence reviewed for the observation window (incomplete evidence is not a pass).
                        </label>
                        <label className="crcl-check">
                          <input type="checkbox" checked={irreversibleConfirm} onChange={(e) => setIrreversibleConfirm(e.target.checked)} />
                          Irreversible effect: proposing retirement may lead to unrecoverable delete/release after approval.
                        </label>
                      </fieldset>
                    )}
                    <button
                      type="button"
                      className="btn btn-primary"
                      disabled={
                        busy
                        || (decision === 'retire' && (isCleanupFixture(candidate) || Boolean(candidate.is_fixture) || !iacConfirm || !activityConfirm || !irreversibleConfirm || !ownerName.trim()))
                        || (decision === 'assign' && !ownerName.trim())
                      }
                      onClick={submitDecision}
                    >
                      {busy ? 'Saving…' : 'Submit decision'}
                    </button>
                    {decision === 'retire' && !(isCleanupFixture(candidate) || candidate.is_fixture) && (
                      <p className="crcl-helper">
                        After proposing retirement, create an immutable plan from{' '}
                        <Link href={scopeHref('/cleanup/new', projectId, environment, { candidate_id: candidate.id })}>Propose retirement</Link>.
                      </p>
                    )}
                    {(isCleanupFixture(candidate) || candidate.is_fixture) && (
                      <p className="crcl-helper">Sample resources stay review-only and cannot enter retirement or execution.</p>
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
                          <td>{sourceLabel(dep.source)}</td>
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
                    {(isCleanupFixture(candidate) || candidate.is_fixture) ? (
                      <>
                        <h3>Retirement unavailable</h3>
                        <p>Retirement is unavailable for sample resources. You can inspect the evidence and review history.</p>
                      </>
                    ) : canProposeCleanupRetirement(candidate.review_state) ? (
                      <>
                        <h3>No retirement plan yet</h3>
                        <p>After owner review, create an immutable plan that binds the exact resource IDs.</p>
                        {canManage && (
                          <Link className="btn btn-primary" href={scopeHref('/cleanup/new', projectId, environment, { candidate_id: candidate.id })}>
                            Propose retirement
                          </Link>
                        )}
                      </>
                    ) : (
                      <>
                        <h3>Not ready for a retirement draft</h3>
                        <p>
                          Complete owner review first (Investigate, Assign, or Propose retirement on Overview).
                          Detected-only candidates cannot enter a draft yet.
                        </p>
                      </>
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
                            <td><Badge tone={planStatusTone(plan.status)}>{planStatusLabel(plan.status)}</Badge></td>
                            <td>{savingsStateLabel(plan.savings_state)}</td>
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
                        <strong>{decisionLabel(item.decision)}</strong> — {item.reason || 'No reason'}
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
                        <strong>{activityActionLabel(item.action)}</strong> — {item.summary || '—'}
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
