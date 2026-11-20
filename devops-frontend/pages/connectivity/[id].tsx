import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  ConnectivityPhase,
  ConnectivityRun,
  formatConnectivityDestination,
  modeBadge,
  phaseStateLabel,
  phaseTone,
  runStatusLabel,
  scopeHref,
  verdictTone,
} from '../../lib/connectivity';

const TOKEN_KEY = 'devops_token';
const TABS = ['Summary', 'Path evidence', 'Probe details', 'Compare', 'Activity'] as const;

function destinationLabel(run: ConnectivityRun): string {
  return formatConnectivityDestination(run.destination_host, run.destination_port, run.protocol);
}

function Badge({ tone, children }: { tone: string; children: React.ReactNode }) {
  return <span className={`cnet-badge cnet-badge--${tone}`}>{children}</span>;
}

function PhaseList({ phases }: { phases: ConnectivityPhase[] }) {
  const order = ['dns', 'routing', 'tcp', 'tls'];
  const sorted = [...phases].sort((a, b) => order.indexOf(a.phase) - order.indexOf(b.phase));
  return (
    <ol className="cnet-path">
      {sorted.map((phase, index) => {
        const tone = phaseTone(phase.state);
        const next = sorted[index + 1];
        const connectorOk = phase.state === 'checked' && next?.state === 'checked';
        return (
          <li key={`${phase.phase}-${index}`} className={`cnet-path-item cnet-path-item--${tone}`}>
            <div className="cnet-path-node">
              <strong>{phase.phase.toUpperCase()}</strong>
              <Badge tone={tone}>{phaseStateLabel(phase.state)}</Badge>
              <Badge tone={phase.mode === 'static' ? 'static' : 'live'}>{phase.mode === 'static' ? 'Static' : 'Live'}</Badge>
            </div>
            <p>{phase.detail}</p>
            {phase.evidence && <p className="cnet-mono cnet-wrap">{phase.evidence}</p>}
            {phase.latency_ms != null && <p className="cnet-muted">{phase.latency_ms} ms</p>}
            {phase.error_category && <p className="cnet-muted">Category: {phase.error_category}</p>}
            {index < sorted.length - 1 && (
              <div className={`cnet-path-connector ${connectorOk ? 'is-solid' : 'is-dashed'}`} aria-hidden />
            )}
          </li>
        );
      })}
    </ol>
  );
}

export default function ConnectivityRunDetailPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { updateScope } = useWorkspaceScope();
  const id = typeof router.query.id === 'string' ? router.query.id : '';
  const [run, setRun] = useState<ConnectivityRun | null>(null);
  const [previous, setPrevious] = useState<ConnectivityRun | null>(null);
  const [compareNote, setCompareNote] = useState('');
  const [tab, setTab] = useState<(typeof TABS)[number]>('Summary');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [incidentId, setIncidentId] = useState('');
  const [drawerPhase, setDrawerPhase] = useState<ConnectivityPhase | null>(null);

  const load = useCallback(async () => {
    if (!apiUrl || !id) return;
    setLoading(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/runs/${id}`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Diagnostic could not be loaded.');
      setRun(data.run);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Diagnostic could not be loaded.');
    } finally {
      setLoading(false);
    }
  }, [apiUrl, id]);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    if (!run?.project_id) return;
    updateScope({
      projectId: String(run.project_id),
      environment: run.environment || '',
    });
  }, [run?.environment, run?.project_id, updateScope]);

  useEffect(() => {
    if (!run || !apiUrl) return;
    if (run.status === 'queued' || run.status === 'running') {
      const timer = window.setInterval(load, 2500);
      return () => window.clearInterval(timer);
    }
    return undefined;
  }, [apiUrl, load, run?.status]);

  const loadCompare = async () => {
    if (!apiUrl || !id) return;
    const response = await fetch(`${apiUrl}/api/connectivity/runs/${id}/compare`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    });
    const data = await response.json().catch(() => ({}));
    setPrevious(data.previous || null);
    setCompareNote(data.note || '');
  };

  useEffect(() => {
    if (tab === 'Compare') loadCompare().catch(() => undefined);
  }, [tab, id, apiUrl]);

  const cancelRun = async () => {
    if (!apiUrl || !id) return;
    setBusy(true);
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/runs/${id}/cancel`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Cancel failed.');
      setRun(data.run);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Cancel failed.');
    } finally {
      setBusy(false);
    }
  };

  const savePair = async () => {
    if (!apiUrl || !id) return;
    setBusy(true);
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/runs/${id}/save-pair`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Save failed.');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Save failed.');
    } finally {
      setBusy(false);
    }
  };

  const linkIncident = async () => {
    if (!apiUrl || !id || !incidentId) return;
    setBusy(true);
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/runs/${id}/incident-link`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ incident_id: Number(incidentId) }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Incident link failed.');
      setRun(data.run);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Incident link failed.');
    } finally {
      setBusy(false);
    }
  };

  const createIncident = async () => {
    if (!apiUrl || !id) return;
    setBusy(true);
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/runs/${id}/create-incident`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Incident create failed.');
      setRun(data.run || null);
      const incidentId = data.incident?.id || data.run?.linked_incident_id;
      if (incidentId) await router.push(`/incidents/${incidentId}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Incident create failed.');
    } finally {
      setBusy(false);
    }
  };

  const copyText = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value);
    } catch {
      setError('Copy failed.');
    }
  };

  const mode = modeBadge(run?.mode || 'live');
  const failedPhase = (run?.phases || []).find((p) => p.state === 'failed');

  return (
    <DevOpsLayout>
      <Head>
        <title>{run?.headline || 'Diagnostic'} — Connectivity</title>
      </Head>
      <div className="cnet-page">
        <header className="cnet-header">
          <div>
            <p className="cnet-eyebrow">
              <Link href={scopeHref('/connectivity', run?.project_id ? String(run.project_id) : undefined, run?.environment)}>
                Connectivity
              </Link>
            </p>
            <h1>{loading ? 'Loading' : (run?.headline || 'Diagnostic')}</h1>
            {run && (
              <p className="cnet-subtitle cnet-mono cnet-wrap">
                {run.source_label} → {destinationLabel(run)}
                <button
                  type="button"
                  className="btn btn-secondary btn-sm cnet-copy"
                  onClick={() => copyText(`${run.source_label} → ${destinationLabel(run)}`)}
                >
                  Copy
                </button>
              </p>
            )}
          </div>
          <div className="cnet-header-actions">
            {run && (run.status === 'queued' || run.status === 'running') && !run.cancel_requested && (
              <button type="button" className="btn btn-danger" disabled={busy} onClick={cancelRun}>Cancel</button>
            )}
            {run?.cancel_requested && run.status !== 'cancelled' && (
              <span className="cnet-badge cnet-badge--warning">Cancel requested</span>
            )}
            <Link
              className="btn btn-secondary"
              href={scopeHref('/connectivity', run?.project_id ? String(run.project_id) : undefined, run?.environment)}
            >
              Back
            </Link>
          </div>
        </header>

        {error && <div className="cnet-notice cnet-notice--critical" role="alert">{error}</div>}

        {run && (
          <>
            <div className="cnet-result-meta">
              <Badge tone={verdictTone(run.verdict, run.status)}>{run.verdict}</Badge>
              <Badge tone={mode.tone}>{mode.label}</Badge>
              <Badge tone={run.cancel_requested && run.status !== 'cancelled' ? 'warning' : 'neutral'}>
                {runStatusLabel(run)}
              </Badge>
              {run.linked_incident_number && (
                <Badge tone="info">Incident {run.linked_incident_number}</Badge>
              )}
            </div>

            <div className="cnet-tabs" role="tablist">
              {TABS.map((item) => (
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

            {tab === 'Summary' && (
              <section className="cnet-section">
                <p>{run.explanation}</p>
                {(run.limitations || []).length > 0 && (
                  <ul className="cnet-limitations">
                    {run.limitations!.map((item) => <li key={item}>{item}</li>)}
                  </ul>
                )}
                {failedPhase && (
                  <button type="button" className="btn btn-secondary" onClick={() => setDrawerPhase(failedPhase)}>
                    View blocking evidence
                  </button>
                )}
                <div className="cnet-header-actions" style={{ marginTop: 16 }}>
                  <button type="button" className="btn btn-secondary" disabled={busy} onClick={savePair}>Save endpoint pair</button>
                  <button type="button" className="btn btn-secondary" disabled={busy || Boolean(run.linked_incident_id)} onClick={createIncident}>
                    {run.linked_incident_id ? `Linked ${run.linked_incident_number || ''}`.trim() : 'Create incident with evidence'}
                  </button>
                  {run.linked_incident_id && (
                    <Link className="btn btn-secondary" href={`/incidents/${run.linked_incident_id}`}>Open incident</Link>
                  )}
                </div>
                <div className="cnet-form-row cnet-form-row--source" style={{ marginTop: 16 }}>
                  <label>
                    <span className="cnet-label-text">Link existing incident ID</span>
                    <input value={incidentId} onChange={(e) => setIncidentId(e.target.value)} inputMode="numeric" />
                  </label>
                  <button type="button" className="btn btn-secondary" disabled={busy || !incidentId} onClick={linkIncident}>
                    Link
                  </button>
                </div>
              </section>
            )}

            {tab === 'Path evidence' && (
              <section className="cnet-section">
                <PhaseList phases={run.phases || []} />
                <p className="cnet-muted">Unknown intermediate hops are explicitly absent — never invented.</p>
                {(run.config_snapshots || []).map((snap) => (
                  <article key={snap.operation_id} className="cnet-snapshot">
                    <Badge tone="static">Static</Badge>
                    <p>{snap.summary}</p>
                    <p className="cnet-muted">Freshness {new Date(snap.freshness_at).toLocaleString()}{snap.stale ? ' · stale' : ''}</p>
                  </article>
                ))}
              </section>
            )}

            {tab === 'Probe details' && (
              <section className="cnet-section">
                <dl className="cnet-review">
                  <div><dt>Provider</dt><dd>{run.provider}</dd></div>
                  <div><dt>Protocol</dt><dd>{run.protocol}</dd></div>
                  <div><dt>Mode</dt><dd>{run.mode}</dd></div>
                  <div><dt>Plan hash</dt><dd className="cnet-mono">{run.plan_hash}</dd></div>
                  <div><dt>Provider operation</dt><dd className="cnet-mono">{run.provider_operation_id || '—'}</dd></div>
                  <div><dt>Started</dt><dd>{run.started_at ? new Date(run.started_at).toLocaleString() : '—'}</dd></div>
                  <div><dt>Finished</dt><dd>{run.finished_at ? new Date(run.finished_at).toLocaleString() : '—'}</dd></div>
                </dl>
                <PhaseList phases={run.phases || []} />
              </section>
            )}

            {tab === 'Compare' && (
              <section className="cnet-section">
                <p className="cnet-muted">{compareNote}</p>
                {!previous ? (
                  <p>No comparable prior run.</p>
                ) : (
                  <div className="cnet-compare">
                    <article>
                      <h3>Current #{run.id}</h3>
                      <Badge tone={verdictTone(run.verdict, run.status)}>{run.headline}</Badge>
                      <PhaseList phases={run.phases || []} />
                    </article>
                    <article>
                      <h3>Previous #{previous.id}</h3>
                      <Badge tone={verdictTone(previous.verdict, previous.status)}>{previous.headline}</Badge>
                      <PhaseList phases={previous.phases || []} />
                    </article>
                  </div>
                )}
              </section>
            )}

            {tab === 'Activity' && (
              <section className="cnet-section">
                <ul className="cnet-activity">
                  {(run.activity || []).map((item, index) => (
                    <li key={`${item.created_at}-${index}`}>
                      <strong>{item.action}</strong>
                      <span className="cnet-muted">{new Date(item.created_at).toLocaleString()}</span>
                      <p>{item.summary}</p>
                    </li>
                  ))}
                  {(run.activity || []).length === 0 && <li className="cnet-muted">No activity yet.</li>}
                </ul>
              </section>
            )}
          </>
        )}

        {drawerPhase && (
          <div className="cnet-drawer-backdrop" onClick={() => setDrawerPhase(null)} role="presentation">
            <aside
              className="cnet-drawer"
              role="dialog"
              aria-modal="true"
              aria-label="Blocking evidence"
              onClick={(e) => e.stopPropagation()}
              onKeyDown={(e) => { if (e.key === 'Escape') setDrawerPhase(null); }}
            >
              <header>
                <h2>Blocking evidence</h2>
                <button type="button" className="btn btn-secondary btn-sm" autoFocus onClick={() => setDrawerPhase(null)}>Close</button>
              </header>
              <p><strong>Phase:</strong> {drawerPhase.phase}</p>
              <p><strong>Direction / scope:</strong> source → {run ? destinationLabel(run) : '—'}</p>
              <p><strong>Protocol:</strong> {run?.protocol}</p>
              <p><strong>Timestamp:</strong> {new Date(drawerPhase.occurred_at).toLocaleString()}</p>
              <p>{drawerPhase.detail}</p>
              {drawerPhase.evidence && <p className="cnet-mono cnet-wrap">{drawerPhase.evidence}</p>}
              <p className="cnet-muted">Read-only explanation. Create a change draft in the existing change flow — no one-click firewall fix.</p>
              <footer>
                <Link className="btn btn-secondary" href="/changes/new">Create change draft</Link>
              </footer>
            </aside>
          </div>
        )}
      </div>
    </DevOpsLayout>
  );
}
