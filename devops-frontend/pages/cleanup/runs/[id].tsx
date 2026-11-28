import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import DevOpsLayout from '../../../components/DevOpsLayout';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  CleanupCandidate,
  CleanupRun,
  cleanupRuleLabel,
  formatCleanupCost,
  isConcreteCleanupEnvironment,
  resourceTypeLabel,
  reviewStateLabel,
  runStatusLabel,
  scopeHref,
} from '../../../lib/cleanup';

const TOKEN_KEY = 'devops_token';

export default function CleanupRunDetailPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const id = typeof router.query.id === 'string' ? Number(router.query.id) : 0;
  const [run, setRun] = useState<CleanupRun | null>(null);
  const [candidates, setCandidates] = useState<CleanupCandidate[]>([]);
  const [error, setError] = useState('');

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = isConcreteCleanupEnvironment(scope.environment)
    ? scope.environment
    : typeof router.query.environment === 'string'
      ? router.query.environment
      : '';

  const load = useCallback(async () => {
    if (!apiUrl || !id) return;
    const response = await fetch(`${apiUrl}/api/cleanup/runs/${id}`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data.error || 'Run could not be loaded.');
    setRun(data.run || null);
    setCandidates(Array.isArray(data.candidates) ? data.candidates : []);
  }, [apiUrl, id]);

  useEffect(() => {
    load().catch((err) => setError(err instanceof Error ? err.message : 'Run could not be loaded.'));
  }, [load]);

  return (
    <DevOpsLayout>
      <Head><title>Cleanup run #{id} — Cleanup</title></Head>
      <div className="crcl-page">
        <header className="crcl-header">
          <div>
            <p className="crcl-eyebrow"><Link href={scopeHref('/cleanup', projectId, environment)}>Cleanup</Link></p>
            <h1>Cleanup run #{id}</h1>
            <p className="crcl-subtitle">Manual discovery only — suggestions for review, not deletions.</p>
          </div>
          <div className="crcl-header-actions">
            <Link className="btn btn-secondary crcl-btn-secondary" href={scopeHref('/cleanup', projectId, environment)}>Back</Link>
          </div>
        </header>

        {error && <div className="crcl-notice crcl-notice--critical" role="alert">{error}</div>}

        {run && (
          <>
            <section className="crcl-section">
              <dl className="crcl-review">
                <div><dt>Status</dt><dd>{runStatusLabel(run.status)}</dd></div>
                <div><dt>Evidence window</dt><dd>{run.evidence_window_days} days</dd></div>
                <div><dt>Accounts</dt><dd>{run.accounts_scanned} scanned · {run.accounts_skipped} skipped</dd></div>
                <div><dt>Candidates</dt><dd>{run.candidates_created}</dd></div>
                <div><dt>Regions</dt><dd>{(run.regions || []).join(', ') || '—'}</dd></div>
                <div><dt>Rules</dt><dd>{(run.rules || []).map(cleanupRuleLabel).join(', ') || '—'}</dd></div>
                <div><dt>Started</dt><dd>{run.started_at ? new Date(run.started_at).toLocaleString() : '—'}</dd></div>
                <div><dt>Finished</dt><dd>{run.finished_at ? new Date(run.finished_at).toLocaleString() : '—'}</dd></div>
              </dl>
              <p>{run.note}</p>
            </section>

            <section className="crcl-section">
              <h2>Account / region coverage</h2>
              <div className="crcl-table-wrap">
                <table className="crcl-table">
                  <thead>
                    <tr>
                      <th>Account</th>
                      <th>Region</th>
                      <th>Inventory rows</th>
                      <th>Complete</th>
                      <th>Candidates</th>
                      <th>Error</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(run.account_results || []).map((row) => (
                      <tr key={row.id}>
                        <td>
                          <div>{row.account_label}</div>
                          <div className="crcl-mono crcl-muted">{row.provider} · {row.account_ref}</div>
                        </td>
                        <td className="crcl-region">{row.region || '—'}</td>
                        <td>{row.resource_count}</td>
                        <td>{row.complete ? 'Yes' : 'No'}</td>
                        <td>{row.candidates}</td>
                        <td>{row.error || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>

            <section className="crcl-section">
              <h2>Candidates from this run</h2>
              {candidates.length === 0 ? (
                <p className="crcl-muted">No candidates were produced by this scan.</p>
              ) : (
                <div className="crcl-table-wrap">
                  <table className="crcl-table">
                    <thead>
                      <tr>
                        <th>Resource</th>
                        <th>Type</th>
                        <th>Region</th>
                        <th>Est. cost</th>
                        <th>State</th>
                      </tr>
                    </thead>
                    <tbody>
                      {candidates.map((item) => (
                        <tr key={item.id}>
                          <td>
                            <Link href={scopeHref(`/cleanup/${item.id}`, projectId, environment || run.environment)}>
                              <span className="crcl-mono">{item.display_name || item.resource_id}</span>
                            </Link>
                          </td>
                          <td>{resourceTypeLabel(item.resource_type)}</td>
                          <td className="crcl-region">{item.region || '—'}</td>
                          <td>{formatCleanupCost(item.estimated_cost_monthly, item.cost_currency, item.cost_confidence)}</td>
                          <td>{reviewStateLabel(item.review_state)}</td>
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
