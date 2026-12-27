import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import CrashFix from '../../components/CrashFix';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import {
  K8sFailureRecord,
  ago,
  completenessLabel,
  completenessTone,
  exactTimestamp,
  failureKindLabel,
  investigationLabel,
  reasonTone,
  workloadLabel,
} from '../../lib/k8sFailures';

const TOKEN_KEY = 'devops_token';
type TabId = 'overview' | 'timeline' | 'evidence' | 'related' | 'activity';

function Badge({ tone, children }: { tone: string; children: React.ReactNode }) {
  return <span className={`kfr-badge kfr-badge--${tone}`}>{children}</span>;
}

export default function K8sFailureDetailPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const id = typeof router.query.id === 'string' ? router.query.id : '';
  const [failure, setFailure] = useState<K8sFailureRecord | null>(null);
  const [tab, setTab] = useState<TabId>('overview');
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [loading, setLoading] = useState(true);
  const [incidentId, setIncidentId] = useState('');
  const [busy, setBusy] = useState('');
  const [showStatusJson, setShowStatusJson] = useState(false);

  const load = useCallback(async () => {
    if (!apiUrl || !id) return;
    setLoading(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/failures/${id}`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Failure could not be loaded.');
      setFailure(data.failure || null);
      setNote(data.note || '');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failure could not be loaded.');
    } finally {
      setLoading(false);
    }
  }, [apiUrl, id]);

  useEffect(() => {
    void load();
  }, [load]);

  const resources = useMemo(() => {
    if (!failure?.resources_json) return null;
    try {
      return JSON.parse(failure.resources_json);
    } catch {
      return null;
    }
  }, [failure]);

  async function linkIncident() {
    if (!failure || !incidentId.trim()) return;
    setBusy('link');
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/failures/${failure.id}/incident-link`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ internal_incident_id: Number(incidentId) }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Could not link incident.');
      setFailure(data.failure || failure);
      setNote(data.note || note);
      setIncidentId('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not link incident.');
    } finally {
      setBusy('');
    }
  }

  async function createIncident() {
    if (!failure) return;
    setBusy('create');
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/failures/${failure.id}/create-incident`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({}),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Draft incident could not be created.');
      setFailure(data.failure || failure);
      setNote(data.note || note);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Draft incident could not be created.');
    } finally {
      setBusy('');
    }
  }

  async function markReviewed() {
    if (!failure) return;
    setBusy('review');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/failures/${failure.id}/investigation`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ status: 'reviewed' }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Investigation could not be updated.');
      setFailure(data.failure || failure);
      setNote(data.note || note);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Investigation could not be updated.');
    } finally {
      setBusy('');
    }
  }

  const evidenceByKind = (kind: string) =>
    (failure?.evidence || []).filter((item) => item.kind === kind);

  return (
    <DevOpsLayout>
      <Head>
        <title>{failure ? `${workloadLabel(failure)} failure` : 'Failure detail'} | OpsTrellis</title>
      </Head>
      <div className="kfr-page">
        <header className="kfr-header">
          <div>
            <p className="kfr-eyebrow">
              <Link href="/k8s-failures">Kubernetes failures</Link>
            </p>
            <h1>{failure ? workloadLabel(failure) : 'Failure detail'}</h1>
            {failure ? (
              <p>
                {failure.namespace} · {failureKindLabel(failure.failure_kind)} · {ago(failure.occurred_at)}
              </p>
            ) : null}
          </div>
          <div className="kfr-header__actions">
            <Link className="btn btn-secondary" href="/k8s-failures">Back</Link>
            {failure ? (
              <button type="button" className="btn btn-secondary" onClick={() => void markReviewed()} disabled={busy === 'review'}>
                Mark reviewed
              </button>
            ) : null}
          </div>
        </header>

        {error ? <div className="kfr-banner kfr-banner--critical" role="alert">{error}</div> : null}
        {note ? <p className="kfr-note">{note}</p> : null}
        {loading ? <div className="kfr-empty" role="status">Loading</div> : null}

        {failure ? (
          <>
            <div className="kfr-meta-row">
              <Badge tone={reasonTone(failure.exit_reason)}>{failure.exit_reason}</Badge>
              <Badge tone={completenessTone(failure.completeness)}>{completenessLabel(failure.completeness)}</Badge>
              <Badge tone="neutral">Investigation: {investigationLabel(failure.investigation_status)}</Badge>
              {failure.linked_incident_number ? (
                <Badge tone="info">Incident {failure.linked_incident_number}</Badge>
              ) : null}
            </div>

            <div className="app-check__form">
            <CrashFix key={failure.id} failureId={failure.id} />
            <nav className="kfr-tabs" aria-label="Failure detail tabs">
              {([
                ['overview', 'Overview'],
                ['timeline', 'Timeline'],
                ['evidence', 'Evidence'],
                ['related', 'Related changes'],
                ['activity', 'Activity'],
              ] as [TabId, string][]).map(([key, label]) => (
                <button
                  key={key}
                  type="button"
                  className={tab === key ? 'is-active' : ''}
                  onClick={() => setTab(key)}
                >
                  {label}
                </button>
              ))}
            </nav>
            </div>

            {tab === 'overview' ? (
              <section className="kfr-panel">
                {failure.evidence_summary ? (
                  <div className="kfr-summary">
                    <h2>Evidence-based summary</h2>
                    <p><strong>{failure.evidence_summary.headline}</strong></p>
                    <ul>
                      {(failure.evidence_summary.bullets || []).map((line) => <li key={line}>{line}</li>)}
                    </ul>
                    <h3>Source links</h3>
                    <ul className="kfr-list">
                      {(failure.evidence_summary.source_links || []).map((link, index) => (
                        <li key={`${link.kind}-${index}`}>
                          <strong>{link.label}</strong>
                          <p>{link.available ? 'Available' : 'Unavailable'}{link.reason ? ` — ${link.reason}` : ''}</p>
                          {link.url ? <p><a href={link.url} target="_blank" rel="noreferrer">Open source</a></p> : null}
                        </li>
                      ))}
                    </ul>
                    <p className="kfr-note">{failure.evidence_summary.note}</p>
                  </div>
                ) : null}
                <h2>Termination summary</h2>
                <dl className="kfr-dl">
                  <div><dt>Occurred</dt><dd>{exactTimestamp(failure.occurred_at)}</dd></div>
                  <div><dt>Pod UID</dt><dd><code>{failure.pod_uid}</code></dd></div>
                  <div><dt>Container</dt><dd>{failure.container_name}</dd></div>
                  <div><dt>Execution key</dt><dd><code>{failure.execution_key}</code></dd></div>
                  <div><dt>Exit code</dt><dd>{failure.exit_code ?? 'Unknown'}</dd></div>
                  <div><dt>Signal</dt><dd>{failure.signal ?? 'Unknown'}</dd></div>
                  <div><dt>Restart count</dt><dd>{failure.restart_count ?? 0}</dd></div>
                  <div><dt>Owner</dt><dd>{failure.owner_ref || 'Unassigned'}</dd></div>
                  <div><dt>Cluster</dt><dd>{failure.cluster_name || failure.cluster_uid || 'Unknown'}</dd></div>
                </dl>

                {resources ? (
                  <>
                    <h3>Observed resources</h3>
                    <pre className="kfr-pre">{JSON.stringify(resources, null, 2)}</pre>
                  </>
                ) : null}

                <div className="kfr-split">
                  <div>
                    <h3>What we know</h3>
                    <ul>
                      {(failure.what_we_know || []).map((line) => <li key={line}>{line}</li>)}
                    </ul>
                  </div>
                  <div>
                    <h3>What is unavailable</h3>
                    <ul>
                      {(failure.what_is_unavailable || []).map((line) => <li key={line}>{line}</li>)}
                    </ul>
                  </div>
                </div>

                <div className="kfr-response">
                  <h3>Incident response</h3>
                  <p>Link an existing incident or create a draft. Reviewed never means the workload recovered.</p>
                  <div className="kfr-response__actions">
                    <input
                      value={incidentId}
                      onChange={(event) => setIncidentId(event.target.value)}
                      placeholder="Internal incident ID"
                      inputMode="numeric"
                    />
                    <button type="button" className="btn btn-secondary" onClick={() => void linkIncident()} disabled={busy === 'link'}>
                      Link incident
                    </button>
                    <button type="button" className="btn btn-primary" onClick={() => void createIncident()} disabled={busy === 'create' || Boolean(failure.linked_incident_id)}>
                      Create draft incident
                    </button>
                  </div>
                </div>
              </section>
            ) : null}

            {tab === 'timeline' ? (
              <section className="kfr-panel">
                <h2>Timeline</h2>
                <ol className="kfr-timeline">
                  {(failure.timeline || []).map((item, index) => (
                    <li key={`${item.kind}-${item.occurred_at}-${index}`} className={`kfr-timeline__item kfr-timeline__item--${item.tone}`}>
                      <span className="kfr-timeline__marker" aria-hidden="true" />
                      <div>
                        <strong>{item.label}</strong>
                        <p>{exactTimestamp(item.occurred_at)}</p>
                        {item.detail ? <p>{item.detail}</p> : null}
                      </div>
                    </li>
                  ))}
                </ol>
              </section>
            ) : null}

            {tab === 'evidence' ? (
              <section className="kfr-panel">
                <h2>Evidence</h2>
                {['logs', 'events', 'status_json', 'metrics'].map((kind) => {
                  const items = evidenceByKind(kind);
                  return (
                    <article key={kind} className="kfr-evidence">
                      <h3>{kind === 'status_json' ? 'Status JSON' : kind.charAt(0).toUpperCase() + kind.slice(1)}</h3>
                      {items.length === 0 ? <p>No evidence recorded.</p> : null}
                      {items.map((item) => (
                        <div key={item.id} className="kfr-evidence__block">
                          <Badge tone={item.availability === 'available' ? 'ok' : 'warn'}>
                            {item.availability === 'available' ? 'Available' : 'Unavailable'}
                          </Badge>
                          {item.availability_reason ? <p>{item.availability_reason}</p> : null}
                          {item.object_ref ? (
                            <p>
                              <a href={item.object_ref} target="_blank" rel="noreferrer">Open central logs / metrics</a>
                            </p>
                          ) : null}
                          {kind === 'status_json' ? (
                            <>
                              <button type="button" className="btn btn-secondary btn-sm" onClick={() => setShowStatusJson((value) => !value)}>
                                {showStatusJson ? 'Hide raw JSON' : 'Show raw JSON'}
                              </button>
                              {showStatusJson && item.snippet ? <pre className="kfr-pre">{item.snippet}</pre> : null}
                            </>
                          ) : null}
                          {kind === 'logs' && item.snippet ? (
                            <>
                              <p className="kfr-sample">Sample content — redacted at source</p>
                              <pre className="kfr-pre">{item.snippet}</pre>
                            </>
                          ) : null}
                          {kind === 'events' && item.snippet ? <pre className="kfr-pre">{item.snippet}</pre> : null}
                        </div>
                      ))}
                    </article>
                  );
                })}
              </section>
            ) : null}

            {tab === 'related' ? (
              <section className="kfr-panel">
                <h2>Related changes</h2>
                <p className="kfr-note">Correlation is not causation. Hypotheses stay separate from captured evidence.</p>
                {(failure.correlations || []).length === 0 ? (
                  <div className="kfr-empty" role="status">No correlated deployments or monitoring references in the window.</div>
                ) : (
                  <ul className="kfr-list">
                    {(failure.correlations || []).map((item) => (
                      <li key={item.id}>
                        <strong>{item.title || item.source_ref}</strong>
                        <p>{item.source_kind} · Δ {item.time_delta_seconds ?? 0}s · {item.confidence_basis}</p>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            ) : null}

            {tab === 'activity' ? (
              <section className="kfr-panel">
                <h2>Activity</h2>
                {(failure.activity || []).length === 0 ? (
                  <div className="kfr-empty" role="status">No investigation activity yet.</div>
                ) : (
                  <ul className="kfr-list">
                    {(failure.activity || []).map((item) => (
                      <li key={item.id}>
                        <strong>{item.action}</strong>
                        <p>{item.summary}</p>
                        <small>{exactTimestamp(item.created_at)}</small>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            ) : null}
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
