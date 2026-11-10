import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  ExternalIncident,
  ExternalProvider,
  ExternalSubscription,
  ExternalSummary,
  ago,
  collectionHealthLabel,
  componentLabel,
  impactLabel,
  impactTone,
  monitoredScopeLabel,
  canManageExternalStatus,
  operationalToneClass,
  overallExternalStatus,
  providerOperationalStatus,
  regionsLabel,
  relevanceLabel,
} from '../../lib/externalStatus';

const TOKEN_KEY = 'devops_token';

type ViewId = 'now' | 'providers' | 'maintenance' | 'history';

export default function ExternalStatusPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [providers, setProviders] = useState<ExternalProvider[]>([]);
  const [subscriptions, setSubscriptions] = useState<ExternalSubscription[]>([]);
  const [incidents, setIncidents] = useState<ExternalIncident[]>([]);
  const [summary, setSummary] = useState<ExternalSummary>({
    relevant_active: 0,
    mapped_services_potentially_affected: 0,
    upcoming_maintenance: 0,
    stale_sources: 0,
  });
  const [lastChecked, setLastChecked] = useState('');
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [loading, setLoading] = useState(true);
  const [view, setView] = useState<ViewId>('now');
  const [viewAll, setViewAll] = useState(false);
  const [providerFilter, setProviderFilter] = useState('');
  const [environmentFilter, setEnvironmentFilter] = useState('');
  const [refreshState, setRefreshState] = useState('');
  const [historyReport, setHistoryReport] = useState<any>(null);
  const [canManage, setCanManage] = useState(false);
  const [deletingId, setDeletingId] = useState<number | null>(null);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const workspaceEnv = scope.environment || (typeof router.query.environment === 'string' ? router.query.environment : '');

  useEffect(() => {
    if (workspaceEnv && !environmentFilter) setEnvironmentFilter(workspaceEnv);
  }, [environmentFilter, workspaceEnv]);

  useEffect(() => {
    setCanManage(canManageExternalStatus());
  }, []);

  useEffect(() => {
    const tabQuery = typeof router.query.tab === 'string' ? router.query.tab : '';
    if (tabQuery === 'providers') setView('providers');
    else if (tabQuery === 'maintenance') setView('maintenance');
    else if (tabQuery === 'history') setView('history');
    else if (tabQuery === 'relevant' || tabQuery === 'now') setView('now');
  }, [router.query.tab]);

  const load = useCallback(() => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setLoading(true);
    setError('');
    const params = new URLSearchParams();
    if (projectId) params.set('project_id', String(projectId));
    if (providerFilter) params.set('provider', providerFilter);
    if (environmentFilter) params.set('environment', environmentFilter);
    const home = fetch(`${apiUrl}/api/devops/external-status?${params.toString()}`, {
      headers: { Authorization: `Bearer ${token}` },
    }).then((res) => res.json().catch(() => ({})));
    const all = viewAll
      ? fetch(`${apiUrl}/api/devops/external-status/incidents?view=all&${params.toString()}`, {
        headers: { Authorization: `Bearer ${token}` },
      }).then((res) => res.json().catch(() => ({})))
      : Promise.resolve(null);
    Promise.all([home, all])
      .then(([homeBody, allBody]) => {
        setProviders(Array.isArray(homeBody.providers) ? homeBody.providers : []);
        setSubscriptions(Array.isArray(homeBody.subscriptions) ? homeBody.subscriptions : []);
        setSummary(homeBody.summary || {
          relevant_active: 0,
          mapped_services_potentially_affected: 0,
          upcoming_maintenance: 0,
          stale_sources: 0,
        });
        setLastChecked(typeof homeBody.last_checked === 'string' ? homeBody.last_checked : '');
        const rows = viewAll && allBody && Array.isArray(allBody.incidents)
          ? allBody.incidents
          : (Array.isArray(homeBody.incidents) ? homeBody.incidents : []);
        setIncidents(rows);
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'External status could not be loaded'))
      .finally(() => setLoading(false));
  }, [apiUrl, environmentFilter, projectId, providerFilter, viewAll]);

  useEffect(() => { load(); }, [load]);

  useEffect(() => {
    if (view !== 'history') return;
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/external-status/history-report?days=30`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then((res) => res.json().catch(() => ({})))
      .then((body) => setHistoryReport(body.report || null))
      .catch(() => setHistoryReport(null));
  }, [apiUrl, view]);

  const refreshAll = async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !providers.length) {
      setRefreshState('Nothing to refresh yet');
      return;
    }
    setRefreshState('Checking…');
    try {
      for (const provider of providers) {
        await fetch(`${apiUrl}/api/devops/external-status/refresh`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
          body: JSON.stringify({ provider_id: provider.id }),
        });
      }
      setRefreshState('Updated');
      load();
    } catch {
      setRefreshState('Failed');
    }
  };

  const overall = useMemo(
    () => overallExternalStatus(providers, incidents, subscriptions),
    [incidents, providers, subscriptions],
  );

  const disruptions = useMemo(() => (
    incidents.filter((item) => (
      item.status !== 'resolved'
      && item.kind !== 'maintenance'
      && (viewAll || item.relevance === 'relevant_provider_outage' || item.relevance === 'confirmed_resource_impact' || item.relevance === 'scope_unknown')
    ))
  ), [incidents, viewAll]);

  const maintenanceItems = useMemo(() => (
    incidents.filter((item) => item.kind === 'maintenance' && item.status !== 'resolved')
  ), [incidents]);

  const environmentOptions = useMemo(
    () => Array.from(new Set(subscriptions.map((item) => item.environment).filter(Boolean) as string[])),
    [subscriptions],
  );

  const hasProviders = providers.length > 0;

  const providerCards = useMemo(() => providers.map((provider) => {
    const subs = subscriptions.filter((item) => item.provider_id === provider.id);
    const relevantCount = incidents.filter((item) => (
      item.provider_id === provider.id
      && item.status !== 'resolved'
      && item.kind !== 'maintenance'
      && (item.relevance === 'relevant_provider_outage' || item.relevance === 'confirmed_resource_impact')
    )).length;
    const maintenanceCount = incidents.filter((item) => (
      item.provider_id === provider.id
      && item.kind === 'maintenance'
      && item.status !== 'resolved'
    )).length;
    const notifyEnabled = !subs.length || subs.some((sub) => sub.notify_enabled !== false);
    const status = providerOperationalStatus(provider, {
      relevantOutageCount: relevantCount,
      maintenanceCount,
      notifyEnabled,
    });
    return { provider, subs, status, relevantCount };
  }), [incidents, providers, subscriptions]);

  const onScorecard = (kind: 'now' | 'mapped' | 'maintenance' | 'providers') => {
    if (kind === 'maintenance') {
      setView('maintenance');
      return;
    }
    if (kind === 'providers') {
      setView('providers');
      return;
    }
    if (kind === 'mapped') {
      setView('now');
      setViewAll(false);
      return;
    }
    setView('now');
  };

  const deleteProvider = async (provider: ExternalProvider) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !canManage) return;
    const confirmed = window.confirm(
      `Delete ${provider.display_name}? This removes its subscriptions and stored incidents for this provider.`,
    );
    if (!confirmed) return;
    setDeletingId(provider.id);
    setError('');
    setNote('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/external-status/providers/${provider.id}`, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${token}` },
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(typeof body.error === 'string' ? body.error : 'Provider could not be deleted');
      setNote(typeof body.note === 'string' ? body.note : `${provider.display_name} deleted.`);
      if (providerFilter === provider.provider_kind) setProviderFilter('');
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Provider could not be deleted');
    } finally {
      setDeletingId(null);
    }
  };

  return (
    <DevOpsLayout>
      <Head><title>External Status - OpsTrellis</title></Head>
      <div className="portal-page ext-status">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">Operations</span>
            <h1 className="portal-page__title">External Status</h1>
            <p className="portal-page__subtitle">
              Scorecards show whether monitored providers are clear or reporting an outage for your services.
            </p>
            <p className="ext-freshness">
              {overall.label}
              {' · '}Last checked {lastChecked ? ago(lastChecked) : 'not yet'}
              {refreshState ? ` · ${refreshState}` : ''}
            </p>
          </div>
          <div className="portal-page__actions">
            <button
              type="button"
              className="btn btn-secondary"
              onClick={() => void refreshAll()}
              disabled={!hasProviders || refreshState === 'Checking…'}
            >
              {refreshState === 'Checking…' ? 'Checking…' : 'Check now'}
            </button>
            <Link className="btn btn-primary" href="/external-status/onboard">Add provider</Link>
          </div>
        </div>

        {error ? <div className="alert alert-error">{error}</div> : null}
        {note ? <p className="access-hint">{note}</p> : null}

        {!hasProviders && !loading ? (
          <section className="ext-landing-empty">
            <h2>Nothing is being watched yet</h2>
            <p>Add a provider, choose the regions or components you care about, and OpsTrellis will highlight only matching outages.</p>
            <ol className="ext-landing-steps">
              <li>Choose AWS, Azure, GitHub, or a custom status feed</li>
              <li>Pick regions / components and optional internal services</li>
              <li>Get alerts when an outage matches that scope</li>
            </ol>
            <Link className="btn btn-primary" href="/external-status/onboard">Add your first provider</Link>
          </section>
        ) : null}

        {hasProviders ? (
          <>
            <section className="ext-scorecards" aria-label="External status summary">
              <button
                type="button"
                className={`ext-scorecard${summary.relevant_active ? ' ext-scorecard--alert' : ' ext-scorecard--ok'}`}
                onClick={() => onScorecard('now')}
              >
                <strong>{summary.relevant_active}</strong>
                <span>{summary.relevant_active ? 'Active outages for you' : 'No active outages'}</span>
                <small>{summary.relevant_active ? 'Open details below' : 'Providers look clear'}</small>
              </button>
              <button
                type="button"
                className={`ext-scorecard${summary.mapped_services_potentially_affected ? ' ext-scorecard--warn' : ' ext-scorecard--ok'}`}
                onClick={() => onScorecard('mapped')}
              >
                <strong>{summary.mapped_services_potentially_affected}</strong>
                <span>Services linked to outages</span>
                <small>{summary.mapped_services_potentially_affected ? 'Impact not confirmed' : 'None flagged'}</small>
              </button>
              <button
                type="button"
                className={`ext-scorecard${summary.upcoming_maintenance ? ' ext-scorecard--info' : ' ext-scorecard--ok'}`}
                onClick={() => onScorecard('maintenance')}
              >
                <strong>{summary.upcoming_maintenance}</strong>
                <span>Upcoming maintenance</span>
                <small>{summary.upcoming_maintenance ? 'Not an outage' : 'None scheduled'}</small>
              </button>
              <button
                type="button"
                className={`ext-scorecard${summary.stale_sources ? ' ext-scorecard--stale' : ' ext-scorecard--ok'}`}
                onClick={() => onScorecard('providers')}
              >
                <strong>{summary.stale_sources}</strong>
                <span>{summary.stale_sources ? 'Feeds needing attention' : 'Feeds healthy'}</span>
                <small>{summary.stale_sources ? 'Open provider details' : 'Status checks are current'}</small>
              </button>
            </section>

            <div className="ext-simple-nav" role="tablist" aria-label="External status views">
              {([
                ['now', 'Outages'],
                ['providers', 'Providers'],
                ['maintenance', 'Maintenance'],
                ['history', 'History'],
              ] as const).map(([id, label]) => (
                <button
                  key={id}
                  type="button"
                  role="tab"
                  aria-selected={view === id}
                  className={`ext-simple-nav__item${view === id ? ' is-active' : ''}`}
                  onClick={() => {
                    setView(id);
                    if (id === 'now') setViewAll(false);
                  }}
                >
                  {label}
                </button>
              ))}
            </div>

            <div className="ext-simple-filters">
              <label>
                Environment
                <select value={environmentFilter} onChange={(event) => setEnvironmentFilter(event.target.value)}>
                  <option value="">All environments</option>
                  {environmentOptions.map((item) => <option key={item} value={item}>{item}</option>)}
                </select>
              </label>
              <label>
                Provider
                <select value={providerFilter} onChange={(event) => setProviderFilter(event.target.value)}>
                  <option value="">All providers</option>
                  {providers.map((provider) => (
                    <option key={provider.id} value={provider.provider_kind}>{provider.display_name}</option>
                  ))}
                </select>
              </label>
            </div>

            {loading ? <div className="empty-state">Loading…</div> : null}

            {!loading && view === 'now' ? (
              <section className="ext-section">
                <div className="ext-section__head">
                  <h2>Outage details</h2>
                  <p>Open an outage for full provider updates, linked services, and actions.</p>
                </div>

                {!disruptions.length ? (
                  <div className={`ext-clear-scorecard ext-clear-scorecard--${overall.tone}`}>
                    <span className={`ext-badge ${operationalToneClass(overall.tone === 'ok' ? 'ok' : overall.tone)}`}>
                      {overall.tone === 'ok' ? 'No outage' : overall.label}
                    </span>
                    <strong>{overall.tone === 'ok' ? 'Everything looks clear' : overall.detail}</strong>
                    <p>Your monitored providers are not reporting a matching outage right now.</p>
                    <div className="portal-form-actions">
                      <button type="button" className="btn btn-secondary btn-sm" onClick={() => setView('providers')}>View provider details</button>
                      <button type="button" className="btn btn-ghost btn-sm" onClick={() => setViewAll(true)}>Show every provider event</button>
                    </div>
                  </div>
                ) : (
                  <div className="ext-scorecard-grid">
                    {disruptions.map((item) => (
                      <IncidentScorecard key={item.id} item={item} />
                    ))}
                  </div>
                )}

                {viewAll ? (
                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => setViewAll(false)}>
                    Back to matching outages only
                  </button>
                ) : null}
              </section>
            ) : null}

            {!loading && view === 'providers' ? (
              <section className="ext-section">
                <div className="ext-section__head">
                  <h2>Provider details</h2>
                  <p>Each scorecard shows status and feed health. Open details to edit, pause, diagnose, or delete.</p>
                </div>
                {!providerCards.length ? (
                  <p className="access-hint">No providers match the current filters.</p>
                ) : (
                  <div className="ext-scorecard-grid">
                    {providerCards.map(({ provider, subs, status }) => (
                      <article key={provider.id} className={`ext-detail-scorecard ext-detail-scorecard--${status.tone}`}>
                        <div className="ext-detail-scorecard__top">
                          <h3>{provider.display_name}</h3>
                          <span className={`ext-badge ${operationalToneClass(status.tone)}`}>{status.label}</span>
                        </div>
                        <p className="ext-detail-scorecard__scope">
                          {subs.map((sub) => monitoredScopeLabel(sub, provider)).join('; ') || 'Scope not set'}
                        </p>
                        <p className="ext-detail-scorecard__copy">{status.detail}</p>
                        <dl className="ext-detail-scorecard__meta">
                          <div>
                            <dt>Feed</dt>
                            <dd>
                              <span className={`ext-badge ${provider.collection_state === 'ok' || provider.collection_state === 'current' ? 'ext-badge--ok' : 'ext-badge--stale'}`}>
                                {collectionHealthLabel(provider.collection_state)}
                              </span>
                            </dd>
                          </div>
                          <div>
                            <dt>Last checked</dt>
                            <dd>{ago(provider.last_attempt_at || provider.last_success_at)}</dd>
                          </div>
                        </dl>
                        <div className="portal-form-actions">
                          <Link className="btn btn-primary btn-sm" href={`/external-status/providers/${provider.id}`}>
                            View details
                          </Link>
                          {status.tone === 'disruption' ? (
                            <button
                              type="button"
                              className="btn btn-secondary btn-sm"
                              onClick={() => {
                                setProviderFilter(provider.provider_kind);
                                setView('now');
                              }}
                            >
                              Open outage
                            </button>
                          ) : null}
                          {canManage ? (
                            <button
                              type="button"
                              className="btn btn-ghost btn-sm"
                              onClick={() => void deleteProvider(provider)}
                              disabled={deletingId === provider.id}
                            >
                              {deletingId === provider.id ? 'Deleting…' : 'Delete'}
                            </button>
                          ) : null}
                        </div>
                      </article>
                    ))}
                  </div>
                )}
              </section>
            ) : null}

            {!loading && view === 'maintenance' ? (
              <section className="ext-section">
                <div className="ext-section__head">
                  <h2>Maintenance details</h2>
                  <p>Scheduled provider work. This is not treated as an outage.</p>
                </div>
                {!maintenanceItems.length ? (
                  <div className="ext-clear-scorecard ext-clear-scorecard--ok">
                    <span className={`ext-badge ${operationalToneClass('ok')}`}>None scheduled</span>
                    <strong>No upcoming maintenance in this view</strong>
                  </div>
                ) : (
                  <div className="ext-scorecard-grid">
                    {maintenanceItems.map((item) => (
                      <IncidentScorecard key={item.id} item={item} />
                    ))}
                  </div>
                )}
              </section>
            ) : null}

            {!loading && view === 'history' ? (
              <section className="ext-section">
                <div className="ext-section__head">
                  <h2>History details · last 30 days</h2>
                  <p>How often providers reported issues that matched your scope.</p>
                </div>
                {historyReport ? (
                  <>
                    <section className="ext-scorecards" aria-label="History summary">
                      <div className="ext-scorecard">
                        <strong>{historyReport.total_incidents || 0}</strong>
                        <span>All provider events</span>
                      </div>
                      <div className="ext-scorecard">
                        <strong>{historyReport.total_relevant || 0}</strong>
                        <span>Matched your scope</span>
                      </div>
                      <div className="ext-scorecard">
                        <strong>{historyReport.total_resolved || 0}</strong>
                        <span>Resolved</span>
                      </div>
                    </section>
                    <div className="ext-scorecard-grid">
                      {(historyReport.by_provider || []).map((row: any) => (
                        <article key={row.provider} className="ext-detail-scorecard">
                          <div className="ext-detail-scorecard__top">
                            <h3>{row.provider}</h3>
                          </div>
                          <dl className="ext-detail-scorecard__meta">
                            <div>
                              <dt>Events</dt>
                              <dd>{row.incidents}</dd>
                            </div>
                            <div>
                              <dt>Matched you</dt>
                              <dd>{row.relevant}</dd>
                            </div>
                          </dl>
                        </article>
                      ))}
                      {!(historyReport.by_provider || []).length ? (
                        <p className="access-hint">No history in this window.</p>
                      ) : null}
                    </div>
                  </>
                ) : (
                  <p className="access-hint">History is loading…</p>
                )}
              </section>
            ) : null}
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}

function IncidentScorecard({ item }: { item: ExternalIncident }) {
  const stale = ['failed', 'stale', 'not_connected'].includes(item.collection_state);
  return (
    <article className="ext-detail-scorecard ext-detail-scorecard--incident">
      <div className="ext-detail-scorecard__top">
        <span className={`ext-badge ${impactTone(item.impact, item.collection_state)}`}>{impactLabel(item.impact)}</span>
        <span className="ext-badge ext-badge--neutral">{item.provider_name}</span>
      </div>
      <h3>{item.title}</h3>
      <p className="ext-detail-scorecard__scope">
        {regionsLabel(item.affected_regions)}
        {item.affected_components?.length ? ` · ${item.affected_components.map(componentLabel).join(', ')}` : ''}
      </p>
      <p className="ext-detail-scorecard__copy">
        {item.match_reason || relevanceLabel(item.relevance)}
        {item.mapped_service_count
          ? ` · ${item.mapped_service_count} linked service${item.mapped_service_count === 1 ? '' : 's'} (impact not confirmed)`
          : ''}
      </p>
      <p className="access-hint">
        Updated {ago(item.updated_at_source)}
        {stale ? ' · Feed not current' : ''}
      </p>
      <div className="portal-form-actions">
        <Link className="btn btn-primary btn-sm" href={`/external-status/${item.id}`}>View details</Link>
        {item.source_url ? (
          <a className="btn btn-ghost btn-sm" href={item.source_url} target="_blank" rel="noreferrer">Official page</a>
        ) : null}
        {item.provider_id ? (
          <Link className="btn btn-secondary btn-sm" href={`/external-status/providers/${item.provider_id}`}>Provider details</Link>
        ) : null}
      </div>
    </article>
  );
}
