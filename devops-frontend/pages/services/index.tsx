import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { FormEvent, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  FilterBar,
  ColumnChooser,
  CopyButton,
  DataTable,
  EmptyState,
  FreshnessIndicator,
  LoadState,
  PORTAL_LOAD_TIMEOUT_MS,
  InspectorDrawer,
  PageFilters,
  RelativeTime,
  StatusBadge,
  buildPortalApiUrl,
  portalFetch,
  useWorkspaceScope,
  type ColumnChooserOption,
  type DataTableColumn,
  type LoadFailure,
} from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import { rememberService } from '../../lib/recentServices';
import { ServiceClassBadge } from '../../components/SreServiceWorkspace';
import { SERVICE_CLASSES, catalogueSliTone, inventoryServicesPath, scheduleModeCopy, scoreDisplay, serviceHealthLabel } from '../../lib/sreMonitoring';
import { environmentMatches, shortEnvironmentName } from '../../lib/operationalViews';
import ScopedLink from '../../components/ScopedLink';
import { serviceDetailHref, serviceTicketHref } from '../../lib/scopeHref';
import { useApiUrl } from '../../context/ApiUrlContext';
import { expireIfUnauthorized, expireSession } from '../../lib/sessionExpiry';
import { serviceHasOwner, serviceNeedsSetup } from '../../lib/serviceSetup';
import { statTileValue } from '../../lib/statDisplay';

const DEVOPS_TOKEN_KEY = 'devops_token';
const SERVICE_COLUMNS_STORAGE_KEY = 'service-columns';
const SERVICE_POLL_MS = 45_000;
const SERVICE_COLUMN_OPTIONS: ColumnChooserOption[] = [
  { id: 'project', label: 'Project' },
  { id: 'owner', label: 'Owner team' },
  { id: 'class', label: 'Class' },
  { id: 'health', label: 'Health' },
  { id: 'findings', label: 'Findings' },
  { id: 'evaluation', label: 'Last evaluation' },
  { id: 'tickets', label: 'Requests' },
];

interface ServiceRow {
  id: number;
  project_id?: number;
  service: string;
  repo: string;
  environment: string;
  team?: string;
  project_name?: string;
  criticality?: string;
  open_critical?: number;
  /** Undefined when the SLO records could not be read. */
  has_slo?: boolean;
  open_warning?: number;
  last_evaluated_at?: string;
  schedule_minutes?: number;
  last_availability_bps?: number;
  last_sli_state?: string;
  grafana_uid?: string;
  dashboard_url?: string;
  metrics_url?: string;
  promql?: string;
}

interface ProjectOption {
  id: number;
  name: string;
  code: string;
}

interface OwnerTeam {
  id: number;
  name: string;
  slug: string;
}

function label(value: string): string {
  const text = value.trim();
  return text || 'Unknown';
}

function firstQuery(value: string | string[] | undefined): string {
  const text = Array.isArray(value) ? value[0] : value;
  return (text || '').trim();
}

function readTeams(data: { teams?: unknown; owner_teams?: unknown }): OwnerTeam[] {
  const raw = Array.isArray(data?.owner_teams) ? data.owner_teams : Array.isArray(data?.teams) ? data.teams : [];
  return raw
    .map((item) => {
      const row = item as { id?: number; name?: string; slug?: string };
      return {
        id: typeof row.id === 'number' ? row.id : 0,
        name: String(row.name || '').trim(),
        slug: String(row.slug || '').trim(),
      };
    })
    .filter((item) => item.id > 0 && item.name);
}

async function loadOwnerTeams(apiUrl: string, token: string): Promise<OwnerTeam[]> {
  const [mine, options] = await Promise.all([
    portalFetch(buildPortalApiUrl(apiUrl, '/api/devops/my-teams'), { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS })
      .then((res) => (res.ok ? res.json() : {}))
      .catch(() => ({})),
    portalFetch(buildPortalApiUrl(apiUrl, '/api/devops/project-options'), { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS })
      .then((res) => (res.ok ? res.json() : {}))
      .catch(() => ({})),
  ]);
  const byId = new Map<number, OwnerTeam>();
  [...readTeams(mine), ...readTeams(options)].forEach((team) => byId.set(team.id, team));
  return [...byId.values()].sort((left, right) => left.name.localeCompare(right.name));
}

function teamMatches(serviceTeam: string, team: OwnerTeam | undefined): boolean {
  if (!team) return true;
  const current = serviceTeam.trim().toLowerCase();
  return current === team.name.toLowerCase() || (team.slug !== '' && current === team.slug.toLowerCase());
}

function needsSetup(item: ServiceRow): boolean {
  return serviceNeedsSetup(item, true);
}

function openFindingCount(item: ServiceRow): number {
  return (item.open_critical || 0) + (item.open_warning || 0);
}

export default function ServiceInventoryPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope, updateScope } = useWorkspaceScope();
  const envScope = scope.environment.trim();
  const [items, setItems] = useState<ServiceRow[]>([]);
  const [projects, setProjects] = useState<ProjectOption[]>([]);
  const [teams, setTeams] = useState<OwnerTeam[]>([]);
  const [error, setError] = useState('');
  const [loadFailure, setLoadFailure] = useState<LoadFailure | null>(null);
  const [refreshFailed, setRefreshFailed] = useState(false);
  const [loading, setLoading] = useState(true);
  const [query, setQuery] = useState('');
  const [ownerTeamId, setOwnerTeamId] = useState('');
  const [classFilter, setClassFilter] = useState('');
  const [findingsFilter, setFindingsFilter] = useState('');
  const [gapFilter, setGapFilter] = useState('');
  const [evaluatingId, setEvaluatingId] = useState<number | null>(null);
  const [filtersReady, setFiltersReady] = useState(false);
  const [hiddenColumns, setHiddenColumns] = useState<string[]>([]);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [preview, setPreview] = useState<ServiceRow | null>(null);
  const hasLoadedInventory = useRef(false);
  // Dropdown is driven strictly by the workspace scope (top-bar chip); the URL is kept in sync from it.
  const projectFilter = scope.projectId;

  useEffect(() => {
    if (!router.isReady || filtersReady) return;
    setQuery(firstQuery(router.query.q));
    setOwnerTeamId(firstQuery(router.query.team));
    setClassFilter(firstQuery(router.query.class));
    setFindingsFilter(firstQuery(router.query.findings));
    setGapFilter(firstQuery(router.query.gap));
    setFiltersReady(true);
  }, [filtersReady, router.isReady, router.query.class, router.query.findings, router.query.gap, router.query.q, router.query.team]);

  const selectedTeam = teams.find((team) => String(team.id) === ownerTeamId);

  useEffect(() => {
    if (!router.isReady || !filtersReady) return;
    const next = new URLSearchParams();
    if (projectFilter) next.set('project_id', projectFilter);
    if (scope.environment) next.set('environment', scope.environment);
    if (query.trim()) next.set('q', query.trim());
    if (ownerTeamId) next.set('team', ownerTeamId);
    if (classFilter) next.set('class', classFilter);
    if (findingsFilter) next.set('findings', findingsFilter);
    if (gapFilter) next.set('gap', gapFilter);
    const current = new URLSearchParams();
    ['project_id', 'environment', 'q', 'team', 'class', 'findings', 'gap'].forEach((key) => {
      const value = firstQuery(router.query[key]);
      if (value) current.set(key, value);
    });
    if (next.toString() === current.toString()) return;
    void router.replace({ pathname: '/services', query: Object.fromEntries(next.entries()) }, undefined, { shallow: true });
  }, [classFilter, filtersReady, findingsFilter, gapFilter, ownerTeamId, projectFilter, query, router, scope.environment]);

  const loadInventory = useCallback((silent = false) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      if (!silent) setLoading(false);
      expireSession();
      return Promise.resolve();
    }
    if (!filtersReady) return Promise.resolve();
    if (!silent) {
      setLoading(true);
      setLoadFailure(null);
    }
    const servicesUrl = buildPortalApiUrl(apiUrl, inventoryServicesPath());
    return Promise.all([
      portalFetch(servicesUrl, { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS }).then(async (res) => {
        if (expireIfUnauthorized(res.status)) return null;
        return { ok: res.ok, status: res.status, body: await res.json().catch(() => ({})) };
      }),
      portalFetch(buildPortalApiUrl(apiUrl, '/api/devops/projects'), { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS }).then(async (res) => {
        if (expireIfUnauthorized(res.status)) return null;
        return res.json().catch(() => ({}));
      }),
      loadOwnerTeams(apiUrl, token),
    ])
      .then(([servicesResult, projectsData, ownerTeams]) => {
        if (!servicesResult) return;
        const servicesData = servicesResult.body;
        if ((servicesData?.error && !Array.isArray(servicesData.services)) || (!servicesResult.ok && !Array.isArray(servicesData?.services))) {
          const failure: LoadFailure = {
            label: 'services',
            status: servicesResult.status,
            url: servicesUrl,
            message: servicesData?.error || 'Failed to load service inventory',
          };
          if (silent && hasLoadedInventory.current) {
            setRefreshFailed(true);
            return;
          }
          setLoadFailure(failure);
          return;
        }
        setLoadFailure(null);
        setRefreshFailed(false);
        hasLoadedInventory.current = true;
        setItems(Array.isArray(servicesData.services) ? servicesData.services as ServiceRow[] : []);
        const list = Array.isArray(projectsData?.projects) ? projectsData.projects : [];
        setProjects(
          list
            .map((item: { id?: number; name?: string; code?: string }) => ({
              id: typeof item.id === 'number' ? item.id : 0,
              name: item.name || '',
              code: item.code || '',
            }))
            .filter((item: ProjectOption) => item.id > 0),
        );
        setTeams(ownerTeams);
        setUpdatedAt(new Date());
      })
      .catch((err) => {
        const timedOut = err instanceof Error && err.name === 'AbortError';
        const failure: LoadFailure = {
          label: 'services',
          status: timedOut ? 'timed out' : undefined,
          url: servicesUrl,
          message: timedOut ? 'timed out' : 'Failed to load service inventory',
        };
        if (silent && hasLoadedInventory.current) {
          setRefreshFailed(true);
          return;
        }
        setLoadFailure(failure);
      })
      .finally(() => {
        if (!silent) setLoading(false);
      });
  }, [apiUrl, filtersReady]);

  useEffect(() => {
    void loadInventory();
  }, [loadInventory]);

  useEffect(() => {
    try {
      const stored = window.localStorage.getItem(SERVICE_COLUMNS_STORAGE_KEY);
      if (stored) setHiddenColumns(stored.split(',').map((id) => id.trim()).filter(Boolean));
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    const id = window.setInterval(() => {
      if (document.visibilityState === 'visible') void loadInventory(true);
    }, SERVICE_POLL_MS);
    return () => window.clearInterval(id);
  }, [loadInventory]);

  const rows = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return items.filter((item) => {
      if (envScope && !environmentMatches(item.environment, envScope)) return false;
      if (projectFilter && String(item.project_id || 0) !== projectFilter) return false;
      if (ownerTeamId && !teamMatches(item.team || '', selectedTeam)) return false;
      if (classFilter && (item.criticality || 'unclassified') !== classFilter) return false;
      if (findingsFilter === 'open' && openFindingCount(item) === 0) return false;
      if (findingsFilter === 'critical' && !(item.open_critical || 0)) return false;
      if (findingsFilter === 'none' && openFindingCount(item) > 0) return false;
      if (gapFilter === 'owner' && serviceHasOwner(item)) return false;
      if (gapFilter === 'slo' && item.has_slo !== false) return false;
      if (!needle) return true;
      return [item.service, item.repo, item.team, item.project_name].join(' ').toLowerCase().includes(needle);
    });
  }, [classFilter, envScope, findingsFilter, gapFilter, items, ownerTeamId, projectFilter, query, selectedTeam]);

  const scopedServices = useMemo(
    () => (envScope ? items.filter((item) => environmentMatches(item.environment, envScope)) : items),
    [envScope, items],
  );
  const inventorySubtitle = envScope
    ? `Services in ${envScope} with observability, findings, and configuration.`
    : 'Services with observability, findings, and configuration.';
  const envShort = shortEnvironmentName(envScope);
  const catalogueTitle = !envShort
    ? 'Service catalogue'
    : envShort === 'prod'
      ? 'Production catalogue'
      : `${envShort === 'uat' ? 'UAT' : envShort.charAt(0).toUpperCase() + envShort.slice(1)} catalogue`;
  const inventoryHint = envScope ? `${envScope} inventory` : 'Service inventory';

  const selectedProject = projects.find((project) => String(project.id) === projectFilter);
  const filterChips = [
    query.trim() ? { key: 'q', label: 'Search', value: query.trim() } : null,
    projectFilter ? { key: 'project', label: 'Project', value: selectedProject?.name || selectedProject?.code || projectFilter } : null,
    classFilter ? { key: 'class', label: 'Class', value: SERVICE_CLASSES.find((entry) => entry.value === classFilter)?.label || classFilter } : null,
    ownerTeamId ? { key: 'team', label: 'Owner team', value: selectedTeam?.name || ownerTeamId } : null,
    findingsFilter ? { key: 'findings', label: 'Findings', value: findingsFilter === 'open' ? 'Has open' : findingsFilter === 'critical' ? 'Has critical' : 'None open' } : null,
    gapFilter ? { key: 'gap', label: 'Missing', value: gapFilter === 'slo' ? 'SLO' : 'Owner' } : null,
  ].filter((chip): chip is { key: string; label: string; value: string } => Boolean(chip));
  const removeChip = (key: string) => {
    if (key === 'q') setQuery('');
    if (key === 'project') setProjectFilter('');
    if (key === 'class') setClassFilter('');
    if (key === 'team') setOwnerTeamId('');
    if (key === 'findings') setFindingsFilter('');
    if (key === 'gap') setGapFilter('');
  };
  const filtering = Boolean(query.trim() || ownerTeamId || classFilter || findingsFilter || gapFilter);
  const incompleteCount = scopedServices.filter(needsSetup).length;
  const openFindings = scopedServices.reduce((sum, item) => sum + openFindingCount(item), 0);

  const evaluateService = async (item: ServiceRow) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    setEvaluatingId(item.id);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/services/${item.id}/monitoring/refresh`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ environment: item.environment || '' }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok && response.status !== 202) {
        throw new Error(typeof data.error === 'string' ? data.error : 'Evaluation did not start');
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Evaluation did not start');
    } finally {
      setEvaluatingId(null);
    }
  };

  const search = (event: FormEvent) => {
    event.preventDefault();
    const first = rows[0];
    if (query.trim() && first) void router.push(serviceDetailHref(first.id, router.query));
  };

  const clearFilters = () => {
    // Keep project_id / environment — those come from the top-bar scope (SHA-63).
    setQuery('');
    setOwnerTeamId('');
    setClassFilter('');
    setFindingsFilter('');
    setGapFilter('');
  };

  const setProjectFilter = (value: string) => {
    updateScope({ projectId: value });
    const next = new URLSearchParams();
    if (value) next.set('project_id', value);
    if (scope.environment) next.set('environment', scope.environment);
    if (query.trim()) next.set('q', query.trim());
    if (ownerTeamId) next.set('team', ownerTeamId);
    if (classFilter) next.set('class', classFilter);
    if (findingsFilter) next.set('findings', findingsFilter);
    if (gapFilter) next.set('gap', gapFilter);
    void router.replace({ pathname: '/services', query: Object.fromEntries(next.entries()) }, undefined, { shallow: true });
  };

  const columns: DataTableColumn<ServiceRow>[] = useMemo(() => [
    {
      id: 'service',
      header: 'Service',
      cell: (item) => (
        <Link className="ig-cell-stack ig-cell-link" href={serviceDetailHref(item.id, router.query)}>
          <span className="ig-cell-title">{item.service || 'Unknown'}</span>
          <span className="ig-cell-meta">{needsSetup(item) ? 'Setup incomplete — resume from the service' : ((item.repo || '').trim() || 'Repository not connected')}</span>
        </Link>
      ),
    },
    {
      id: 'health',
      header: 'Health',
      cell: (item) => {
        const health = serviceHealthLabel(item);
        return <StatusBadge kind="status" value={health.label} tone={health.tone} />;
      },
    },
    {
      id: 'project',
      header: 'Project',
      cell: (item) => label(item.project_name || ''),
    },
    {
      id: 'owner',
      header: 'Owner team',
      cell: (item) => (label(item.team || '') === 'Unknown' ? 'Not assigned' : label(item.team || '')),
    },
    {
      id: 'class',
      header: 'Class',
      cell: (item) => <ServiceClassBadge value={item.criticality} />,
    },
    {
      id: 'findings',
      header: 'Findings',
      cell: (item) => (
        openFindingCount(item) ? (
          <ScopedLink className="ig-cell-link" href="/security/findings?open=1">
            {item.open_critical || 0} critical / {item.open_warning || 0} warning
          </ScopedLink>
        ) : 'No open findings'
      ),
    },
    {
      id: 'evaluation',
      header: 'Last evaluation',
      width: '11rem',
      cell: (item) => {
        const score = scoreDisplay({ state: item.last_sli_state, availability_bps: item.last_availability_bps });
        const when = item.last_evaluated_at || '';
        return (
          <div className="svc-eval">
            <span className={`sre-sli sre-sli--${catalogueSliTone(item.last_sli_state)}`}>{score}</span>
            {when ? <span className="ig-cell-meta"><RelativeTime value={when} /></span> : null}
            <button
              type="button"
              className="svc-eval__run"
              disabled={evaluatingId === item.id}
              title={scheduleModeCopy(item.schedule_minutes)}
              onClick={(event) => {
                event.stopPropagation();
                void evaluateService(item);
              }}
            >
              {evaluatingId === item.id ? 'Evaluating…' : 'Evaluate'}
            </button>
          </div>
        );
      },
    },
    {
      id: 'tickets',
      header: 'Requests',
      width: '10.5rem',
      cell: (item) => (
        <div className="runbooks__action-row">
          <Link className="btn btn-secondary btn-sm" href={serviceTicketHref('/changes/new', item)}>Change</Link>
          <Link className="btn btn-secondary btn-sm" href={serviceTicketHref('/incidents/new', item)}>Incident</Link>
        </div>
      ),
    },
  ], [evaluatingId, router.query]);
  const visibleColumns = useMemo(() => columns.filter((column) => !hiddenColumns.includes(column.id)), [columns, hiddenColumns]);

  const openPreview = (item: ServiceRow) => {
    rememberService({
      id: item.id,
      name: item.service,
      project: item.project_name,
      environment: item.environment,
    });
    setPreview(item);
  };

  return (
    <DevOpsLayout>
      <Head>
        <title>Service inventory - OpsTrellis</title>
      </Head>
      <div className="portal-page service-inventory-page">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">Services</span>
            <h1 className="portal-page__title">Service inventory</h1>
            <p className="portal-page__subtitle">{inventorySubtitle}</p>
            <p className="service-inventory__status" role="status">
              {`Registered services ${statTileValue(loading, scopedServices.length, { error: loadFailure ? 'failed' : error })} · Needs setup ${statTileValue(loading, incompleteCount, { error: loadFailure ? 'failed' : error })} · Open findings ${statTileValue(loading, openFindings, { error: loadFailure ? 'failed' : error })}`}
            </p>
          </div>
          {loading || loadFailure || filtering || rows.length ? <ScopedLink href={projectFilter ? `/services/new?project_id=${projectFilter}` : '/services/new'} className="btn btn-primary">Add service</ScopedLink> : null}
        </div>
        <section className="ops-minis service-inventory__summary" aria-label={`Service inventory summary: Registered services ${statTileValue(loading, scopedServices.length, { error: loadFailure ? 'failed' : error })}, Needs setup ${statTileValue(loading, incompleteCount, { error: loadFailure ? 'failed' : error })}, Open findings ${statTileValue(loading, openFindings, { error: loadFailure ? 'failed' : error })}`} aria-busy={loading}>
          <article className="ops-mini ops-mini--mint">
            <span>Registered services</span>
            <strong>{statTileValue(loading, scopedServices.length, { error: loadFailure ? 'failed' : error })}</strong>
            <small>{loading ? 'Loading…' : inventoryHint}</small>
          </article>
          <article className="ops-mini ops-mini--lilac">
            <span>Needs setup</span>
            <strong>{statTileValue(loading, incompleteCount, { error: loadFailure ? 'failed' : error })}</strong>
            <small>{loading ? 'Loading…' : 'Owner, repository, environment, or monitoring missing'}</small>
          </article>
          <article className="ops-mini ops-mini--blue ops-mini--linked">
            <ScopedLink href="/security/findings?open=1" className="ops-mini__link">
              <span>Open findings</span>
              <strong>{statTileValue(loading, openFindings, { error: loadFailure ? 'failed' : error })}</strong>
              <small>{loading ? 'Loading…' : 'Critical and warning on this inventory'}</small>
            </ScopedLink>
          </article>
        </section>
        {loadFailure && !loading ? <LoadState failure={loadFailure} onRetry={() => void loadInventory()} /> : null}
        {error ? <div className="alert alert-error">{error}</div> : null}
        <section className="portal-surface">
          <div className="portal-surface__header">
            <div>
              <h2 className="portal-surface__title">{catalogueTitle}</h2>
              <p className="portal-surface__subtitle">Open a row for observability, findings, and configuration.</p>
            </div>
          </div>
          <FilterBar
            noun="service"
            count={loading ? null : rows.length}
            search={{ value: query, onChange: setQuery, placeholder: 'Name, repository, or team' }}
            fields={[
              { key: 'project', label: 'Project', value: projectFilter, options: [...(projectFilter && !selectedProject ? [{ value: projectFilter, label: `Project ${projectFilter}` }] : []), ...projects.map((project) => ({ value: String(project.id), label: project.name || project.code }))], onChange: setProjectFilter },
              { key: 'class', label: 'Criticality', value: classFilter, options: SERVICE_CLASSES, onChange: setClassFilter },
              { key: 'owner', label: 'Owner team', value: ownerTeamId, options: teams.map((team) => ({ value: String(team.id), label: team.name })), onChange: setOwnerTeamId },
              { key: 'findings', label: 'Findings', value: findingsFilter, options: [{ value: 'open', label: 'Has open findings' }, { value: 'critical', label: 'Has critical findings' }, { value: 'none', label: 'No open findings' }], onChange: setFindingsFilter },
              { key: 'gap', label: 'Missing', value: gapFilter, options: [{ value: 'owner', label: 'No owner' }, { value: 'slo', label: 'No SLO' }], onChange: setGapFilter },
            ]}
            onClear={clearFilters}
            onSubmit={search}
            old={
              <form className="svc-filters svc-filters--inventory" onSubmit={search}>
                <label>
                  Search
                  <input className="input" type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Name, repository, or team" />
                </label>
                <label>
                  Project
                  <select className="input" value={projectFilter} onChange={(event) => setProjectFilter(event.target.value)}>
                    <option value="">All projects</option>
                    {projectFilter && !selectedProject ? <option value={projectFilter}>Project {projectFilter}</option> : null}
                    {projects.map((project) => (
                      <option key={project.id} value={project.id}>{project.name || project.code}</option>
                    ))}
                  </select>
                </label>
                <label>
                  Criticality
                  <select className="input" value={classFilter} onChange={(event) => setClassFilter(event.target.value)}>
                    <option value="">All classes</option>
                    {SERVICE_CLASSES.map((entry) => (
                      <option key={entry.value} value={entry.value}>{entry.label}</option>
                    ))}
                  </select>
                </label>
                <label>
                  Owner team
                  <select
                    className="input"
                    value={ownerTeamId}
                    onChange={(event) => setOwnerTeamId(event.target.value)}
                    disabled={loading || (!teams.length && !ownerTeamId)}
                    aria-busy={loading}
                  >
                    <option value="">
                      {loading ? 'Loading teams…' : teams.length ? 'All owner teams' : 'No owner teams available'}
                    </option>
                    {teams.map((team) => (
                      <option key={team.id} value={team.id}>{team.name}</option>
                    ))}
                  </select>
                </label>
                <label>
                  Findings
                  <select className="input" value={findingsFilter} onChange={(event) => setFindingsFilter(event.target.value)}>
                    <option value="">Any findings</option>
                    <option value="open">Has open findings</option>
                    <option value="critical">Has critical findings</option>
                    <option value="none">No open findings</option>
                  </select>
                </label>
                <label>
                  Missing
                  <select className="input" value={gapFilter} onChange={(event) => setGapFilter(event.target.value)}>
                    <option value="">Any setup</option>
                    <option value="owner">No owner</option>
                    <option value="slo">No SLO</option>
                  </select>
                </label>
                {filtering ? <button type="button" className="btn btn-secondary" onClick={clearFilters}>Clear</button> : <span />}
              </form>
            }
          />
          <PageFilters chips={filterChips} onRemoveChip={removeChip} />
          <div className="ig-table-toolbar" style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 12, margin: '8px 0' }}>
            <span className="ig-table-toolbar__count" role="status">
              {loading ? 'Loading…' : `Showing ${rows.length} of ${scopedServices.length} service${scopedServices.length === 1 ? '' : 's'}`}
            </span>
            <ColumnChooser
              storageKey={SERVICE_COLUMNS_STORAGE_KEY}
              options={SERVICE_COLUMN_OPTIONS}
              hidden={hiddenColumns}
              onChange={setHiddenColumns}
            />
            <FreshnessIndicator updatedAt={updatedAt} live={!loadFailure && !refreshFailed} loading={loading} refreshFailed={refreshFailed} onRefresh={() => void loadInventory()} label="Service inventory" />
          </div>
          {loadFailure && !loading ? null : (
          <div className="ig-legacy-table">
            <DataTable<ServiceRow>
              label="Service inventory"
              columns={visibleColumns}
              rows={rows}
              rowKey={(item) => item.id}
              loading={loading}
              activeKey={preview?.id ?? null}
              rowVersion={(item) => `${item.last_sli_state || ''}:${item.open_critical || 0}:${item.open_warning || 0}:${item.last_evaluated_at || ''}`}
              onRowOpen={openPreview}
              empty={
                <EmptyState
                  icon="◇"
                  title={filtering ? 'No services match these filters' : 'No production services yet'}
                  body={filtering ? 'Clear filters to see the full inventory.' : 'Add a service to this inventory.'}
                  action={filtering ? (
                    <button type="button" className="btn btn-secondary btn-sm" onClick={clearFilters}>Clear filters</button>
                  ) : (
                    <ScopedLink href={projectFilter ? `/services/new?project_id=${projectFilter}` : '/services/new'} className="btn btn-primary btn-sm">
                      Add service
                    </ScopedLink>
                  )}
                  learnMoreHref="/getting-started"
                  learnMoreLabel="How the service inventory works"
                />
              }
            />
          </div>
          )}
        </section>
        <InspectorDrawer
          open={Boolean(preview)}
          onClose={() => setPreview(null)}
          resetKey={preview?.id}
          label="Service preview"
          eyebrow="Service"
          title={preview?.service || 'Service'}
          subtitle={preview ? [preview.project_name || 'Project unknown', preview.environment || 'Environment unknown', preview.team || 'Owner not assigned'].join(' · ') : undefined}
          headerActions={preview ? <CopyButton value={preview.service} label="service name" /> : null}
          footer={preview ? (
            <div className="portal-page__actions">
              <Link className="btn btn-secondary" href={serviceTicketHref('/changes/new', preview)}>New change</Link>
              <Link className="btn btn-secondary" href={serviceTicketHref('/incidents/new', preview)}>New incident</Link>
              <Link className="btn btn-primary" href={serviceDetailHref(preview.id, router.query)}>Open full page</Link>
            </div>
          ) : null}
        >
          {preview ? (
            <div className="portal-stack">
              {needsSetup(preview) ? <p>Setup incomplete. Resume from the service page.</p> : null}
              <p>Repository: {(preview.repo || '').trim() || 'Not connected'}</p>
              <p>Class: <ServiceClassBadge value={preview.criticality} /></p>
              <p>
                Findings:{' '}
                {openFindingCount(preview)
                  ? <ScopedLink href="/security/findings?open=1">{preview.open_critical || 0} critical / {preview.open_warning || 0} warning</ScopedLink>
                  : 'No open findings'}
              </p>
              <p>
                Last evaluation:{' '}
                {preview.last_evaluated_at ? <RelativeTime value={preview.last_evaluated_at} /> : 'Not evaluated yet'}
                {' · '}
                {scoreDisplay({ state: preview.last_sli_state, availability_bps: preview.last_availability_bps })}
              </p>
              <p>{scheduleModeCopy(preview.schedule_minutes)}</p>
            </div>
          ) : null}
        </InspectorDrawer>
      </div>
    </DevOpsLayout>
  );
}
