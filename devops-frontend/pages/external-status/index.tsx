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
  componentsSummary,
  impactLabel,
  impactTone,
  monitoredScopeLabel,
  providerStatusFromIncidents,
  regionLabel,
  regionsLabel,
  relevanceLabel,
  scopeSummary,
} from '../../lib/externalStatus';

const TOKEN_KEY = 'devops_token';

type TabId = 'relevant' | 'providers' | 'maintenance' | 'history';
type FocusMode = 'all' | 'active' | 'mapped' | 'attention';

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
  const [note, setNote] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [tab, setTab] = useState<TabId>('relevant');
  const [focus, setFocus] = useState<FocusMode>('all');
  const [viewAll, setViewAll] = useState(false);
  const [compactTable, setCompactTable] = useState(false);
  const [providerFilter, setProviderFilter] = useState('');
  const [regionFilter, setRegionFilter] = useState('');
  const [componentFilter, setComponentFilter] = useState('');
  const [environmentFilter, setEnvironmentFilter] = useState('');
  const [refreshState, setRefreshState] = useState('');
  const [filtersOpen, setFiltersOpen] = useState(false);
  const [scopeExpanded, setScopeExpanded] = useState(false);
  const [historyReport, setHistoryReport] = useState<any>(null);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const workspaceEnv = scope.environment || (typeof router.query.environment === 'string' ? router.query.environment : '');

  useEffect(() => {
    if (workspaceEnv && !environmentFilter) setEnvironmentFilter(workspaceEnv);
  }, [environmentFilter, workspaceEnv]);

  useEffect(() => {
    const tabQuery = typeof router.query.tab === 'string' ? router.query.tab : '';
    if (tabQuery === 'providers' || tabQuery === 'maintenance' || tabQuery === 'history' || tabQuery === 'relevant') {
      setTab(tabQuery);
    }
  }, [router.query.tab]);

  const load = useCallback(() => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setLoading(true);
    setError('');
    const params = new URLSearchParams();
    if (projectId) params.set('project_id', String(projectId));
    if (providerFilter) params.set('provider', providerFilter);
    if (regionFilter) params.set('region', regionFilter);
    if (componentFilter) params.set('component', componentFilter);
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
        setNote(typeof homeBody.note === 'string' ? homeBody.note : '');
        const rows = viewAll && allBody && Array.isArray(allBody.incidents)
          ? allBody.incidents
          : (Array.isArray(homeBody.incidents) ? homeBody.incidents : []);
        setIncidents(rows);
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'External status could not be loaded'))
      .finally(() => setLoading(false));
  }, [apiUrl, componentFilter, environmentFilter, projectId, providerFilter, regionFilter, viewAll]);

  useEffect(() => { load(); }, [load]);

  useEffect(() => {
    if (tab !== 'history') return;
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/external-status/history-report?days=30`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then((res) => res.json().catch(() => ({})))
      .then((body) => setHistoryReport(body.report || null))
      .catch(() => setHistoryReport(null));
  }, [apiUrl, tab]);

  const refreshAll = async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !providers.length) {
      setRefreshState('No providers to refresh');
      return;
    }
    setRefreshState('Queued');
    try {
      for (const provider of providers) {
        setRefreshState('Checking');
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

  const regionOptions = useMemo(
    () => Array.from(new Set(subscriptions.flatMap((item) => item.regions || []).concat(incidents.flatMap((item) => item.affected_regions || [])))),
    [incidents, subscriptions],
  );
  const componentOptions = useMemo(
    () => Array.from(new Set(subscriptions.flatMap((item) => item.components || []).concat(incidents.flatMap((item) => item.affected_components || [])))),
    [incidents, subscriptions],
  );
  const environmentOptions = useMemo(
    () => Array.from(new Set(subscriptions.map((item) => item.environment).filter(Boolean) as string[])),
    [subscriptions],
  );

  const visibleIncidents = useMemo(() => {
    let rows = incidents;
    if (tab === 'maintenance') rows = rows.filter((item) => item.kind === 'maintenance');
    else if (tab === 'history') rows = rows.filter((item) => item.status === 'resolved');
    else rows = rows.filter((item) => item.kind !== 'maintenance' && item.status !== 'resolved');
    if (focus === 'active') rows = rows.filter((item) => item.status !== 'resolved' && item.kind !== 'maintenance');
    if (focus === 'mapped') rows = rows.filter((item) => item.mapped_service_count > 0);
    return rows;
  }, [focus, incidents, tab]);

  const attentionProviders = useMemo(
    () => providers.filter((provider) => ['failed', 'stale', 'not_connected'].includes(provider.collection_state) || !provider.last_success_at),
    [providers],
  );

  const selectedScope = scopeSummary(subscriptions, providers);
  const monitoredComponents = useMemo(
    () => Array.from(new Set(subscriptions.flatMap((item) => item.components || []))),
    [subscriptions],
  );
  const componentScope = componentsSummary(monitoredComponents);
  const hasProviders = providers.length > 0;
  const filtersActive = Boolean(providerFilter || regionFilter || componentFilter || environmentFilter || viewAll);

  const clearFilters = () => {
    setProviderFilter('');
    setRegionFilter('');
    setComponentFilter('');
    setEnvironmentFilter('');
    setViewAll(false);
    setFocus('all');
  };

  const onScorecard = (kind: 'active' | 'mapped' | 'maintenance' | 'attention') => {
    if (kind === 'maintenance') {
      setTab('maintenance');
      setFocus('all');
      return;
    }
    if (kind === 'attention') {
      setTab('providers');
      setFocus('attention');
      return;
    }
    setTab('relevant');
    setFocus(kind);
  };

  const emptyMessage = () => {
    if (!hasProviders) return null;
    if (filtersActive && !visibleIncidents.length) {
      return (
        <div className="ext-empty">
          <p>No incidents match these filters.</p>
          <button type="button" className="btn btn-secondary" onClick={clearFilters}>Clear filters</button>
        </div>
      );
    }
    if (!visibleIncidents.length) {
      return (
        <div className="ext-empty">
          <p>No active provider incidents reported for your selected scope.</p>
          <button type="button" className="btn btn-ghost" onClick={() => setViewAll(true)}>Browse all provider events</button>
        </div>
      );
    }
    return null;
  };

  return (
    <DevOpsLayout>
      <Head><title>External Status - OpsTrellis</title></Head>
      <div className="portal-page ext-status">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">Operations</span>
            <h1 className="portal-page__title">External Status</h1>
            <p className="portal-page__subtitle">Provider incidents relevant to your services and regions.</p>
            <p className="ext-freshness">
              Last checked {lastChecked ? ago(lastChecked) : 'Unknown'}
              {refreshState ? ` · ${refreshState}` : ''}
            </p>
          </div>
          <div className="portal-page__actions">
            <button type="button" className="btn btn-secondary" onClick={() => void refreshAll()} disabled={!hasProviders || refreshState === 'Checking'}>
              Refresh
            </button>
            <Link className="btn btn-primary" href="/external-status/onboard">+ Add provider</Link>
          </div>
        </div>

        {error ? <div className="alert alert-error">{error}</div> : null}

        {!hasProviders && !loading ? (
          <section className="portal-surface ext-empty ext-empty--hero">
            <p>Monitor the external services your team relies on.</p>
            <Link className="btn btn-primary" href="/external-status/onboard">Add provider</Link>
          </section>
        ) : null}

        {hasProviders ? (
          <>
            <div className="ext-scope-bar">
              <div className="ext-scope-bar__row">
                <p className="ext-scope-summary">
                  <strong>{selectedScope}</strong>
                  {componentScope.remaining > 0 ? (
                    <>
                      {' '}
                      <button type="button" className="btn btn-ghost btn-sm" onClick={() => setScopeExpanded((open) => !open)}>
                        {scopeExpanded ? 'Hide components' : 'Show all components'}
                      </button>
                    </>
                  ) : null}
                </p>
                <button type="button" className="btn btn-secondary btn-sm ext-filters-toggle" onClick={() => setFiltersOpen((open) => !open)} aria-expanded={filtersOpen}>
                  {filtersOpen ? 'Hide filters' : 'Filters'}
                  {filtersActive ? ' · on' : ''}
                </button>
              </div>
              {scopeExpanded && componentScope.remaining > 0 ? (
                <p className="access-hint">Components: {componentScope.all.join(', ')}</p>
              ) : null}
              <div className={`ext-filter-chips${filtersOpen ? ' is-open' : ''}`}>
                <label className="ext-chip">
                  <span>Environment</span>
                  <select value={environmentFilter} onChange={(event) => setEnvironmentFilter(event.target.value)}>
                    <option value="">All environments</option>
                    {environmentOptions.map((item) => <option key={item} value={item}>{item}</option>)}
                  </select>
                </label>
                <label className="ext-chip">
                  <span>Provider</span>
                  <select value={providerFilter} onChange={(event) => setProviderFilter(event.target.value)}>
                    <option value="">All providers</option>
                    {providers.map((provider) => <option key={provider.id} value={provider.provider_kind}>{provider.display_name}</option>)}
                  </select>
                </label>
                <label className="ext-chip">
                  <span>Region</span>
                  <select value={regionFilter} onChange={(event) => setRegionFilter(event.target.value)}>
                    <option value="">All regions</option>
                    {regionOptions.map((item) => <option key={item} value={item}>{regionLabel(item)}</option>)}
                  </select>
                </label>
                <label className="ext-chip">
                  <span>Component</span>
                  <select value={componentFilter} onChange={(event) => setComponentFilter(event.target.value)}>
                    <option value="">All components</option>
                    {componentOptions.map((item) => <option key={item} value={item}>{componentLabel(item)}</option>)}
                  </select>
                </label>
                {filtersActive ? (
                  <button type="button" className="btn btn-ghost btn-sm" onClick={clearFilters}>Clear</button>
                ) : null}
              </div>
            </div>

            <section className="ext-scorecards" aria-label="External status summary">
              <button type="button" className={`ext-scorecard${summary.relevant_active ? ' ext-scorecard--alert' : ''}`} onClick={() => onScorecard('active')}>
                <strong>{summary.relevant_active}</strong>
                <span>Relevant active incidents</span>
              </button>
              <button type="button" className={`ext-scorecard${summary.mapped_services_potentially_affected ? ' ext-scorecard--warn' : ''}`} onClick={() => onScorecard('mapped')}>
                <strong>{summary.mapped_services_potentially_affected}</strong>
                <span>Potentially affected services</span>
                <small>Impact unconfirmed</small>
              </button>
              <button type="button" className={`ext-scorecard${summary.upcoming_maintenance ? ' ext-scorecard--info' : ''}`} onClick={() => onScorecard('maintenance')}>
                <strong>{summary.upcoming_maintenance}</strong>
                <span>Upcoming maintenance</span>
              </button>
              <button type="button" className={`ext-scorecard${summary.stale_sources ? ' ext-scorecard--stale' : ''}`} onClick={() => onScorecard('attention')}>
                <strong>{summary.stale_sources}</strong>
                <span>Sources needing attention</span>
              </button>
            </section>

            <div className="ext-toolbar">
              <div className="portal-tabs" role="tablist">
                {([
                  ['relevant', 'Relevant incidents'],
                  ['providers', 'Providers'],
                  ['maintenance', 'Maintenance'],
                  ['history', 'History'],
                ] as const).map(([id, label]) => (
                  <button key={id} type="button" className={`btn btn-secondary${tab === id ? ' is-active' : ''}`} onClick={() => { setTab(id); setFocus('all'); }}>{label}</button>
                ))}
              </div>
              <div className="ext-toolbar__aside">
                {tab !== 'providers' ? (
                  <>
                    <label className="ext-toggle">
                      <input type="checkbox" checked={compactTable} onChange={(event) => setCompactTable(event.target.checked)} />
                      <span>Compact table</span>
                    </label>
                    {viewAll ? (
                      <button type="button" className="btn btn-ghost btn-sm" onClick={() => setViewAll(false)}>
                        Show relevant only
                      </button>
                    ) : null}
                  </>
                ) : null}
              </div>
            </div>

            {note ? <p className="access-hint">{note}</p> : null}
            {loading ? <div className="empty-state">Loading external status…</div> : null}

            {!loading && tab === 'providers' ? (
              <section className="portal-surface">
                {!providers.length ? (
                  <div className="ext-empty">
                    <p>Monitor the external services your team relies on.</p>
                    <Link className="btn btn-primary" href="/external-status/onboard">Add provider</Link>
                  </div>
                ) : (
                  <div className="table-wrap">
                    <table className="ext-providers-table">
                      <thead>
                        <tr>
                          <th>Provider</th>
                          <th>Monitored scope</th>
                          <th>Provider status</th>
                          <th>Collection health</th>
                          <th>Last checked</th>
                          <th>Action</th>
                        </tr>
                      </thead>
                      <tbody>
                        {(focus === 'attention' ? attentionProviders : providers).map((provider) => {
                          const subs = subscriptions.filter((item) => item.provider_id === provider.id);
                          const relevantCount = incidents.filter((item) => item.provider_id === provider.id && item.status !== 'resolved' && (item.relevance === 'relevant_provider_outage' || item.relevance === 'confirmed_resource_impact')).length;
                          const needsDiagnose = ['failed', 'stale', 'not_connected'].includes(provider.collection_state);
                          return (
                            <tr key={provider.id}>
                              <td>{provider.display_name}</td>
                              <td>{subs.map((sub) => monitoredScopeLabel(sub, provider)).join('; ') || 'Not configured'}</td>
                              <td>{providerStatusFromIncidents(relevantCount)}</td>
                              <td>
                                <span className={`ext-badge ${provider.collection_state === 'ok' ? 'ext-badge--ok' : 'ext-badge--stale'}`}>
                                  {collectionHealthLabel(provider.collection_state)}
                                </span>
                              </td>
                              <td>{ago(provider.last_attempt_at || provider.last_success_at)}</td>
                              <td>
                                <Link className="btn btn-secondary btn-sm" href={`/external-status/providers/${provider.id}`}>
                                  {needsDiagnose ? 'Diagnose' : 'Manage'}
                                </Link>
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            ) : null}

            {!loading && tab === 'history' && historyReport ? (
              <section className="portal-surface">
                <h2 className="portal-surface__title">Historical reporting · last {historyReport.days || 30} days</h2>
                <div className="ext-scorecards">
                  <div className="ext-scorecard"><strong>{historyReport.total_incidents || 0}</strong><span>Provider incidents</span></div>
                  <div className="ext-scorecard"><strong>{historyReport.total_relevant || 0}</strong><span>Relevant to your scope</span></div>
                  <div className="ext-scorecard"><strong>{historyReport.total_resolved || 0}</strong><span>Resolved</span></div>
                </div>
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Provider</th>
                        <th>Incidents</th>
                        <th>Relevant</th>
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
                        <tr><td colSpan={3}>No historical provider incidents in this window.</td></tr>
                      ) : null}
                    </tbody>
                  </table>
                </div>
                {(historyReport.series || []).length ? (
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>Day</th>
                          <th>Incidents</th>
                          <th>Relevant</th>
                          <th>Resolved</th>
                        </tr>
                      </thead>
                      <tbody>
                        {(historyReport.series || []).map((row: any) => (
                          <tr key={row.day}>
                            <td>{row.day}</td>
                            <td>{row.incidents}</td>
                            <td>{row.relevant}</td>
                            <td>{row.resolved}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                ) : null}
              </section>
            ) : null}

            {!loading && tab !== 'providers' ? (
              <section className="portal-surface">
                {tab === 'history' ? <h2 className="portal-surface__title">Resolved incident history</h2> : null}
                {emptyMessage()}
                {visibleIncidents.length && compactTable ? (
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>Provider</th>
                          <th>Status</th>
                          <th>Impact</th>
                          <th>Region</th>
                          <th>Relevance</th>
                          <th>Updated</th>
                          <th />
                        </tr>
                      </thead>
                      <tbody>
                        {visibleIncidents.map((item) => (
                          <tr key={item.id}>
                            <td>{item.provider_name} · {componentLabel(item.affected_components[0] || item.kind)}</td>
                            <td>{item.status}</td>
                            <td><span className={`ext-badge ${impactTone(item.impact, item.collection_state)}`}>{impactLabel(item.impact)}</span></td>
                            <td>{regionsLabel(item.affected_regions)}</td>
                            <td>{relevanceLabel(item.relevance)}</td>
                            <td>{ago(item.updated_at_source)}</td>
                            <td><Link href={`/external-status/${item.id}`}>View</Link></td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                ) : null}
                {visibleIncidents.length && !compactTable ? (
                  <div className="ext-incident-list">
                    {visibleIncidents.map((item) => {
                      const component = componentLabel(item.affected_components[0] || item.kind);
                      const stale = ['failed', 'stale', 'not_connected'].includes(item.collection_state);
                      return (
                        <article key={item.id} className="ext-incident-card">
                          <div className="ext-incident-card__top">
                            <span className={`ext-badge ${impactTone(item.impact, item.collection_state)}`}>
                              {impactLabel(item.impact)} · {item.provider_name.split(' ')[0]} {component}
                            </span>
                            {stale ? <span className="ext-badge ext-badge--stale">Source stale</span> : null}
                          </div>
                          <h2 className="ext-incident-card__title">{item.title}</h2>
                          <p className="ext-incident-card__scope">
                            <strong>{regionsLabel(item.affected_regions)}</strong>
                            {environmentFilter || subscriptions.find((sub) => sub.provider_id === item.provider_id)?.environment
                              ? ` · ${(environmentFilter || subscriptions.find((sub) => sub.provider_id === item.provider_id)?.environment || '').replace(/^./, (c) => c.toUpperCase())}`
                              : ''}
                          </p>
                          <p className="ext-incident-card__reason">
                            {item.match_reason || (item.relevance === 'scope_unknown'
                              ? 'The provider has not identified affected regions.'
                              : relevanceLabel(item.relevance))}
                          </p>
                          <p className="ext-incident-card__deps">
                            <strong>
                              {item.mapped_service_count
                                ? `${item.mapped_service_count} mapped service${item.mapped_service_count === 1 ? '' : 's'} — application impact unconfirmed`
                                : 'No mapped internal services'}
                            </strong>
                          </p>
                          <p className="ext-incident-card__meta">
                            {knownStatus(item.status)} · Started {ago(item.started_at)} · Updated {ago(item.updated_at_source)}
                          </p>
                          <div className="ext-incident-card__actions">
                            <Link className="btn btn-primary btn-sm" href={`/external-status/${item.id}`}>View incident</Link>
                            {item.source_url ? (
                              <a className="btn btn-ghost btn-sm" href={item.source_url} target="_blank" rel="noreferrer">Open official status ↗</a>
                            ) : null}
                            {item.relevance === 'scope_unknown' ? (
                              <a className="btn btn-secondary btn-sm" href={item.source_url || '#'} target="_blank" rel="noreferrer">View source</a>
                            ) : null}
                            {stale ? (
                              <Link className="btn btn-secondary btn-sm" href={`/external-status/providers/${item.provider_id}`}>Diagnose</Link>
                            ) : null}
                          </div>
                        </article>
                      );
                    })}
                  </div>
                ) : null}
              </section>
            ) : null}
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}

function knownStatus(status: string): string {
  const value = (status || '').trim();
  if (!value) return 'Unknown';
  return value.charAt(0).toUpperCase() + value.slice(1);
}
