import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  ConnectivityAgent,
  ConnectivityRun,
  ConnectivitySavedPair,
  ConnectivitySummary,
  canManageConnectivity,
  modeBadge,
  verdictTone,
} from '../../lib/connectivity';

const TOKEN_KEY = 'devops_token';

function Badge({ tone, children }: { tone: string; children: React.ReactNode }) {
  return <span className={`cnet-badge cnet-badge--${tone}`}>{children}</span>;
}

export default function ConnectivityLandingPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [summary, setSummary] = useState<ConnectivitySummary>({
    recent_failed_probes: 0,
    inconclusive_analyses: 0,
    active_runs: 0,
    agents_unavailable: 0,
    period_hours: 24,
  });
  const [runs, setRuns] = useState<ConnectivityRun[]>([]);
  const [agents, setAgents] = useState<ConnectivityAgent[]>([]);
  const [pairs, setPairs] = useState<ConnectivitySavedPair[]>([]);
  const [setupNeeded, setSetupNeeded] = useState(false);
  const [note, setNote] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [canManage, setCanManage] = useState(false);
  const [seeding, setSeeding] = useState(false);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = scope.environment || (typeof router.query.environment === 'string' ? router.query.environment : '');

  const load = useCallback(async () => {
    if (!apiUrl || !projectId) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError('');
    try {
      const params = new URLSearchParams({ project_id: String(projectId), period_hours: '24' });
      if (environment) params.set('environment', environment);
      const response = await fetch(`${apiUrl}/api/connectivity?${params.toString()}`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Connectivity diagnostics could not be loaded.');
      setSummary(data.summary || summary);
      setRuns(Array.isArray(data.runs) ? data.runs : []);
      setAgents(Array.isArray(data.agents) ? data.agents : []);
      setPairs(Array.isArray(data.saved_pairs) ? data.saved_pairs : []);
      setSetupNeeded(Boolean(data.setup_needed));
      setNote(data.note || '');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Connectivity diagnostics could not be loaded.');
    } finally {
      setLoading(false);
    }
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    setCanManage(canManageConnectivity());
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const seedFixtures = async () => {
    if (!apiUrl || !projectId || !environment) return;
    setSeeding(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/seed-fixtures`, {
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
      setSeeding(false);
    }
  };

  return (
    <DevOpsLayout>
      <Head>
        <title>Connectivity — OpsTrellis</title>
      </Head>
      <div className="cnet-page">
        <header className="cnet-header">
          <div>
            <p className="cnet-eyebrow">Infrastructure</p>
            <h1>Connectivity</h1>
            <p className="cnet-subtitle">Locate the evidenced boundary where an authorised connection fails.</p>
          </div>
          <div className="cnet-header-actions">
            <Link className="btn btn-secondary" href="/connectivity/agents">Agents</Link>
            <Link className="btn btn-primary" href="/connectivity/new">New diagnostic</Link>
          </div>
        </header>

        {!projectId && (
          <div className="cnet-notice cnet-notice--warning" role="status">
            Select a project in the workspace scope to load diagnostics.
          </div>
        )}
        {error && (
          <div className="cnet-notice cnet-notice--critical" role="alert">{error}</div>
        )}
        {note && (
          <div className="cnet-notice cnet-notice--info" role="status">{note}</div>
        )}

        <section className="cnet-scorecards" aria-label="Connectivity summary">
          <article className="cnet-scorecard">
            <span className="cnet-scorecard-label">Recent failed probes</span>
            <strong className="cnet-scorecard-value">{summary.recent_failed_probes}</strong>
            <span className="cnet-scorecard-meta">Last {summary.period_hours}h</span>
          </article>
          <article className="cnet-scorecard">
            <span className="cnet-scorecard-label">Inconclusive analyses</span>
            <strong className="cnet-scorecard-value">{summary.inconclusive_analyses}</strong>
            <span className="cnet-scorecard-meta">Last {summary.period_hours}h</span>
          </article>
          <article className="cnet-scorecard">
            <span className="cnet-scorecard-label">Active runs</span>
            <strong className="cnet-scorecard-value">{summary.active_runs}</strong>
            <span className="cnet-scorecard-meta">Queued or running</span>
          </article>
          <article className="cnet-scorecard">
            <span className="cnet-scorecard-label">Agents unavailable</span>
            <strong className="cnet-scorecard-value">{summary.agents_unavailable}</strong>
            <span className="cnet-scorecard-meta">{agents.length} registered</span>
          </article>
        </section>

        {setupNeeded && (
          <div className="cnet-empty">
            <h2>Connect a probe agent</h2>
            <p>Empty state: register an outbound agent or choose a supported provider source before live diagnostics.</p>
            <div className="cnet-header-actions">
              <Link className="btn btn-primary" href="/connectivity/agents">Connect agent</Link>
              {canManage && environment && (
                <button type="button" className="btn btn-secondary" disabled={seeding} onClick={seedFixtures}>
                  {seeding ? 'Seeding…' : 'Seed non-prod fixtures'}
                </button>
              )}
            </div>
          </div>
        )}

        <section className="cnet-section">
          <div className="cnet-section-head">
            <h2>Recent diagnostics</h2>
          </div>
          {loading ? (
            <p className="cnet-muted">Loading</p>
          ) : runs.length === 0 ? (
            <p className="cnet-muted">No diagnostics yet. Start a new diagnostic to gather DNS, TCP, and TLS evidence.</p>
          ) : (
            <>
              <div className="cnet-table-wrap cnet-desktop-only">
                <table className="cnet-table">
                  <thead>
                    <tr>
                      <th>Result</th>
                      <th>Source → destination</th>
                      <th>Mode</th>
                      <th>Status</th>
                      <th>When</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {runs.map((run) => {
                      const mode = modeBadge(run.mode);
                      return (
                        <tr key={run.id}>
                          <td>
                            <Badge tone={verdictTone(run.verdict, run.status)}>
                              {run.headline || run.verdict}
                            </Badge>
                          </td>
                          <td>
                            <div className="cnet-mono">{run.source_label} → {run.destination_host}:{run.destination_port}</div>
                            <div className="cnet-muted">{run.protocol.toUpperCase()}</div>
                          </td>
                          <td><Badge tone={mode.tone}>{mode.label}</Badge></td>
                          <td>{run.status}</td>
                          <td className="cnet-muted">{new Date(run.created_at).toLocaleString()}</td>
                          <td>
                            <Link className="btn btn-secondary btn-sm" href={`/connectivity/${run.id}`}>Open</Link>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
              <div className="cnet-mobile-cards cnet-mobile-only">
                {runs.map((run) => {
                  const mode = modeBadge(run.mode);
                  return (
                    <article key={run.id} className="cnet-mobile-card">
                      <Badge tone={verdictTone(run.verdict, run.status)}>{run.headline || run.verdict}</Badge>
                      <p className="cnet-mono">{run.source_label} → {run.destination_host}:{run.destination_port}</p>
                      <p className="cnet-muted">{mode.label} · {run.status}</p>
                      <Link className="btn btn-secondary btn-sm" href={`/connectivity/${run.id}`}>Open</Link>
                    </article>
                  );
                })}
              </div>
            </>
          )}
        </section>

        <section className="cnet-section">
          <div className="cnet-section-head">
            <h2>Saved endpoint pairs</h2>
          </div>
          {pairs.length === 0 ? (
            <p className="cnet-muted">No saved pairs yet. Save a comparison from a completed diagnostic.</p>
          ) : (
            <ul className="cnet-pair-list">
              {pairs.map((pair) => (
                <li key={pair.id}>
                  <span className="cnet-mono">{pair.label}</span>
                  <span className="cnet-muted">{pair.protocol.toUpperCase()} · {pair.mode}</span>
                  <Link className="btn btn-secondary btn-sm" href={`/connectivity/new?agent_id=${pair.source_agent_id}&host=${encodeURIComponent(pair.destination_host)}&port=${pair.destination_port}&protocol=${pair.protocol}&mode=${pair.mode}`}>
                    Re-run
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </DevOpsLayout>
  );
}
