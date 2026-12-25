import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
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

type DetailTab = 'overview' | 'response' | 'updates' | 'dependencies' | 'activity';

type Dependency = {
  service_name: string;
  service_id?: number | null;
  team_name?: string;
  project_id?: number | null;
  project_name?: string;
  project_code?: string;
  environment?: string;
  relevance?: string;
  match_reason?: string;
  observed_health?: string;
  service_impact?: string;
  exposure?: string;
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

type ResponseContext = {
  project_id?: number | null;
  project_name?: string;
  project_code?: string;
  owner_team?: string;
  primary_service?: string;
  recommended_action?: string;
  draft_summary?: string;
  draft_notes?: string;
  oncall?: {
    available?: boolean;
    date?: string;
    contacts?: Array<{ team_name?: string; name?: string; role?: string; user_id?: number }>;
  };
  runbooks?: Array<{ id: number; title: string; service?: string; link_url?: string; project_id?: number }>;
  candidate_incidents?: Array<{
    id: number;
    incident_number?: string;
    summary?: string;
    status?: string;
    service?: string;
    environment?: string;
    project_name?: string;
  }>;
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
  const [response, setResponse] = useState<ResponseContext | null>(null);
  const [serviceImpact, setServiceImpact] = useState('Potentially affected');
  const [potentialExposure, setPotentialExposure] = useState(0);
  const [confirmedImpactCount, setConfirmedImpactCount] = useState(0);
  const [providerReportsOutage, setProviderReportsOutage] = useState(false);
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [loading, setLoading] = useState(true);
  const [tab, setTab] = useState<DetailTab>('overview');
  const [linkId, setLinkId] = useState('');
  const [busy, setBusy] = useState('');

  const applyDetail = useCallback((body: any) => {
    setIncident(body.incident || null);
    setUpdates(Array.isArray(body.updates) ? body.updates : []);
    setDependencies(Array.isArray(body.dependencies) ? body.dependencies : []);
    setLinks(Array.isArray(body.links) ? body.links : []);
    setActivity(Array.isArray(body.activity) ? body.activity : []);
    setResponse(body.response || null);
    setServiceImpact(typeof body.service_impact === 'string' ? body.service_impact : 'Potentially affected');
    setPotentialExposure(Number(body.potential_exposure) || 0);
    setConfirmedImpactCount(Number(body.confirmed_impact_count) || 0);
    setProviderReportsOutage(Boolean(body.provider_reports_outage));
  }, []);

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
        applyDetail(body);
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'Incident could not be loaded'))
      .finally(() => setLoading(false));
  }, [apiUrl, applyDetail, id]);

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
        body: JSON.stringify({
          status: 'draft',
          summary: response?.draft_summary || incident?.title || '',
          notes: response?.draft_notes || '',
          service: response?.primary_service || '',
          project_id: response?.project_id || undefined,
        }),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Could not create internal incident');
      if (body.already_linked) {
        setNote(typeof body.note === 'string' ? body.note : 'An internal incident is already linked.');
        if (Array.isArray(body.links)) setLinks(body.links);
      } else {
        setNote(typeof body.note === 'string' ? body.note : 'Draft created and linked.');
        load();
      }
      setTab('response');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not create internal incident');
    } finally {
      setBusy('');
    }
  };

  const linkInternal = async (event: FormEvent, explicitId?: number) => {
    event.preventDefault();
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    const internalId = explicitId || Number.parseInt(linkId, 10);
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
      setTab('response');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not link incident');
    } finally {
      setBusy('');
    }
  };

  const confirmImpact = async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setBusy('confirm');
    setError('');
    setNote('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/external-status/incidents/${id}/confirm-impact`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ note: 'Impact confirmed from External Status response panel.' }),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Could not confirm impact');
      setNote(typeof body.note === 'string' ? body.note : 'Impact confirmed.');
      if (body.detail) applyDetail(body.detail);
      else load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not confirm impact');
    } finally {
      setBusy('');
    }
  };

  const latest = updates[0];
  const readableComponentNames = readableComponents(incident?.affected_components);
  const component = componentLabel(readableComponentNames[0] || incident?.kind);
  const opaqueComponentIds = (incident?.affected_components || []).filter((item) => isOpaqueComponentId(item));
  const candidates = useMemo(
    () => (response?.candidate_incidents || []).filter((item) => !links.some((link) => link.internal_incident_id === item.id)),
    [links, response?.candidate_incidents],
  );

  const providerStatusLabel = providerReportsOutage
    ? 'Provider outage reported'
    : incident?.kind === 'maintenance'
      ? 'Provider maintenance'
      : 'No active provider outage';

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
          <div className="portal-page__actions">
            <button type="button" className="btn btn-primary" onClick={() => setTab('response')}>
              Open response panel
            </button>
            <Link className="btn btn-secondary" href="/external-status">Back</Link>
          </div>
        </div>

        {error ? <div className="alert alert-error">{error}</div> : null}
        {note ? <p className="access-hint">{note}</p> : null}
        {loading ? <div className="empty-state">Loading incident…</div> : null}

        {!loading && incident ? (
          <>
            <section className="ext-impact-split ext-impact-split--three" aria-label="Status distinction">
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">1. Provider status</span>
                <strong>{providerStatusLabel}</strong>
                <p className="access-hint">What the provider reports. Separate from your services.</p>
              </div>
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">2. Potential exposure</span>
                <strong>{potentialExposure || dependencies.length || 0} mapped service{(potentialExposure || dependencies.length || 0) === 1 ? '' : 's'}</strong>
                <p className="access-hint">Potentially affected until internal monitoring confirms impact.</p>
              </div>
              <div className="ext-impact-panel">
                <span className="ext-impact-panel__label">3. Confirmed internal impact</span>
                <strong className={serviceImpact === 'Confirmed' ? 'ext-text--major' : serviceImpact === 'Recovered' ? 'ext-text--ok' : 'ext-text--warn'}>
                  {serviceImpact === 'Confirmed'
                    ? `${confirmedImpactCount || 1} confirmed`
                    : serviceImpact}
                </strong>
                <p className="access-hint">Only flips when operators confirm, not from the provider feed alone.</p>
              </div>
            </section>

            <div className="portal-tabs" role="group" aria-label="What to show">
              {([
                ['overview', 'Overview'],
                ['response', 'Response'],
                ['updates', 'Provider updates'],
                ['dependencies', 'Dependencies'],
                ['activity', 'Activity'],
              ] as const).map(([tabId, label]) => (
                <button key={tabId} type="button" aria-pressed={tab === tabId} className={`btn btn-secondary${tab === tabId ? ' is-active' : ''}`} onClick={() => setTab(tabId)}>{label}</button>
              ))}
            </div>

            {tab === 'overview' ? (
              <section className="portal-surface">
                <h2 className="portal-surface__title">Why this matches your subscription</h2>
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
                    <dt>Match reason</dt>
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

                <h2 className="portal-surface__title">Potentially affected services</h2>
                {!dependencies.length ? (
                  <p className="access-hint">No mapped internal services for this match. Map dependencies on the provider subscription to see exposure here.</p>
                ) : (
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>Service</th>
                          <th>Project</th>
                          <th>Owner</th>
                          <th>Exposure</th>
                          <th>Observed health</th>
                        </tr>
                      </thead>
                      <tbody>
                        {dependencies.slice(0, 6).map((dep, index) => (
                          <tr key={`${dep.service_name}-${index}`}>
                            <td>
                              <strong>{dep.service_name}</strong>
                              <div className="access-hint">{known(dep.environment)}</div>
                            </td>
                            <td>{known(dep.project_name || dep.project_code)}</td>
                            <td>{known(dep.team_name)}</td>
                            <td>{known(dep.exposure || dep.service_impact)}</td>
                            <td>{known(dep.observed_health)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}

                <h2 className="portal-surface__title">Latest provider update</h2>
                {latest ? (
                  <div className="ext-update-card">
                    <p className="ext-update-card__meta">{known(latest.status)} · {ago(latest.observed_at)}</p>
                    <p>{latest.body || 'No message body from the provider.'}</p>
                  </div>
                ) : (
                  <p className="access-hint">No provider updates stored yet.</p>
                )}

                <div className="portal-form-actions">
                  <button type="button" className="btn btn-primary" onClick={() => setTab('response')}>Continue to response panel</button>
                  {serviceImpact !== 'Confirmed' && serviceImpact !== 'Recovered' ? (
                    <button type="button" className="btn btn-secondary" onClick={() => void confirmImpact()} disabled={busy === 'confirm'}>
                      {busy === 'confirm' ? 'Confirming…' : 'Confirm internal impact'}
                    </button>
                  ) : null}
                </div>
              </section>
            ) : null}

            {tab === 'response' ? (
              <section className="portal-surface ext-response-panel">
                <h2 className="portal-surface__title">Incident response</h2>
                <p className="access-hint">{response?.recommended_action || 'Coordinate response using mapped owners and linked incidents.'}</p>

                <dl className="ext-settings-grid">
                  <div>
                    <dt>Responsible team</dt>
                    <dd>{known(response?.owner_team || dependencies[0]?.team_name)}</dd>
                  </div>
                  <div>
                    <dt>Project</dt>
                    <dd>{known(response?.project_name || response?.project_code)}</dd>
                  </div>
                  <div>
                    <dt>Primary service</dt>
                    <dd>{known(response?.primary_service)}</dd>
                  </div>
                  <div className="ext-settings-grid__wide">
                    <dt>On-call now</dt>
                    <dd>
                      {response?.oncall?.available && response.oncall.contacts?.length ? (
                        <ul className="ext-response-list">
                          {response.oncall.contacts.map((contact, index) => (
                            <li key={`${contact.name}-${index}`}>
                              <strong>{contact.name}</strong>
                              {contact.team_name ? ` · ${contact.team_name}` : ''}
                              {contact.role ? ` · ${contact.role}` : ''}
                            </li>
                          ))}
                        </ul>
                      ) : (
                        'No on-call contact configured for this project.'
                      )}
                    </dd>
                  </div>
                  <div className="ext-settings-grid__wide">
                    <dt>Recommended runbooks</dt>
                    <dd>
                      {response?.runbooks?.length ? (
                        <ul className="ext-response-list">
                          {response.runbooks.map((book) => (
                            <li key={book.id}>
                              {book.link_url ? (
                                <a href={book.link_url} target="_blank" rel="noreferrer">{book.title}</a>
                              ) : book.title}
                              {book.service ? ` · ${book.service}` : ''}
                            </li>
                          ))}
                        </ul>
                      ) : (
                        'No project runbooks matched these services yet.'
                      )}
                    </dd>
                  </div>
                </dl>

                <h3 className="portal-surface__title">Linked internal incidents</h3>
                {!links.length ? <p className="access-hint">None linked yet. Prefer linking an existing ticket before creating a draft.</p> : null}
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

                {candidates.length ? (
                  <>
                    <h3 className="portal-surface__title">Open incidents you can link</h3>
                    <ul className="ext-response-list">
                      {candidates.map((item) => (
                        <li key={item.id} className="ext-response-candidate">
                          <div>
                            <strong>{item.incident_number || `#${item.id}`}</strong>
                            {' · '}{known(item.status)}
                            {item.summary ? ` — ${item.summary}` : ''}
                            <div className="access-hint">
                              {[item.project_name, item.service, item.environment].filter(Boolean).join(' · ')}
                            </div>
                          </div>
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            disabled={busy === 'link'}
                            onClick={(event) => void linkInternal(event, item.id)}
                          >
                            Link
                          </button>
                        </li>
                      ))}
                    </ul>
                  </>
                ) : null}

                <form className="ext-link-form" onSubmit={(event) => void linkInternal(event)}>
                  <label className="label">
                    Or paste an internal incident id
                    <input className="input" value={linkId} onChange={(event) => setLinkId(event.target.value)} placeholder="e.g. 42" />
                  </label>
                  <div className="portal-form-actions">
                    <button type="submit" className="btn btn-secondary" disabled={busy === 'link'}>
                      {busy === 'link' ? 'Linking…' : 'Link existing incident'}
                    </button>
                    <button type="button" className="btn btn-primary" disabled={busy === 'create'} onClick={() => void createInternal()}>
                      {busy === 'create' ? 'Creating draft…' : 'Create prefilled draft'}
                    </button>
                    {serviceImpact !== 'Confirmed' && serviceImpact !== 'Recovered' ? (
                      <button type="button" className="btn btn-ghost" disabled={busy === 'confirm'} onClick={() => void confirmImpact()}>
                        {busy === 'confirm' ? 'Confirming…' : 'Confirm internal impact'}
                      </button>
                    ) : null}
                  </div>
                </form>
                <p className="access-hint">
                  Drafts are prefilled from this provider incident and stay linked. Provider recovery does not auto-resolve internal incidents.
                </p>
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
                <h2 className="portal-surface__title">Dependency impact mapping</h2>
                {!dependencies.length ? <p className="access-hint">No mapped internal services for this match.</p> : null}
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Internal service</th>
                        <th>Project</th>
                        <th>Environment</th>
                        <th>Owner</th>
                        <th>Observed internal health</th>
                        <th>Exposure</th>
                      </tr>
                    </thead>
                    <tbody>
                      {dependencies.map((dep, index) => (
                        <tr key={`${dep.service_name}-${index}`}>
                          <td>{dep.service_name}</td>
                          <td>{known(dep.project_name || dep.project_code)}</td>
                          <td>{known(dep.environment)}</td>
                          <td>{known(dep.team_name)}</td>
                          <td>{known(dep.observed_health)}</td>
                          <td>{known(dep.exposure || dep.service_impact)}</td>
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
