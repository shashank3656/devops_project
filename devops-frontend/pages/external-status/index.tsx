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
  const [loading, setLoading] = useState(true);
  const [view, setView] = useState<ViewId>('now');
  const [viewAll, setViewAll] = useState(false);
  const [providerFilter, setProviderFilter] = useState('');
  const [environmentFilter, setEnvironmentFilter] = useState('');
  const [refreshState, setRefreshState] = useState('');
  const [historyReport, setHistoryReport] = useState<any>(null);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const workspaceEnv = scope.environment || (typeof router.query.environment === 'string' ? router.query.environment : '');

  useEffect(() => {
    if (workspaceEnv && !environmentFilter) setEnvironmentFilter(workspaceEnv);
  }, [environmentFilter, workspaceEnv]);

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

  const attentionProviders = useMemo(
    () => providers.filter((provider) => ['failed', 'stale', 'not_connected'].includes(provider.collection_state)),
    [providers],
  );

  const environmentOptions = useMemo(
    () => Array.from(new Set(subscriptions.map((item) => item.environment).filter(Boolean) as string[])),
    [subscriptions],
  );

  const hasProviders = providers.length > 0;

  const providerRows = useMemo(() => providers.map((provider) => {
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
    return { provider, subs, status };
  }), [incidents, providers, subscriptions]);

  const headline = (() => {
    if (!hasProviders) return 'Add a cloud or SaaS provider to start watching for outages.';
    if (overall.tone === 'ok') return 'No outage matches what you monitor.';
    if (overall.tone === 'disruption') return 'A provider outage matches your monitored services.';
    if (overall.tone === 'attention') return 'Some provider feeds need a check before status is trustworthy.';
    if (overall.tone === 'maintenance') return 'No outage right now. Maintenance is coming up.';
    if (overall.tone === 'paused') return 'Monitoring is paused.';
    return 'Waiting for the first status check.';
  })();

  return (
    <DevOpsLayout>
      <Head><title>External Status - OpsTrellis</title></Head>
      <div className="portal-page ext-status">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">Operations</span>
            <h1 className="portal-page__title">External Status</h1>
            <p className="portal-page__subtitle">
              Watches AWS, Azure, GitHub, and other providers for outages that affect your services.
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
            <section className={`ext-status-hero ext-status-hero--${overall.tone}`} aria-live="polite">
              <div className="ext-status-hero__copy">
                <span className={`ext-badge ${operationalToneClass(overall.tone)}`}>{overall.label}</span>
                <h2>{headline}</h2>
                <p>
                  Last checked {lastChecked ? ago(lastChecked) : 'not yet'}.
                  {refreshState ? ` ${refreshState}.` : ''}
                  {' '}A provider outage does not automatically mark your own services as down.
                </p>
              </div>
              <div className="ext-status-hero__stats" aria-label="Quick counts">
                <button type="button" className="ext-status-stat" onClick={() => setView('now')}>
                  <strong>{summary.relevant_active}</strong>
                  <span>Outages for you</span>
                </button>
                <button type="button" className="ext-status-stat" onClick={() => setView('maintenance')}>
                  <strong>{summary.upcoming_maintenance}</strong>
                  <span>Maintenance</span>
                </button>
                <button type="button" className="ext-status-stat" onClick={() => { setView('providers'); }}>
                  <strong>{summary.stale_sources}</strong>
                  <span>Feeds to fix</span>
                </button>
              </div>
            </section>

            <div className="ext-simple-nav" role="tablist" aria-label="External status views">
              {([
                ['now', 'Right now'],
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
                  {id === 'now' && summary.relevant_active ? ` (${summary.relevant_active})` : ''}
                  {id === 'maintenance' && summary.upcoming_maintenance ? ` (${summary.upcoming_maintenance})` : ''}
                  {id === 'providers' && summary.stale_sources ? ` (${summary.stale_sources})` : ''}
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
                  <h2>What needs attention</h2>
                  <p>Only outages that match your monitored regions and services.</p>
                </div>

                {attentionProviders.length ? (
                  <div className="ext-callout ext-callout--warn">
                    <strong>{attentionProviders.length === 1 ? '1 provider feed needs a check' : `${attentionProviders.length} provider feeds need a check`}</strong>
                    <p>Until those feeds are current, their status is not confirmed.</p>
                    <button type="button" className="btn btn-secondary btn-sm" onClick={() => setView('providers')}>Open providers</button>
                  </div>
                ) : null}

                {!disruptions.length ? (
                  <div className="ext-clear-panel">
                    <span className={`ext-badge ${operationalToneClass('ok')}`}>No outage</span>
                    <h3>Nothing needs attention</h3>
                    <p>Your monitored providers are not reporting a matching outage right now.</p>
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => setViewAll(true)}>Show every provider event</button>
                  </div>
                ) : (
                  <ul className="ext-plain-list">
                    {disruptions.map((item) => (
                      <li key={item.id}>
                        <IncidentRow item={item} />
                      </li>
                    ))}
                  </ul>
                )}

                {viewAll ? (
                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => setViewAll(false)}>
                    Back to matching outages only
                  </button>
                ) : null}

                <div className="ext-section__head ext-section__head--spaced">
                  <h2>What you are watching</h2>
                  <p>Quick view of each connected provider.</p>
                </div>
                <ProviderTable rows={providerRows} onOpenOutages={(kind) => {
                  setProviderFilter(kind);
                  setView('now');
                }}
                />
              </section>
            ) : null}

            {!loading && view === 'providers' ? (
              <section className="ext-section">
                <div className="ext-section__head">
                  <h2>Providers</h2>
                  <p>Green means no matching outage. Collection must be current before we trust that.</p>
                </div>
                <ProviderTable rows={providerRows} onOpenOutages={(kind) => {
                  setProviderFilter(kind);
                  setView('now');
                }}
                />
              </section>
            ) : null}

            {!loading && view === 'maintenance' ? (
              <section className="ext-section">
                <div className="ext-section__head">
                  <h2>Maintenance</h2>
                  <p>Scheduled work from providers. This is not the same as an outage.</p>
                </div>
                {!maintenanceItems.length ? (
                  <p className="access-hint">No upcoming maintenance in your current view.</p>
                ) : (
                  <ul className="ext-plain-list">
                    {maintenanceItems.map((item) => (
                      <li key={item.id}><IncidentRow item={item} /></li>
                    ))}
                  </ul>
                )}
              </section>
            ) : null}

            {!loading && view === 'history' ? (
              <section className="ext-section">
                <div className="ext-section__head">
                  <h2>Last 30 days</h2>
                  <p>How often providers reported issues that matched your scope.</p>
                </div>
                {historyReport ? (
                  <>
                    <div className="ext-status-hero__stats ext-status-hero__stats--static">
                      <div className="ext-status-stat">
                        <strong>{historyReport.total_incidents || 0}</strong>
                        <span>All provider events</span>
                      </div>
                      <div className="ext-status-stat">
                        <strong>{historyReport.total_relevant || 0}</strong>
                        <span>Matched your scope</span>
                      </div>
                      <div className="ext-status-stat">
                        <strong>{historyReport.total_resolved || 0}</strong>
                        <span>Resolved</span>
                      </div>
                    </div>
                    <div className="table-wrap">
                      <table>
                        <thead>
                          <tr>
                            <th>Provider</th>
                            <th>Events</th>
                            <th>Matched you</th>
                          </tr>
                        </thead>
                        <tbody>
                          {(historyReport.by_provider || []).map((row: any) => (
                            <tr key={row.provider}>
                              <td>{row.provider}</td>
                              <td>{row.incidents}</td>
                              <td>{row.relevant}</td>
                            </tr>
                          ))}
                          {!(historyReport.by_provider || []).length ? (
                            <tr><td colSpan={3}>No history in this window.</td></tr>
                          ) : null}
                        </tbody>
                      </table>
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

function ProviderTable({
  rows,
  onOpenOutages,
}: {
  rows: Array<{
    provider: ExternalProvider;
    subs: ExternalSubscription[];
    status: ReturnType<typeof providerOperationalStatus>;
  }>;
  onOpenOutages: (providerKind: string) => void;
}) {
  if (!rows.length) {
    return <p className="access-hint">No providers match the current filters.</p>;
  }
  return (
    <div className="table-wrap">
      <table className="ext-watch-table">
        <thead>
          <tr>
            <th>Provider</th>
            <th>Watching</th>
            <th>Status</th>
            <th>Feed</th>
            <th>Checked</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {rows.map(({ provider, subs, status }) => (
            <tr key={provider.id} className={`ext-watch-row ext-watch-row--${status.tone}`}>
              <td>
                <strong>{provider.display_name}</strong>
              </td>
              <td>{subs.map((sub) => monitoredScopeLabel(sub, provider)).join('; ') || 'Not set'}</td>
              <td>
                <span className={`ext-badge ${operationalToneClass(status.tone)}`}>{status.label}</span>
              </td>
              <td>
                <span className={`ext-badge ${provider.collection_state === 'ok' || provider.collection_state === 'current' ? 'ext-badge--ok' : 'ext-badge--stale'}`}>
                  {collectionHealthLabel(provider.collection_state)}
                </span>
              </td>
              <td>{ago(provider.last_attempt_at || provider.last_success_at)}</td>
              <td className="ext-watch-actions">
                <Link className="btn btn-secondary btn-sm" href={`/external-status/providers/${provider.id}`}>
                  {status.tone === 'attention' || status.tone === 'unknown' ? 'Fix feed' : 'Manage'}
                </Link>
                {status.tone === 'disruption' ? (
                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => onOpenOutages(provider.provider_kind)}>
                    View outage
                  </button>
                ) : null}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function IncidentRow({ item }: { item: ExternalIncident }) {
  const stale = ['failed', 'stale', 'not_connected'].includes(item.collection_state);
  return (
    <article className="ext-incident-row">
      <div className="ext-incident-row__main">
        <div className="ext-incident-row__badges">
          <span className={`ext-badge ${impactTone(item.impact, item.collection_state)}`}>{impactLabel(item.impact)}</span>
          <span className="ext-badge ext-badge--neutral">{item.provider_name}</span>
          {stale ? <span className="ext-badge ext-badge--stale">Feed not current</span> : null}
        </div>
        <h3>{item.title}</h3>
        <p>
          {regionsLabel(item.affected_regions)}
          {item.affected_components?.length ? ` · ${item.affected_components.map(componentLabel).join(', ')}` : ''}
        </p>
        <p className="access-hint">
          {item.match_reason || relevanceLabel(item.relevance)}
          {item.mapped_service_count
            ? ` · ${item.mapped_service_count} linked internal service${item.mapped_service_count === 1 ? '' : 's'} (impact not confirmed)`
            : ''}
          {' · '}Updated {ago(item.updated_at_source)}
        </p>
      </div>
      <div className="ext-incident-row__actions">
        <Link className="btn btn-primary btn-sm" href={`/external-status/${item.id}`}>Open</Link>
        {item.source_url ? (
          <a className="btn btn-ghost btn-sm" href={item.source_url} target="_blank" rel="noreferrer">Official page</a>
        ) : null}
      </div>
    </article>
  );
}
