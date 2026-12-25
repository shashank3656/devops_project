import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import {
  normalizeScopeProjects,
  useWorkspaceScope,
  type ScopeProject,
} from '@infragate/ui';
import {
  ConnectivityAgent,
  ConnectivityRun,
  ConnectivitySavedPair,
  ConnectivitySummary,
  canManageConnectivity,
  catalogProjectName,
  isConcreteConnectivityEnvironment,
  formatConnectivityDestination,
  modeBadge,
  runStatusLabel,
  scopeHref,
  verdictTone,
} from '../../lib/connectivity';

const TOKEN_KEY = 'devops_token';

function Badge({ tone, children }: { tone: string; children: React.ReactNode }) {
  return <span className={`cnet-badge cnet-badge--${tone}`}>{children}</span>;
}

export default function ConnectivityLandingPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope, updateScope } = useWorkspaceScope();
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
  const [projects, setProjects] = useState<ScopeProject[]>([]);
  const [projectName, setProjectName] = useState('');

  const queryProjectId = typeof router.query.project_id === 'string' ? router.query.project_id : '';
  const queryEnvironment = typeof router.query.environment === 'string' ? router.query.environment : '';
  const projectId = scope.projectId || queryProjectId;
  const environment = isConcreteConnectivityEnvironment(scope.environment)
    ? scope.environment
    : isConcreteConnectivityEnvironment(queryEnvironment)
      ? queryEnvironment
      : '';

  useEffect(() => {
    if (!router.isReady) return;
    const next: { projectId?: string; environment?: string } = {};
    if (queryProjectId && queryProjectId !== scope.projectId) next.projectId = queryProjectId;
    if (isConcreteConnectivityEnvironment(queryEnvironment) && queryEnvironment !== scope.environment) {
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
      const params = new URLSearchParams({ project_id: String(projectId), period_hours: '24' });
      if (environment) params.set('environment', environment);
      const headers = { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` };
      const [response, envRes] = await Promise.all([
        fetch(`${apiUrl}/api/connectivity?${params.toString()}`, { headers }),
        fetch(`${apiUrl}/api/devops/environment-catalog?project_id=${projectId}`, { headers }),
      ]);
      const data = await response.json().catch(() => ({}));
      const envData = await envRes.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Connectivity diagnostics could not be loaded.');
      setSummary(data.summary || {
        recent_failed_probes: 0,
        inconclusive_analyses: 0,
        active_runs: 0,
        agents_unavailable: 0,
        period_hours: 24,
      });
      setRuns(Array.isArray(data.runs) ? data.runs : []);
      setAgents(Array.isArray(data.agents) ? data.agents : []);
      setPairs(Array.isArray(data.saved_pairs) ? data.saved_pairs : []);
      setSetupNeeded(Boolean(data.setup_needed));
      setNote(data.note || '');
      const named = catalogProjectName(envData, projectId);
      if (named) setProjectName(named);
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
    if (!apiUrl) return;
    fetch(`${apiUrl}/api/devops/projects`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => setProjects(normalizeScopeProjects(data?.projects)))
      .catch(() => setProjects([]));
  }, [apiUrl]);

  useEffect(() => {
    const match = projects.find((item) => String(item.id) === String(projectId));
    if (match?.name) setProjectName(match.name);
  }, [projectId, projects]);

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

  const hasActivity = runs.length > 0 || summary.active_runs > 0 || summary.recent_failed_probes > 0;
  const agentsHref = scopeHref('/connectivity/agents', projectId, environment);
  const newHref = scopeHref('/connectivity/new', projectId, environment);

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
            {projectId && (
              <p className="cnet-helper">
                Scope: <strong>{projectName || `Project ${projectId}`}</strong>
                {environment ? ` · ${environment}` : ' · select a concrete environment'}
              </p>
            )}
          </div>
          <div className="cnet-header-actions">
            {setupNeeded ? (
              <>
                <Link className={projectId ? 'btn btn-secondary' : 'btn btn-primary'} href={agentsHref}>Connect agent</Link>
                <Link className="btn btn-secondary" href={newHref}>New diagnostic</Link>
              </>
            ) : (
              <>
                <Link className="btn btn-secondary" href={agentsHref}>Agents</Link>
                <Link className="btn btn-primary" href={newHref}>New diagnostic</Link>
              </>
            )}
          </div>
        </header>

        {!projectId && (
          <div className="cnet-notice cnet-notice--warning" role="status">
            Select a concrete project in the workspace scope to load diagnostics. Creation is blocked until a project is selected.
          </div>
        )}
        {projectId && !environment && (
          <div className="cnet-notice cnet-notice--warning" role="status">
            Select a concrete environment (not “All environments”) before running diagnostics.
          </div>
        )}
        {error && (
          <div className="cnet-notice cnet-notice--critical" role="alert">{error}</div>
        )}
        {note && (
          <div className="cnet-notice cnet-notice--info" role="status">{note}</div>
        )}

        {setupNeeded && projectId && (
          <div className="cnet-empty">
            <h2>Connect an agent to run checks from your network</h2>
            <p>
              No probe agents are registered for this scope yet. Register an outbound agent, install it, and wait for a heartbeat before live diagnostics.
              Static analysis is available only when a provider adapter is enabled.
            </p>
            <div className="cnet-header-actions">
              <Link className="btn btn-primary" href={agentsHref}>Connect agent</Link>
              {canManage && environment && (
                <button type="button" className="btn btn-secondary" disabled={seeding} onClick={seedFixtures}>
                  {seeding ? 'Seeding…' : 'Seed non-prod fixtures'}
                </button>
              )}
            </div>
            <p className="cnet-helper">
              Fixtures are labelled and stay unavailable — they cannot appear as genuine live diagnostic evidence.
            </p>
          </div>
        )}

        {hasActivity ? (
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
        ) : projectId && !setupNeeded ? (
          <div className="cnet-notice cnet-notice--info" role="status">
            No diagnostics yet for this scope. States stay untested until the first run completes.
          </div>
        ) : null}

        <section className="cnet-section">
          <div className="cnet-section-head">
            <h2>Recent diagnostics</h2>
          </div>
          {loading ? (
            <p className="cnet-muted">Loading</p>
          ) : runs.length === 0 ? (
            <p className="cnet-muted">Untested — no diagnostics yet. Connect an agent, then start a diagnostic to gather DNS, TCP, and TLS evidence.</p>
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
                            <div className="cnet-mono">{run.source_label} → {formatConnectivityDestination(run.destination_host, run.destination_port, run.protocol)}</div>
                            <div className="cnet-muted">{run.protocol.toUpperCase()}</div>
                          </td>
                          <td><Badge tone={mode.tone}>{mode.label}</Badge></td>
                          <td>{runStatusLabel(run)}</td>
                          <td className="cnet-muted">{new Date(run.created_at).toLocaleString()}</td>
                          <td>
                            <Link className="btn btn-secondary btn-sm" href={scopeHref(`/connectivity/${run.id}`, projectId, environment)}>Open</Link>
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
                      <p className="cnet-mono">{run.source_label} → {formatConnectivityDestination(run.destination_host, run.destination_port, run.protocol)}</p>
                      <p className="cnet-muted">{mode.label} · {runStatusLabel(run)}</p>
                      <Link className="btn btn-secondary btn-sm" href={scopeHref(`/connectivity/${run.id}`, projectId, environment)}>Open</Link>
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
                  <Link
                    className="btn btn-secondary btn-sm"
                    href={( () => {
                      const params = new URLSearchParams();
                      if (projectId) params.set('project_id', String(projectId));
                      const env = pair.environment || environment;
                      if (env) params.set('environment', env);
                      params.set('agent_id', String(pair.source_agent_id));
                      params.set('host', pair.destination_host);
                      params.set('port', String(pair.destination_port));
                      params.set('protocol', pair.protocol);
                      params.set('mode', pair.mode);
                      return `/connectivity/new?${params.toString()}`;
                    })()}
                  >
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
