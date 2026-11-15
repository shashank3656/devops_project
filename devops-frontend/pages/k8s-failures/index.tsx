import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  K8sFailureCollector,
  K8sFailureRecord,
  K8sFailureSummary,
  ago,
  canManageK8sFailures,
  completenessLabel,
  completenessTone,
  coverageLabel,
  coverageTone,
  exactTimestamp,
  failureKindLabel,
  reasonTone,
  workloadLabel,
} from '../../lib/k8sFailures';

const TOKEN_KEY = 'devops_token';

function Badge({ tone, children }: { tone: string; children: React.ReactNode }) {
  return <span className={`kfr-badge kfr-badge--${tone}`}>{children}</span>;
}

export default function K8sFailuresPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [summary, setSummary] = useState<K8sFailureSummary>({
    failures_in_period: 0,
    affected_workloads: 0,
    partial_captures: 0,
    collectors_needing_attention: 0,
  });
  const [failures, setFailures] = useState<K8sFailureRecord[]>([]);
  const [collectors, setCollectors] = useState<K8sFailureCollector[]>([]);
  const [setupNeeded, setSetupNeeded] = useState(false);
  const [note, setNote] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [search, setSearch] = useState('');
  const [reasonFilter, setReasonFilter] = useState('');
  const [completenessFilter, setCompletenessFilter] = useState('');
  const [canManage, setCanManage] = useState(false);
  const [seeding, setSeeding] = useState(false);
  const [rotatingId, setRotatingId] = useState<number | null>(null);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [issuedToken, setIssuedToken] = useState('');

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
      const params = new URLSearchParams({ project_id: String(projectId) });
      if (environment) params.set('environment', environment);
      if (reasonFilter) params.set('reason', reasonFilter);
      if (completenessFilter) params.set('completeness', completenessFilter);
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures?${params.toString()}`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Failures could not be loaded.');
      setSummary(data.summary || {
        failures_in_period: 0,
        affected_workloads: 0,
        partial_captures: 0,
        collectors_needing_attention: 0,
      });
      setFailures(Array.isArray(data.failures) ? data.failures : []);
      setCollectors(Array.isArray(data.collectors) ? data.collectors : []);
      setSetupNeeded(Boolean(data.setup_needed));
      setNote(data.note || '');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failures could not be loaded.');
    } finally {
      setLoading(false);
    }
  }, [apiUrl, completenessFilter, environment, projectId, reasonFilter]);

  useEffect(() => {
    setCanManage(canManageK8sFailures());
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function deleteCollector(collectorId: number) {
    if (!apiUrl) return;
    if (!window.confirm('Remove this collector registration and revoke its ingestion token? Stored evidence is kept until retention expiry.')) {
      return;
    }
    setDeletingId(collectorId);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/collectors/${collectorId}`, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Collector could not be removed.');
      setNote(data.note || 'Collector removed and token revoked.');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Collector could not be removed.');
    } finally {
      setDeletingId(null);
    }
  }

  async function rotateToken(collectorId: number) {
    if (!apiUrl) return;
    setRotatingId(collectorId);
    setError('');
    setIssuedToken('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/collectors/${collectorId}/rotate-token`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Token could not be rotated.');
      setIssuedToken(String(data.collector_token || ''));
      setNote(data.note || 'Token rotated. Update the in-cluster secret.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Token could not be rotated.');
    } finally {
      setRotatingId(null);
    }
  }

  async function downloadInstall(collectorId: number) {
    if (!apiUrl) return;
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/collectors/${collectorId}/install`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Install manifest could not be loaded.');
      const blob = new Blob([String(data.yaml || '')], { type: 'text/yaml' });
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = `opstrellis-kfr-collector-${collectorId}.yaml`;
      anchor.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Install manifest could not be loaded.');
    }
  }

  async function seedFixtures() {
    if (!apiUrl || !projectId) return;
    setSeeding(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/seed-fixtures`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment: environment || undefined,
          collector_id: collectors[0]?.id || undefined,
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Fixtures could not be seeded.');
      setNote(data.note || note);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Fixtures could not be seeded.');
    } finally {
      setSeeding(false);
    }
  }

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return failures;
    return failures.filter((item) =>
      [item.workload, item.container_name, item.namespace, item.exit_reason, item.pod_uid, item.cluster_name]
        .join(' ')
        .toLowerCase()
        .includes(q),
    );
  }, [failures, search]);

  return (
    <DevOpsLayout>
      <Head>
        <title>Kubernetes failures | OpsTrellis</title>
      </Head>
      <div className="kfr-page">
        <header className="kfr-header">
          <div>
            <h1>Investigate workload failures</h1>
            <p>Preserve pod and container termination evidence after replacements. Capture complete does not mean healthy.</p>
          </div>
          <div className="kfr-header__actions">
            {canManage ? (
              <Link className="btn btn-primary" href="/k8s-failures/connect">
                {setupNeeded ? 'Connect cluster' : 'Add collector'}
              </Link>
            ) : null}
            {canManage && projectId ? (
              <button type="button" className="btn btn-secondary" onClick={() => void seedFixtures()} disabled={seeding}>
                {seeding ? 'Seeding…' : 'Seed acceptance fixtures'}
              </button>
            ) : null}
            <button type="button" className="btn btn-secondary" onClick={() => void load()} disabled={loading || !projectId}>
              Refresh evidence
            </button>
          </div>
        </header>

        {!projectId ? (
          <div className="kfr-empty" role="status">
            <h2>Select a project</h2>
            <p>Choose a workspace project to view Kubernetes failure evidence for that scope.</p>
          </div>
        ) : null}

        {error ? <div className="kfr-banner kfr-banner--critical" role="alert">{error}</div> : null}
        {note ? <p className="kfr-note">{note}</p> : null}
        {issuedToken ? (
          <div className="kfr-banner kfr-banner--info" role="status">
            <p>Rotated collector token (shown once):</p>
            <pre className="kfr-pre">{issuedToken}</pre>
          </div>
        ) : null}

        {setupNeeded && projectId ? (
          <div className="kfr-empty" role="status">
            <h2>No collector connected</h2>
            <p>Connect an authorised cluster to capture termination status, events, and optional bounded logs.</p>
            {canManage ? <Link className="btn btn-primary" href="/k8s-failures/connect">Connect cluster</Link> : null}
          </div>
        ) : null}

        {projectId && !setupNeeded ? (
          <>
            <section className="kfr-scorecards" aria-label="Failure summary">
              <article className="kfr-scorecard">
                <span>Failures in selected period</span>
                <strong>{summary.failures_in_period}</strong>
              </article>
              <article className="kfr-scorecard">
                <span>Affected workloads</span>
                <strong>{summary.affected_workloads}</strong>
              </article>
              <article className={`kfr-scorecard ${summary.partial_captures ? 'kfr-scorecard--warn' : ''}`}>
                <span>Partial captures</span>
                <strong>{summary.partial_captures}</strong>
              </article>
              <article className={`kfr-scorecard ${summary.collectors_needing_attention ? 'kfr-scorecard--warn' : ''}`}>
                <span>Collectors needing attention</span>
                <strong>{summary.collectors_needing_attention}</strong>
              </article>
            </section>

            <section className="kfr-panel" aria-label="Collectors">
              <div className="kfr-panel__head">
                <h2>Collector health</h2>
              </div>
              <div className="kfr-collector-row">
                {collectors.map((collector) => (
                  <div key={collector.id} className="kfr-collector-chip">
                    <strong>{collector.cluster_name}</strong>
                    <Badge tone={coverageTone(collector.coverage_state, collector.attention)}>
                      {coverageLabel(collector.coverage_state)}
                    </Badge>
                    <small>Heartbeat {ago(collector.heartbeat_at)}</small>
                    {collector.spool_drops ? <small>Spool drops: {collector.spool_drops}</small> : null}
                    {collector.retention_health ? <small>Retention: {collector.retention_health}</small> : null}
                    {canManage ? (
                      <div className="kfr-form__actions">
                        <button type="button" className="btn btn-secondary btn-sm" onClick={() => void downloadInstall(collector.id)}>
                          Install YAML
                        </button>
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          onClick={() => void rotateToken(collector.id)}
                          disabled={rotatingId === collector.id}
                        >
                          {rotatingId === collector.id ? 'Rotating…' : 'Rotate token'}
                        </button>
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          onClick={() => void deleteCollector(collector.id)}
                          disabled={deletingId === collector.id}
                        >
                          {deletingId === collector.id ? 'Removing…' : 'Remove'}
                        </button>
                      </div>
                    ) : null}
                  </div>
                ))}
              </div>
            </section>

            <section className="kfr-panel" aria-label="Failure list">
              <div className="kfr-filters">
                <label>
                  Search
                  <input
                    value={search}
                    onChange={(event) => setSearch(event.target.value)}
                    placeholder="Workload, reason, pod UID"
                  />
                </label>
                <label>
                  Reason
                  <input
                    value={reasonFilter}
                    onChange={(event) => setReasonFilter(event.target.value)}
                    placeholder="Reason filter"
                  />
                </label>
                <label>
                  Completeness
                  <select value={completenessFilter} onChange={(event) => setCompletenessFilter(event.target.value)}>
                    <option value="">All completeness</option>
                    <option value="complete">Capture complete</option>
                    <option value="partial">Partial</option>
                    <option value="enriching">Enriching</option>
                    <option value="observed">Observed</option>
                  </select>
                </label>
              </div>

              {loading ? (
                <div className="kfr-empty" role="status">Loading</div>
              ) : filtered.length === 0 ? (
                <div className="kfr-empty" role="status">
                  <h2>No failures captured in this period</h2>
                  <p>
                    Collection coverage:{' '}
                    {summary.collectors_needing_attention > 0
                      ? `${summary.collectors_needing_attention} collector(s) need attention`
                      : 'collectors reporting current'}
                    . This is not a healthy-workload guarantee.
                  </p>
                </div>
              ) : (
                <>
                  <div className="kfr-table-wrap kfr-table-desktop" role="region" aria-label="Failures table">
                    <table className="kfr-table">
                      <thead>
                        <tr>
                          <th>Occurred</th>
                          <th>Workload / container</th>
                          <th>Reported reason</th>
                          <th>Type</th>
                          <th>Evidence</th>
                          <th>Owner</th>
                          <th>Incident</th>
                          <th />
                        </tr>
                      </thead>
                      <tbody>
                        {filtered.map((item) => (
                          <tr key={item.id}>
                            <td>
                              <div>{ago(item.occurred_at)}</div>
                              <small>{exactTimestamp(item.occurred_at)}</small>
                            </td>
                            <td>
                              <strong>{workloadLabel(item)}</strong>
                              <small>{item.namespace}</small>
                            </td>
                            <td>
                              <Badge tone={reasonTone(item.exit_reason)}>{item.exit_reason}</Badge>
                            </td>
                            <td>{failureKindLabel(item.failure_kind)}</td>
                            <td>
                              <Badge tone={completenessTone(item.completeness)}>
                                {completenessLabel(item.completeness)}
                              </Badge>
                            </td>
                            <td>{item.owner_ref || 'Unassigned'}</td>
                            <td>{item.linked_incident_number || '—'}</td>
                            <td>
                              <Link className="btn btn-secondary btn-sm" href={`/k8s-failures/${item.id}`}>
                                Open
                              </Link>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>

                  <div className="kfr-cards-mobile" aria-label="Failures cards">
                    {filtered.map((item) => (
                      <article key={item.id} className="kfr-card">
                        <div className="kfr-card__head">
                          <strong>{workloadLabel(item)}</strong>
                          <Badge tone={reasonTone(item.exit_reason)}>{item.exit_reason}</Badge>
                        </div>
                        <p>{item.namespace} · {ago(item.occurred_at)}</p>
                        <p>{failureKindLabel(item.failure_kind)} · {completenessLabel(item.completeness)}</p>
                        <Link className="btn btn-secondary btn-sm" href={`/k8s-failures/${item.id}`}>
                          Open
                        </Link>
                      </article>
                    ))}
                  </div>
                </>
              )}
            </section>
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
