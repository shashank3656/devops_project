import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { FormEvent, useCallback, useEffect, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import {
  ExternalIncident,
  ago,
  componentLabel,
  impactLabel,
  impactTone,
  incidentScopeLabel,
  isOpaqueComponentId,
  known,
  readableComponents,
  relevanceLabel,
} from '../../lib/externalStatus';

const TOKEN_KEY = 'devops_token';

type DetailTab = 'overview' | 'updates' | 'dependencies' | 'activity';

type Dependency = {
  service_name: string;
  team_name?: string;
  environment?: string;
  relevance?: string;
  match_reason?: string;
  observed_health?: string;
  service_impact?: string;
  note?: string;
};

type Update = {
  external_update_id: string;
  status: string;
  body: string;
  observed_at: string;
};

type LinkedIncident = {
  internal_incident_id: number;
  incident_number?: string;
  status?: string;
  summary?: string;
  link_type?: string;
};

type ActivityItem = {
  kind: string;
  detail: string;
  created_at: string;
};

export default function ExternalStatusDetailPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const raw = Array.isArray(router.query.id) ? router.query.id[0] : router.query.id;
  const id = Number.parseInt(raw || '', 10);
  const [incident, setIncident] = useState<ExternalIncident | null>(null);
  const [updates, setUpdates] = useState<Update[]>([]);
  const [dependencies, setDependencies] = useState<Dependency[]>([]);
  const [links, setLinks] = useState<LinkedIncident[]>([]);
  const [activity, setActivity] = useState<ActivityItem[]>([]);
  const [serviceImpact, setServiceImpact] = useState('Not confirmed');
  const [providerReportsOutage, setProviderReportsOutage] = useState(false);
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [loading, setLoading] = useState(true);
  const [tab, setTab] = useState<DetailTab>('overview');
  const [linkId, setLinkId] = useState('');
  const [busy, setBusy] = useState('');

  const load = useCallback(() => {
    if (!Number.isFinite(id) || id <= 0) return;
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setLoading(true);
    fetch(`${apiUrl}/api/devops/external-status/incidents/${id}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then(async (res) => {
        const body = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Incident could not be loaded');
        setIncident(body.incident || null);
        setUpdates(Array.isArray(body.updates) ? body.updates : []);
        setDependencies(Array.isArray(body.dependencies) ? body.dependencies : []);
        setLinks(Array.isArray(body.links) ? body.links : []);
        setActivity(Array.isArray(body.activity) ? body.activity : []);
        setServiceImpact(typeof body.service_impact === 'string' ? body.service_impact : 'Not confirmed');
        setProviderReportsOutage(Boolean(body.provider_reports_outage));
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'Incident could not be loaded'))
      .finally(() => setLoading(false));
  }, [apiUrl, id]);

  useEffect(() => { load(); }, [load]);

  const createInternal = async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setBusy('create');
    setError('');
    setNote('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/external-status/incidents/${id}/create-internal`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: '{}',
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Could not create internal incident');
      setNote(typeof body.note === 'string' ? body.note : 'Internal incident created and linked.');
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not create internal incident');
    } finally {
      setBusy('');
    }
  };

  const linkInternal = async (event: FormEvent) => {
    event.preventDefault();
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    const internalId = Number.parseInt(linkId, 10);
    if (!Number.isFinite(internalId) || internalId <= 0) {
      setError('Enter a valid internal incident id');
      return;
    }
    setBusy('link');
    setError('');
    setNote('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/external-status/incidents/${id}/link`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ internal_incident_id: internalId }),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Could not link incident');
      setNote(typeof body.note === 'string' ? body.note : 'Linked.');
      setLinkId('');
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not link incident');
    } finally {
      setBusy('');
    }
  };

  const latest = updates[0];
  const readableComponentNames = readableComponents(incident?.affected_components);
  const component = componentLabel(readableComponentNames[0] || incident?.kind);
  const opaqueComponentIds = (incident?.affected_components || []).filter((item) => isOpaqueComponentId(item));

  return (
    <DevOpsLayout>
      <Head><title>{incident ? incident.title : 'Provider incident'} - OpsTrellis</title></Head>
      <div className="portal-page ext-status">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">External Status</span>
            <h1 className="portal-page__title">{incident ? incident.title : 'Provider incident'}</h1>
            {incident ? (
              <>
                <div className="ext-detail-header-meta">
                  <span className={`ext-badge ${impactTone(incident.impact, incident.collection_state)}`}>
                    {impactLabel(incident.impact)}
                  </span>
                  <span className="ext-badge ext-badge--neutral">{incident.provider_name} · {component}</span>
                  <span className="ext-badge ext-badge--neutral">{known(incident.status)}</span>
                  {incident.source_url ? (
                    <a href={incident.source_url} target="_blank" rel="noreferrer">Official source ↗</a>
                  ) : null}
                </div>
                <p className="ext-status-caption">Impact in your monitored scope</p>
              </>
            ) : null}
          </div>
          <Link className="btn btn-secondary" href="/external-status">Back</Link>
        </div>

        {error ? <div className="alert alert-error">{error}</div> : null}
        {note ? <p className="access-hint">{note}</p> : null}
        {loading ? <div className="empty-state">Loading incident…</div> : null}

        {!loading && incident ? (
          <>
            <section className="ext-impact-split" aria-label="Impact distinction">
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">Provider reports an outage</span>
                <strong>{providerReportsOutage ? 'Yes' : incident.kind === 'maintenance' ? 'Maintenance' : 'No active outage report'}</strong>
              </div>
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">Your service impact</span>
                <strong className={serviceImpact === 'Confirmed' ? 'ext-text--major' : serviceImpact === 'Recovered' ? 'ext-text--ok' : 'ext-text--warn'}>
                  {serviceImpact}
                </strong>
              </div>
            </section>

            <div className="portal-tabs" role="tablist">
              {([
                ['overview', 'Overview'],
                ['updates', 'Provider updates'],
                ['dependencies', 'Dependencies'],
                ['activity', 'Activity'],
              ] as const).map(([tabId, label]) => (
                <button key={tabId} type="button" className={`btn btn-secondary${tab === tabId ? ' is-active' : ''}`} onClick={() => setTab(tabId)}>{label}</button>
              ))}
            </div>

            {tab === 'overview' ? (
              <section className="portal-surface">
                <h2 className="portal-surface__title">Scope</h2>
                <dl className="ext-settings-grid">
                  <div>
                    <dt>Scope</dt>
                    <dd>
                      {incidentScopeLabel(incident.affected_regions, {
                        scopeConfidence: incident.scope_confidence,
                        matchReason: incident.match_reason,
                      })}
                    </dd>
                  </div>
                  <div>
                    <dt>Components</dt>
                    <dd>{readableComponentNames.map(componentLabel).join(', ') || 'Unknown'}</dd>
                  </div>
                  <div className="ext-settings-grid__wide">
                    <dt>Why it matches</dt>
                    <dd>{incident.match_reason || relevanceLabel(incident.relevance)}</dd>
                  </div>
                  <div><dt>Relevance</dt><dd>{relevanceLabel(incident.relevance)}</dd></div>
                  <div><dt>Source freshness</dt><dd>{known(incident.collection_state)}</dd></div>
                  {opaqueComponentIds.length ? (
                    <div className="ext-settings-grid__wide">
                      <dt>Technical component IDs</dt>
                      <dd><code>{opaqueComponentIds.join(', ')}</code></dd>
                    </div>
                  ) : null}
                </dl>

                <h2 className="portal-surface__title">Latest update</h2>
                {latest ? (
                  <div className="ext-update-card">
                    <p className="ext-update-card__meta">{known(latest.status)} · {ago(latest.observed_at)}</p>
                    <p>{latest.body || 'No message body from the provider.'}</p>
                    {['failed', 'stale'].includes(incident.collection_state) ? (
                      <p className="access-hint">Latest status could not be verified. Showing the last known update.</p>
                    ) : null}
                  </div>
                ) : (
                  <p className="access-hint">No provider updates stored yet.</p>
                )}

                <h2 className="portal-surface__title">Linked internal incidents</h2>
                {!links.length ? <p className="access-hint">No linked internal incidents yet. Link an existing ticket before creating a new one when possible.</p> : null}
                <ul className="ext-activity">
                  {links.map((link) => (
                    <li key={link.internal_incident_id}>
                      <Link href={`/incidents/${link.internal_incident_id}`}>
                        {link.incident_number || `Incident #${link.internal_incident_id}`}
                      </Link>
                      {' · '}{known(link.status)} · {link.link_type || 'linked'}
                      {link.summary ? ` — ${link.summary}` : ''}
                    </li>
                  ))}
                </ul>

                <form className="ext-link-form" onSubmit={linkInternal}>
                  <label className="label">
                    Link existing internal incident id
                    <input className="input" value={linkId} onChange={(event) => setLinkId(event.target.value)} placeholder="e.g. 42" />
                  </label>
                  <div className="portal-form-actions">
                    <button type="submit" className="btn btn-secondary" disabled={busy === 'link'}>{busy === 'link' ? 'Linking…' : 'Link existing incident'}</button>
                    <button type="button" className="btn btn-primary" disabled={busy === 'create'} onClick={() => void createInternal()}>
                      {busy === 'create' ? 'Creating…' : 'Create incident'}
                    </button>
                    <Link className="btn btn-ghost" href="/notification-settings">Notification preferences</Link>
                  </div>
                </form>
                <p className="access-hint">Provider resolution updates linked timelines but does not automatically resolve internal incidents.</p>
              </section>
            ) : null}

            {tab === 'updates' ? (
              <section className="portal-surface">
                <h2 className="portal-surface__title">Provider updates</h2>
                {!updates.length ? <p className="access-hint">No provider updates stored yet.</p> : null}
                <ol className="ext-timeline">
                  {updates.map((update) => (
                    <li key={`${update.external_update_id}-${update.observed_at}`}>
                      <div className="ext-timeline__stamp">{ago(update.observed_at)}</div>
                      <div className="ext-timeline__body">
                        <strong>{known(update.status)}</strong>
                        <p>{update.body || 'No message body from the provider.'}</p>
                      </div>
                    </li>
                  ))}
                </ol>
              </section>
            ) : null}

            {tab === 'dependencies' ? (
              <section className="portal-surface">
                <h2 className="portal-surface__title">Dependencies</h2>
                {!dependencies.length ? <p className="access-hint">No mapped internal services for this match.</p> : null}
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Internal service</th>
                        <th>Environment</th>
                        <th>Owner</th>
                        <th>Observed internal health</th>
                        <th>Service impact</th>
                      </tr>
                    </thead>
                    <tbody>
                      {dependencies.map((dep, index) => (
                        <tr key={`${dep.service_name}-${index}`}>
                          <td>{dep.service_name}</td>
                          <td>{known(dep.environment)}</td>
                          <td>{known(dep.team_name)}</td>
                          <td>{known(dep.observed_health)}</td>
                          <td>{known(dep.service_impact)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                <p className="access-hint">Provider severity stays separate from internal service health. A provider outage alone does not mark a service as down.</p>
              </section>
            ) : null}

            {tab === 'activity' ? (
              <section className="portal-surface">
                <h2 className="portal-surface__title">Activity</h2>
                <ul className="ext-activity">
                  <li>Incident opened in OpsTrellis when first matched · {ago(incident.started_at)}</li>
                  <li>Last provider update · {ago(incident.updated_at_source)}</li>
                  <li>Relevance · {relevanceLabel(incident.relevance)}</li>
                  {incident.resolved_at ? <li>Provider resolved · {ago(incident.resolved_at)}. Internal incidents are not auto-closed.</li> : null}
                  {activity.map((item, index) => (
                    <li key={`${item.kind}-${index}`}>{item.detail} · {ago(item.created_at)}</li>
                  ))}
                </ul>
              </section>
            ) : null}
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
