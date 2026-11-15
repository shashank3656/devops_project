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
  canManageExternalStatus,
  collectionHealthLabel,
  collectionToneClass,
  componentLabel,
  exactTimestamp,
  impactLabel,
  impactTone,
  incidentScopeLabel,
  integrationLabel,
  operationalToneClass,
  overallExternalStatus,
  pausedMonitoringLabel,
  providerMark,
  providerOperationalStatus,
  readableComponents,
  regionLabel,
  relevanceLabel,
  scopeChips,
  sourceIsCurrent,
  sourceNeedsAttention,
} from '../../lib/externalStatus';

const TOKEN_KEY = 'devops_token';

type ViewId = 'now' | 'providers' | 'maintenance' | 'history';
type CollectionFilter = '' | 'current' | 'attention';
type MonitoringFilter = '' | 'active' | 'paused';
type ProviderSummaryFocus = '' | 'connected' | 'current' | 'attention' | 'paused';

type ProviderRow = {
  provider: ExternalProvider;
  subs: ExternalSubscription[];
  status: ReturnType<typeof providerOperationalStatus>;
  relevantCount: number;
  paused: boolean;
  collectionAttention: boolean;
  collectionCurrent: boolean;
};

function StatusIcon({ tone }: { tone: string }) {
  if (tone === 'ok') {
    return (
      <svg viewBox="0 0 16 16" aria-hidden="true" className="ext-badge__icon">
        <path fill="currentColor" d="M6.7 11.3 3.4 8l1.1-1.1 2.2 2.2 4.8-4.8L12.6 5.4z" />
      </svg>
    );
  }
  if (tone === 'disruption' || tone === 'major') {
    return (
      <svg viewBox="0 0 16 16" aria-hidden="true" className="ext-badge__icon">
        <path fill="currentColor" d="M8 1.5 14.5 13H1.5L8 1.5zm0 3.2-.9 5h1.8l-.9-5zM7.2 11.4h1.6V13H7.2z" />
      </svg>
    );
  }
  if (tone === 'maintenance') {
    return (
      <svg viewBox="0 0 16 16" aria-hidden="true" className="ext-badge__icon">
        <path fill="currentColor" d="M3 2.5h10v11H3zm1.2 1.2v1.8h7.6V3.7zm0 3v5.6h7.6V6.7z" />
      </svg>
    );
  }
  if (tone === 'paused') {
    return (
      <svg viewBox="0 0 16 16" aria-hidden="true" className="ext-badge__icon">
        <path fill="currentColor" d="M5 3.5h2.2v9H5zm3.8 0H11v9H8.8z" />
      </svg>
    );
  }
  return (
    <svg viewBox="0 0 16 16" aria-hidden="true" className="ext-badge__icon">
      <path fill="currentColor" d="M8 1.6A6.4 6.4 0 1 0 14.4 8 6.4 6.4 0 0 0 8 1.6zm.7 9.7H7.3V9.9h1.4zm0-2.4H7.3V4.7h1.4z" />
    </svg>
  );
}

function CollectionIcon({ state }: { state?: string }) {
  const key = (state || '').toLowerCase();
  if (key === 'ok' || key === 'current') {
    return (
      <svg viewBox="0 0 16 16" aria-hidden="true" className="ext-badge__icon">
        <path fill="currentColor" d="M6.7 11.3 3.4 8l1.1-1.1 2.2 2.2 4.8-4.8L12.6 5.4z" />
      </svg>
    );
  }
  if (key === 'failed' || key === 'not_connected') {
    return (
      <svg viewBox="0 0 16 16" aria-hidden="true" className="ext-badge__icon">
        <path fill="currentColor" d="M8 1.5 14.5 13H1.5L8 1.5zm0 3.2-.9 5h1.8l-.9-5zM7.2 11.4h1.6V13H7.2z" />
      </svg>
    );
  }
  return (
    <svg viewBox="0 0 16 16" aria-hidden="true" className="ext-badge__icon">
      <path fill="currentColor" d="M8 2.2a5.8 5.8 0 1 0 5.8 5.8A5.8 5.8 0 0 0 8 2.2zm.7 8.8H7.3v-1.4h1.4zm0-2.5H7.3V4.8h1.4z" />
    </svg>
  );
}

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
  const [providerSearch, setProviderSearch] = useState('');
  const [collectionFilter, setCollectionFilter] = useState<CollectionFilter>('');
  const [monitoringFilter, setMonitoringFilter] = useState<MonitoringFilter>('');
  const [summaryFocus, setSummaryFocus] = useState<ProviderSummaryFocus>('');
  const [expandedScopes, setExpandedScopes] = useState<Record<number, boolean>>({});
  const [menuOpenId, setMenuOpenId] = useState<number | null>(null);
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

  useEffect(() => {
    if (menuOpenId == null) return;
    const onPointer = (event: MouseEvent) => {
      const target = event.target as HTMLElement | null;
      if (target?.closest?.(`[data-ext-menu="${menuOpenId}"]`)) return;
      setMenuOpenId(null);
    };
    window.addEventListener('mousedown', onPointer);
    return () => window.removeEventListener('mousedown', onPointer);
  }, [menuOpenId]);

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

  const providerRows = useMemo<ProviderRow[]>(() => providers.map((provider) => {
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
    const paused = Boolean(subs.length) && subs.every((sub) => sub.notify_enabled === false);
    const notifyEnabled = !subs.length || subs.some((sub) => sub.notify_enabled !== false);
    const collectionAttention = sourceNeedsAttention(provider);
    const collectionCurrent = sourceIsCurrent(provider);
    const status = providerOperationalStatus(provider, {
      relevantOutageCount: relevantCount,
      maintenanceCount,
      notifyEnabled,
    });
    return {
      provider,
      subs,
      status,
      relevantCount,
      paused,
      collectionAttention,
      collectionCurrent,
    };
  }), [incidents, providers, subscriptions]);

  const providerSummary = useMemo(() => ({
    connected: providerRows.length,
    current: providerRows.filter((row) => row.collectionCurrent).length,
    attention: providerRows.filter((row) => row.collectionAttention).length,
    paused: providerRows.filter((row) => row.paused).length,
  }), [providerRows]);

  const filteredProviderRows = useMemo(() => {
    const query = providerSearch.trim().toLowerCase();
    let rows = [...providerRows];
    if (query) {
      rows = rows.filter(({ provider, subs }) => {
        const haystack = [
          provider.display_name,
          provider.provider_kind,
          integrationLabel(provider.integration_type),
          ...subs.flatMap((sub) => [sub.environment || '', ...(sub.regions || []), ...(sub.components || [])]),
        ].join(' ').toLowerCase();
        return haystack.includes(query);
      });
    }
    if (collectionFilter === 'current') rows = rows.filter((row) => row.collectionCurrent);
    if (collectionFilter === 'attention' || summaryFocus === 'attention') {
      rows = rows.filter((row) => row.collectionAttention);
    }
    if (monitoringFilter === 'paused' || summaryFocus === 'paused') rows = rows.filter((row) => row.paused);
    if (monitoringFilter === 'active') rows = rows.filter((row) => !row.paused);
    if (summaryFocus === 'current') rows = rows.filter((row) => row.collectionCurrent);
    if (collectionFilter === 'attention' || summaryFocus === 'attention') {
      rows.sort((a, b) => {
        const rank = (state: string) => {
          if (state === 'failed' || state === 'not_connected') return 0;
          if (state === 'stale') return 1;
          return 2;
        };
        return rank(a.provider.collection_state) - rank(b.provider.collection_state);
      });
    }
    return rows;
  }, [collectionFilter, monitoringFilter, providerRows, providerSearch, summaryFocus]);

  const setViewAndTab = (next: ViewId) => {
    setView(next);
    if (next === 'now') setViewAll(false);
    const query = { ...router.query, tab: next === 'now' ? 'relevant' : next };
    void router.replace({ pathname: router.pathname, query }, undefined, { shallow: true });
  };

  const onIncidentScorecard = (kind: 'now' | 'mapped' | 'maintenance' | 'providers') => {
    if (kind === 'maintenance') {
      setViewAndTab('maintenance');
      return;
    }
    if (kind === 'providers') {
      setViewAndTab('providers');
      setSummaryFocus('attention');
      setCollectionFilter('attention');
      return;
    }
    setViewAndTab('now');
    setViewAll(false);
  };

  const deleteProvider = async (provider: ExternalProvider) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !canManage) return;
    const confirmed = window.confirm(
      `Delete ${provider.display_name}? This removes its subscriptions and stored incidents for this provider.`,
    );
    if (!confirmed) return;
    setDeletingId(provider.id);
    setMenuOpenId(null);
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

  const diagnoseProvider = async (provider: ExternalProvider) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    setMenuOpenId(null);
    setRefreshState(`Checking ${provider.display_name}…`);
    try {
      await fetch(`${apiUrl}/api/devops/external-status/refresh`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider_id: provider.id }),
      });
      setRefreshState('Updated');
      load();
    } catch {
      setRefreshState('Failed');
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
              {refreshState === 'Checking…' ? 'Checking…' : 'Refresh'}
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
              <li>Choose AWS, Azure, GitHub, Cloudflare, or a custom status feed</li>
              <li>Pick regions / components and optional internal services</li>
              <li>Get alerts when an outage matches that scope</li>
            </ol>
            <Link className="btn btn-primary" href="/external-status/onboard">Add your first provider</Link>
          </section>
        ) : null}

        {hasProviders ? (
          <>
            <div className="ext-simple-nav" role="tablist" aria-label="External status views">
              {([
                ['now', 'Relevant incidents'],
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
                  onClick={() => setViewAndTab(id)}
                >
                  {label}
                </button>
              ))}
            </div>

            {view === 'now' ? (
              <section className="ext-scorecards" aria-label="Incident summary">
                <button
                  type="button"
                  className={`ext-scorecard${summary.relevant_active ? ' ext-scorecard--alert' : ' ext-scorecard--ok'}`}
                  onClick={() => onIncidentScorecard('now')}
                >
                  <strong>{summary.relevant_active}</strong>
                  <span>{summary.relevant_active ? 'Active outages for you' : 'No active outages'}</span>
                  <small>{summary.relevant_active ? 'Open details below' : 'Providers look clear'}</small>
                </button>
                <button
                  type="button"
                  className={`ext-scorecard${summary.mapped_services_potentially_affected ? ' ext-scorecard--warn' : ' ext-scorecard--ok'}`}
                  onClick={() => onIncidentScorecard('mapped')}
                >
                  <strong>{summary.mapped_services_potentially_affected}</strong>
                  <span>Potentially affected services</span>
                  <small>{summary.mapped_services_potentially_affected ? 'Until internal monitoring confirms' : 'None mapped'}</small>
                </button>
                <button
                  type="button"
                  className={`ext-scorecard${summary.upcoming_maintenance ? ' ext-scorecard--info' : ' ext-scorecard--ok'}`}
                  onClick={() => onIncidentScorecard('maintenance')}
                >
                  <strong>{summary.upcoming_maintenance}</strong>
                  <span>Upcoming maintenance</span>
                  <small>{summary.upcoming_maintenance ? 'Not an outage' : 'None scheduled'}</small>
                </button>
                <button
                  type="button"
                  className={`ext-scorecard${summary.stale_sources ? ' ext-scorecard--stale' : ' ext-scorecard--ok'}`}
                  onClick={() => onIncidentScorecard('providers')}
                >
                  <strong>{summary.stale_sources}</strong>
                  <span>Sources needing attention</span>
                  <small>{summary.stale_sources ? 'Open provider details' : 'All sources are current'}</small>
                </button>
              </section>
            ) : null}

            {view === 'providers' ? (
              <section className="ext-provider-summary" aria-label="Provider summary">
                {([
                  ['connected', 'Connected providers', providerSummary.connected],
                  ['current', 'Current sources', providerSummary.current],
                  ['attention', 'Sources needing attention', providerSummary.attention],
                  ['paused', 'Paused', providerSummary.paused],
                ] as const).map(([id, label, value]) => (
                  <button
                    key={id}
                    type="button"
                    className={`ext-provider-summary__item${summaryFocus === id ? ' is-active' : ''}${id === 'attention' && value ? ' is-warn' : ''}`}
                    onClick={() => {
                      const next = summaryFocus === id ? '' : id;
                      setSummaryFocus(next);
                      if (next === 'attention') {
                        setCollectionFilter('attention');
                        setMonitoringFilter('');
                      } else if (next === 'paused') {
                        setMonitoringFilter('paused');
                        setCollectionFilter('');
                      } else if (next === 'current') {
                        setCollectionFilter('current');
                        setMonitoringFilter('');
                      } else {
                        setCollectionFilter('');
                        setMonitoringFilter('');
                      }
                    }}
                  >
                    <strong>{value}</strong>
                    <span>{label}</span>
                  </button>
                ))}
              </section>
            ) : null}

            {view === 'providers' ? (
              <div className="ext-simple-filters ext-simple-filters--providers">
                <label className="ext-search">
                  Search providers
                  <input
                    type="search"
                    value={providerSearch}
                    onChange={(event) => setProviderSearch(event.target.value)}
                    placeholder="Name, region, component…"
                  />
                </label>
                <label>
                  Collection health
                  <select
                    value={collectionFilter}
                    onChange={(event) => {
                      setCollectionFilter(event.target.value as CollectionFilter);
                      setSummaryFocus('');
                    }}
                  >
                    <option value="">All sources</option>
                    <option value="current">Current</option>
                    <option value="attention">Needs attention</option>
                  </select>
                </label>
                <label>
                  Monitoring state
                  <select
                    value={monitoringFilter}
                    onChange={(event) => {
                      setMonitoringFilter(event.target.value as MonitoringFilter);
                      setSummaryFocus('');
                    }}
                  >
                    <option value="">All monitoring</option>
                    <option value="active">Active</option>
                    <option value="paused">Paused</option>
                  </select>
                </label>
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
            ) : (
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
            )}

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
                      <StatusIcon tone={overall.tone === 'ok' ? 'ok' : overall.tone} />
                      {overall.tone === 'ok' ? 'No reported incidents' : overall.label}
                    </span>
                    <strong>{overall.tone === 'ok' ? 'Everything looks clear' : overall.detail}</strong>
                    <p>Your monitored providers are not reporting a matching outage right now.</p>
                    <div className="portal-form-actions">
                      <button type="button" className="btn btn-secondary btn-sm" onClick={() => setViewAndTab('providers')}>Manage providers</button>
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
                {!filteredProviderRows.length ? (
                  <p className="access-hint">No providers match the current filters.</p>
                ) : (
                  <>
                    <div className="ext-provider-table-wrap" role="table" aria-label="Connected providers">
                      <div className="ext-provider-table__head" role="row">
                        <span role="columnheader">Provider</span>
                        <span role="columnheader">Monitored scope</span>
                        <span role="columnheader">Provider-wide status</span>
                        <span role="columnheader">Collection</span>
                        <span role="columnheader">Last checked</span>
                        <span role="columnheader">Actions</span>
                      </div>
                      {filteredProviderRows.map((row) => {
                        const { provider, subs, status, paused, collectionAttention } = row;
                        const mark = providerMark(provider.provider_kind);
                        const checkedAt = provider.last_attempt_at || provider.last_success_at;
                        const expanded = Boolean(expandedScopes[provider.id]);
                        const chips = scopeChips(
                          subs[0],
                          provider,
                          expanded ? 99 : 3,
                        );
                        const componentCount = Array.from(new Set(subs.flatMap((sub) => readableComponents(sub.components)))).length;
                        const pausedSub = subs.find((sub) => sub.notify_enabled === false);
                        return (
                          <article key={provider.id} className="ext-provider-row" role="row">
                            <div className="ext-provider-row__provider" role="cell">
                              <span className={`ext-provider-mark ext-provider-mark--${mark.tone}`} aria-hidden="true">
                                {mark.initials}
                              </span>
                              <div>
                                <strong>{provider.display_name}</strong>
                                <small>{integrationLabel(provider.integration_type)}</small>
                              </div>
                            </div>
                            <div className="ext-provider-row__scope" role="cell">
                              <div className="ext-scope-chips">
                                {chips.coverage.map((chip) => (
                                  <span key={`coverage-${chip}`} className="ext-scope-chip ext-scope-chip--coverage">{chip}</span>
                                ))}
                                {chips.chips.map((chip) => (
                                  <span key={chip} className="ext-scope-chip">{chip}</span>
                                ))}
                                {!expanded && chips.remaining > 0 ? (
                                  <button
                                    type="button"
                                    className="ext-scope-chip ext-scope-chip--more"
                                    onClick={() => setExpandedScopes((current) => ({ ...current, [provider.id]: true }))}
                                  >
                                    +{chips.remaining} more
                                  </button>
                                ) : null}
                                {expanded && chips.all.length > 3 ? (
                                  <button
                                    type="button"
                                    className="ext-scope-chip ext-scope-chip--more"
                                    onClick={() => setExpandedScopes((current) => ({ ...current, [provider.id]: false }))}
                                  >
                                    Show less
                                  </button>
                                ) : null}
                              </div>
                              {componentCount > 0 ? (
                                <button
                                  type="button"
                                  className="ext-expand-link"
                                  onClick={() => setExpandedScopes((current) => ({ ...current, [provider.id]: !expanded }))}
                                >
                                  {componentCount} component{componentCount === 1 ? '' : 's'}
                                  {subs.length > 1 ? ` · ${subs.length} subscriptions` : ''}
                                </button>
                              ) : null}
                              {expanded ? (
                                <ul className="ext-subscription-expand">
                                  {subs.map((sub) => {
                                    const names = readableComponents(sub.components).map(componentLabel);
                                    return (
                                      <li key={sub.id}>
                                        <strong>{sub.environment || 'All environments'}</strong>
                                        <span>
                                          {(sub.regions || []).map((code) => regionLabel(code)).join(', ') || 'No regions'}
                                          {names.length
                                            ? ` · ${names.join(', ')}`
                                            : sub.all_services_in_regions
                                              ? ' · All services'
                                              : ''}
                                          {sub.include_global ? ' · Coverage: Global' : ''}
                                        </span>
                                        {!sub.notify_enabled ? (
                                          <em>{pausedMonitoringLabel(sub)}</em>
                                        ) : null}
                                      </li>
                                    );
                                  })}
                                </ul>
                              ) : null}
                              {paused && pausedSub ? (
                                <p className="ext-paused-note">{pausedMonitoringLabel(pausedSub)}</p>
                              ) : null}
                            </div>
                            <div className="ext-provider-row__status" role="cell">
                              <span className={`ext-badge ${operationalToneClass(status.tone)}`}>
                                <StatusIcon tone={status.tone} />
                                {status.label}
                              </span>
                              <small className="ext-status-caption">Provider-wide status</small>
                            </div>
                            <div className="ext-provider-row__collection" role="cell">
                              <span className={`ext-badge ${collectionToneClass(provider.collection_state)}`}>
                                <CollectionIcon state={provider.collection_state} />
                                {collectionHealthLabel(provider.collection_state)}
                              </span>
                              {collectionAttention ? (
                                <button
                                  type="button"
                                  className="btn btn-ghost btn-sm"
                                  onClick={() => void diagnoseProvider(provider)}
                                >
                                  Diagnose
                                </button>
                              ) : null}
                            </div>
                            <div className="ext-provider-row__checked" role="cell">
                              <time dateTime={checkedAt || undefined} title={exactTimestamp(checkedAt)}>
                                {ago(checkedAt)}
                              </time>
                            </div>
                            <div className="ext-provider-row__actions" role="cell">
                              <Link className="btn btn-secondary btn-sm" href={`/external-status/providers/${provider.id}`}>
                                Manage
                              </Link>
                              <div className="ext-overflow" data-ext-menu={provider.id}>
                                <button
                                  type="button"
                                  className="btn btn-ghost btn-sm ext-overflow__trigger"
                                  aria-expanded={menuOpenId === provider.id}
                                  aria-haspopup="menu"
                                  onClick={() => setMenuOpenId((current) => (current === provider.id ? null : provider.id))}
                                >
                                  ⋯
                                </button>
                                {menuOpenId === provider.id ? (
                                  <div className="ext-overflow__menu" role="menu">
                                    {status.tone === 'disruption' ? (
                                      <button
                                        type="button"
                                        role="menuitem"
                                        onClick={() => {
                                          setProviderFilter(provider.provider_kind);
                                          setMenuOpenId(null);
                                          setViewAndTab('now');
                                        }}
                                      >
                                        Open outage
                                      </button>
                                    ) : null}
                                    <Link role="menuitem" href={`/external-status/providers/${provider.id}`}>
                                      Open settings
                                    </Link>
                                    {canManage ? (
                                      <button
                                        type="button"
                                        role="menuitem"
                                        className="is-danger"
                                        onClick={() => void deleteProvider(provider)}
                                        disabled={deletingId === provider.id}
                                      >
                                        {deletingId === provider.id ? 'Deleting…' : 'Delete'}
                                      </button>
                                    ) : null}
                                  </div>
                                ) : null}
                              </div>
                            </div>
                          </article>
                        );
                      })}
                    </div>
                    <div className="ext-provider-cards-mobile">
                      {filteredProviderRows.map((row) => {
                        const { provider, subs, status, collectionAttention } = row;
                        const mark = providerMark(provider.provider_kind);
                        const checkedAt = provider.last_attempt_at || provider.last_success_at;
                        const chips = scopeChips(subs[0], provider, 4);
                        return (
                          <article key={`mobile-${provider.id}`} className="ext-provider-mobile-card">
                            <div className="ext-provider-row__provider">
                              <span className={`ext-provider-mark ext-provider-mark--${mark.tone}`} aria-hidden="true">
                                {mark.initials}
                              </span>
                              <div>
                                <strong>{provider.display_name}</strong>
                                <small>{integrationLabel(provider.integration_type)}</small>
                              </div>
                            </div>
                            <div className="ext-scope-chips">
                              {chips.coverage.map((chip) => (
                                <span key={`coverage-${chip}`} className="ext-scope-chip ext-scope-chip--coverage">{chip}</span>
                              ))}
                              {chips.chips.map((chip) => <span key={chip} className="ext-scope-chip">{chip}</span>)}
                              {chips.remaining > 0 ? <span className="ext-scope-chip ext-scope-chip--more">+{chips.remaining} more</span> : null}
                            </div>
                            <div className="ext-provider-mobile-card__badges">
                              <div>
                                <span className={`ext-badge ${operationalToneClass(status.tone)}`}>
                                  <StatusIcon tone={status.tone} />
                                  {status.label}
                                </span>
                                <small className="ext-status-caption">Provider-wide status</small>
                              </div>
                              <span className={`ext-badge ${collectionToneClass(provider.collection_state)}`}>
                                <CollectionIcon state={provider.collection_state} />
                                {collectionHealthLabel(provider.collection_state)}
                              </span>
                            </div>
                            <p className="access-hint">
                              <time dateTime={checkedAt || undefined} title={exactTimestamp(checkedAt)}>
                                Last checked {ago(checkedAt)}
                              </time>
                            </p>
                            <div className="portal-form-actions">
                              <Link className="btn btn-secondary btn-sm" href={`/external-status/providers/${provider.id}`}>
                                Manage
                              </Link>
                              {collectionAttention ? (
                                <button type="button" className="btn btn-ghost btn-sm" onClick={() => void diagnoseProvider(provider)}>
                                  Diagnose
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
                        );
                      })}
                    </div>
                  </>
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
                    <span className={`ext-badge ${operationalToneClass('ok')}`}>
                      <StatusIcon tone="ok" />
                      None scheduled
                    </span>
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
  const components = readableComponents(item.affected_components).map(componentLabel);
  return (
    <article className="ext-detail-scorecard ext-detail-scorecard--incident">
      <div className="ext-detail-scorecard__top">
        <span className={`ext-badge ${impactTone(item.impact, item.collection_state)}`}>
          <StatusIcon tone={item.kind === 'maintenance' ? 'maintenance' : 'disruption'} />
          {impactLabel(item.impact)}
        </span>
        <span className="ext-badge ext-badge--neutral">{item.provider_name}</span>
      </div>
      <p className="ext-status-caption">Impact in your monitored scope</p>
      <h3>{item.title}</h3>
      <p className="ext-detail-scorecard__scope">
        {incidentScopeLabel(item.affected_regions, {
          scopeConfidence: item.scope_confidence,
          matchReason: item.match_reason,
        })}
        {components.length ? ` · ${components.join(', ')}` : ''}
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
          <Link className="btn btn-secondary btn-sm" href={`/external-status/providers/${item.provider_id}`}>Manage</Link>
        ) : null}
      </div>
    </article>
  );
}
