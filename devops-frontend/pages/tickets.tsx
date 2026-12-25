import { useEffect, useRef, useState } from 'react';
import { useRouter } from 'next/router';
import Head from 'next/head';
import Link from 'next/link';
import {
  EmptyState,
  BulkBar,
  ColumnChooser,
  DataTable,
  FilterBar,
  InspectorDrawer,
  NothingFound,
  PageFilters,
  SavedViews,
  Status,
  UndoToaster,
  options,
  useNewLook,
  useSavedFilterViews,
  CopyButton,
  RelativeTime,
  queryString,
  buildPortalApiUrl,
  portalFetch,
  type DataTableColumn,
  type FilterField,
  type StatusLevel,
  type RowKey,
  type SavedView,
} from '@infragate/ui';
import DevOpsLayout from '../components/DevOpsLayout';
import RequestReviewPanel from '../components/RequestReviewPanel';
import { useApiUrl } from '../context/ApiUrlContext';
import { getRecentRequestIds, addRecentRequestId } from '../lib/recentRequests';
import { asRecord, getString } from '../lib/payload';
import { expireSession } from '../lib/sessionExpiry';
import { recordReference, requestIdFromQuery } from '../lib/recordRef';
import { priorityTone, requestPriorityName } from '../lib/requestPriority';
import {
  filterText,
  formatDateOnly,
  formatStatus,
  getRequestBundleCount,
  getStatusBadgeClass,
  isAccessRequest,
  type TicketRow,
} from '../lib/requestReview';
import { useRequestDecisions } from '../lib/useRequestDecisions';
import { useRequestReview } from '../lib/useRequestReview';

const DEVOPS_TOKEN_KEY = 'devops_token';

const CLOUDS = ['AWS', 'GCP', 'Azure'];
const STATUS_OPTIONS = [
  { value: '', label: 'All statuses' },
  { value: 'pending_approval', label: 'Pending approval' },
  { value: 'pending_user_manager_approval', label: 'Pending user manager' },
  { value: 'pending_devops_approval', label: 'Pending DevOps approval' },
  { value: 'in_progress', label: 'In progress' },
  { value: 'completed', label: 'Completed' },
  { value: 'rejected', label: 'Rejected' },
];

const SORTS = [
  { value: 'created_at:desc', label: 'Newest' },
  { value: 'created_at:asc', label: 'Oldest' },
  { value: 'updated_at:desc', label: 'Last updated' },
  { value: 'updated_at:asc', label: 'Longest without an update' },
  { value: 'priority:desc', label: 'Highest priority' },
  { value: 'priority:asc', label: 'Lowest priority' },
  { value: 'due_date:asc', label: 'Due first' },
  { value: 'due_date:desc', label: 'Due last' },
];
const STATUS_LEVELS: Record<string, StatusLevel> = { completed: 'healthy', rejected: 'critical', in_progress: 'info' };

interface TicketFilters {
  idFilter: string;
  team: string;
  projectId: string;
  cloud: string;
  status: string;
  search: string;
  requester: string;
  sortBy: string;
  sortOrder: string;
  atRisk: boolean;
  mine: boolean;
}

const DEFAULT_TICKET_FILTERS: TicketFilters = {
  idFilter: '', team: '', projectId: '', cloud: '', status: '', search: '', requester: '', sortBy: 'created_at', sortOrder: 'desc', atRisk: false, mine: false,
};

const TICKET_VIEW_PRESETS: SavedView<TicketFilters>[] = [
  { name: 'Active & owned', filters: { ...DEFAULT_TICKET_FILTERS, mine: true, status: 'in_progress' } },
  { name: 'Assigned to me', filters: { ...DEFAULT_TICKET_FILTERS, mine: true } },
  { name: 'Awaiting approval', filters: { ...DEFAULT_TICKET_FILTERS, status: 'pending_devops_approval' } },
  { name: 'Breaching SLA', filters: { ...DEFAULT_TICKET_FILTERS, atRisk: true, sortBy: 'due_date', sortOrder: 'asc' } },
];

interface ProjectSummary {
  id: number;
  name: string;
  code: string;
}

export default function DevOpsTickets() {
  const router = useRouter();
  const newLook = useNewLook();
  const apiUrl = useApiUrl();
  const [requests, setRequests] = useState<TicketRow[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [listError, setListError] = useState('');
  const [idFilter, setIdFilter] = useState('');
  const [team, setTeam] = useState('');
  const [projectId, setProjectId] = useState('');
  const [environment, setEnvironment] = useState('');
  const [cloud, setCloud] = useState('');
  const [status, setStatus] = useState('');
  const [search, setSearch] = useState('');
  const [requester, setRequester] = useState('');
  const [sortBy, setSortBy] = useState('created_at');
  const [sortOrder, setSortOrder] = useState('desc');
  const [atRisk, setAtRisk] = useState(false);
  const [mine, setMine] = useState(false);
  const [hiddenColumns, setHiddenColumns] = useState<string[]>([]);
  const [offset, setOffset] = useState(0);
  const [shareReady, setShareReady] = useState(false);
  const [filterExpanded, setFilterExpanded] = useState(false);
  const [recentIds, setRecentIds] = useState<number[]>([]);
  const [projects, setProjects] = useState<ProjectSummary[]>([]);
  const listSeq = useRef(0);
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set());
  const [pageSize, setPageSize] = useState(10);
  const [actionError, setActionError] = useState('');
  const limit = pageSize;

  const token = typeof window !== 'undefined' ? localStorage.getItem(DEVOPS_TOKEN_KEY) : null;
  const review = useRequestReview({
    apiUrl,
    token,
    onLoaded: (id) => {
      addRecentRequestId(id);
      setRecentIds(getRecentRequestIds());
    },
  });
  const { detailId, detailRequest, detailLoading, setDetailError, setDetailNotice } = review;
  const detailRequestIsAccess = isAccessRequest(detailRequest);
  const { undoQueue, pendingDecisions, send, scheduleDecision, decide } = useRequestDecisions({
    apiUrl,
    token,
    onStart: () => {
      setDetailError('');
      setDetailNotice('');
      setActionError('');
    },
    onUndo: (ids) => {
      if (ids.length > 1) setSelectedIds(new Set(ids));
    },
    onError: (message) => {
      setActionError(message);
      fetchTickets();
    },
    onCommitted: (ids) => {
      fetchTickets();
      if (detailId && ids.includes(detailId)) void review.load(detailId);
    },
  });
  const { remoteViews, ready: savedViewsReady, saveRemote, deleteRemote } = useSavedFilterViews<TicketFilters>({
    apiUrl,
    token,
    scope: 'devops_tickets',
    storageKey: 'infragate.devops.tickets.views',
    portal: 'devops',
  });

  const envFilter = filterText(environment);
  const projectFilter = filterText(projectId);
  const idQuery = filterText(idFilter);
  const teamFilter = filterText(team);
  const cloudFilter = filterText(cloud);
  const statusFilter = filterText(status);
  const searchFilter = filterText(search);
  const requesterFilter = filterText(requester);
  const hasActiveFilters = Boolean(idQuery || teamFilter || cloudFilter || statusFilter || searchFilter || requesterFilter || atRisk || mine);
  const activeFilterCount = [
    idQuery.trim(),
    teamFilter.trim(),
    cloudFilter,
    statusFilter,
    searchFilter.trim(),
    requesterFilter.trim(),
    atRisk ? 'at-risk' : '',
    mine ? 'mine' : '',
    sortBy !== 'created_at' ? sortBy : '',
    sortOrder !== 'desc' ? sortOrder : '',
  ].filter(Boolean).length;
  const detailOutsideScope = Boolean(
    detailRequest && (
      (projectFilter && String(detailRequest.project_id || '') !== projectFilter) ||
      (envFilter && String(detailRequest.env || '').toLowerCase() !== envFilter.toLowerCase()) ||
      (statusFilter && detailRequest.status !== statusFilter) ||
      (cloudFilter && detailRequest.cloud !== cloudFilter) ||
      (teamFilter && detailRequest.team !== teamFilter) ||
      (searchFilter.trim() && !`${detailRequest.service} ${detailRequest.team} ${detailRequest.project_name || ''}`.toLowerCase().includes(searchFilter.trim().toLowerCase()))
    ),
  );

  const fetchTickets = () => {
    if (!token) return;
    listSeq.current += 1;
    const seq = listSeq.current;
    setLoading(true);
    setListError('');
    const params = new URLSearchParams();
    if (idQuery.trim()) params.set('id', requestIdFromQuery(idQuery));
    if (teamFilter) params.set('team', teamFilter);
    if (projectFilter) params.set('project_id', projectFilter);
    if (envFilter) params.set('environment', envFilter);
    if (cloudFilter) params.set('cloud', cloudFilter);
    if (statusFilter) params.set('status', statusFilter);
    if (searchFilter) params.set('q', searchFilter);
    if (requesterFilter) params.set('requester', requesterFilter);
    params.set('sort_by', sortBy);
    params.set('sort_order', sortOrder);
    if (atRisk) params.set('at_risk', 'true');
    if (mine) params.set('mine', '1');
    params.set('limit', String(limit));
    params.set('offset', String(offset));
    portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/requests?${params.toString()}`), { token })
      .then(async (res) => {
        if (seq !== listSeq.current) return null;
        if (res.status === 401) {
          expireSession();
          return null;
        }
        if (res.status === 403) {
          setRequests([]);
          setTotal(0);
          setListError('You do not have access to this request queue. Your own requests are on My requests.');
          return null;
        }
        const data = asRecord(await res.json().catch(() => ({})));
        const rows = Array.isArray(data.requests) ? data.requests : Array.isArray(data.tickets) ? data.tickets : null;
        if (!res.ok || !rows) {
          setRequests([]);
          setTotal(0);
          setListError('The request queue could not be loaded.');
          return null;
        }
        const payload: { requests: TicketRow[]; total_count: number } = {
          requests: rows as TicketRow[],
          total_count: typeof data.total_count === 'number' ? data.total_count : rows.length,
        };
        return payload;
      })
      .then((data) => {
        if (!data || seq !== listSeq.current) return;
        setRequests(data.requests);
        setTotal(data.total_count);
      })
      .catch(() => {
        if (seq !== listSeq.current) return;
        setRequests([]);
        setTotal(0);
        setListError('We couldn’t load the request queue right now.');
      })
      .finally(() => {
        if (seq === listSeq.current) setLoading(false);
      });
  };

  const fetchProjects = () => {
    if (!token) return;
    fetch(`${apiUrl}/api/devops/projects`, { headers: { Authorization: `Bearer ${token}` } })
      .then(async (res) => (res.ok ? asRecord(await res.json().catch(() => ({}))) : null))
      .then((data) => setProjects(Array.isArray(data?.projects) ? (data.projects as Array<{ id: number; name: string; code: string }>) : []))
      .catch(() => setProjects([]));
  };

  const loadDetail = async (id: number, syncUrl = true) => {
    if (!token) return;
    if (syncUrl) {
      sessionStorage.setItem('opstrellis-tickets-scroll', String(window.scrollY));
      const next = { ...(router.query as Record<string, string | string[]>), id: String(id) };
      void router.push({ pathname: '/tickets', query: next }, undefined, { shallow: true });
    }
    await review.load(id);
  };

  const closeDetail = () => {
    if (router.query.id) {
      const next = { ...(router.query as Record<string, string | string[]>) };
      delete next.id;
      void router.replace({ pathname: '/tickets', query: next }, undefined, { shallow: true });
      return;
    }
    review.clear();
    const savedScroll = Number(sessionStorage.getItem('opstrellis-tickets-scroll') || '');
    if (Number.isFinite(savedScroll)) window.requestAnimationFrame(() => window.scrollTo(0, savedScroll));
  };

  const refreshDetail = async () => {
    if (!detailId) return;
    await review.load(detailId);
  };

  const handleDecision = (action: 'approve' | 'reject') => {
    if (!token || !detailRequest) return;
    decide({
      id: detailRequest.id,
      action,
      reason: review.rejectReason.trim(),
      highRiskAcknowledged: review.ackHighRiskMerge,
      ackReasons: review.ackReasons.split('\n').map((line) => line.trim()).filter(Boolean),
    });
  };

  const isDevopsPending = (row: { id: number; status: string }) => row.status === 'pending_devops_approval' && !pendingDecisions[row.id];
  const selectedActionableIds = Array.from<number>(selectedIds).filter((id) => {
    const row = requests.find((req) => req.id === id);
    return row ? isDevopsPending(row) : false;
  });

  const handleBulk = (action: 'approve' | 'reject') => {
    const ids = selectedActionableIds.slice(0, 50);
    if (ids.length === 0) return;
    let reason = '';
    if (action === 'reject') {
      const input = window.prompt(`Reject ${ids.length} request(s)? Add a reason (optional, visible to requesters):`);
      if (input === null) return;
      reason = input.trim();
    }
    setSelectedIds(new Set());
    setDetailNotice(`Sending ${ids.length} on this page. Each item is recorded separately.`);
    scheduleDecision(
      ids,
      action,
      `${action === 'approve' ? 'Approved' : 'Rejected'} ${ids.length} request${ids.length === 1 ? '' : 's'}`,
      async () => {
        const outcomes: string[] = [];
        for (const id of ids) {
          try {
            const fresh = await send('GET', `/api/devops/requests/${id}`);
            const freshStatus = getString(asRecord(fresh.data.request).status);
            if (!fresh.ok || freshStatus !== 'pending_devops_approval') {
              outcomes.push(`${recordReference('REQ', id)} is now ${freshStatus.replace(/_/g, ' ') || 'unavailable'}. It was left unchanged.`);
              continue;
            }
            const result = await send('POST', `/api/devops/requests/${id}/${action}`, action === 'reject' ? { reason } : {});
            outcomes.push(`${recordReference('REQ', id)} ${result.ok ? 'recorded' : 'not recorded'}`);
          } catch {
            outcomes.push(`${recordReference('REQ', id)} not recorded`);
          }
        }
        const failed = outcomes.filter((line) => line.endsWith('not recorded'));
        const summary = outcomes.join('; ');
        if (failed.length === ids.length) throw new Error(summary);
        if (failed.length) setActionError(summary);
        else setDetailNotice(summary);
      },
    );
  };

  const handleSortChange = (key: string) => {
    if (sortBy === key) setSortOrder(sortOrder === 'desc' ? 'asc' : 'desc');
    else {
      setSortBy(key);
      setSortOrder('desc');
    }
    setOffset(0);
  };

  const ticketColumns: DataTableColumn<TicketRow>[] = [
    {
      id: 'request',
      header: 'Request',
      width: '46%',
      className: 'ig-col-title',
      cell: (req) => {
        const bundleCount = getRequestBundleCount(req);
        const context = [req.project_name, req.env, req.team || req.created_by_username].filter(Boolean).join(' · ');
        return (
          <div className="ig-cell-stack">
            <span className="ig-cell-title">{req.service || 'Request'}</span>
            <span className="ig-cell-meta">
              <span className="ig-mono">{recordReference('REQ', req.id)}</span>
              <CopyButton value={recordReference('REQ', req.id)} label="request reference" />
              {context ? ` · ${context}` : ''}
              {bundleCount > 1 ? ` · ${bundleCount}` : ''}
              {isAccessRequest(req) ? ' · Access' : ''}
            </span>
          </div>
        );
      },
    },
    {
      id: 'priority',
      header: 'Priority',
      sortable: true,
      cell: (req) => {
        if (newLook) return requestPriorityName(typeof req.priority === 'string' && req.priority.trim() ? req.priority.trim().toLowerCase() : 'medium');
        const priority = typeof req.priority === 'string' && req.priority.trim() ? req.priority.trim().toLowerCase() : 'medium';
        return <span className={`ig-priority ig-priority--${priorityTone(priority)}`}>{requestPriorityName(priority)}</span>;
      },
    },
    {
      id: 'due_date',
      header: 'Due',
      sortable: true,
      cell: (req) => (
        <div className="ig-cell-stack">
          <span className="ig-cell-meta">{formatDateOnly(req.due_date)}</span>
          {req.due_status === 'stale' && req.status !== 'completed' && req.status !== 'rejected' ? <span className="ig-badge ig-badge--medium">Stale</span> : null}
          {req.pr_url && req.due_status === 'overdue' && req.status !== 'completed' && req.status !== 'rejected' ? (
            <span className="ig-badge ig-badge--medium" title="A merged pull request does not complete this request.">Awaiting verify</span>
          ) : req.due_status === 'overdue' && req.status !== 'completed' && req.status !== 'rejected' ? (
            <span className="ig-badge ig-badge--danger">Overdue</span>
          ) : null}
          {req.due_status === 'due_soon' ? <span className="ig-badge ig-badge--medium">Due in 24h</span> : null}
        </div>
      ),
    },
    {
      id: 'status',
      header: 'Status',
      cell: (req) =>
        pendingDecisions[req.id] ? (
          <span className="ig-badge ig-badge--info">{pendingDecisions[req.id]}…</span>
        ) : (
          newLook ? <Status level={STATUS_LEVELS[req.status] || (req.status.startsWith('pending') ? 'warning' : 'unknown')}>{formatStatus(req.status)}</Status> : <span className={`ticket-status ${getStatusBadgeClass(req.status)}`}>{formatStatus(req.status)}</span>
        ),
    },
    {
      id: 'updated_at',
      header: 'Updated',
      sortable: true,
      cell: (req) => (
        <span className="ig-cell-meta">
          <RelativeTime value={req.updated_at} />
        </span>
      ),
    },
    {
      id: 'pr',
      header: <span className="ig-sr-only">Pull request</span>,
      align: 'right',
      cell: (req) =>
        req.pr_url ? (
          <a href={req.pr_url} target="_blank" rel="noopener noreferrer" className="btn btn-ghost btn-sm" title="A merged pull request does not complete this request.">
            PR ↗
          </a>
        ) : null,
    },
  ];

  useEffect(() => {
    if (!token) router.replace('/login');
  }, [token, router]);

  useEffect(() => {
    const saveScroll = () => {
      if (!window.location.pathname.startsWith('/tickets')) return;
      sessionStorage.setItem('opstrellis-tickets-scroll', String(window.scrollY));
    };
    router.events.on('routeChangeStart', saveScroll);
    return () => router.events.off('routeChangeStart', saveScroll);
  }, [router]);

  useEffect(() => {
    if (!router.isReady || router.query.id) return;
    const savedScroll = Number(sessionStorage.getItem('opstrellis-tickets-scroll') || '');
    if (!Number.isFinite(savedScroll) || savedScroll <= 0) return;
    window.requestAnimationFrame(() => window.scrollTo(0, savedScroll));
  }, [router.isReady, router.query.id]);

  useEffect(() => {
    if (!token) return;
    fetchTickets();
  }, [token, apiUrl, idFilter, team, projectId, environment, cloud, status, search, requester, sortBy, sortOrder, atRisk, mine, offset, limit]);

  useEffect(() => {
    setSelectedIds(new Set());
  }, [idFilter, team, projectId, environment, cloud, status, search, requester, sortBy, sortOrder, atRisk, mine, offset, limit]);

  useEffect(() => {
    setOffset(0);
  }, [idFilter, team, projectId, environment, cloud, status, search, requester, atRisk, mine]);

  useEffect(() => {
    if (!router.isReady) return;
    setProjectId(queryString(router.query, 'project_id'));
    setEnvironment(queryString(router.query, 'environment'));
    setStatus(queryString(router.query, 'status'));
    setSearch(queryString(router.query, 'q'));
    setMine(queryString(router.query, 'mine') === '1');
    setAtRisk(queryString(router.query, 'at_risk') === 'true');
    setShareReady(true);
  }, [router.isReady, router.query.project_id, router.query.environment, router.query.status, router.query.q, router.query.mine, router.query.at_risk]);

  useEffect(() => {
    if (!router.isReady || !shareReady) return;
    const next: Record<string, string | string[]> = { ...router.query as Record<string, string | string[]> };
    const assign = (key: string, value: string) => {
      if (value) next[key] = value;
      else delete next[key];
    };
    assign('status', filterText(status));
    assign('q', filterText(search));
    assign('mine', mine ? '1' : '');
    assign('at_risk', atRisk ? 'true' : '');
    const same = ['status', 'q', 'mine', 'at_risk'].every((key) => queryString(next, key) === queryString(router.query, key));
    if (same) return;
    void router.replace({ pathname: '/tickets', query: next }, undefined, { shallow: true });
  }, [atRisk, mine, router.isReady, router.query.at_risk, router.query.mine, router.query.q, router.query.status, search, shareReady, status]);

  useEffect(() => {
    fetchProjects();
  }, [apiUrl, token]);

  useEffect(() => {
    if (team || cloud || requester || atRisk || sortBy !== 'created_at' || sortOrder !== 'desc') {
      setFilterExpanded(true);
    }
  }, [team, cloud, requester, atRisk, sortBy, sortOrder]);

  useEffect(() => {
    setRecentIds(getRecentRequestIds());
    const stored = window.localStorage.getItem('opstrellis-ticket-columns');
    if (stored) setHiddenColumns(stored.split(',').map((id) => id.trim()).filter(Boolean));
  }, []);

  useEffect(() => {
    if (requests.length === 1 && idQuery.trim()) {
      const id = parseInt(idQuery.trim(), 10);
      if (!Number.isNaN(id) && requests[0].id === id) {
        addRecentRequestId(id);
        setRecentIds(getRecentRequestIds());
      }
    }
  }, [requests, idFilter]);

  useEffect(() => {
    if (!router.isReady || !token) return;
    const idParam = router.query.id;
    const parsed = typeof idParam === 'string' ? parseInt(idParam, 10) : NaN;
    if (!Number.isNaN(parsed) && parsed > 0 && parsed !== detailId) {
      loadDetail(parsed, false);
      return;
    }
    if ((typeof idParam !== 'string' || Number.isNaN(parsed) || parsed <= 0) && detailId) {
      review.clear();
      const savedScroll = Number(sessionStorage.getItem('opstrellis-tickets-scroll') || '');
      if (Number.isFinite(savedScroll)) window.requestAnimationFrame(() => window.scrollTo(0, savedScroll));
    }
  }, [router.isReady, router.query.id, token, detailId]);

  const goToRecent = (id: number) => {
    setIdFilter(String(id));
    setTeam('');
    setCloud('');
    setStatus('');
    setSearch('');
    setRequester('');
    setAtRisk(false);
    setMine(false);
    setOffset(0);
    loadDetail(id);
  };

  const applyFilterSet = (next: TicketFilters) => {
    setIdFilter(filterText(next.idFilter));
    setTeam(filterText(next.team));
    setProjectId(filterText(next.projectId));
    setCloud(filterText(next.cloud));
    setStatus(filterText(next.status));
    setSearch(filterText(next.search));
    setRequester(filterText(next.requester));
    setSortBy(filterText(next.sortBy) || 'created_at');
    setSortOrder(filterText(next.sortOrder) || 'desc');
    setAtRisk(Boolean(next.atRisk));
    setMine(Boolean(next.mine));
    setOffset(0);
    setFilterExpanded(Boolean(filterText(next.team) || filterText(next.cloud) || filterText(next.requester) || next.atRisk || filterText(next.sortBy) !== 'created_at' || filterText(next.sortOrder) !== 'desc'));
  };

  const clearFilters = () => applyFilterSet(DEFAULT_TICKET_FILTERS);

  const currentFilters: TicketFilters = { idFilter, team, projectId, cloud, status, search, requester, sortBy, sortOrder, atRisk, mine };

  const searchBox = { value: search, onChange: setSearch, label: 'Search requests', placeholder: 'Project, team, service, or requester' };
  const filterFields: FilterField[] = [
    { key: 'status', label: 'Status', value: status, options: STATUS_OPTIONS, onChange: setStatus },
    { key: 'id', label: 'Request', kind: 'text', placeholder: 'REQ0000013', value: idFilter, onChange: setIdFilter },
    { key: 'team', label: 'Team', kind: 'text', placeholder: 'Team name', value: team, onChange: setTeam },
    { key: 'cloud', label: 'Cloud', value: cloud, options: options(CLOUDS), onChange: setCloud },
    { key: 'requester', label: 'Requester', kind: 'text', placeholder: 'Username or user ID', value: requester, onChange: setRequester },
    { key: 'mine', label: 'Assigned to me or raised by me', kind: 'yes', value: mine ? '1' : '', onChange: (value) => setMine(value === '1') },
    { key: 'at_risk', label: 'Overdue or due soon', kind: 'yes', value: atRisk ? '1' : '', onChange: (value) => setAtRisk(value === '1') },
  ];
  const savedViews = (
    <SavedViews<TicketFilters>
      storageKey="infragate.devops.tickets.views"
      current={currentFilters}
      onApply={applyFilterSet}
      presets={TICKET_VIEW_PRESETS}
      canSave={activeFilterCount > 0}
      serverViews={savedViewsReady ? remoteViews : undefined}
      onServerSave={saveRemote}
      onServerDelete={deleteRemote}
    />
  );

  return (
    <>
      <Head>
        <title>Requests - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <div className="portal-page devops-tickets-page">
          <div className="portal-page__header devops-tickets-header">
            <div>
              <h1 className="portal-page__title">Requests</h1>
              {recentIds.length > 0 && (
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 12, flexWrap: 'wrap' }}>
                  <span style={{ fontSize: 13, color: 'var(--color-text-muted)' }}>Recent:</span>
                  {recentIds.map((id) => (
                    <button
                      key={id}
                      type="button"
                      className="btn btn-secondary"
                      style={{ padding: '6px 12px', fontSize: 13 }}
                      onClick={() => goToRecent(id)}
                      title={`Open ${recordReference('REQ', id)}`}
                    >
                      {recordReference('REQ', id)}
                    </button>
                  ))}
                </div>
              )}
            </div>
          </div>

          {newLook ? savedViews : null}
          <FilterBar
            noun="request"
            count={loading || listError ? null : total}
            search={searchBox}
            fields={filterFields}
            sort={{ value: `${sortBy}:${sortOrder}`, options: SORTS, onChange: (value) => { const [key, order] = value.split(':'); setSortBy(key); setSortOrder(order); setOffset(0); } }}
            onClear={() => applyFilterSet({ ...DEFAULT_TICKET_FILTERS, sortBy, sortOrder })}
            actions={<ColumnChooser storageKey="opstrellis-ticket-columns" options={[{ id: 'updated_at', label: 'Updated' }, { id: 'pr', label: 'Pull request' }]} hidden={hiddenColumns} onChange={setHiddenColumns} />}
            old={
          <div className="devops-filter-ribbon card">
            <PageFilters
              chips={[
                idQuery ? { key: 'id', label: 'Request', value: idQuery } : null,
                statusFilter ? { key: 'status', label: 'Status', value: formatStatus(statusFilter) } : null,
                searchFilter ? { key: 'q', label: 'Search', value: searchFilter } : null,
                teamFilter ? { key: 'team', label: 'Team', value: teamFilter } : null,
                requesterFilter ? { key: 'requester', label: 'Requester', value: requesterFilter } : null,
                cloudFilter ? { key: 'cloud', label: 'Cloud', value: cloudFilter } : null,
                atRisk ? { key: 'at_risk', label: 'Risk', value: 'At risk' } : null,
                mine ? { key: 'mine', label: 'Assigned', value: 'Me' } : null,
              ].filter((chip): chip is { key: string; label: string; value: string } => Boolean(chip))}
              onRemoveChip={(key) => {
                if (key === 'id') setIdFilter('');
                if (key === 'status') setStatus('');
                if (key === 'q') setSearch('');
                if (key === 'team') setTeam('');
                if (key === 'requester') setRequester('');
                if (key === 'cloud') setCloud('');
                if (key === 'at_risk') setAtRisk(false);
                if (key === 'mine') setMine(false);
              }}
              onClear={hasActiveFilters ? clearFilters : undefined}
            />
            <div className="devops-filter-ribbon__bar">
              <label className="devops-filter-ribbon__pill">
                <span className="devops-filter-ribbon__key">Request #</span>
                <input
                  type="text"
                  placeholder="REQ0000013"
                  value={idFilter}
                  onChange={(e) => setIdFilter(e.target.value)}
                  className="devops-filter-ribbon__control"
                />
              </label>
              <label className="devops-filter-ribbon__pill devops-filter-ribbon__pill--search">
                <span className="devops-filter-ribbon__key">Search</span>
                <input
                  type="text"
                  placeholder="Project, team, service, or requester"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  className="devops-filter-ribbon__control"
                />
              </label>
              <label className="devops-filter-ribbon__pill devops-filter-ribbon__pill--status">
                <span className="devops-filter-ribbon__key">Status</span>
                <select value={status} onChange={(e) => setStatus(e.target.value)} className="devops-filter-ribbon__control">
                  {STATUS_OPTIONS.map((entry) => (
                    <option key={entry.value || 'all'} value={entry.value}>{entry.label}</option>
                  ))}
                </select>
              </label>
              <div className="devops-filter-ribbon__actions">
                {activeFilterCount > 0 && <span className="devops-filter-ribbon__badge">{activeFilterCount} active</span>}
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={() => setFilterExpanded(!filterExpanded)}
                  aria-expanded={filterExpanded}
                >
                  {filterExpanded ? 'Less' : 'More'}
                </button>
                <button type="button" className="btn btn-secondary btn-sm" onClick={clearFilters} disabled={!activeFilterCount}>
                  Clear
                </button>
              </div>
            </div>

            <div className="devops-filter-ribbon__footer">
              {savedViews}
            </div>

            {filterExpanded && (
              <div className="devops-filter-ribbon__panel">
                <div className="devops-filter-ribbon__panel-grid">
                  <label className="devops-tickets-filter-group">
                    <span className="devops-tickets-filter-label">Team</span>
                    <input
                      type="text"
                      placeholder="Team name"
                      value={team}
                      onChange={(e) => setTeam(e.target.value)}
                      className="input devops-tickets-filter-input"
                    />
                  </label>
                  <label className="devops-tickets-filter-group">
                    <span className="devops-tickets-filter-label">Cloud</span>
                    <select value={cloud} onChange={(e) => setCloud(e.target.value)} className="input devops-tickets-filter-input">
                      <option value="">All clouds</option>
                      {CLOUDS.map((entry) => (
                        <option key={entry} value={entry}>{entry}</option>
                      ))}
                    </select>
                  </label>
                  <label className="devops-tickets-filter-group">
                    <span className="devops-tickets-filter-label">Requester</span>
                    <input
                      type="text"
                      placeholder="Username or user ID"
                      value={requester}
                      onChange={(e) => setRequester(e.target.value)}
                      className="input devops-tickets-filter-input"
                    />
                  </label>
                  <label className="devops-tickets-filter-group">
                    <span className="devops-tickets-filter-label">Sort by</span>
                    <select value={sortBy} onChange={(e) => setSortBy(e.target.value)} className="input devops-tickets-filter-input">
                      <option value="created_at">Created</option>
                      <option value="updated_at">Updated</option>
                      <option value="priority">Priority</option>
                      <option value="due_date">Due date</option>
                    </select>
                  </label>
                  <label className="devops-tickets-filter-group">
                    <span className="devops-tickets-filter-label">Order</span>
                    <select value={sortOrder} onChange={(e) => setSortOrder(e.target.value)} className="input devops-tickets-filter-input">
                      <option value="desc">Newest first</option>
                      <option value="asc">Oldest first</option>
                    </select>
                  </label>
                  <div className="devops-tickets-filter-group devops-tickets-filter-group--checkbox">
                    <label className="devops-tickets-filter-checkbox">
                      <input type="checkbox" checked={mine} onChange={(e) => setMine(e.target.checked)} />
                      <span>Assigned to me</span>
                    </label>
                    <p className="access-hint">Includes requests assigned to you and requests you raised.</p>
                  </div>
                  <div className="devops-tickets-filter-group devops-tickets-filter-group--checkbox">
                    <label className="devops-tickets-filter-checkbox">
                      <input type="checkbox" checked={atRisk} onChange={(e) => setAtRisk(e.target.checked)} />
                      <span>Breaching SLA</span>
                    </label>
                    <p className="access-hint">Requests that are overdue or due soon.</p>
                  </div>
                </div>
              </div>
            )}
          </div>
            }
          />

          {actionError ? (
            <div className="alert alert-error" role="alert">
              {actionError}
            </div>
          ) : null}

          {!loading && listError ? (
            <div className="portal-table-state portal-table-state--error">
              <div className="portal-table-state__icon" aria-hidden>!</div>
              <h3 className="portal-table-state__title">We couldn’t load this queue</h3>
              <p className="portal-table-state__copy">{listError}</p>
              <div className="portal-table-state__actions">
                <button type="button" className="btn btn-secondary" onClick={fetchTickets}>
                  Try again
                </button>
                <Link href="/my-requests" className="btn btn-secondary">My requests</Link>
              </div>
            </div>
          ) : (
            <>
              {newLook ? null : <div className="devops-tickets-summary">
                <span>{loading ? '—' : `Showing ${requests.length} of ${total} requests`}</span>
                <div className="devops-tickets-summary__columns">
                  <label className="devops-tickets-filter-checkbox">
                    <input
                      type="checkbox"
                      checked={!hiddenColumns.includes('updated_at')}
                      onChange={() => {
                        setHiddenColumns((current) => {
                          const next = current.includes('updated_at') ? current.filter((id) => id !== 'updated_at') : [...current, 'updated_at'];
                          window.localStorage.setItem('opstrellis-ticket-columns', next.join(','));
                          return next;
                        });
                      }}
                    />
                    <span>Updated</span>
                  </label>
                  <label className="devops-tickets-filter-checkbox">
                    <input
                      type="checkbox"
                      checked={!hiddenColumns.includes('pr')}
                      onChange={() => {
                        setHiddenColumns((current) => {
                          const next = current.includes('pr') ? current.filter((id) => id !== 'pr') : [...current, 'pr'];
                          window.localStorage.setItem('opstrellis-ticket-columns', next.join(','));
                          return next;
                        });
                      }}
                    />
                    <span>Pull request</span>
                  </label>
                </div>
              </div>}
              <div className="devops-tickets-table-card card ig-table-card">
                <DataTable<TicketRow>
                  label="DevOps request queue"
                  columns={ticketColumns.filter((column) => !hiddenColumns.includes(column.id))}
                  rows={requests}
                  rowKey={(req) => req.id}
                  loading={loading}
                  selectable
                  selectedKeys={selectedIds as Set<RowKey>}
                  onSelectionChange={(next) => setSelectedIds(new Set(Array.from(next).map(Number)))}
                  isRowSelectable={isDevopsPending}
                  activeKey={detailId}
                  onRowOpen={(req) => void loadDetail(req.id)}
                  sort={{ key: sortBy, direction: sortOrder === 'asc' ? 'asc' : 'desc' }}
                  onSortChange={handleSortChange}
                  rowClassName={(req) => (pendingDecisions[req.id] ? 'is-pending' : undefined)}
                  rowVersion={(req) => req.status}
                  empty={newLook && hasActiveFilters ? <NothingFound nouns="requests" search={searchBox} fields={filterFields} onClear={clearFilters} /> : !hasActiveFilters ? (
                    <EmptyState
                      title="No requests yet"
                      body="A request for access, a resource or a release appears here after someone raises it."
                      action={<Link href="/requests/new" className="btn btn-secondary btn-sm">New request</Link>}
                    />
                  ) :
                    <div className="ig-table-empty">
                      <strong>No requests match these filters</strong>
                      <p>Clear a filter or two to bring the queue back.</p>
                      <button type="button" className="btn btn-secondary btn-sm" onClick={clearFilters}>
                        Clear filters
                      </button>
                    </div>
                  }
                />
              </div>
              <p className="ig-table-hint">
                <span className="ig-kbd">J</span>/<span className="ig-kbd">K</span> move · <span className="ig-kbd">Enter</span> open ·{' '}
                <span className="ig-kbd">X</span> select · <span className="ig-kbd">Esc</span> close
              </p>
              <div className="devops-tickets-pagination">
                  <span className="devops-tickets-pagination-info">
                    {loading
                      ? 'Loading…'
                      : `Page ${Math.floor(offset / limit) + 1} of ${Math.max(1, Math.ceil(total / limit))} (${total} total). Selection is this page only.`}
                  </span>
                  <label className="label">
                    Page size
                    <select
                      className="input"
                      value={pageSize}
                      onChange={(event) => {
                        setPageSize(Number(event.target.value));
                        setOffset(0);
                        setSelectedIds(new Set());
                      }}
                    >
                      <option value={10}>10</option>
                      <option value={25}>25</option>
                      <option value={50}>50</option>
                    </select>
                  </label>
                  <div className="devops-tickets-pagination__actions">
                    <button type="button" className="btn btn-secondary btn-sm" disabled={offset === 0} onClick={() => setOffset((value) => Math.max(0, value - limit))}>
                      Previous
                    </button>
                    <button type="button" className="btn btn-secondary btn-sm" disabled={offset + limit >= total} onClick={() => setOffset((value) => value + limit)}>
                      Next
                    </button>
                  </div>
                </div>
            </>
          )}

          <BulkBar count={selectedIds.size} noun="request" onClear={() => setSelectedIds(new Set())}>
            <span>{selectedActionableIds.length} on this page can be sent. Each result is recorded separately.</span>
            <button type="button" className="btn btn-primary btn-sm" disabled={selectedActionableIds.length === 0} onClick={() => handleBulk('approve')}>
              Approve
            </button>
            <button type="button" className="btn btn-secondary btn-sm" disabled={selectedActionableIds.length === 0} onClick={() => handleBulk('reject')}>
              Reject
            </button>
          </BulkBar>

          <UndoToaster
            entries={undoQueue.entries}
            onUndo={undoQueue.undo}
            onCommit={(id) => void undoQueue.commitNow(id)}
            onUndoLatest={undoQueue.undoLatest}
          />

          {(detailId || detailLoading || detailRequest) && (
            <InspectorDrawer
              open
              onClose={closeDetail}
              resetKey={detailId}
              returnFocusId={detailId ? `ig-row-${detailId}` : undefined}
              label="Request details"
              eyebrow={detailRequestIsAccess ? 'Access request' : 'Request'}
              title={
                detailRequest ? (
                  <>
                    <span className="ig-mono">{recordReference('REQ', detailRequest.id)}</span> <CopyButton value={recordReference('REQ', detailRequest.id)} label="request reference" /> {detailRequest.service}
                  </>
                ) : (
                  'Loading request'
                )
              }
              subtitle={detailRequest ? [detailRequest.project_name, detailRequest.team, detailRequest.env].filter(Boolean).join(' · ') : undefined}
              headerActions={
                <>
                  {detailRequest && pendingDecisions[detailRequest.id] ? (
                    <span className="ig-badge ig-badge--info">{pendingDecisions[detailRequest.id]}…</span>
                  ) : null}
                  <button type="button" className="btn btn-ghost btn-sm" onClick={refreshDetail} disabled={detailLoading}>
                    Refresh
                  </button>
                </>
              }
            >
              <RequestReviewPanel
                apiUrl={apiUrl}
                token={token}
                review={review}
                outsideScope={detailOutsideScope}
                pendingLabel={detailRequest ? pendingDecisions[detailRequest.id] : undefined}
                onDecide={handleDecision}
              />
            </InspectorDrawer>
          )}
        </div>
      </DevOpsLayout>
    </>
  );
}
