import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  CleanupAccountOption,
  CleanupCandidate,
  CleanupCharts,
  CleanupRetirementPlan,
  CleanupRun,
  CleanupSchedule,
  CleanupSummary,
  canManageCleanup,
  depLabel,
  depTone,
  formatCleanupCost,
  isConcreteCleanupEnvironment,
  reviewStateLabel,
  reviewStateTone,
  scopeHref,
} from '../../lib/cleanup';

const TOKEN_KEY = 'devops_token';

function Badge({ tone, children }: { tone: string; children: ReactNode }) {
  return <span className={`crcl-badge crcl-badge--${tone}`}>{children}</span>;
}

export default function CleanupLandingPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope, updateScope } = useWorkspaceScope();
  const [summary, setSummary] = useState<CleanupSummary>({
    awaiting_review: 0,
    blocked_evidence: 0,
    approved_plans: 0,
    verified_savings: 0,
    potential_monthly: 0,
    currency: 'USD',
    inventory_coverage: 'missing',
    inventory_note: '',
    accounts_available: 0,
    accounts_healthy: 0,
    runs_completed: 0,
    period_hours: 24,
  });
  const [candidates, setCandidates] = useState<CleanupCandidate[]>([]);
  const [plans, setPlans] = useState<CleanupRetirementPlan[]>([]);
  const [runs, setRuns] = useState<CleanupRun[]>([]);
  const [accounts, setAccounts] = useState<CleanupAccountOption[]>([]);
  const [charts, setCharts] = useState<CleanupCharts>({ by_type: [], trend: [], funnel: [] });
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [canManage, setCanManage] = useState(false);
  const [executionDisabled, setExecutionDisabled] = useState(true);
  const [runStatusFilter, setRunStatusFilter] = useState('all');
  const [selectedIds, setSelectedIds] = useState<number[]>([]);
  const [bulkOwner, setBulkOwner] = useState('');
  const [schedule, setSchedule] = useState<CleanupSchedule | null>(null);
  const [scheduleEnabled, setScheduleEnabled] = useState(false);

  const queryProjectId = typeof router.query.project_id === 'string' ? router.query.project_id : '';
  const queryEnvironment = typeof router.query.environment === 'string' ? router.query.environment : '';
  const projectId = scope.projectId || queryProjectId;
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : isConcreteCleanupEnvironment(queryEnvironment)
      ? queryEnvironment
      : '';

  useEffect(() => {
    setCanManage(canManageCleanup());
  }, []);

  useEffect(() => {
    if (!router.isReady) return;
    const next: { projectId?: string; environment?: string } = {};
    if (queryProjectId && queryProjectId !== scope.projectId) next.projectId = queryProjectId;
    if (isConcreteCleanupEnvironment(queryEnvironment) && queryEnvironment !== scope.environment) {
      next.environment = queryEnvironment;
    }
    if (Object.keys(next).length) updateScope(next);
  }, [queryEnvironment, queryProjectId, router.isReady, scope.environment, scope.projectId, updateScope]);

  const load = useCallback(async () => {
    if (!apiUrl || !projectId) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError('');
    try {
      const params = new URLSearchParams({ project_id: String(projectId) });
      if (environment) params.set('environment', environment);
      const headers = { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` };
      const response = await fetch(`${apiUrl}/api/cleanup?${params}`, { headers });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Cleanup workspace could not be loaded.');
      setSummary(data.summary || summary);
      setCandidates(Array.isArray(data.candidates) ? data.candidates : []);
      setPlans(Array.isArray(data.plans) ? data.plans : []);
      setRuns(Array.isArray(data.runs) ? data.runs : []);
      setAccounts(Array.isArray(data.accounts) ? data.accounts : []);
      setCharts(data.charts || { by_type: [], trend: [], funnel: [] });
      setNote(data.note || '');
      setExecutionDisabled(data.execution_disabled !== false);
      const schedRes = await fetch(`${apiUrl}/api/cleanup/schedules?${params}`, { headers });
      const schedData = await schedRes.json().catch(() => ({}));
      if (schedRes.ok && schedData.schedule) {
        setSchedule(schedData.schedule);
        setScheduleEnabled(Boolean(schedData.schedule.enabled));
      } else {
        setSchedule(null);
        setScheduleEnabled(false);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Cleanup workspace could not be loaded.');
    } finally {
      setLoading(false);
    }
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    load();
  }, [load]);

  const toggleSelected = (id: number) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const bulkDecision = async (decision: 'assign' | 'investigate') => {
    if (!apiUrl || !projectId || selectedIds.length === 0) return;
    if (decision === 'assign' && !bulkOwner.trim()) {
      setError('Owner name is required for bulk assign.');
      return;
    }
    setBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/candidates/bulk-decision`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          candidate_ids: selectedIds,
          decision,
          owner_name: bulkOwner,
          reason: decision === 'assign' ? 'Bulk owner assignment' : 'Bulk investigate request',
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Bulk update failed.');
      setSelectedIds([]);
      setNote(`Updated ${data.updated || 0} candidate(s).`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Bulk update failed.');
    } finally {
      setBusy(false);
    }
  };

  const saveSchedule = async () => {
    if (!apiUrl || !projectId) return;
    setBusy(true);
    setError('');
    try {
      const accountIds = (accounts || []).map((a) => a.id).slice(0, 5);
      const regions = Array.from(new Set((accounts || []).flatMap((a) => a.regions || []))).slice(0, 8);
      const response = await fetch(`${apiUrl}/api/cleanup/schedules`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          enabled: scheduleEnabled,
          cloud_account_ids: schedule?.cloud_account_ids?.length ? schedule.cloud_account_ids : accountIds,
          regions: schedule?.regions?.length ? schedule.regions : regions,
          rules: schedule?.rules?.length ? schedule.rules : ['unattached_volume', 'unassociated_static_address'],
          evidence_window_days: schedule?.evidence_window_days || 14,
          cron_note: 'daily',
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Schedule could not be saved.');
      setSchedule(data.schedule || null);
      setNote(scheduleEnabled ? 'Daily discovery schedule enabled (requires CLEANUP_AUTO_SCHEDULE_ENABLED on API).' : 'Discovery schedule disabled.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Schedule could not be saved.');
    } finally {
      setBusy(false);
    }
  };

  const seedFixtures = async () => {
    if (!apiUrl || !projectId) return;
    setBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/seed-fixtures`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ project_id: Number(projectId), environment }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Fixtures could not be seeded.');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Fixtures could not be seeded.');
    } finally {
      setBusy(false);
    }
  };

  const maxType = Math.max(1, ...(charts.by_type || []).map((x) => x.count));
  const maxTrend = Math.max(1, ...(charts.trend || []).flatMap((x) => [x.detected, x.kept, x.proposed]));
  const maxFunnel = Math.max(1, ...(charts.funnel || []).map((x) => x.count));

  return (
    <DevOpsLayout>
      <Head>
        <title>Cleanup — Resource lifecycle</title>
      </Head>
      <div className="crcl-page">
        <header className="crcl-header">
          <div>
            <p className="crcl-eyebrow">Infrastructure</p>
            <h1>Cleanup</h1>
            <p className="crcl-subtitle">
              Discover potentially unused resources from onboarded cloud accounts, review ownership and dependencies, and track retirement plans.
              Suggestions only — no automatic deletion.
            </p>
          </div>
          <div className="crcl-header-actions">
            {canManage && (
              <>
                <Link className="btn btn-secondary" href={scopeHref('/cleanup/new', projectId, environment)}>
                  Propose retirement
                </Link>
                <Link className="btn btn-primary" href={scopeHref('/cleanup/runs/new', projectId, environment)}>
                  Run cleanup scan
                </Link>
              </>
            )}
          </div>
        </header>

        {!projectId && (
          <div className="crcl-notice crcl-notice--warning" role="status">
            Select a concrete project in the workspace header before reviewing cleanup candidates.
          </div>
        )}

        {projectId && summary.inventory_coverage === 'no_accounts' && (
          <div className="crcl-empty">
            <h3>Connect a cloud account</h3>
            <p>{summary.inventory_note}</p>
            <Link className="btn btn-primary" href="/cloud-accounts">Open cloud accounts</Link>
          </div>
        )}

        {projectId && summary.inventory_coverage !== 'no_accounts' && (
          <div className={`crcl-notice ${summary.inventory_coverage === 'complete' ? 'crcl-notice--info' : 'crcl-notice--warning'}`} role="status">
            Coverage: <strong>{summary.inventory_coverage}</strong>
            {' · '}
            {summary.accounts_healthy}/{summary.accounts_available} healthy accounts
            {' · '}
            {summary.runs_completed} completed scan(s)
            {summary.inventory_note ? ` — ${summary.inventory_note}` : ''}
          </div>
        )}

        {executionDisabled && (
          <div className="crcl-notice crcl-notice--info" role="status">
            Cloud execution is gated. Review and plans work now; live delete needs CLEANUP_EXECUTION_ENABLED (+ LIVE flags).
          </div>
        )}

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}
        {note && <p className="crcl-helper">{note}</p>}

        <section className="crcl-cards">
          <article className="crcl-card">
            <p className="crcl-card-label">Awaiting review</p>
            <p className="crcl-card-value">{summary.awaiting_review}</p>
          </article>
          <article className="crcl-card">
            <p className="crcl-card-label">Blocked / incomplete evidence</p>
            <p className="crcl-card-value">{summary.blocked_evidence}</p>
          </article>
          <article className="crcl-card">
            <p className="crcl-card-label">Approved retirement plans</p>
            <p className="crcl-card-value">{summary.approved_plans}</p>
          </article>
          <article className="crcl-card">
            <p className="crcl-card-label">Verified savings</p>
            <p className="crcl-card-value">{summary.verified_savings}</p>
          </article>
        </section>
        <p className="crcl-helper">
          Potential estimated savings (not bill-verified): {formatCleanupCost(summary.potential_monthly, summary.currency)}
        </p>

        <section className="crcl-charts">
          <article className="crcl-chart-card">
            <h3>Candidates by type</h3>
            {(charts.by_type || []).length === 0 ? (
              <p className="crcl-muted">No candidate data yet.</p>
            ) : (
              <ul className="crcl-bar-list">
                {charts.by_type.map((item) => (
                  <li key={item.name}>
                    <div className="crcl-bar-meta"><span>{item.name}</span><strong>{item.count}</strong></div>
                    <div className="crcl-bar-track"><span style={{ width: `${(item.count / maxType) * 100}%` }} /></div>
                  </li>
                ))}
              </ul>
            )}
          </article>
          <article className="crcl-chart-card">
            <h3>14-day review trend</h3>
            {(charts.trend || []).length === 0 ? (
              <p className="crcl-muted">No trend yet.</p>
            ) : (
              <div className="crcl-trend">
                {charts.trend.map((point) => (
                  <div key={point.day} className="crcl-trend-col" title={`${point.day}: ${point.detected} open / ${point.kept} kept / ${point.proposed} proposed`}>
                    <div className="crcl-trend-stack">
                      <span className="is-detected" style={{ height: `${(point.detected / maxTrend) * 100}%` }} />
                      <span className="is-kept" style={{ height: `${(point.kept / maxTrend) * 100}%` }} />
                      <span className="is-proposed" style={{ height: `${(point.proposed / maxTrend) * 100}%` }} />
                    </div>
                    <small>{point.day.slice(5)}</small>
                  </div>
                ))}
              </div>
            )}
            <p className="crcl-helper">Blue open · slate kept · purple proposed</p>
          </article>
          <article className="crcl-chart-card">
            <h3>Savings funnel</h3>
            {(charts.funnel || []).length === 0 ? (
              <p className="crcl-muted">No funnel data yet.</p>
            ) : (
              <ul className="crcl-bar-list">
                {charts.funnel.map((item) => (
                  <li key={item.name}>
                    <div className="crcl-bar-meta"><span>{item.name}</span><strong>{item.count}</strong></div>
                    <div className="crcl-bar-track"><span className="is-funnel" style={{ width: `${(item.count / maxFunnel) * 100}%` }} /></div>
                  </li>
                ))}
              </ul>
            )}
            <p className="crcl-helper">Verified savings fill after plan verify-savings — separate from deletion.</p>
          </article>
        </section>

        <section className="crcl-section">
          <div className="crcl-section-head">
            <h2>Recent scans</h2>
            <div className="crcl-header-actions">
              <label className="crcl-inline-filter">
                <span className="crcl-muted">Status</span>
                <select value={runStatusFilter} onChange={(e) => setRunStatusFilter(e.target.value)}>
                  <option value="all">All</option>
                  <option value="completed">Completed</option>
                  <option value="partial">Partial</option>
                  <option value="failed">Failed</option>
                  <option value="running">Running</option>
                </select>
              </label>
              {canManage && (
                <Link className="btn btn-secondary btn-sm" href={scopeHref('/cleanup/runs/new', projectId, environment)}>
                  New scan
                </Link>
              )}
            </div>
          </div>
          {loading ? (
            <p className="crcl-muted">Loading</p>
          ) : runs.length === 0 ? (
            <div className="crcl-empty">
              <h3>No scans yet</h3>
              <p>Start a manual cleanup scan against onboarded cloud accounts to produce candidates.</p>
            </div>
          ) : (
            <div className="crcl-table-wrap">
              <table className="crcl-table">
                <thead>
                  <tr>
                    <th>Run</th>
                    <th>Status</th>
                    <th>Accounts</th>
                    <th>Candidates</th>
                    <th>When</th>
                  </tr>
                </thead>
                <tbody>
                  {runs
                    .filter((run) => runStatusFilter === 'all' || run.status === runStatusFilter)
                    .map((run) => (
                    <tr key={run.id}>
                      <td><Link href={scopeHref(`/cleanup/runs/${run.id}`, projectId, environment)}>#{run.id}</Link></td>
                      <td>{run.status}</td>
                      <td>{run.accounts_scanned} scanned · {run.accounts_skipped} skipped</td>
                      <td>{run.candidates_created}</td>
                      <td>{new Date(run.created_at).toLocaleString()}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>

        <section className="crcl-section">
          <div className="crcl-section-head">
            <h2>Candidates</h2>
          </div>
          {canManage && candidates.length > 0 && (
            <div className="crcl-form crcl-bulk-bar">
              <label>
                <span className="crcl-label-text">Bulk owner</span>
                <input value={bulkOwner} onChange={(e) => setBulkOwner(e.target.value)} placeholder="team or person" />
              </label>
              <button type="button" className="btn btn-secondary" disabled={busy || selectedIds.length === 0} onClick={() => void bulkDecision('assign')}>
                Assign selected
              </button>
              <button type="button" className="btn btn-secondary" disabled={busy || selectedIds.length === 0} onClick={() => void bulkDecision('investigate')}>
                Request investigate
              </button>
              <span className="crcl-muted">{selectedIds.length} selected</span>
            </div>
          )}
          {loading ? (
            <p className="crcl-muted">Loading</p>
          ) : candidates.length === 0 ? (
            <div className="crcl-empty">
              <h3>No candidates</h3>
              <p>
                {summary.inventory_coverage === 'missing' || summary.runs_completed === 0
                  ? 'Run a cleanup scan after cloud accounts are connected.'
                  : 'No potentially unused volumes or static addresses matched current rules for this scope.'}
              </p>
              {canManage && (
                <button type="button" className="btn btn-secondary" disabled={busy || !projectId} onClick={seedFixtures}>
                  {busy ? 'Seeding…' : 'Seed non-prod fixtures'}
                </button>
              )}
            </div>
          ) : (
            <div className="crcl-table-wrap">
              <table className="crcl-table">
                <thead>
                  <tr>
                    <th />
                    <th>Resource</th>
                    <th>Type</th>
                    <th>Account / region</th>
                    <th>Reason</th>
                    <th>Dependencies</th>
                    <th>Est. cost</th>
                    <th>State</th>
                  </tr>
                </thead>
                <tbody>
                  {candidates.map((item) => (
                    <tr key={item.id}>
                      <td>
                        <input
                          type="checkbox"
                          checked={selectedIds.includes(item.id)}
                          onChange={() => toggleSelected(item.id)}
                          aria-label={`Select ${item.resource_id}`}
                        />
                      </td>
                      <td>
                        <Link href={scopeHref(`/cleanup/${item.id}`, projectId, environment)}>
                          <span className="crcl-mono">{item.display_name || item.resource_id}</span>
                        </Link>
                        <div className="crcl-muted">{item.resource_id}</div>
                      </td>
                      <td>{item.resource_type}</td>
                      <td>{item.account_id || '—'} · {item.region || '—'}</td>
                      <td>{item.reason}</td>
                      <td><Badge tone={depTone(item.dependency_coverage)}>{depLabel(item.dependency_coverage)}</Badge></td>
                      <td>{formatCleanupCost(item.estimated_cost_monthly, item.cost_currency, item.cost_confidence)}</td>
                      <td><Badge tone={reviewStateTone(item.review_state)}>{reviewStateLabel(item.review_state)}</Badge></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>

        {canManage && projectId && summary.inventory_coverage !== 'no_accounts' && (
          <section className="crcl-section crcl-form">
            <h2>Discovery schedule</h2>
            <p className="crcl-helper">
              Optional daily re-scan of onboarded accounts. Worker honor requires CLEANUP_AUTO_SCHEDULE_ENABLED on the API.
              {schedule?.last_run_at ? ` Last run ${new Date(schedule.last_run_at).toLocaleString()}.` : ''}
            </p>
            <label className="crcl-check">
              <input type="checkbox" checked={scheduleEnabled} onChange={(e) => setScheduleEnabled(e.target.checked)} />
              Enable daily discovery for this project scope
            </label>
            <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => void saveSchedule()}>
              {busy ? 'Saving…' : 'Save schedule'}
            </button>
          </section>
        )}

        <section className="crcl-section">
          <h2>Onboarded accounts in scope</h2>
          {accounts.length === 0 ? (
            <p className="crcl-muted">No accounts listed for this project.</p>
          ) : (
            <div className="crcl-table-wrap">
              <table className="crcl-table">
                <thead>
                  <tr>
                    <th>Account</th>
                    <th>Provider</th>
                    <th>Status</th>
                    <th>Regions available</th>
                  </tr>
                </thead>
                <tbody>
                  {accounts.map((acct) => (
                    <tr key={acct.id}>
                      <td>
                        <div>{acct.display_name || acct.account_id}</div>
                        <div className="crcl-mono crcl-muted">{acct.account_id}</div>
                      </td>
                      <td>{acct.provider}</td>
                      <td>{acct.status}</td>
                      <td>{(acct.regions || []).join(', ') || '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>

        <section className="crcl-section">
          <h2>Retirement plans</h2>
          {plans.length === 0 ? (
            <p className="crcl-muted">No retirement plans yet.</p>
          ) : (
            <div className="crcl-table-wrap">
              <table className="crcl-table">
                <thead>
                  <tr>
                    <th>Title</th>
                    <th>Status</th>
                    <th>Targets</th>
                    <th>Est. monthly</th>
                    <th>Savings</th>
                  </tr>
                </thead>
                <tbody>
                  {plans.map((plan) => (
                    <tr key={plan.id}>
                      <td>
                        <Link href={scopeHref(`/cleanup/plan/${plan.id}`, projectId, environment)}>{plan.title}</Link>
                      </td>
                      <td>{plan.status}</td>
                      <td>{(plan.candidate_ids || []).length}</td>
                      <td>{formatCleanupCost(plan.estimated_monthly, plan.cost_currency)}</td>
                      <td>{plan.savings_state}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
    </DevOpsLayout>
  );
}
