import Head from 'next/head';
import { useRouter } from 'next/router';
import Link from 'next/link';
import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  BulkBar,
  ChangeCatalogTable,
  ColumnChooser,
  CopyButton,
  EmptyState,
  FreshnessIndicator,
  InspectorDrawer,
  PageFilters,
  SavedViews,
  useSavedFilterViews,
  type ChangeCatalogRow,
  type ColumnChooserOption,
  type RowKey,
  type SavedView,
} from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import BlockedAction from '../../components/BlockedAction';
import { useApiUrl } from '../../context/ApiUrlContext';
import { OPERATIONS_SCOPE, OPERATIONS_STORAGE_KEY, OPERATIONS_VIEW_PRESETS, environmentMatches } from '../../lib/operationalViews';

type ChangeView = { team: string; environment: string; mine: string; unassigned: string; awaiting: string; query: string; status: string; type: string };

/** Statuses that still need the assignee (matches workspaceChangeNeedsAction + scheduled). */
const AWAITING_ACTION_STATUSES = new Set(['new', 'scheduled', 'implementing', 'monitoring']);

const CHANGE_COLUMNS_STORAGE_KEY = 'opstrellis-change-columns';
const CHANGE_POLL_MS = 45_000;
const CHANGE_COLUMN_OPTIONS: ColumnChooserOption[] = [
  { id: 'priority', label: 'Priority' },
  { id: 'environment', label: 'Environment' },
  { id: 'risk', label: 'Risk' },
  { id: 'type', label: 'Type' },
  { id: 'created', label: 'Created' },
  { id: 'incidents', label: 'Incidents' },
];

const CHANGE_VIEW_PRESETS: SavedView<ChangeView>[] = [
  ...OPERATIONS_VIEW_PRESETS.map((preset) => ({ name: preset.name, filters: { ...preset.filters, query: '', status: '', type: '', awaiting: '' } })),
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
}

const CHANGE_WEBHOOK_SAMPLE = `- name: Record OpsTrellis change
  if: success() && github.ref == 'refs/heads/main'
  env:
    OPSTRELLIS_API: \${{ secrets.OPSTRELLIS_API_URL }}
    OPSTRELLIS_SECRET: \${{ secrets.CHANGE_WEBHOOK_SECRET }}
    CHANGE_TITLE: \${{ github.event.head_commit.message }}
    CHANGE_SUMMARY: \${{ github.event.pull_request.body || github.event.head_commit.message }}
    CHANGE_AUTHOR: \${{ github.actor }}
    PR_NUMBER: \${{ github.event.pull_request.number || 0 }}
    PR_URL: \${{ github.event.pull_request.html_url || '' }}
  run: |
    set -euo pipefail
    SERVICE="\${GITHUB_REPOSITORY##*/}"
    TITLE="$(printf '%s' "$CHANGE_TITLE" | head -n1)"
    SUMMARY="$(printf '%s' "$CHANGE_SUMMARY" | head -c 8000)"
    curl -sf -X POST "\${OPSTRELLIS_API%/}/api/webhooks/change" \\
      -H "Content-Type: application/json" \\
      -H "X-CI-Secret: $OPSTRELLIS_SECRET" \\
      --data "$(jq -n \\
        --arg repo "$GITHUB_REPOSITORY" \\
        --arg sha "$GITHUB_SHA" \\
        --arg previous_sha "\${GITHUB_EVENT_BEFORE:-}" \\
        --arg service "$SERVICE" \\
        --arg title "$TITLE" \\
        --arg summary "$SUMMARY" \\
        --arg author "$CHANGE_AUTHOR" \\
        --arg pr_url "$PR_URL" \\
        --arg pipeline_url "$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID" \\
        --arg status "implemented" \\
        --arg sbom_url "\${SBOM_URL:-}" \\
        --arg attestation_url "\${ATTESTATION_URL:-}" \\
        --arg image_digest "\${IMAGE_DIGEST:-}" \\
        --argjson pr_number "\${PR_NUMBER:-0}" \\
        --argjson infracost_report "\${INFRACOST_REPORT:-null}" \\
        '{
          repo: $repo,
          sha: $sha,
          previous_sha: $previous_sha,
          service: $service,
          title: $title,
          summary: $summary,
          author: $author,
          pr_number: $pr_number,
          pr_url: $pr_url,
          pipeline_url: $pipeline_url,
          status: $status,
          change_type: "standard",
          priority: "medium",
          risk_level: "medium",
          watch_minutes: 120,
          sbom_url: $sbom_url,
          attestation_url: $attestation_url,
          image_digest: $image_digest,
          infracost_report: $infracost_report
        }')"`;

const CHANGE_WEBHOOK_LIFECYCLE_SAMPLE = `# Two-phase: same repo + sha — implementing before deploy, implemented after.
- name: OpsTrellis — deploy started
  if: success() && github.ref == 'refs/heads/main'
  env:
    OPSTRELLIS_API: \${{ secrets.OPSTRELLIS_API_URL }}
    OPSTRELLIS_SECRET: \${{ secrets.CHANGE_WEBHOOK_SECRET }}
    CHANGE_TITLE: \${{ github.event.head_commit.message }}
    CHANGE_SUMMARY: \${{ github.event.pull_request.body || github.event.head_commit.message }}
    CHANGE_AUTHOR: \${{ github.actor }}
  run: |
    curl -sf -X POST "\${OPSTRELLIS_API%/}/api/webhooks/change" -H "Content-Type: application/json" -H "X-CI-Secret: $OPSTRELLIS_SECRET" \\
      --data "$(jq -n --arg repo "$GITHUB_REPOSITORY" --arg sha "$GITHUB_SHA" \\
        --arg service "\${GITHUB_REPOSITORY##*/}" --arg title "$(printf '%s' "$CHANGE_TITLE" | head -n1)" \\
        --arg summary "$(printf '%s' "$CHANGE_SUMMARY" | head -c 8000)" --arg author "$CHANGE_AUTHOR" \\
        --arg status "implementing" \\
        '{ repo: $repo, sha: $sha, service: $service, title: $title, summary: $summary, author: $author, status: $status, change_type: "standard", watch_minutes: 120 }')"
# … deploy …
- name: OpsTrellis — deploy finished
  if: success() && github.ref == 'refs/heads/main'
  env:
    OPSTRELLIS_API: \${{ secrets.OPSTRELLIS_API_URL }}
    OPSTRELLIS_SECRET: \${{ secrets.CHANGE_WEBHOOK_SECRET }}
  run: |
    curl -sf -X POST "\${OPSTRELLIS_API%/}/api/webhooks/change" -H "Content-Type: application/json" -H "X-CI-Secret: $OPSTRELLIS_SECRET" \\
      --data "$(jq -n --arg repo "$GITHUB_REPOSITORY" --arg sha "$GITHUB_SHA" --arg service "\${GITHUB_REPOSITORY##*/}" \\
        --arg status "implemented" \\
        '{ repo: $repo, sha: $sha, service: $service, status: $status, change_type: "standard", watch_minutes: 120 }')"`;

export default function ChangesCatalogPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [items, setItems] = useState<ChangeRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [bulkActing, setBulkActing] = useState('');
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState('');
  const [typeFilter, setTypeFilter] = useState('');
  const [mine, setMine] = useState(false);
  const [unassigned, setUnassigned] = useState(false);
  const [awaiting, setAwaiting] = useState(false);
  const [environmentFilter, setEnvironmentFilter] = useState('');
  const [preview, setPreview] = useState<ChangeCatalogRow | null>(null);
  const [filtersReady, setFiltersReady] = useState(false);
  const [selectedKeys, setSelectedKeys] = useState<Set<RowKey>>(new Set());
  const [copied, setCopied] = useState(false);
  const [hiddenColumns, setHiddenColumns] = useState<string[]>([]);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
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
    if (!token) return;
    if (!silent) setLoading(true);
    setError('');
    try {
      const params = new URLSearchParams();
      const projectId = queryValue(router.query.project_id);
      const environment = queryValue(router.query.environment);
      if (projectId) params.set('project_id', projectId);
      if (environment) params.set('environment', environment);
      if (statusFilter) params.set('status', statusFilter);
      if (typeFilter) params.set('change_type', typeFilter);
      if (query.trim()) params.set('q', query.trim());
      const search = params.toString();
      const headers = { Authorization: `Bearer ${token}` };
      const res = await fetch(`${apiUrl}/api/devops/changes?${search}`, { headers });
      const data = await res.json().catch(() => ({}));
      let changes = Array.isArray(data?.changes) ? data.changes : [];
      if (storedIsAdmin()) {
        const adminRes = await fetch(`${apiUrl}/api/admin/changes?${search}`, { headers });
        if (adminRes.ok) {
          const adminData = await adminRes.json().catch(() => ({}));
          if (Array.isArray(adminData?.changes)) changes = adminData.changes;
        }
      }
      if (!res.ok && changes.length === 0) {
        setError(data?.error || 'Failed to load changes');
        return;
      }
      setItems(changes);
      setUpdatedAt(new Date());
    } catch {
      setError('Failed to load changes');
    } finally {
      if (!silent) setLoading(false);
    }
  }, [apiUrl, query, router.query.environment, router.query.project_id, statusFilter, typeFilter]);

  useEffect(() => {
    void load();
  }, [load]);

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
    setEnvironmentFilter(queryValue(router.query.environment));
    setFiltersReady(true);
  }, [filtersReady, router.isReady, router.query]);

  useEffect(() => {
    if (!router.isReady || !filtersReady) return;
    const next: Record<string, string> = {};
    const projectId = queryValue(router.query.project_id);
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
  }, [awaiting, environmentFilter, filtersReady, mine, query, router, statusFilter, typeFilter, unassigned]);

  const environmentOptions = useMemo(() => {
    return Array.from(new Set(items.map((item) => (item.environment || '').trim()).filter((value) => value && value.toLowerCase() !== 'unspecified'))).sort();
  }, [items]);

  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const username = currentUsername().toLowerCase();
    return items.filter((item) => {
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
    });
  }, [awaiting, environmentFilter, items, mine, query, unassigned]);

  const implementedCount = items.filter((item) => item.status === 'implemented' || item.status === 'monitoring' || item.status === 'resolved' || item.status === 'closed').length;
  const failedCount = items.filter((item) => item.status === 'failed').length;
  const watchingCount = items.filter((item) => item.status === 'monitoring' || item.status === 'implemented').length;
  const pendingApprove = items.filter((item) => AWAITING_ACTION_STATUSES.has(String(item.status || '').toLowerCase()) && item.cab_status !== 'approved').length;

  const filterChips = [
    query.trim() ? { key: 'query', label: 'Search', value: query.trim() } : null,
    statusFilter ? { key: 'status', label: 'Status', value: statusFilter } : null,
    typeFilter ? { key: 'type', label: 'Type', value: typeFilter } : null,
    environmentFilter ? { key: 'environment', label: 'Environment', value: environmentFilter } : null,
    mine ? { key: 'mine', label: 'Assigned', value: 'Me' } : null,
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

        {error ? <div className="alert alert-error">{error}</div> : null}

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

        <section className="portal-surface">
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
                <option value="new">New</option>
                <option value="scheduled">Scheduled</option>
                <option value="implementing">Implementing</option>
                <option value="implemented">Implemented</option>
                <option value="monitoring">Monitoring</option>
                <option value="resolved">Resolved</option>
                <option value="closed">Closed</option>
                <option value="failed">Failed</option>
                <option value="cancelled">Cancelled</option>
              </select>
              <select aria-label="Filter by type" className="input" value={typeFilter} onChange={(event) => setTypeFilter(event.target.value)}>
                <option value="">All types</option>
                <option value="standard">Standard</option>
                <option value="normal">Normal</option>
                <option value="emergency">Emergency</option>
                <option value="preview">Preview</option>
                <option value="flag">Feature flag</option>
              </select>
              <select aria-label="Filter by environment" className="input" value={environmentFilter} onChange={(event) => setEnvironmentFilter(event.target.value)}>
                <option value="">All environments</option>
                <option value="prod">Production</option>
                {environmentOptions.filter((environment) => !environment.toLowerCase().startsWith('prod')).map((environment) => (
                  <option key={environment} value={environment}>{environment}</option>
                ))}
              </select>
              <button type="button" className={`btn btn-sm ${mine ? 'btn-primary' : 'btn-secondary'}`} aria-pressed={mine} onClick={() => setMine((value) => !value)}>Mine</button>
              <button type="button" className={`btn btn-sm ${awaiting ? 'btn-primary' : 'btn-secondary'}`} aria-pressed={awaiting} onClick={() => setAwaiting((value) => !value)} title="New, scheduled, implementing, or monitoring">Awaiting action</button>
              <button type="button" className={`btn btn-sm ${unassigned ? 'btn-primary' : 'btn-secondary'}`} aria-pressed={unassigned} onClick={() => setUnassigned((value) => !value)}>Unassigned</button>
            </div>
          </div>
          <PageFilters chips={filterChips} onRemoveChip={removeChip} onClear={hasFilters ? clearChangeFilters : undefined} />
          <div className="ig-table-toolbar" style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 12, margin: '8px 0' }}>
            <span className="ig-table-toolbar__count" role="status">
              {loading ? 'Loading…' : `Showing ${visible.length} of ${items.length} change${items.length === 1 ? '' : 's'}`}
            </span>
            <ColumnChooser
              storageKey={CHANGE_COLUMNS_STORAGE_KEY}
              options={CHANGE_COLUMN_OPTIONS}
              hidden={hiddenColumns}
              onChange={setHiddenColumns}
            />
            <FreshnessIndicator updatedAt={updatedAt} live loading={loading} onRefresh={() => void load()} label="Changes" />
          </div>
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
              hasFilters ? (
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
                  learnMoreHref="/operations/webhooks"
                  learnMoreLabel="Set up the change webhook"
                />
              )
            }
            onOpen={(item) => setPreview(item)}
          />
        </section>

        <section className="portal-surface" aria-label="Webhook setup">
          <div className="portal-surface__header">
            <div>
              <h2 className="portal-surface__title">Webhook setup</h2>
              <p className="portal-surface__subtitle">Record merges from CI. Samples and auth details live in docs.</p>
            </div>
            <div className="portal-page__actions">
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => void copyWebhook()}>
                {copied ? 'Copied' : 'Copy webhook URL'}
              </button>
              <Link href="/operations/webhooks" className="btn btn-secondary btn-sm">Open webhook settings</Link>
            </div>
          </div>
          <details className="onboard-advanced">
            <summary>Sample GitHub Actions</summary>
            <p className="portal-surface__subtitle" style={{ marginTop: 12 }}>
              Endpoint <code className="changes-page__webhook-url">{webhookUrl}</code>. Send <code>X-CI-Secret</code>. Full guide: <code>docs/CICD.md</code>.
            </p>
            <pre className="code-block changes-page__sample">{CHANGE_WEBHOOK_SAMPLE}</pre>
            <pre className="code-block changes-page__sample">{CHANGE_WEBHOOK_LIFECYCLE_SAMPLE}</pre>
          </details>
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
