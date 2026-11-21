import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  CleanupCandidate,
  CleanupRetirementPlan,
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
    period_hours: 24,
  });
  const [candidates, setCandidates] = useState<CleanupCandidate[]>([]);
  const [plans, setPlans] = useState<CleanupRetirementPlan[]>([]);
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [canManage, setCanManage] = useState(false);
  const [executionDisabled, setExecutionDisabled] = useState(true);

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
      setNote(data.note || '');
      setExecutionDisabled(data.execution_disabled !== false);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Cleanup workspace could not be loaded.');
    } finally {
      setLoading(false);
    }
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    load();
  }, [load]);

  const runScan = async () => {
    if (!apiUrl || !projectId) return;
    setBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/cleanup/scan`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ project_id: Number(projectId), environment }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Discovery scan failed.');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Discovery scan failed.');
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
              Identify potentially unused resources, verify dependencies and ownership, and track reviewed retirement safely.
              MVP is discovery and owner review only — no automatic deletion.
            </p>
          </div>
          <div className="crcl-header-actions">
            {canManage && (
              <>
                <button type="button" className="btn btn-secondary" disabled={busy || !projectId} onClick={runScan}>
                  {busy ? 'Working…' : 'Run discovery scan'}
                </button>
                <Link className="btn btn-primary" href={scopeHref('/cleanup/new', projectId, environment)}>
                  Propose retirement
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

        {summary.inventory_coverage !== 'complete' && projectId && (
          <div className="crcl-notice crcl-notice--warning" role="status">
            Inventory coverage: <strong>{summary.inventory_coverage}</strong>
            {summary.inventory_note ? ` — ${summary.inventory_note}` : ''}
            {' '}Accounts are never silently excluded; incomplete scans cannot prove continuous inactivity.
          </div>
        )}

        {executionDisabled && (
          <div className="crcl-notice crcl-notice--info" role="status">
            Execution endpoint is disabled. Deletion and verified savings are separate later phases.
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
            <p className="crcl-card-label">Potential savings</p>
            <p className="crcl-card-value">{formatCleanupCost(summary.potential_monthly, summary.currency)}</p>
            <p className="crcl-helper">Estimated only — not verified bill impact.</p>
          </article>
        </section>

        <section className="crcl-section">
          <div className="crcl-section-head">
            <h2>Candidates</h2>
            {canManage && candidates.length === 0 && (
              <button type="button" className="btn btn-secondary btn-sm" disabled={busy || !projectId} onClick={seedFixtures}>
                Seed fixtures
              </button>
            )}
          </div>
          {loading ? (
            <p className="crcl-muted">Loading</p>
          ) : candidates.length === 0 ? (
            <div className="crcl-empty">
              <h3>No candidates</h3>
              <p>
                {summary.inventory_coverage === 'missing'
                  ? 'Inventory not connected or no scan yet. Run discovery after cloud inventory is available.'
                  : 'No potentially unused volumes or static addresses matched current rules for this scope.'}
              </p>
            </div>
          ) : (
            <div className="crcl-table-wrap">
              <table className="crcl-table">
                <thead>
                  <tr>
                    <th>Resource</th>
                    <th>Type</th>
                    <th>Account / region</th>
                    <th>Reason</th>
                    <th>Evidence</th>
                    <th>Dependencies</th>
                    <th>Est. cost</th>
                    <th>State</th>
                  </tr>
                </thead>
                <tbody>
                  {candidates.map((item) => (
                    <tr key={item.id}>
                      <td>
                        <Link href={scopeHref(`/cleanup/${item.id}`, projectId, environment)}>
                          <span className="crcl-mono">{item.display_name || item.resource_id}</span>
                        </Link>
                        <div className="crcl-muted">{item.resource_id}</div>
                      </td>
                      <td>{item.resource_type}</td>
                      <td>{item.account_id || '—'} · {item.region || '—'}</td>
                      <td>{item.reason}</td>
                      <td>{item.evidence_window_days}d{item.evidence_complete ? '' : ' · incomplete'}</td>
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

        <section className="crcl-section">
          <h2>Retirement plans</h2>
          {plans.length === 0 ? (
            <p className="crcl-muted">No retirement plans yet. Owner review must propose retirement before a plan is created.</p>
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
