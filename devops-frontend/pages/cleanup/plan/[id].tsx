import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  CleanupRetirementPlan,
  formatCleanupCost,
  isConcreteCleanupEnvironment,
  planStatusTone,
  scopeHref,
} from '../../../lib/cleanup';

const TOKEN_KEY = 'devops_token';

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
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : typeof router.query.environment === 'string'
      ? router.query.environment
      : '';

  const load = useCallback(async () => {
    if (!apiUrl || !id) return;
    const response = await fetch(`${apiUrl}/api/cleanup/plans/${id}`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data.error || 'Plan could not be loaded.');
    setPlan(data.plan || null);
    if (data.plan?.preflight_json) {
      try {
        setPreflight(JSON.parse(data.plan.preflight_json));
      } catch {
        setPreflight(null);
      }
    }
  }, [apiUrl, id]);

  useEffect(() => {
    load().catch((err) => setError(err instanceof Error ? err.message : 'Plan could not be loaded.'));
  }, [load]);

  const runPreflight = async () => {
    if (!apiUrl || !id) return;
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
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Preflight failed.');
    } finally {
      setBusy(false);
    }
  };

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
            <p className="crcl-subtitle">Immutable target list bound by plan hash. Target changes or stale evidence invalidate the plan.</p>
          </div>
          <div className="crcl-header-actions">
            {plan && <Badge tone={planStatusTone(plan.status)}>{plan.status}</Badge>}
            <button type="button" className="btn btn-secondary" disabled={busy} onClick={runPreflight}>
              {busy ? 'Checking…' : 'Run preflight'}
            </button>
            <Link className="btn btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>Back</Link>
          </div>
        </header>

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}

        {plan && (
          <>
            <section className="crcl-section">
              <dl className="crcl-review">
                <div><dt>Plan hash</dt><dd className="crcl-mono">{plan.plan_hash}</dd></div>
                <div><dt>Environment</dt><dd>{plan.environment || '—'}</dd></div>
                <div><dt>Estimated monthly</dt><dd>{formatCleanupCost(plan.estimated_monthly, plan.cost_currency)}</dd></div>
                <div><dt>Savings state</dt><dd>{plan.savings_state} (verified savings are separate from deletion)</dd></div>
                <div><dt>Expires</dt><dd>{plan.expires_at ? new Date(plan.expires_at).toLocaleString() : '—'}</dd></div>
                <div><dt>Execution</dt><dd>{plan.execution_disabled ? 'Disabled in MVP' : 'Enabled'}</dd></div>
              </dl>
              <p>{plan.rationale}</p>
              {plan.backup_refs && <p className="crcl-muted">Backup refs: {plan.backup_refs}</p>}
              <p className="crcl-muted">Dependency evidence: {plan.dependency_evidence || '—'}</p>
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
                        <td>{c.resource_type}</td>
                        <td>{c.account_id} · {c.region}</td>
                        <td>{c.dependency_coverage}</td>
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
                  {Array.isArray(preflight.blockers) && (preflight.blockers as string[]).length > 0 && (
                    <>
                      <p><strong>Blockers</strong></p>
                      <ul>{(preflight.blockers as string[]).map((b) => <li key={b}>{b}</li>)}</ul>
                    </>
                  )}
                  {Array.isArray(preflight.warnings) && (preflight.warnings as string[]).length > 0 && (
                    <>
                      <p><strong>Warnings</strong></p>
                      <ul>{(preflight.warnings as string[]).map((b) => <li key={b}>{b}</li>)}</ul>
                    </>
                  )}
                </div>
                <button type="button" className="btn btn-danger" disabled title="Execution disabled in MVP">
                  Execute (disabled)
                </button>
              </section>
            )}
          </>
        )}
      </div>
    </DevOpsLayout>
  );
}
