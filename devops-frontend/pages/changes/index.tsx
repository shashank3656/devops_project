import Head from 'next/head';
import { useRouter } from 'next/router';
import Link from 'next/link';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  BulkBar,
  ChangeCatalogTable,
  ColumnChooser,
  FilterBar,
  NothingFound,
  options,
  useNewLook,
  CopyButton,
  EmptyState,
  FreshnessIndicator,
  LoadState,
  PORTAL_LOAD_TIMEOUT_MS,
  InspectorDrawer,
  PageFilters,
  SavedViews,
  buildPortalApiUrl,
  portalFetch,
  useSavedFilterViews,
  useWorkspaceScope,
  type ChangeCatalogRow,
  type ColumnChooserOption,
  type FilterField,
  type LoadFailure,
  type RowKey,
  type SavedView,
} from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import BlockedAction from '../../components/BlockedAction';
import FreezeBanner from '../../components/FreezeBanner';
import { useApiUrl } from '../../context/ApiUrlContext';
import { changeIsFrozen, type DeploymentFreeze } from '../../lib/deploymentFreezes';
import {
  OPERATIONS_SCOPE,
  OPERATIONS_STORAGE_KEY,
  environmentMatches,
  resolveEnvironmentOptions,
  shortEnvironmentName,
} from '../../lib/operationalViews';
import { expireIfUnauthorized, expireSession } from '../../lib/sessionExpiry';

type ChangeView = { team: string; environment: string; mine: string; unassigned: string; awaiting: string; query: string; status: string; type: string };

/** Statuses that still need the assignee (matches workspaceChangeNeedsAction + scheduled). */
const AWAITING_ACTION_STATUSES = new Set(['new', 'scheduled', 'implementing', 'monitoring']);

const CHANGE_COLUMNS_STORAGE_KEY = 'opstrellis-change-columns';
const CHANGE_POLL_MS = 45_000;
const CHANGE_COLUMN_OPTIONS: ColumnChooserOption[] = [
  { id: 'service', label: 'Service' },
  { id: 'priority', label: 'Priority' },
  { id: 'environment', label: 'Environment' },
  { id: 'window', label: 'Window' },
  { id: 'risk', label: 'Risk' },
  { id: 'type', label: 'Type' },
  { id: 'created', label: 'Created' },
  { id: 'incidents', label: 'Incidents' },
];

const CHANGE_STATUSES = [
  { value: 'new', label: 'New' },
  { value: 'scheduled', label: 'Scheduled' },
  { value: 'implementing', label: 'Implementing' },
  { value: 'implemented', label: 'Implemented' },
  { value: 'monitoring', label: 'Monitoring' },
  { value: 'resolved', label: 'Resolved' },
  { value: 'closed', label: 'Closed' },
  { value: 'failed', label: 'Failed' },
  { value: 'cancelled', label: 'Cancelled' },
];
const CHANGE_TYPES = [
  { value: 'standard', label: 'Standard' },
  { value: 'normal', label: 'Normal' },
  { value: 'emergency', label: 'Emergency' },
  { value: 'preview', label: 'Preview' },
  { value: 'flag', label: 'Feature flag' },
];

/** Page-specific saved views only — operational dims use separate toggles (SHA-52). */
const CHANGE_VIEW_PRESETS: SavedView<ChangeView>[] = [
  // Assignee + open action states — not status=new alone (that hides implementing changes).
  { name: 'Changes awaiting my approval', filters: { team: '', environment: '', mine: '1', unassigned: '', awaiting: '1', query: '', status: '', type: '' } },
  { name: 'Failed changes', filters: { team: '', environment: '', mine: '', unassigned: '', awaiting: '', query: '', status: 'failed', type: '' } },
];

function currentUsername(): string {
  try {
    const raw = localStorage.getItem(DEVOPS_USER_KEY);
    const user = raw ? JSON.parse(raw) as { username?: string } : null;
    return typeof user?.username === 'string' ? user.username : '';
  } catch {
    return '';
  }
}

function queryValue(value: string | string[] | undefined): string {
  return Array.isArray(value) ? value[0] || '' : value || '';
}

const DEVOPS_TOKEN_KEY = 'devops_token';
const DEVOPS_USER_KEY = 'devops_user';

function storedIsAdmin(): boolean {
  try {
    const raw = localStorage.getItem(DEVOPS_USER_KEY);
    const user = raw ? JSON.parse(raw) as { role?: string } : null;
    return user?.role === 'admin';
  } catch {
    return false;
  }
}

interface ChangeRow {
  id: number;
  change_number: string;
  project_id?: number;
  project_name?: string;
  project_code?: string;
  service: string;
  environment: string;
  repo: string;
  pr_number: number;
  sha: string;
  title: string;
  summary?: string;
  author?: string;
  status: string;
  cab_status?: string;
  change_type: string;
  linked_incidents: number;
  assignee_username?: string;
  priority?: string;
  risk_level?: string;
  created_at: string;
  cab_window_start?: string | null;
  cab_window_end?: string | null;
}

export default function ChangesCatalogPage() {
  const newLook = useNewLook();
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope, updateScope } = useWorkspaceScope();
  const [items, setItems] = useState<ChangeRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [bulkActing, setBulkActing] = useState('');
  const [error, setError] = useState('');
  const [loadFailure, setLoadFailure] = useState<LoadFailure | null>(null);
  const [refreshFailed, setRefreshFailed] = useState(false);
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState('');
  const [typeFilter, setTypeFilter] = useState('');
  const [mine, setMine] = useState(false);
  const [unassigned, setUnassigned] = useState(false);
  const [awaiting, setAwaiting] = useState(false);
  const [catalogEnvironments, setCatalogEnvironments] = useState<string[]>([]);
  const [preview, setPreview] = useState<ChangeCatalogRow | null>(null);
  const [filtersReady, setFiltersReady] = useState(false);
  const [selectedKeys, setSelectedKeys] = useState<Set<RowKey>>(new Set());
  const [copied, setCopied] = useState(false);
  const [hiddenColumns, setHiddenColumns] = useState<string[]>([]);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [freezes, setFreezes] = useState<DeploymentFreeze[]>([]);
  const hasLoadedItems = useRef(false);
  const environmentFilter = shortEnvironmentName(scope.environment);
  const webhookUrl = `${apiUrl.replace(/\/$/, '')}/api/webhooks/change`;
  const token = typeof window !== 'undefined' ? localStorage.getItem(DEVOPS_TOKEN_KEY) : null;
  const { remoteViews, ready: savedViewsReady, saveRemote, deleteRemote } = useSavedFilterViews<ChangeView>({
    apiUrl,
    token,
    scope: OPERATIONS_SCOPE,
    storageKey: OPERATIONS_STORAGE_KEY,
    portal: 'devops',
  });

  const load = useCallback(async (silent = false) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      if (!silent) setLoading(false);
      expireSession();
      return;
    }
    if (!silent) {
      setLoading(true);
      setLoadFailure(null);
    }
    const params = new URLSearchParams();
    const projectId = queryValue(router.query.project_id) || scope.projectId;
    const environment = environmentFilter;
    if (projectId) params.set('project_id', projectId);
    if (environment) params.set('environment', environment);
    if (statusFilter) params.set('status', statusFilter);
    if (typeFilter) params.set('change_type', typeFilter);
    if (query.trim()) params.set('q', query.trim());
    const search = params.toString();
    const listUrl = buildPortalApiUrl(apiUrl, `/api/devops/changes?${search}`);
    try {
      const res = await portalFetch(listUrl, { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS });
      if (expireIfUnauthorized(res.status)) return;
      const data = await res.json().catch(() => ({}));
      let changes = Array.isArray(data?.changes) ? data.changes : [];
      if (storedIsAdmin()) {
        const adminRes = await portalFetch(buildPortalApiUrl(apiUrl, `/api/admin/changes?${search}`), {
          token,
          timeoutMs: PORTAL_LOAD_TIMEOUT_MS,
        });
        if (expireIfUnauthorized(adminRes.status)) return;
        if (adminRes.ok) {
          const adminData = await adminRes.json().catch(() => ({}));
          if (Array.isArray(adminData?.changes)) changes = adminData.changes;
        }
      }
      if (!res.ok && changes.length === 0) {
        const failure: LoadFailure = {
          label: 'changes',
          status: res.status,
          url: listUrl,
          message: data?.error || 'Failed to load changes',
        };
        if (silent && hasLoadedItems.current) {
          setRefreshFailed(true);
          return;
        }
        setLoadFailure(failure);
        return;
      }
      hasLoadedItems.current = true;
      setItems(changes);
      setUpdatedAt(new Date());
      setLoadFailure(null);
      setRefreshFailed(false);
    } catch (err) {
      const timedOut = err instanceof Error && err.name === 'AbortError';
      const failure: LoadFailure = {
        label: 'changes',
        status: timedOut ? 'timed out' : undefined,
        url: listUrl,
        message: timedOut ? 'timed out' : 'Failed to load changes',
      };
      if (silent && hasLoadedItems.current) {
        setRefreshFailed(true);
        return;
      }
      setLoadFailure(failure);
    } finally {
      if (!silent) setLoading(false);
    }
  }, [apiUrl, environmentFilter, query, router.query.project_id, scope.projectId, statusFilter, typeFilter]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    const auth = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!apiUrl || !auth) {
      setFreezes([]);
      return;
    }
    const params = new URLSearchParams();
    const projectId = queryValue(router.query.project_id);
    const environment = queryValue(router.query.environment);
    if (projectId) params.set('project_id', projectId);
    if (environment) params.set('environment', environment);
    const query = params.toString();
    let cancelled = false;
    portalFetch(buildPortalApiUrl(apiUrl, query ? `/api/devops/freezes?${query}` : '/api/devops/freezes'), {
      token: auth,
      timeoutMs: PORTAL_LOAD_TIMEOUT_MS,
    })
      .then(async (res) => (res.ok ? res.json() : null))
      .then((body) => {
        if (cancelled) return;
        setFreezes(Array.isArray(body?.freezes) ? body.freezes : []);
      })
      .catch(() => {
        if (!cancelled) setFreezes([]);
      });
    return () => {
      cancelled = true;
    };
  }, [apiUrl, router.query.environment, router.query.project_id]);

  useEffect(() => {
    try {
      const stored = window.localStorage.getItem(CHANGE_COLUMNS_STORAGE_KEY);
      if (stored) setHiddenColumns(stored.split(',').map((id) => id.trim()).filter(Boolean));
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    const id = window.setInterval(() => {
      if (document.visibilityState === 'visible') void load(true);
    }, CHANGE_POLL_MS);
    return () => window.clearInterval(id);
  }, [load]);

  useEffect(() => {
    if (!router.isReady || filtersReady) return;
    setStatusFilter(queryValue(router.query.status));
    setTypeFilter(queryValue(router.query.change_type));
    setQuery(queryValue(router.query.q));
    setMine(router.query.mine === '1');
    setUnassigned(router.query.unassigned === '1');
    setAwaiting(router.query.awaiting === '1');
    const fromQuery = shortEnvironmentName(queryValue(router.query.environment));
    if (fromQuery && fromQuery !== shortEnvironmentName(scope.environment)) {
      updateScope({ environment: fromQuery });
    }
    setFiltersReady(true);
  }, [filtersReady, router.isReady, router.query, scope.environment, updateScope]);

  useEffect(() => {
    if (!router.isReady || !filtersReady) return;
    const next: Record<string, string> = {};
    const projectId = queryValue(router.query.project_id) || scope.projectId;
    if (projectId) next.project_id = projectId;
    if (environmentFilter) next.environment = environmentFilter;
    if (statusFilter) next.status = statusFilter;
    if (typeFilter) next.change_type = typeFilter;
    if (query.trim()) next.q = query.trim();
    if (mine) next.mine = '1';
    if (unassigned) next.unassigned = '1';
    if (awaiting) next.awaiting = '1';
    const current = new URLSearchParams();
    Object.entries(next).forEach(([key, value]) => current.set(key, value));
    const existing = new URLSearchParams();
    ['project_id', 'environment', 'status', 'change_type', 'q', 'mine', 'unassigned', 'awaiting'].forEach((key) => {
      const value = queryValue(router.query[key]);
      if (value) existing.set(key, value);
    });
    if (current.toString() === existing.toString()) return;
    void router.replace({ pathname: '/changes', query: next }, undefined, { shallow: true });
  }, [awaiting, environmentFilter, filtersReady, mine, query, router, scope.projectId, statusFilter, typeFilter, unassigned]);

  useEffect(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!apiUrl || !token || !scope.projectId) {
      setCatalogEnvironments([]);
      return;
    }
    let cancelled = false;
    fetch(`${apiUrl}/api/devops/environment-catalog?project_id=${encodeURIComponent(scope.projectId)}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => {
        if (cancelled) return;
        const names = Array.isArray(data?.environments)
          ? data.environments.map((row: { name?: string }) => String(row?.name || '').trim()).filter(Boolean)
          : [];
        setCatalogEnvironments(names);
      })
      .catch(() => {
        if (!cancelled) setCatalogEnvironments([]);
      });
    return () => {
      cancelled = true;
    };
  }, [apiUrl, scope.projectId]);

  const environmentOptions = useMemo(
    () => resolveEnvironmentOptions(catalogEnvironments, environmentFilter),
    [catalogEnvironments, environmentFilter],
  );

  const setEnvironmentFilter = (value: string) => {
    updateScope({ environment: shortEnvironmentName(value) });
  };

  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const username = currentUsername().toLowerCase();
    const rows = items
      .filter((item) => {
        if (!environmentMatches(item.environment, environmentFilter)) return false;
        if (mine) {
          const assignee = (item.assignee_username || '').toLowerCase();
          if (!username || assignee !== username) return false;
        }
        if (unassigned && (item.assignee_username || '').trim()) return false;
        if (awaiting && !AWAITING_ACTION_STATUSES.has(String(item.status || '').toLowerCase())) return false;
        if (!needle) return true;
        return `${item.change_number} ${item.repo} ${item.title} ${item.summary || ''} ${item.service} ${item.sha} ${item.pr_number}`
          .toLowerCase()
          .includes(needle);
      })
      .map((item) => ({
        ...item,
        frozen: changeIsFrozen(item, freezes),
      }));
    if (statusFilter.toLowerCase() !== 'scheduled') return rows;
    return [...rows].sort((left, right) => {
      const leftStart = left.cab_window_start || '';
      const rightStart = right.cab_window_start || '';
      if (leftStart === rightStart) return (left.cab_window_end || '').localeCompare(right.cab_window_end || '');
      if (!leftStart) return 1;
      if (!rightStart) return -1;
      return leftStart.localeCompare(rightStart);
    });
  }, [awaiting, environmentFilter, freezes, items, mine, query, statusFilter, unassigned]);

  const implementedCount = items.filter((item) => item.status === 'implemented' || item.status === 'monitoring' || item.status === 'resolved' || item.status === 'closed').length;
  const failedCount = items.filter((item) => item.status === 'failed').length;
  const watchingCount = items.filter((item) => item.status === 'monitoring' || item.status === 'implemented').length;
  const pendingApprove = items.filter((item) => AWAITING_ACTION_STATUSES.has(String(item.status || '').toLowerCase()) && item.cab_status !== 'approved').length;

  const filterChips = [
    query.trim() ? { key: 'query', label: 'Search', value: query.trim() } : null,
    statusFilter ? { key: 'status', label: 'Status', value: statusFilter } : null,
    typeFilter ? { key: 'type', label: 'Type', value: typeFilter } : null,
    environmentFilter ? { key: 'environment', label: 'Environment', value: environmentFilter } : null,
    mine ? { key: 'mine', label: 'Assigned', value: 'Mine' } : null,
    awaiting ? { key: 'awaiting', label: 'Action', value: 'Awaiting' } : null,
    unassigned ? { key: 'unassigned', label: 'Assignee', value: 'Unassigned' } : null,
  ].filter((chip): chip is { key: string; label: string; value: string } => Boolean(chip));
  const hasFilters = filterChips.length > 0;

  const clearChangeFilters = () => {
    setQuery('');
    setStatusFilter('');
    setTypeFilter('');
    setEnvironmentFilter('');
    setMine(false);
    setAwaiting(false);
    setUnassigned(false);
  };

  const removeChip = (key: string) => {
    if (key === 'query') setQuery('');
    if (key === 'status') setStatusFilter('');
    if (key === 'type') setTypeFilter('');
    if (key === 'environment') setEnvironmentFilter('');
    if (key === 'mine') setMine(false);
    if (key === 'awaiting') setAwaiting(false);
    if (key === 'unassigned') setUnassigned(false);
  };

  const search = { value: query, onChange: setQuery, label: 'Search changes', placeholder: 'Search repo, PR, SHA, title, summary' };
  const filterFields: FilterField[] = [
    { key: 'status', label: 'Status', value: statusFilter, options: CHANGE_STATUSES, onChange: setStatusFilter },
    { key: 'type', label: 'Type', value: typeFilter, options: CHANGE_TYPES, onChange: setTypeFilter },
    { key: 'environment', label: 'Environment', value: environmentFilter, options: options(environmentOptions), onChange: setEnvironmentFilter },
    { key: 'awaiting', label: 'Awaiting action', kind: 'yes', value: awaiting ? '1' : '', onChange: (value) => setAwaiting(value === '1') },
    { key: 'mine', label: 'Assigned to me', kind: 'yes', value: mine ? '1' : '', onChange: (value) => setMine(value === '1') },
    { key: 'unassigned', label: 'Not assigned', kind: 'yes', value: unassigned ? '1' : '', onChange: (value) => setUnassigned(value === '1') },
  ];
  const columnMenu = <ColumnChooser storageKey={CHANGE_COLUMNS_STORAGE_KEY} options={CHANGE_COLUMN_OPTIONS} hidden={hiddenColumns} onChange={setHiddenColumns} />;
  const freshness = <FreshnessIndicator updatedAt={updatedAt} live={!loadFailure && !refreshFailed} loading={loading} refreshFailed={refreshFailed} onRefresh={() => void load()} label="Changes" />;

  const runBulk = async (action: string) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    const ids = Array.from(selectedKeys).map((key) => Number(key)).filter((id) => id > 0);
    if (!token || ids.length === 0) return;
    setBulkActing(action);
    setError('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/changes?mode=bulk`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
          'X-Change-Bulk': '1',
        },
        body: JSON.stringify({ ids, action }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(data?.error || `Bulk ${action} failed`);
        return;
      }
      if (Array.isArray(data.errors) && data.errors.length) {
        setError(data.errors.slice(0, 3).join('; '));
      }
      setSelectedKeys(new Set());
      await load();
    } catch {
      setError(`Bulk ${action} failed`);
    } finally {
      setBulkActing('');
    }
  };

  const copyWebhook = async () => {
    try {
      await navigator.clipboard.writeText(webhookUrl);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      setCopied(false);
    }
  };

  return (
    <DevOpsLayout>
      <Head>
        <title>Changes - OpsTrellis</title>
      </Head>
      <div className="portal-page changes-page">
        <div className="portal-page__header">
          <div>
            <h1 className="portal-page__title">Changes</h1>
          </div>
          <div className="portal-page__actions">
            <button type="button" className="btn btn-primary" onClick={() => void router.push('/changes/new')}>
              New change
            </button>
          </div>
        </div>

        <FreezeBanner />
        {loadFailure && !loading ? <LoadState failure={loadFailure} onRetry={() => void load()} /> : null}
        {error ? <div className="alert alert-error">{error}</div> : null}

        {/* Summary counts stay above filters and the table (SHA-52). */}
        <section className="changes-facts" aria-label="Change summary" aria-busy={loading}>
          <div><span>Changes</span><strong>{loading ? '—' : items.length}</strong></div>
          <div><span>Awaiting approval</span><strong>{loading ? '—' : pendingApprove}</strong></div>
          <div><span>Watching</span><strong>{loading ? '—' : watchingCount}</strong></div>
          <div><span>Shipped</span><strong>{loading ? '—' : implementedCount}</strong></div>
          <div><span>Failed</span><strong>{loading ? '—' : failedCount}</strong></div>
        </section>

        <SavedViews<ChangeView>
          storageKey={OPERATIONS_STORAGE_KEY}
          current={{ team: '', environment: environmentFilter, mine: mine ? '1' : '', unassigned: unassigned ? '1' : '', awaiting: awaiting ? '1' : '', query, status: statusFilter, type: typeFilter }}
          onApply={(next) => {
            setQuery(next.query || '');
            setStatusFilter(next.status || '');
            setTypeFilter(next.type || '');
            setMine(next.mine === '1');
            setUnassigned(next.unassigned === '1');
            setAwaiting(next.awaiting === '1');
            setEnvironmentFilter(next.environment || '');
          }}
          presets={CHANGE_VIEW_PRESETS}
          canSave={Boolean(query.trim() || statusFilter || typeFilter || mine || unassigned || awaiting || environmentFilter)}
          serverViews={savedViewsReady ? remoteViews : undefined}
          onServerSave={saveRemote}
          onServerDelete={deleteRemote}
        />

        <BulkBar count={selectedKeys.size} noun="change" onClear={() => setSelectedKeys(new Set())}>
          <BlockedAction blocked={!!bulkActing} reason="Wait for the current action to finish.">
          <button type="button" className="btn btn-primary" disabled={!!bulkActing} title={bulkActing ? 'Wait for the current action to finish.' : 'Approve the selected changes'} onClick={() => void runBulk('approve')}>
            {bulkActing === 'approve' ? 'Approving…' : 'Approve'}
          </button>
          <button type="button" className="btn btn-secondary" disabled={!!bulkActing} onClick={() => void runBulk('schedule')}>
            {bulkActing === 'schedule' ? 'Scheduling…' : 'Schedule'}
          </button>
          <button type="button" className="btn btn-secondary" disabled={!!bulkActing} onClick={() => void runBulk('implement')}>
            {bulkActing === 'implement' ? 'Starting…' : 'Implement'}
          </button>
          <button type="button" className="btn btn-secondary" disabled={!!bulkActing} onClick={() => void runBulk('cancel')}>
            {bulkActing === 'cancel' ? 'Cancelling…' : 'Cancel'}
          </button>
          <button type="button" className="btn btn-secondary" disabled={!!bulkActing} onClick={() => void runBulk('close')}>
            {bulkActing === 'close' ? 'Closing…' : 'Close'}
          </button>
          </BlockedAction>
        </BulkBar>

        <FilterBar
          noun="change"
          count={loading || loadFailure ? null : visible.length}
          total={items.length}
          search={search}
          fields={filterFields}
          onClear={clearChangeFilters}
          actions={columnMenu}
          old={null}
        />
        <section className={`portal-surface${newLook ? ' look-list' : ''}`}>
          {newLook ? null : <>
          <div className="portal-surface__header">
            <div>
              <span className="portal-surface__eyebrow">Catalog</span>
              <h2 className="portal-surface__title">Recorded changes</h2>
            </div>
            <div className="ig-filter-bar devops-incident-filter-row">
              <input aria-label="Search changes"
                className="input"
                placeholder="Search repo, PR, SHA, title, summary"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
              />
              <select aria-label="Filter by status" className="input" value={statusFilter} onChange={(event) => setStatusFilter(event.target.value)}>
                <option value="">All status</option>
                {CHANGE_STATUSES.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
              </select>
              <select aria-label="Filter by type" className="input" value={typeFilter} onChange={(event) => setTypeFilter(event.target.value)}>
                <option value="">All types</option>
                {CHANGE_TYPES.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
              </select>
              <select aria-label="Filter by environment" className="input" value={environmentFilter} onChange={(event) => setEnvironmentFilter(event.target.value)}>
                <option value="">All envs</option>
                {environmentOptions.map((environment) => (
                  <option key={environment} value={environment}>{environment}</option>
                ))}
              </select>
              <button type="button" className={`btn btn-sm ${awaiting ? 'btn-primary' : 'btn-secondary'}`} aria-pressed={awaiting} onClick={() => setAwaiting((value) => !value)} title="New, scheduled, implementing, or monitoring">Awaiting action</button>
            </div>
          </div>
          <PageFilters chips={filterChips} onRemoveChip={removeChip} onClear={hasFilters ? clearChangeFilters : undefined} />
          <div className="ig-table-toolbar" style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 12, margin: '8px 0' }}>
            <span className="ig-table-toolbar__count" role="status">
              {loading ? 'Loading…' : `Showing ${visible.length} of ${items.length} change${items.length === 1 ? '' : 's'}`}
            </span>
            {columnMenu}
            {freshness}
          </div>
          </>}
          {loadFailure && !loading ? null : (
          <ChangeCatalogTable
            rows={visible}
            loading={loading}
            showRisk
            selectable
            selectedKeys={selectedKeys}
            onSelectionChange={setSelectedKeys}
            hiddenColumns={hiddenColumns}
            rowVersion={(item) => `${item.status || ''}:${item.cab_status || ''}`}
            empty={
              hasFilters && newLook ? (
                <NothingFound nouns="changes" search={search} fields={filterFields} onClear={clearChangeFilters} />
              ) : hasFilters ? (
                <EmptyState
                  icon="○"
                  title="No changes match these filters"
                  body="Clear a filter or two to bring the catalog back."
                  action={<button type="button" className="btn btn-secondary btn-sm" onClick={clearChangeFilters}>Clear filters</button>}
                />
              ) : (
                <EmptyState
                  icon="⇄"
                  title="No changes yet"
                  body="Create a change from a pull request, or record merges automatically with the change webhook."
                  action={<Link href="/changes/new" className="btn btn-primary btn-sm">Create from PR</Link>}
                  learnMoreHref="/getting-started"
                  learnMoreLabel="Getting started"
                />
              )
            }
            onOpen={(item) => setPreview(item)}
          />
          )}
        </section>
        {newLook ? freshness : null}

        <section className="portal-surface" aria-label="Webhook setup">
          <div className="portal-surface__header">
            <div>
              <h2 className="portal-surface__title">Webhook setup</h2>
              <p className="portal-surface__subtitle">
                Record merges from CI. Sample GitHub Actions and auth details are in{' '}
                <Link href="/operations/webhooks">webhook settings</Link>
                {' '}and <code>docs/CICD.md</code>.
              </p>
            </div>
            <div className="portal-page__actions">
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => void copyWebhook()}>
                {copied ? 'Copied' : 'Copy webhook URL'}
              </button>
              <Link href="/operations/webhooks" className="btn btn-secondary btn-sm">Open webhook settings</Link>
            </div>
          </div>
        </section>
        <InspectorDrawer
          open={Boolean(preview)}
          onClose={() => setPreview(null)}
          resetKey={preview?.id}
          label="Change preview"
          eyebrow="Change"
          title={preview?.change_number || 'Change'}
          subtitle={preview ? [preview.service || 'Service unknown', preview.environment && preview.environment !== 'unspecified' ? preview.environment : 'Environment unknown', preview.status].filter(Boolean).join(' · ') : undefined}
          headerActions={preview ? <CopyButton value={preview.change_number || String(preview.id)} label="change number" /> : null}
          footer={preview ? <Link className="btn btn-primary" href={`/changes/${preview.id}`}>Open change</Link> : null}
        >
          {preview ? (
            <div className="portal-stack">
              <p>{preview.title || 'No title was saved.'}</p>
              <p>{preview.summary || 'No summary was saved.'}</p>
              <p>Service: {preview.service || 'Unknown'} · Environment: {preview.environment && preview.environment !== 'unspecified' ? preview.environment : 'Unknown'}</p>
              <p>Assigned to: {preview.assignee_username || 'Unassigned'} · Status: {preview.status || 'Unknown'}</p>
              {preview.sha ? <p>Commit <code>{preview.sha}</code> <CopyButton value={preview.sha} label="commit SHA" /></p> : <p>Commit SHA is unknown.</p>}
            </div>
          ) : null}
        </InspectorDrawer>
      </div>
    </DevOpsLayout>
  );
}
