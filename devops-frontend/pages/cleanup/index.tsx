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
  executionStatusLabel,
  formatCleanupCost,
  formatCleanupPotentialSavings,
  isCleanupFixture,
  isConcreteCleanupEnvironment,
  matchesCleanupCandidateFilter,
  planStatusLabel,
  provenanceLabel,
  provenanceTone,
  resourceTypeLabel,
  reviewStateLabel,
  reviewStateTone,
  runStatusLabel,
  savingsStateLabel,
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
  const [demoMode, setDemoMode] = useState(false);
  const [demoCandidates, setDemoCandidates] = useState<CleanupCandidate[]>([]);
  const [executionStatus, setExecutionStatus] = useState('Execution disabled');
  const [candidateFilter, setCandidateFilter] = useState<'all' | 'review' | 'blocked'>('all');
  const [planFilter, setPlanFilter] = useState<'all' | 'awaiting' | 'verified'>('all');
  const [decommissionOpen, setDecommissionOpen] = useState(false);
  const [decommissionResourceType, setDecommissionResourceType] = useState('preview');
  const [decommissionResourceId, setDecommissionResourceId] = useState('');
  const [decommissionDisplayName, setDecommissionDisplayName] = useState('');
  const [decommissionReason, setDecommissionReason] = useState('');
  const [decommissionBusy, setDecommissionBusy] = useState(false);

  const queryProjectId = typeof router.query.project_id === 'string' ? router.query.project_id : '';
  const queryEnvironment = typeof router.query.environment === 'string' ? router.query.environment : '';
  const wantDecommission = router.query.decommission === '1' || router.query.decommission === 'true';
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
    if (wantDecommission) setDecommissionOpen(true);
  }, [queryEnvironment, queryProjectId, router.isReady, scope.environment, scope.projectId, updateScope, wantDecommission]);

  const submitDecommission = async () => {
    if (!apiUrl || !projectId || !environment) {
      setError('Choose a project and environment before requesting decommission.');
      return;
    }
    if (!decommissionResourceId.trim() || !decommissionResourceType.trim()) {
      setError('Resource type and resource id are required.');
      return;
    }
    setDecommissionBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/decommission`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          resource_type: decommissionResourceType.trim(),
          resource_id: decommissionResourceId.trim(),
          display_name: decommissionDisplayName.trim(),
          reason: decommissionReason.trim() || 'Decommission requested from Cleanup.',
          provider: 'aws',
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Decommission could not be queued.');
      const candidateId = data?.candidate?.id;
      const stubNote = data?.gitops_pr?.note ? ` ${data.gitops_pr.note}` : '';
      setNote(`Decommission queued${candidateId ? ` as candidate #${candidateId}` : ''}.${stubNote}`);
      setDecommissionResourceId('');
      setDecommissionDisplayName('');
      setDecommissionReason('');
      await load();
      if (candidateId) {
        await router.push(scopeHref(`/cleanup/${candidateId}`, projectId, environment));
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Decommission could not be queued.');
    } finally {
      setDecommissionBusy(false);
    }
  };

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
      if (demoMode) params.set('demo', '1');
      const headers = { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` };
      const response = await fetch(`${apiUrl}/api/cleanup?${params}`, { headers });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Cleanup workspace could not be loaded.');
      setSummary(data.summary || summary);
      setCandidates(Array.isArray(data.candidates) ? data.candidates : []);
      setDemoCandidates(Array.isArray(data.demo_candidates) ? data.demo_candidates : []);
      setPlans(Array.isArray(data.plans) ? data.plans : []);
      setRuns(Array.isArray(data.runs) ? data.runs : []);
      setAccounts(Array.isArray(data.accounts) ? data.accounts : []);
      setCharts(data.charts || { by_type: [], trend: [], funnel: [] });
      setNote(data.note || '');
      setExecutionDisabled(data.execution_disabled !== false);
      setExecutionStatus(data.execution_status || executionStatusLabel(data.execution_disabled !== false, data.execution_mode));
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
  }, [apiUrl, demoMode, environment, projectId]);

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
      setNote(scheduleEnabled
        ? 'Daily discovery schedule saved. Runs only when automatic scheduling is enabled in server configuration.'
        : 'Discovery schedule disabled.');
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
      if (!response.ok) throw new Error(data.error || 'Sample resources could not be loaded.');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Sample resources could not be loaded.');
    } finally {
      setBusy(false);
    }
  };

  const maxType = Math.max(1, ...(charts.by_type || []).map((x) => x.count));
  const maxTrend = Math.max(1, ...(charts.trend || []).flatMap((x) => [x.detected, x.kept, x.proposed]));
  const maxFunnel = Math.max(1, ...(charts.funnel || []).map((x) => x.count));
  const noAccounts = summary.inventory_coverage === 'no_accounts';
  // Only completed/partial scans count — queued/failed runs are not a savings or retirement basis.
  const hasScans = (summary.runs_completed || 0) > 0;
  const hasChartData =
    (charts.by_type || []).length > 0
    || (charts.trend || []).length > 0
    || (charts.funnel || []).some((item) => item.count > 0);
  const hasSampleResources = (summary.demo_excluded || 0) > 0 || demoCandidates.length > 0;
  const potentialLabel = formatCleanupPotentialSavings(summary.potential_monthly, summary.currency, {
    hasCandidates: candidates.length > 0 || (summary.awaiting_review || 0) > 0,
    hasScans,
  });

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
            </p>
          </div>
          <div className="crcl-header-actions">
            {canManage && !noAccounts && (
              <>
                {hasScans && (
                  <Link className="btn btn-secondary crcl-btn-secondary" href={scopeHref('/cleanup/new', projectId, environment)}>
                    Propose retirement
                  </Link>
                )}
                <Link className={runs.length || loading ? 'btn btn-primary' : 'btn btn-secondary'} href={scopeHref('/cleanup/runs/new', projectId, environment)}>
                  {hasScans ? 'Run cleanup scan' : 'Run first scan'}
                </Link>
              </>
            )}
            {canManage && noAccounts && !projectId && (
              <Link className="btn btn-primary" href="/cloud-accounts">
                Connect cloud account
              </Link>
            )}
          </div>
        </header>

        {!projectId && (
          <div className="crcl-notice crcl-notice--warning" role="status">
            Select a concrete project in the workspace header before reviewing cleanup candidates.
          </div>
        )}

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}
        {note && <p className="crcl-helper">{note}</p>}

        {canManage ? (
          <section className="crcl-section">
            <div className="crcl-section-head">
              <h2>Decommission a resource</h2>
              <button type="button" className="btn btn-secondary crcl-btn-secondary btn-sm" onClick={() => setDecommissionOpen((open) => !open)}>
                {decommissionOpen ? 'Hide' : 'Open form'}
              </button>
            </div>
            {decommissionOpen ? (
              <>
                <p className="crcl-helper">
                  Queues an owner-review Cleanup candidate and returns a GitOps removal PR stub. Nothing is deleted until a plan is approved.
                </p>
                <div className="portal-form-grid">
                  <label className="label">
                    Resource type
                    <input className="input" value={decommissionResourceType} onChange={(event) => setDecommissionResourceType(event.target.value)} placeholder="preview" />
                  </label>
                  <label className="label">
                    Resource id
                    <input className="input" value={decommissionResourceId} onChange={(event) => setDecommissionResourceId(event.target.value)} placeholder="preview-pr-1842" />
                  </label>
                  <label className="label">
                    Display name
                    <input className="input" value={decommissionDisplayName} onChange={(event) => setDecommissionDisplayName(event.target.value)} placeholder="Optional" />
                  </label>
                  <label className="label">
                    Reason
                    <input className="input" value={decommissionReason} onChange={(event) => setDecommissionReason(event.target.value)} placeholder="Why this should be removed" />
                  </label>
                </div>
                <div className="crcl-header-actions" style={{ marginTop: 12 }}>
                  <button
                    type="button"
                    className="btn btn-secondary"
                    disabled={decommissionBusy || !projectId || !environment}
                    onClick={() => void submitDecommission()}
                  >
                    {decommissionBusy ? 'Queuing…' : 'Queue decommission'}
                  </button>
                </div>
              </>
            ) : null}
          </section>
        ) : null}

        {projectId && noAccounts && (
          <div className="crcl-empty crcl-empty--lead">
            <h3>Get started with Cleanup</h3>
            <ol className="crcl-first-use-steps">
              <li><strong>Connect a cloud account</strong> for this project.</li>
              <li><strong>Run the first scan</strong> to discover potentially unused resources.</li>
              <li><strong>Review candidates</strong> for ownership and evidence before any retirement draft.</li>
            </ol>
            <p>{summary.inventory_note || 'Cleanup scans require an onboarded cloud account for this project.'}</p>
            <div className="crcl-header-actions">
              {canManage && (
                <Link className="btn btn-primary" href="/cloud-accounts">Connect cloud account</Link>
              )}
              <button
                type="button"
                className="btn btn-secondary crcl-btn-secondary"
                onClick={() => setDemoMode((on) => !on)}
              >
                {demoMode ? 'Hide sample resources' : 'Show sample resources'}
              </button>
            </div>
            <p className="crcl-helper">
              Sample resources stay out of operational scorecards and cannot retire or delete cloud resources.
            </p>
          </div>
        )}

        {demoMode && (
          <section className="crcl-section crcl-demo-section">
            <div className="crcl-section-head">
              <h2>Sample resources</h2>
              <button type="button" className="btn btn-secondary crcl-btn-secondary btn-sm" onClick={() => setDemoMode(false)}>
                Hide sample resources
              </button>
            </div>
            <p className="crcl-helper">For review only — excluded from operational scorecards and blocked from retirement.</p>
            {demoCandidates.length === 0 ? (
              <div className="crcl-empty">
                <p className="crcl-muted">No sample resources in this project yet.</p>
                {canManage && !hasSampleResources && (
                  <button type="button" className="btn btn-secondary crcl-btn-secondary" disabled={busy || !projectId} onClick={seedFixtures}>
                    {busy ? 'Loading…' : 'Load sample resources'}
                  </button>
                )}
              </div>
            ) : (
              <ul className="crcl-audit">
                {demoCandidates.map((item) => (
                  <li key={item.id}>
                    <Link href={scopeHref(`/cleanup/${item.id}`, projectId, environment)}>{item.display_name || item.resource_id}</Link>
                    {' · '}{resourceTypeLabel(item.resource_type)}
                    {' · '}{reviewStateLabel(item.review_state)}
                  </li>
                ))}
              </ul>
            )}
          </section>
        )}

        {projectId && !noAccounts && (
          <>
        <div className={`crcl-notice ${summary.inventory_coverage === 'complete' ? 'crcl-notice--info' : 'crcl-notice--warning'}`} role="status">
          Coverage: <strong>{summary.inventory_coverage}</strong>
          {' · '}
          {summary.accounts_healthy}/{summary.accounts_available} healthy accounts
          {' · '}
          {summary.runs_completed} finished scan(s) (completed or partial)
          {summary.inventory_note ? ` — ${summary.inventory_note}` : ''}
        </div>

        <div className="crcl-notice crcl-notice--info" role="status">
          {executionStatus}. Sample resources never change cloud resources.
        </div>

        <div className="crcl-demo-panel">
          <label className="crcl-check crcl-demo-toggle">
            <input type="checkbox" checked={demoMode} onChange={(e) => setDemoMode(e.target.checked)} />
            Show sample resources
            {(summary.demo_excluded || 0) > 0
              ? ` (${summary.demo_excluded} excluded from scorecards)`
              : ''}
          </label>
        </div>

        <section className="crcl-cards">
          <button type="button" className="crcl-card crcl-card--button" onClick={() => setCandidateFilter('review')}>
            <p className="crcl-card-label">Awaiting review</p>
            <p className="crcl-card-value">{summary.awaiting_review}</p>
          </button>
          <button type="button" className="crcl-card crcl-card--button" onClick={() => setCandidateFilter('blocked')}>
            <p className="crcl-card-label">Blocked / incomplete evidence</p>
            <p className="crcl-card-value">{summary.blocked_evidence}</p>
          </button>
          <button type="button" className="crcl-card crcl-card--button" onClick={() => setPlanFilter('awaiting')}>
            <p className="crcl-card-label">Plans awaiting approval</p>
            <p className="crcl-card-value">{summary.plans_awaiting_approval ?? 0}</p>
          </button>
          <button type="button" className="crcl-card crcl-card--button" onClick={() => setPlanFilter('verified')}>
            <p className="crcl-card-label">Plans with verified savings</p>
            <p className="crcl-card-value">{summary.verified_savings}</p>
            <p className="crcl-helper">Count of plans — not a dollar amount</p>
          </button>
        </section>
        <p className="crcl-helper">
          Awaiting review and Blocked can overlap: the same candidate may still need owner review while evidence or dependencies are incomplete.
          Row badges show both state and evidence/dependency status.
        </p>
        <p className="crcl-helper">
          Potential estimated savings (not bill-verified): {potentialLabel}
          {summary.approved_plans ? ` · ${summary.approved_plans} approved plan(s)` : ''}
        </p>

        {hasChartData && (
        <section className="crcl-charts">
          <article className="crcl-chart-card">
            <h3>Candidates by type</h3>
            {(charts.by_type || []).length === 0 ? (
              <p className="crcl-muted">No candidate data yet.</p>
            ) : (
              <ul className="crcl-bar-list">
                {charts.by_type.map((item) => (
                  <li key={item.name}>
                    <div className="crcl-bar-meta"><span>{resourceTypeLabel(item.name)}</span><strong>{item.count}</strong></div>
                    <div className="crcl-bar-track"><span style={{ width: `${(item.count / maxType) * 100}%` }} /></div>
                  </li>
                ))}
              </ul>
            )}
          </article>
          <article className="crcl-chart-card">
            <h3>30-day review trend</h3>
            {(charts.trend || []).length === 0 ? (
              <p className="crcl-muted">No dated observations yet.</p>
            ) : (charts.trend || []).length === 1 ? (
              <p className="crcl-muted">
                Trend available after more scans. One observation on {charts.trend[0].day}: {charts.trend[0].detected} open / {charts.trend[0].kept} kept / {charts.trend[0].proposed} proposed.
              </p>
            ) : (
              <>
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
                <p className="crcl-helper">Blue open · slate kept · purple proposed. Unobserved days stay as gaps.</p>
              </>
            )}
          </article>
          <article className="crcl-chart-card">
            <h3>Retirement pipeline</h3>
            {(charts.funnel || []).every((item) => item.count === 0) ? (
              <p className="crcl-muted">No pipeline data yet.</p>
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
            <p className="crcl-helper">Counts of resources/plans. Money stays in the potential savings line above.</p>
          </article>
        </section>
        )}

        <section className="crcl-section">
          <div className="crcl-section-head">
            <h2>Recent scans</h2>
            <div className="crcl-header-actions">
              {runs.length > 0 && (
                <label className="crcl-inline-filter">
                  <span className="crcl-muted">Status</span>
                  <select value={runStatusFilter} onChange={(e) => setRunStatusFilter(e.target.value)}>
                    <option value="all">All</option>
                    <option value="completed">Completed</option>
                    <option value="partial">Partial</option>
                    <option value="failed">Failed</option>
                    <option value="queued">Queued</option>
                    <option value="running">Running</option>
                  </select>
                </label>
              )}
              {canManage && hasScans && (
                <Link className="btn btn-secondary crcl-btn-secondary btn-sm" href={scopeHref('/cleanup/runs/new', projectId, environment)}>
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
              {canManage && (
                <Link className="btn btn-primary" href={scopeHref('/cleanup/runs/new', projectId, environment)}>
                  Run first scan
                </Link>
              )}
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
                      <td>{runStatusLabel(run.status)}</td>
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
                <span className="crcl-label-text">Assign to owner or team</span>
                <input
                  value={bulkOwner}
                  onChange={(e) => setBulkOwner(e.target.value)}
                  list="cleanup-owner-suggestions"
                  placeholder="Search or type a known owner"
                  required={false}
                />
                <datalist id="cleanup-owner-suggestions">
                  {Array.from(new Set(candidates.map((c) => c.owner_name).filter(Boolean))).map((name) => (
                    <option key={name} value={name} />
                  ))}
                </datalist>
              </label>
              <button type="button" className="btn btn-secondary crcl-btn-secondary" disabled={busy || selectedIds.length === 0 || !bulkOwner.trim()} onClick={() => void bulkDecision('assign')}>
                Assign selected
              </button>
              <button type="button" className="btn btn-secondary crcl-btn-secondary" disabled={busy || selectedIds.length === 0} onClick={() => void bulkDecision('investigate')}>
                Request investigate
              </button>
              <span className="crcl-muted">{selectedIds.length} selected</span>
              {candidateFilter !== 'all' && (
                <button type="button" className="btn btn-secondary crcl-btn-secondary btn-sm" onClick={() => setCandidateFilter('all')}>
                  Clear filter
                </button>
              )}
            </div>
          )}
          {loading ? (
            <p className="crcl-muted">Loading</p>
          ) : candidates.filter((item) => matchesCleanupCandidateFilter(item, candidateFilter)).length === 0 ? (
            <div className="crcl-empty">
              <h3>No operational candidates</h3>
              <p>
                {summary.inventory_coverage === 'missing' || summary.runs_completed === 0
                  ? 'Run a cleanup scan to discover potentially unused volumes and static addresses.'
                  : 'No potentially unused volumes or static addresses matched current rules for this scope.'}
              </p>
              {canManage && !hasScans && (
                <p className="crcl-helper">
                  Use <Link href={scopeHref('/cleanup/runs/new', projectId, environment)}>Run first scan</Link> above to discover candidates.
                </p>
              )}
              {canManage && !hasSampleResources && (
                <button type="button" className="btn btn-secondary crcl-btn-secondary" disabled={busy || !projectId} onClick={() => { setDemoMode(true); void seedFixtures(); }}>
                  {busy ? 'Loading…' : 'Show sample resources'}
                </button>
              )}
            </div>
          ) : (
            <div className="crcl-table-wrap">
              <table className="crcl-table">
                <thead>
                  <tr>
                    {canManage && <th />}
                    <th>Resource</th>
                    <th>Type</th>
                    <th>Account</th>
                    <th>Region</th>
                    <th>Owner</th>
                    <th>Evidence coverage</th>
                    <th>Last checked</th>
                    <th>Provenance</th>
                    <th>Dependencies</th>
                    <th>Est. cost</th>
                    <th>State</th>
                  </tr>
                </thead>
                <tbody>
                  {candidates
                    .filter((item) => matchesCleanupCandidateFilter(item, candidateFilter))
                    .map((item) => (
                    <tr key={item.id}>
                      {canManage && (
                        <td>
                          <input
                            type="checkbox"
                            checked={selectedIds.includes(item.id)}
                            onChange={() => toggleSelected(item.id)}
                            aria-label={`Select ${item.resource_id}`}
                          />
                        </td>
                      )}
                      <td>
                        <Link href={scopeHref(`/cleanup/${item.id}`, projectId, environment)}>
                          <span className="crcl-mono">{item.display_name || item.resource_id}</span>
                        </Link>
                        <div className="crcl-muted crcl-copy-id">
                          <span className="crcl-mono">{item.resource_id}</span>
                          <button
                            type="button"
                            className="crcl-copy-btn"
                            onClick={() => void navigator.clipboard?.writeText(item.resource_id)}
                          >
                            Copy
                          </button>
                        </div>
                      </td>
                      <td>{resourceTypeLabel(item.resource_type)}</td>
                      <td className="crcl-mono">{item.account_id || '—'}</td>
                      <td className="crcl-mono crcl-nowrap">{item.region || '—'}</td>
                      <td>{item.owner_name || 'Unresolved'}</td>
                      <td>
                        <Badge tone={item.evidence_complete ? 'success' : 'warning'}>
                          {item.evidence_complete ? 'Complete' : 'Incomplete'}
                        </Badge>
                        <div className="crcl-muted">{item.evidence_window_days}d window</div>
                      </td>
                      <td>{new Date(item.updated_at).toLocaleString()}</td>
                      <td>
                        {(() => {
                          const label = provenanceLabel(item.provenance, isCleanupFixture(item) || item.is_fixture);
                          return label ? <Badge tone={provenanceTone(item.provenance, isCleanupFixture(item) || item.is_fixture)}>{label}</Badge> : '—';
                        })()}
                      </td>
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

        {canManage && (
          <section className="crcl-section crcl-form">
            <h2>Discovery schedule</h2>
            <p className="crcl-helper">
              Optional daily re-scan of onboarded accounts.
              {' '}Timezone: {schedule?.timezone || 'UTC'}.
              {schedule?.worker_enabled === false
                ? ' Automatic scheduling worker is off in server configuration.'
                : ' Automatic scheduling worker is enabled in server configuration.'}
              {schedule?.last_run_at ? ` Last run ${new Date(schedule.last_run_at).toLocaleString()}.` : ' No prior scheduled run.'}
              {schedule?.next_run_at ? ` Next eligible run about ${new Date(schedule.next_run_at).toLocaleString()} (${schedule.timezone || 'UTC'}).` : ''}
            </p>
            <label className="crcl-check">
              <input
                type="checkbox"
                checked={scheduleEnabled}
                onChange={(e) => setScheduleEnabled(e.target.checked)}
              />
              Enable daily discovery for this project scope
            </label>
            <button
              type="button"
              className="btn btn-secondary crcl-btn-secondary"
              disabled={busy}
              onClick={() => void saveSchedule()}
            >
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
          <div className="crcl-section-head">
            <h2>Retirement plans</h2>
            {planFilter !== 'all' && (
              <button type="button" className="btn btn-secondary crcl-btn-secondary btn-sm" onClick={() => setPlanFilter('all')}>
                Clear plan filter
              </button>
            )}
          </div>
          {plans.filter((plan) => {
            if (planFilter === 'awaiting') return plan.status === 'awaiting_approval';
            if (planFilter === 'verified') return plan.savings_state === 'verified';
            return true;
          }).length === 0 ? (
            <p className="crcl-muted">No retirement plans yet{planFilter !== 'all' ? ' for this filter' : ''}.</p>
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
                  {plans
                    .filter((plan) => {
                      if (planFilter === 'awaiting') return plan.status === 'awaiting_approval';
                      if (planFilter === 'verified') return plan.savings_state === 'verified';
                      return true;
                    })
                    .map((plan) => (
                    <tr key={plan.id}>
                      <td>
                        <Link href={scopeHref(`/cleanup/plan/${plan.id}`, projectId, environment)}>{plan.title}</Link>
                      </td>
                      <td>{planStatusLabel(plan.status)}</td>
                      <td>{(plan.candidate_ids || []).length}</td>
                      <td>{formatCleanupCost(plan.estimated_monthly, plan.cost_currency)}</td>
                      <td>{savingsStateLabel(plan.savings_state)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
          </>
        )}
      </div>
    </DevOpsLayout>
  );
}
