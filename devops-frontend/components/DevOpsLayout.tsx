import Link from 'next/link';
import { useRouter } from 'next/router';
import type { ComponentType, ReactNode, SyntheticEvent } from 'react';
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useApiUrl } from '../context/ApiUrlContext';
import {
  IconLogout,
  IconBell,
  IconTickets,
  IconTemplates,
  IconProjects,
  IconWorkload,
  IconMenu,
  IconShield,
  IconBookOpen,
  IconAlertTriangle,
  IconK8s,
  IconHelpCircle,
  IconFileText,
  IconChevronDown,
  IconUser,
  IconCheckCircle,
  IconCloud,
  IconInbox,
  IconLayers,
  IconList,
  IconMoney,
  IconPhone,
  IconRocket,
  IconSliders,
  IconSwap,
  IconWrench,
} from './Icons';
import { SupportHub } from '@infragate/ui';
import { assistantRecordFor } from '../lib/assistantRecord';
import { supportArticles, supportQuickPromptsFor } from '../lib/supportContent';
import { useMenuChoice } from '../lib/menuChoice';
import { shownMenu, tabFor } from '../lib/workMenu';
import { accessRequirement, homeFor, pageAllowed, pathAllowed, portalGrants } from '../lib/portalAccess';
import { expireSession, readAccessDenied, rememberAccessDenied } from '../lib/sessionExpiry';
import { costHref } from '../lib/cost';
import { isRecordDetailPath } from '../lib/scopeHref';
import { shortEnvironmentName } from '../lib/operationalViews';
import { readSubmissionResult, type SubmissionResult } from '../lib/submissionResult';
import { buildBreadcrumbs } from '../lib/breadcrumbs';
import { PAGE_TITLES, getPageTitle } from '../lib/pageTitles';
import {
  CommandPalette,
  LoadState,
  MobileTabBar,
  TabLinks,
  PORTAL_LOAD_TIMEOUT_MS,
  PortalErrorBoundary,
  ScopeChips,
  SearchTrigger,
  ScopeBar,
  ShortcutSheet,
  ThemeToggle,
  toggleTheme,
  useNewLook,
  buildPortalApiUrl,
  normalizeScopeProjects,
  portalFetch,
  queryToScope,
  readScopeFromLocation,
  readWorkspaceScope,
  resolveActiveScope,
  scopeToQuery,
  useHydrated,
  useShownScope,
  useWorkspaceScope,
  useConfirm,
  type MobileTab,
  type ScopeProject,
  type WorkspaceScope,
} from '@infragate/ui';

const DEVOPS_TOKEN_KEY = 'devops_token';
const DEVOPS_USER_KEY = 'devops_user';
const SIDEBAR_COLLAPSED_KEY = 'devops-sidebar-collapsed';
const SIDEBAR_OPEN_KEY = 'opstrellis-sidebar-open';
const supportEmail = process.env.NEXT_PUBLIC_SUPPORT_EMAIL || '';
const supportEmailReady = supportEmail.includes('@') && !supportEmail.includes('example');

interface DevopsUser {
  id: number;
  username: string;
  email?: string;
  role?: string;
  user_type?: string;
  grants?: { records?: boolean; manager?: boolean };
  devops_profile?: { is_manager: boolean; level: string; position?: string; onboard_date?: string };
  maintenance_approver?: boolean;
}

function readStoredUser(): DevopsUser | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = localStorage.getItem(DEVOPS_USER_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as DevopsUser;
    if (!parsed || typeof parsed !== 'object') return null;
    return parsed;
  } catch {
    return null;
  }
}

function getProfileInitials(): string {
  const user = readStoredUser();
  const name = user?.username || user?.email || '';
  if (!name) return 'D';
  const parts = name.trim().split(/[\s@.]/).filter(Boolean);
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase().slice(0, 2);
  return name.slice(0, 2).toUpperCase();
}

interface PendingApprovalItem {
  id: number;
  project_id?: number | null;
  project_name?: string;
  project_code?: string;
  team?: string;
  cloud?: string;
  service?: string;
  created_at: string;
}

interface NotifyFeedItem {
  id: string;
  kind: string;
  title: string;
  message: string;
  created_at: string;
  request_id?: number;
  project_name?: string;
  service?: string;
  group?: string;
  actionable?: boolean;
}

interface InboxNotification {
  id: number;
  kind: string;
  message: string;
  created_at: string;
  read_at?: string | null;
  request_id?: number | null;
  project_name?: string;
}

function asInboxNotification(item: unknown): InboxNotification | null {
  const row = item && typeof item === 'object' ? (item as Record<string, unknown>) : {};
  const id = typeof row.id === 'number' ? row.id : Number(row.id) || 0;
  if (id <= 0) return null;
  const requestId = typeof row.request_id === 'number' ? row.request_id : Number(row.request_id) || 0;
  return {
    id,
    kind: String(row.kind || '').trim(),
    message: String(row.message || '').trim() || 'Update',
    created_at: String(row.created_at || ''),
    read_at: row.read_at ? String(row.read_at) : null,
    request_id: requestId > 0 ? requestId : null,
    project_name: String(row.project_name || '').trim(),
  };
}

function notifyKindLabel(kind: string): string {
  const value = kind.trim().toLowerCase();
  if (value === 'approved') return 'Approved';
  if (value === 'rejected') return 'Rejected';
  if (value === 'assigned') return 'Assigned';
  if (value === 'pr_created') return 'Pull request';
  if (value === 'pending_approval') return 'Waiting for approval';
  if (value === 'external_status') return 'External Status';
  if (value === 'resource_lifecycle') return 'Resource lifecycle';
  return kind.trim() || 'Update';
}

function notifyItemHref(item: { kind?: string; request_id?: number | null; message?: string }): string {
  if (item.request_id) return `/tickets?id=${item.request_id}`;
  if ((item.kind || '').trim().toLowerCase() === 'external_status') {
    const match = String(item.message || '').match(/\/external-status\/(\d+)/);
    if (match?.[1]) return `/external-status/${match[1]}`;
    return '/external-status';
  }
  return '';
}

function groupNotify<T>(items: T[], keyOf: (item: T) => string): { key: string; items: T[] }[] {
  const groups = new Map<string, T[]>();
  items.forEach((item) => {
    const key = keyOf(item).trim() || 'Unassigned';
    const current = groups.get(key) || [];
    current.push(item);
    groups.set(key, current);
  });
  return [...groups.entries()].map(([key, grouped]) => ({ key, items: grouped }));
}

function formatTime(iso: string): string {
  const d = new Date(iso);
  const now = new Date();
  const diffMs = now.getTime() - d.getTime();
  const diffMins = Math.floor(diffMs / 60000);
  const diffHours = Math.floor(diffMs / 3600000);
  if (diffMins < 1) return 'Just now';
  if (diffMins < 60) return `${diffMins} min ago`;
  if (diffHours < 24) return `${diffHours} hour(s) ago`;
  return d.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
}

const WORK_ICONS: Record<string, ComponentType<{ className?: string }>> = {
  Overview: IconWorkload, 'My work': IconList, Approvals: IconCheckCircle, Incidents: IconAlertTriangle, Changes: IconSwap, Requests: IconInbox, Problems: IconHelpCircle,
  'On-call': IconPhone, Services: IconLayers, Kubernetes: IconK8s, Maintenance: IconWrench, Projects: IconProjects, Releases: IconRocket, Cloud: IconCloud,
  Cost: IconMoney, Security: IconShield, Knowledge: IconBookOpen, 'Settings and access': IconSliders,
};

export default function DevOpsLayout({ children }: { children: ReactNode }) {
  const router = useRouter();
  const menuChoice = useMenuChoice();
  const apiUrl = useApiUrl();
  const pathname = router.pathname;
  const openRecord = assistantRecordFor(router.asPath);
  // The first render must match the server's, which has no remembered account. The effect below fills it in
  // before the browser paints, so the page never sticks on "Confirming session".
  const hydrated = useHydrated();
  const newLook = useNewLook();
  const [user, setUser] = useState<DevopsUser | null>(() => (hydrated ? readStoredUser() : null));
  const [sessionReady, setSessionReady] = useState(() => (hydrated ? Boolean(readStoredUser()) : false));
  const [sessionError, setSessionError] = useState('');
  const [pendingCount, setPendingCount] = useState(0);
  const [openIncidents, setOpenIncidents] = useState<number | null>(null);
  const [pendingCountKnown, setPendingCountKnown] = useState(false);
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [notifyOpen, setNotifyOpen] = useState(false);
  const [profileOpen, setProfileOpen] = useState(false);
  const [profileInitials, setProfileInitials] = useState('D');
  const [pendingApprovals, setPendingApprovals] = useState<PendingApprovalItem[]>([]);
  const [pendingApprovalsLoading, setPendingApprovalsLoading] = useState(false);
  const [notifyItems, setNotifyItems] = useState<NotifyFeedItem[]>([]);
  const [inboxItems, setInboxItems] = useState<InboxNotification[]>([]);
  const [inboxUnread, setInboxUnread] = useState(0);
  const [inboxLoading, setInboxLoading] = useState(false);
  const [supportOpen, setSupportOpen] = useState(false);
  const [supportTab, setSupportTab] = useState<'chat' | 'docs'>('chat');
  const [supportSeed, setSupportSeed] = useState('');
  const [supportMode, setSupportMode] = useState<'help' | 'cost'>('help');
  const [supportCostContext, setSupportCostContext] = useState('');
  const [openNavGroups, setOpenNavGroups] = useState<Record<string, boolean>>({});
  const [openSections, setOpenSections] = useState<Record<string, boolean>>({});
  const [scopeProjects, setScopeProjects] = useState<ScopeProject[]>([]);
  const [catalogEnvironments, setCatalogEnvironments] = useState<string[]>([]);
  const { updateScope } = useWorkspaceScope();
  const scope = useShownScope();
  const confirm = useConfirm();
  const navStateHydrated = useRef(false);
  const [navTooltip, setNavTooltip] = useState<{ text: string; top: number; left: number } | null>(null);
  const notifyRef = useRef<HTMLDivElement>(null);
  const menuRef = useRef<HTMLElement>(null);
  const notifyButtonRef = useRef<HTMLButtonElement>(null);
  const profileRef = useRef<HTMLDivElement>(null);
  const profileButtonRef = useRef<HTMLButtonElement>(null);
  const profileMenuRef = useRef<HTMLDivElement>(null);
  const [shortcutSheetOpen, setShortcutSheetOpen] = useState(false);
  const [newMenuOpen, setNewMenuOpen] = useState(false);
  const [accessNotice, setAccessNotice] = useState('');
  const [submission, setSubmission] = useState<SubmissionResult | null>(null);
  const [seenNotifyIds, setSeenNotifyIds] = useState<string[]>([]);
  const [compactRows, setCompactRows] = useState(false);
  const newMenuRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const stored = readStoredUser();
    if (!stored) return;
    setUser((current) => current || stored);
    setSessionReady(true);
  }, []);

  const clearSessionAndRedirect = useCallback(() => {
    expireSession(router.asPath || '');
  }, [router]);

  useEffect(() => {
    const stored = window.localStorage.getItem('opstrellis-density');
    const compact = stored === 'compact';
    setCompactRows(compact);
    document.documentElement.dataset.density = compact ? 'compact' : 'comfortable';
  }, []);

  useEffect(() => {
    const onInvalid = (event: Event) => {
      const field = event.target;
      if (!(field instanceof HTMLElement)) return;
      const form = field.closest('form');
      if (!form || form.dataset.invalidFocused === '1') return;
      form.dataset.invalidFocused = '1';
      field.focus();
      window.setTimeout(() => {
        delete form.dataset.invalidFocused;
      }, 0);
    };
    document.addEventListener('invalid', onInvalid, true);
    return () => document.removeEventListener('invalid', onInvalid, true);
  }, []);

  useEffect(() => {
    setProfileInitials(getProfileInitials());
    setAccessNotice(readAccessDenied());
    setSubmission(readSubmissionResult());
    try {
      const raw = localStorage.getItem('opstrellis-notify-seen');
      setSeenNotifyIds(raw && /^\d+$/.test(raw) ? [raw] : []);
    } catch {
      setSeenNotifyIds([]);
    }
  }, []);

  useEffect(() => {
    if (!notifyOpen) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      setNotifyOpen(false);
      notifyButtonRef.current?.focus();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [notifyOpen]);

  useEffect(() => {
    if (!profileOpen) return;
    profileMenuRef.current?.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setProfileOpen(false);
        profileButtonRef.current?.focus();
        return;
      }
      if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
      const items = Array.from(profileMenuRef.current?.querySelectorAll<HTMLElement>('[role="menuitem"]') || []);
      if (!items.length) return;
      event.preventDefault();
      const current = items.indexOf(document.activeElement as HTMLElement);
      const next = event.key === 'ArrowDown' ? (current + 1) % items.length : (current - 1 + items.length) % items.length;
      items[next].focus();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [profileOpen]);

  useEffect(() => {
    try {
      const c = localStorage.getItem(SIDEBAR_COLLAPSED_KEY);
      setSidebarCollapsed(c === 'true');
      const saved = JSON.parse(sessionStorage.getItem(SIDEBAR_OPEN_KEY) || '{}');
      if (saved && typeof saved === 'object') {
        if (saved.groups && typeof saved.groups === 'object') setOpenNavGroups(saved.groups);
        if (saved.sections && typeof saved.sections === 'object') setOpenSections(saved.sections);
      }
    } catch (_) {}
    navStateHydrated.current = true;
  }, []);

  useEffect(() => {
    if (!navStateHydrated.current) return;
    try {
      sessionStorage.setItem(SIDEBAR_OPEN_KEY, JSON.stringify({ groups: openNavGroups, sections: openSections }));
    } catch (_) {}
  }, [openNavGroups, openSections]);

  // Restore the remembered account immediately — never wait on apiUrl for the chip label (SHA-34).
  useEffect(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    const stored = readStoredUser();
    if (stored) {
      setUser(stored);
      setSessionReady(true);
      setSessionError('');
    }
  }, [clearSessionAndRedirect]);

  useEffect(() => {
    if (!apiUrl) {
      // ApiUrlContext should seed immediately; never leave the chip on Checking session….
      setSessionReady(true);
      if (!readStoredUser()) setSessionError('Session expired · Sign in');
      return;
    }
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    if (!readStoredUser()) setSessionReady(false);
    let cancelled = false;
    const controller = new AbortController();
    portalFetch(buildPortalApiUrl(apiUrl, '/api/devops/me'), {
      token,
      timeoutMs: Math.min(PORTAL_LOAD_TIMEOUT_MS, 8000),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (cancelled) return null;
        if (response.status === 401) {
          clearSessionAndRedirect();
          return null;
        }
        if (!response.ok) {
          if (readStoredUser()) {
            setSessionError(`Session could not be confirmed (${response.status}). The page is still usable with the stored account.`);
          } else {
            setSessionError('Session expired · Sign in');
          }
          return {};
        }
        setSessionError('');
        return response.json().catch(() => null);
      })
      .then((data) => {
        if (cancelled) return;
        if (data?.user) {
          setUser(data.user);
          localStorage.setItem(DEVOPS_USER_KEY, JSON.stringify(data.user));
          if (typeof data.token === 'string' && data.token.trim()) {
            localStorage.setItem(DEVOPS_TOKEN_KEY, data.token.trim());
          }
        }
        setSessionReady(true);
      })
      .catch((error: Error) => {
        if (cancelled) return;
        setSessionReady(true);
        if (!readStoredUser()) {
          setSessionError('Session expired · Sign in');
          return;
        }
        if (error?.name === 'AbortError') {
          setSessionError('Session could not be confirmed (timed out). The page is still usable with the stored account.');
        }
      });
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [apiUrl, clearSessionAndRedirect]);

  useEffect(() => {
    if (!apiUrl) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/projects`, { headers: { Authorization: `Bearer ${token}` } })
      .then((res) => {
        if (res.status === 401) {
          clearSessionAndRedirect();
          return null;
        }
        return res.ok ? res.json() : null;
      })
      .then((data) => setScopeProjects(normalizeScopeProjects(data?.projects)))
      .catch(() => setScopeProjects([]));
  }, [apiUrl, clearSessionAndRedirect]);

  useEffect(() => {
    if (!apiUrl) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token || !scope.projectId) {
      setCatalogEnvironments([]);
      return;
    }
    const params = new URLSearchParams({ project_id: scope.projectId });
    fetch(`${apiUrl}/api/devops/environment-catalog?${params}`, { headers: { Authorization: `Bearer ${token}` } })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => {
        const names = Array.isArray(data?.environments)
          ? data.environments.map((row: { name?: string }) => shortEnvironmentName(String(row?.name || '').trim())).filter(Boolean)
          : [];
        setCatalogEnvironments(Array.from(new Set<string>(names)));
      })
      .catch(() => setCatalogEnvironments([]));
  }, [apiUrl, scope.projectId]);

  useEffect(() => {
    if (!router.isReady) return;
    const fromQuery = queryToScope(router.query);
    const fromLocation = readScopeFromLocation();
    const urlSetsProject = Object.prototype.hasOwnProperty.call(router.query, 'project_id')
      || Boolean(fromLocation && Object.prototype.hasOwnProperty.call(fromLocation, 'projectId'));
    const urlSetsEnvironment = Object.prototype.hasOwnProperty.call(router.query, 'environment')
      || Boolean(fromLocation && Object.prototype.hasOwnProperty.call(fromLocation, 'environment'));
    const recordDetailPage = isRecordDetailPath(router.pathname);

    // Shareable links win over remembered localStorage scope.
    if (urlSetsProject || urlSetsEnvironment || fromQuery.projectId || fromQuery.environment || fromLocation) {
      const stored = readWorkspaceScope();
      const resolved: WorkspaceScope = {
        projectId: urlSetsProject
          ? (fromQuery.projectId ?? fromLocation?.projectId ?? '')
          : stored.projectId,
        environment: urlSetsEnvironment
          ? (fromQuery.environment ?? fromLocation?.environment ?? '')
          : stored.environment,
      };
      // Always push into React state — storage may already match while this hook is still empty.
      updateScope(resolved);
      if (recordDetailPage && (urlSetsProject || urlSetsEnvironment)) {
        const query = { ...router.query };
        delete query.project_id;
        delete query.environment;
        void router.replace({ pathname: router.pathname, query }, undefined, { shallow: true });
      }
      return;
    }

    // No scope in the URL — restore remembered storage for every page, including
    // folder landing pages. Explicitly clearing scope writes an empty value, so
    // it remains the only way to return to All projects.
    const stored = resolveActiveScope(readWorkspaceScope());
    if (!(stored.projectId || stored.environment)) return;
    updateScope(stored);
    if (!recordDetailPage) {
      // Keep the part after #, so a link to one section of a page still goes there.
      const hash = window.location.hash;
      void router.replace({ pathname: router.pathname, query: { ...router.query, ...scopeToQuery(stored) }, ...(hash ? { hash } : {}) }, undefined, { shallow: true });
    }
  }, [router.isReady, router.asPath, router.pathname]);

  const writeScopeQuery = (next: WorkspaceScope) => {
    if (isRecordDetailPath(router.pathname)) return;
    const query = { ...router.query };
    const projectId = typeof next.projectId === 'string' ? next.projectId : '';
    const environment = typeof next.environment === 'string' ? next.environment : '';
    if (projectId) query.project_id = projectId;
    else delete query.project_id;
    if (environment) query.environment = environment;
    else delete query.environment;
    void router.replace({ pathname: router.pathname, query }, undefined, { shallow: true });
  };

  const changeScope = async (partial: Partial<WorkspaceScope>) => {
    if (sessionStorage.getItem('opstrellis-form-dirty') === '1') {
      const ok = await confirm({
        title: 'Change the workspace filter?',
        message: 'This page has unsaved work. Changing the project or environment refreshes the fields that depend on it.',
        confirmLabel: 'Change filter',
        cancelLabel: 'Keep editing',
      });
      if (!ok) return;
    }
    writeScopeQuery(updateScope(partial));
  };

  useEffect(() => {
    if (!apiUrl) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    const refreshSession = () => {
      const currentToken = localStorage.getItem(DEVOPS_TOKEN_KEY);
      if (!currentToken) return;
      fetch(`${apiUrl}/api/devops/me`, {
        headers: { Authorization: `Bearer ${currentToken}` },
      })
        .then(async (response) => {
          if (response.status === 401) {
            clearSessionAndRedirect();
            return null;
          }
          if (!response.ok) {
            return null;
          }
          return response.json().catch(() => null);
        })
        .then((data) => {
          if (data?.user) {
            setUser(data.user);
            localStorage.setItem(DEVOPS_USER_KEY, JSON.stringify(data.user));
            if (typeof data.token === 'string' && data.token.trim()) {
              localStorage.setItem(DEVOPS_TOKEN_KEY, data.token.trim());
            }
          }
        })
        .catch(() => {});
    };
    const interval = window.setInterval(refreshSession, 20 * 60 * 1000);
    return () => window.clearInterval(interval);
  }, [apiUrl, clearSessionAndRedirect]);

  const isManager = Boolean(user?.devops_profile?.is_manager) || user?.role === 'admin';

  const refreshPendingCount = useCallback(() => {
    if (!isManager || !apiUrl) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/notifications`, { headers: { Authorization: `Bearer ${token}` } })
      .then((r) => {
        if (r.status === 401) {
          clearSessionAndRedirect();
          return null;
        }
        return r.ok ? r.json() : null;
      })
      .then((data) => {
        if (data?.status === 'ok' && typeof data.pending_approval_count === 'number')
          setPendingCount(data.pending_approval_count);
        setNotifyItems(Array.isArray(data?.items) ? data.items : []);
      })
      .catch(() => {})
      .finally(() => setPendingCountKnown(true));
  }, [isManager, apiUrl, clearSessionAndRedirect]);

  const refreshInbox = useCallback(() => {
    if (!apiUrl) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    const headers = { Authorization: `Bearer ${token}` };
    setInboxLoading(true);
    Promise.all([
      fetch(`${apiUrl}/api/me/notifications?unread_only=1&limit=100`, { headers }),
      fetch(`${apiUrl}/api/me/notifications?limit=50`, { headers }),
    ])
      .then(async ([unreadRes, recentRes]) => {
        if (unreadRes.status === 401 || recentRes.status === 401) {
          clearSessionAndRedirect();
          return;
        }
        const unreadBody = unreadRes.ok ? await unreadRes.json().catch(() => ({})) : {};
        const recentBody = recentRes.ok ? await recentRes.json().catch(() => ({})) : {};
        const unread: InboxNotification[] = (Array.isArray(unreadBody?.notifications) ? unreadBody.notifications : [])
          .map(asInboxNotification)
          .filter((item: InboxNotification | null): item is InboxNotification => Boolean(item));
        const recent: InboxNotification[] = (Array.isArray(recentBody?.notifications) ? recentBody.notifications : [])
          .map(asInboxNotification)
          .filter((item: InboxNotification | null): item is InboxNotification => Boolean(item));
        const seen = new Set(unread.map((item) => item.id));
        setInboxItems([...unread, ...recent.filter((item) => !seen.has(item.id))]);
        const unreadCount = typeof recentBody?.unread_count === 'number'
          ? recentBody.unread_count
          : typeof unreadBody?.unread_count === 'number'
            ? unreadBody.unread_count
            : unread.length;
        setInboxUnread(unreadCount);
      })
      .catch(() => {
        setInboxItems([]);
        setInboxUnread(0);
      })
      .finally(() => setInboxLoading(false));
  }, [apiUrl, clearSessionAndRedirect]);

  const markInboxRead = useCallback((ids?: number[]) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/me/notifications`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(ids && ids.length ? { ids } : { mark_read: 'all' }),
    })
      .then((res) => {
        if (res.status === 401) {
          clearSessionAndRedirect();
          return;
        }
        refreshInbox();
      })
      .catch(() => undefined);
  }, [apiUrl, clearSessionAndRedirect, refreshInbox]);

  useEffect(() => {
    refreshPendingCount();
  }, [refreshPendingCount]);

  // The open incidents beside the menu entry. A count that did not load shows nothing, never zero.
  const countsIncidents = newLook && menuChoice === 'work' && Boolean(user) && pathAllowed('/incidents', portalGrants(user));
  useEffect(() => {
    if (!countsIncidents || !apiUrl) return;
    let current = true;
    const load = () => {
      const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
      if (!token) return;
      fetch(`${apiUrl}/api/devops/incidents?mode=count`, { headers: { Authorization: `Bearer ${token}` } })
        .then((response) => (response.ok ? response.json() : null))
        .then((data) => { if (current) setOpenIncidents(typeof data?.open === 'number' ? data.open : null); })
        .catch(() => { if (current) setOpenIncidents(null); });
    };
    load();
    window.addEventListener('focus', load);
    return () => {
      current = false;
      window.removeEventListener('focus', load);
    };
  }, [apiUrl, countsIncidents, pathname]);

  useEffect(() => {
    refreshInbox();
    const onFocus = () => refreshInbox();
    window.addEventListener('focus', onFocus);
    return () => window.removeEventListener('focus', onFocus);
  }, [refreshInbox]);

  useEffect(() => {
    if (!isManager) return;
    const onRefresh = () => refreshPendingCount();
    window.addEventListener('devops-notifications-refresh', onRefresh);
    return () => window.removeEventListener('devops-notifications-refresh', onRefresh);
  }, [isManager, refreshPendingCount]);

  const refreshPendingApprovals = useCallback(() => {
    if (!isManager || !apiUrl) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    setPendingApprovalsLoading(true);
    fetch(`${apiUrl}/api/devops/pending-approvals`, { headers: { Authorization: `Bearer ${token}` } })
      .then((r) => {
        if (r.status === 401) {
          clearSessionAndRedirect();
          return null;
        }
        return r.ok ? r.json() : null;
      })
      .then((data) => {
        setPendingApprovals(Array.isArray(data?.requests) ? data.requests : []);
      })
      .catch(() => setPendingApprovals([]))
      .finally(() => setPendingApprovalsLoading(false));
  }, [apiUrl, isManager, clearSessionAndRedirect]);

  useEffect(() => {
    if (!notifyOpen) return;
    refreshInbox();
    refreshPendingApprovals();
    refreshPendingCount();
  }, [notifyOpen, refreshInbox, refreshPendingApprovals, refreshPendingCount]);

  useEffect(() => {
    const stored = window.localStorage.getItem('opstrellis-notify-read') || '';
    setSeenNotifyIds(stored.split(',').map((id) => id.trim()).filter(Boolean));
  }, []);

  useEffect(() => {
    setNotifyOpen(false);
    setProfileOpen(false);
    setSupportOpen(false);
    setSupportSeed('');
    setSupportMode('help');
    setSupportCostContext('');
  }, [pathname]);

  useEffect(() => {
    const onAsk = (event: Event) => {
      const detail = (event as CustomEvent<{ question?: string; context?: string }>).detail || {};
      const question = detail.question || '';
      if (!question) return;
      setSupportMode('cost');
      setSupportCostContext(detail.context || '');
      setSupportSeed(question);
      setSupportTab('chat');
      setSupportOpen(true);
    };
    window.addEventListener('opstrellis-cost-ask', onAsk as EventListener);
    return () => window.removeEventListener('opstrellis-cost-ask', onAsk as EventListener);
  }, []);

  useEffect(() => {
    if (!notifyOpen && !profileOpen) return;
    const handleClickOutside = (e: MouseEvent) => {
      if (notifyRef.current && !notifyRef.current.contains(e.target as Node)) setNotifyOpen(false);
      if (profileRef.current && !profileRef.current.contains(e.target as Node)) setProfileOpen(false);
    };
    const timer = window.setTimeout(() => {
      document.addEventListener('mousedown', handleClickOutside);
    }, 0);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('mousedown', handleClickOutside);
    };
  }, [notifyOpen, profileOpen]);

  const toggleSidebar = () => {
    const next = !sidebarCollapsed;
    setSidebarCollapsed(next);
    try {
      localStorage.setItem(SIDEBAR_COLLAPSED_KEY, String(next));
    } catch (_) {}
  };

  useEffect(() => {
    let gPressedAt = 0;
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement;
      const inInput = target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable;
      if (e.key === '?' && !e.ctrlKey && !e.metaKey && !e.altKey && !inInput) {
        e.preventDefault();
        setShortcutSheetOpen(true);
        return;
      }
      if (e.key === 'g' && !e.ctrlKey && !e.metaKey && !e.altKey && !inInput) {
        gPressedAt = Date.now();
        return;
      }
      if (gPressedAt && Date.now() - gPressedAt < 800) {
        if (e.key === 'd') {
          e.preventDefault();
          router.push({ pathname: '/dashboard', query: scopeToQuery(scope) });
        } else if (e.key === 't' && isManager) {
          e.preventDefault();
          router.push({ pathname: '/tickets', query: scopeToQuery(scope) });
        } else if (e.key === 'a' && isManager) {
          e.preventDefault();
          router.push({ pathname: '/approval-center', query: scopeToQuery(scope) });
        }
        gPressedAt = 0;
      } else {
        gPressedAt = 0;
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [router, isManager, scope]);

  const handleLogout = () => {
    localStorage.removeItem(DEVOPS_TOKEN_KEY);
    localStorage.removeItem(DEVOPS_USER_KEY);
    router.replace('/login');
  };

  type NavChild = { href: string; label: string };
  type NavItem = {
    href: string;
    label: string;
    Icon: ComponentType<{ className?: string }>;
    children?: NavChild[];
    /** Set by the menu grouped by work, where an entry stands for all its tabs. */
    active?: boolean;
  };
  type SidebarSection = { title: string; items: NavItem[] };

  /** Service desk hub: unified INC / CHG / PRB / requests landing. */
  const serviceDeskHref = '/service-desk';

  const serviceDeskChildren: NavChild[] = [
    { href: '/service-desk', label: 'Overview' },
    { href: '/incidents', label: 'Incidents' },
    { href: '/changes', label: 'Changes' },
    { href: '/problems', label: 'Problems' },
    { href: '/tickets', label: 'Requests' },
    { href: '/knowledge', label: 'Knowledge' },
  ];

  const leafIsActive = (href: string) => {
    if (href === '/integrations') return pathname === '/integrations';
    if (href === '/dashboard') return pathname === '/dashboard' || pathname === '/';
    if (href === '/iam' || href === '/service-desk' || href === '/portal-access') return pathname === href;
    if (href === '/cost') {
      return pathname === '/cost' || pathname.startsWith('/cost/projects/') || pathname.startsWith('/cost/accounts/') || pathname.startsWith('/cost/cloud/');
    }
    if (href === '/cost/budgets') {
      return pathname === '/cost/budgets' || pathname.startsWith('/cost/budgets/') || pathname === '/cost/anomalies';
    }
    if (href === '/k8s') return pathname === '/k8s' || pathname.startsWith('/k8s/');
    if (href === '/deploy-intelligence') {
      return (
        pathname === '/deploy-intelligence'
        || pathname.startsWith('/deploy-intelligence/')
        || pathname === '/pull-requests'
        || pathname === '/pipelines'
      );
    }
    return pathname === href || pathname.startsWith(`${href}/`);
  };

  // "/on-call" also starts "/on-call/handovers": only the closest address is the open one.
  const openChild = (children: NavChild[]) =>
    children.filter((child) => leafIsActive(child.href)).sort((left, right) => right.href.length - left.href.length)[0]?.href;

  const itemIsActive = (item: NavItem) =>
    item.active ?? (Boolean(item.children?.some((child) => leafIsActive(child.href))) || leafIsActive(item.href));

  const dailyNavItems: NavItem[] = [
    { href: '/dashboard', label: 'Overview', Icon: IconWorkload },
    { href: '/my-work', label: 'My work', Icon: IconBookOpen },
    {
      href: serviceDeskHref,
      label: 'Service desk',
      Icon: IconTickets,
      children: serviceDeskChildren,
    },
    { href: '/services', label: 'Service inventory', Icon: IconProjects },
    { href: '/slos', label: 'SLOs', Icon: IconFileText },
    { href: '/alert-suggestions', label: 'Alert suggestions', Icon: IconBell },
  ];
  const operationsNavItems: NavItem[] = isManager
    ? [
        { href: '/on-call', label: 'On-call', Icon: IconBell, children: [
          { href: '/on-call', label: 'Roster' },
          { href: '/on-call/handovers', label: 'Handovers' },
          { href: '/on-call/projects', label: 'Schedules' },
        ] },
        { href: '/certificates', label: 'Certificates & domains', Icon: IconShield },
        { href: '/external-status', label: 'External Status', Icon: IconAlertTriangle, children: [
          { href: '/external-status', label: 'Relevant incidents' },
          { href: '/external-status/onboard', label: 'Add provider' },
        ] },
        { href: '/k8s-failures', label: 'Kubernetes failures', Icon: IconAlertTriangle, children: [
          { href: '/k8s-failures', label: 'Failure history' },
          { href: '/k8s-failures/connect', label: 'Connect cluster' },
        ] },
        { href: '/workflows', label: 'Workflows', Icon: IconFileText },
        { href: '/maintenance', label: 'Maintenance', Icon: IconAlertTriangle },
        { href: '/operations/freezes', label: 'Deployment freezes', Icon: IconAlertTriangle },
        { href: '/operations/webhooks', label: 'Webhooks', Icon: IconFileText },
        { href: '/integrations', label: 'Integrations', Icon: IconProjects, children: [
          { href: '/integrations', label: 'Integration health' },
          { href: '/integrations/jira', label: 'Jira' },
        ] },
        { href: '/runbooks', label: 'Runbooks', Icon: IconBookOpen },
        { href: '/assistant-settings', label: 'Assistant', Icon: IconHelpCircle },
        {
          href: '/notification-settings',
          label: 'Alerts',
          Icon: IconBell,
          children: [
            { href: '/notification-settings', label: 'Alert settings' },
            { href: '/reports-automation', label: 'Reports and automation' },
            { href: '/retry-center', label: 'Delivery retries' },
            { href: '/approval-notification-analytics', label: 'Alert analytics' },
          ],
        },
      ]
    : [
        { href: '/on-call', label: 'On-call', Icon: IconBell, children: [
          { href: '/on-call', label: 'Roster' },
          { href: '/on-call/handovers', label: 'Handovers' },
          { href: '/on-call/projects', label: 'Schedules' },
        ] },
        { href: '/certificates', label: 'Certificates & domains', Icon: IconShield },
        { href: '/external-status', label: 'External Status', Icon: IconAlertTriangle, children: [
          { href: '/external-status', label: 'Relevant incidents' },
          { href: '/external-status/onboard', label: 'Add provider' },
        ] },
        { href: '/k8s-failures', label: 'Kubernetes failures', Icon: IconAlertTriangle, children: [
          { href: '/k8s-failures', label: 'Failure history' },
          { href: '/k8s-failures/connect', label: 'Connect cluster' },
        ] },
        { href: '/maintenance', label: 'Maintenance', Icon: IconAlertTriangle },
        { href: '/operations/freezes', label: 'Deployment freezes', Icon: IconAlertTriangle },
        { href: '/operations/webhooks', label: 'Webhooks', Icon: IconFileText },
        { href: '/integrations', label: 'Integrations', Icon: IconProjects, children: [
          { href: '/integrations', label: 'Integration health' },
          { href: '/integrations/jira', label: 'Jira' },
        ] },
        { href: '/reports-automation', label: 'Reports and automation', Icon: IconFileText },
      ];
  const iamNavItem: NavItem = {
    href: '/iam',
    label: 'IAM',
    Icon: IconShield,
    children: [
      { href: '/iam', label: 'Overview' },
      { href: '/iam/request', label: 'Request access' },
      { href: '/iam/requests', label: 'My requests' },
      { href: '/iam/approvals', label: 'Approvals' },
      { href: '/iam/permissions', label: 'Permissions' },
      { href: '/iam/audit', label: 'Audit' },
      { href: '/iam/policy', label: 'Policy' },
    ],
  };
  const costNavItems: NavItem[] = [
    { href: '/cost', label: 'Cost overview', Icon: IconFileText },
    { href: '/cost/cut', label: 'Cut my cloud cost', Icon: IconFileText },
    { href: '/cost/explorer', label: 'Explorer', Icon: IconFileText },
    { href: '/cost/optimization', label: 'Optimization', Icon: IconFileText },
    { href: '/cost/budgets', label: 'Budgets & alerts', Icon: IconFileText },
    { href: '/cost/savings', label: 'Savings', Icon: IconFileText },
    { href: '/cost/kubernetes', label: 'Kubernetes cost', Icon: IconK8s },
    { href: '/cost/configuration', label: 'Data sources', Icon: IconFileText },
  ];
  const infrastructureNavItems: NavItem[] = [
    { href: '/projects', label: 'Projects', Icon: IconProjects },
    { href: '/environments', label: 'Environments', Icon: IconK8s },
    { href: '/cloud-accounts', label: 'Cloud accounts', Icon: IconFileText },
    { href: '/cloud-resources', label: 'Cloud inventory', Icon: IconFileText },
    iamNavItem,
    { href: '/k8s', label: 'Kubernetes', Icon: IconK8s },
    { href: '/connectivity', label: 'Connectivity', Icon: IconAlertTriangle, children: [
      { href: '/connectivity', label: 'Diagnostics' },
      { href: '/connectivity/new', label: 'New diagnostic' },
      { href: '/connectivity/agents', label: 'Probe agents' },
    ] },
    { href: '/cleanup', label: 'Cleanup', Icon: IconFileText, children: [
      { href: '/cleanup', label: 'Overview' },
      { href: '/cleanup/runs/new', label: 'Run cleanup scan' },
    ] },
    { href: '/promotions', label: 'Releases', Icon: IconFileText },
    { href: '/builds', label: 'Builds', Icon: IconFileText },
    { href: '/deploy-intelligence', label: 'Repositories', Icon: IconFileText },
  ];
  const securityNavItems: NavItem[] = isManager
    ? [
        { href: '/credential-audit', label: 'Secrets', Icon: IconShield },
        { href: '/security/check', label: 'Check my app', Icon: IconShield },
        { href: '/security/vulnerabilities', label: 'Vulnerabilities', Icon: IconShield },
        { href: '/security/cloud-scan', label: 'Cloud scan', Icon: IconShield },
        { href: '/security/findings', label: 'Findings', Icon: IconShield },
      ]
    : [
        { href: '/security/check', label: 'Check my app', Icon: IconShield },
        { href: '/security/vulnerabilities', label: 'Vulnerabilities', Icon: IconShield },
        { href: '/security/cloud-scan', label: 'Cloud scan', Icon: IconShield },
        { href: '/security/findings', label: 'Findings', Icon: IconShield },
      ];
  const grants = portalGrants(user);
  const recordsNavItems: NavItem[] = isManager || grants.records
    ? [
        ...((isManager || grants.infrastructure) ? [] : [{ href: '/pipelines', label: 'Pipelines', Icon: IconFileText }]),
        { href: '/scorecards', label: 'Scorecards', Icon: IconFileText },
        { href: '/evidence', label: 'Evidence', Icon: IconFileText },
        { href: '/templates', label: 'Request templates', Icon: IconTemplates },
      ]
    : [];
  if ((grants.portalAccess || grants.manager) && grants.records && pathAllowed('/scorecards', grants)) {
    dailyNavItems.push({ href: '/scorecards', label: 'Scorecards', Icon: IconFileText });
  }
  if ((grants.portalAccess || grants.manager) && grants.operations && pathAllowed('/on-call', grants)) {
    dailyNavItems.push({ href: '/on-call', label: 'On-call', Icon: IconBell });
  }
  if ((grants.portalAccess || grants.manager) && grants.cost && pathAllowed('/cost', grants)) {
    dailyNavItems.push({ href: '/cost', label: 'Cost overview', Icon: IconFileText });
  }
  const visibleNav = (items: NavItem[]): NavItem[] => items.flatMap((item) => {
    if (!pathAllowed(item.href, grants) && !pageAllowed(item.href, grants)) return [];
    if (!pathAllowed(item.href, grants)) return [];
    const children = item.children?.filter((child) => pathAllowed(child.href, grants));
    return [{ ...item, children }];
  });
  const sidebarSections: SidebarSection[] = [];
  if (grants.requests) {
    sidebarSections.push({
      title: 'Requests',
      items: visibleNav([
        { href: '/my-requests', label: 'My requests', Icon: IconTickets },
        { href: '/requests/new', label: 'New request', Icon: IconFileText },
        { href: '/my-projects', label: 'My projects', Icon: IconProjects },
        { href: '/my-teams', label: 'My teams', Icon: IconBookOpen },
      ]),
    });
  }
  if (grants.daily) {
    const extra = (!grants.operations && !grants.cost) ? [{ href: '/integrations', label: 'Integration health', Icon: IconFileText }] : [];
    sidebarSections.push({ title: 'Daily', items: visibleNav([...dailyNavItems, ...extra]) });
  }
  if (grants.operations) sidebarSections.push({ title: 'Operations', items: visibleNav(operationsNavItems) });
  else if (user?.maintenance_approver) {
    sidebarSections.push({
      title: 'Operations',
      items: [{ href: '/maintenance', label: 'Maintenance', Icon: IconAlertTriangle }],
    });
  }
  if (grants.cost) {
    const extra = grants.operations ? [] : [{ href: '/integrations', label: 'Integration health', Icon: IconFileText }];
    sidebarSections.push({ title: 'Cost', items: visibleNav([...costNavItems, ...extra]) });
  }
  if (grants.infrastructure) {
    const extra = (!grants.operations && !grants.cost && !grants.daily && !grants.security)
      ? [{ href: '/integrations', label: 'Integration health', Icon: IconFileText }]
      : [];
    sidebarSections.push({ title: 'Infrastructure', items: visibleNav([...infrastructureNavItems, ...extra]) });
  }
  if (grants.security) {
    const extra = (!grants.operations && !grants.cost && !grants.daily) ? [{ href: '/integrations', label: 'Integration health', Icon: IconShield }] : [];
    sidebarSections.push({ title: 'Security', items: visibleNav([...securityNavItems, ...extra]) });
  }
  if (grants.records && recordsNavItems.length) sidebarSections.push({ title: 'Records', items: visibleNav(recordsNavItems) });
  if (grants.portalAccess) {
    sidebarSections.push({
      title: 'Portal Access',
      items: [
        { href: '/portal-access', label: 'Portal Access', Icon: IconShield },
        { href: '/portal-access/users', label: 'People', Icon: IconUser },
        { href: '/portal-access/teams', label: 'Groups', Icon: IconProjects },
        { href: '/portal-access/sso', label: 'Sign-in', Icon: IconShield },
      ],
    });
  }
  // Managers decide approvals. Daily comes first because the queue is everyday work.
  const approvalsVisible = isManager && pathAllowed('/approval-center', grants);
  if (approvalsVisible) {
    const approvalsItem: NavItem = { href: '/approval-center', label: 'Approvals', Icon: IconShield };
    const home = sidebarSections.find((section) => section.title === 'Daily') || sidebarSections.find((section) => section.title === 'Operations');
    if (home) {
      const deskIndex = home.items.findIndex((item) => item.href === serviceDeskHref);
      home.items.splice(deskIndex >= 0 ? deskIndex + 1 : home.items.length, 0, approvalsItem);
    } else {
      sidebarSections.push({ title: 'Approvals', items: [approvalsItem] });
    }
  }
  const workMenu = menuChoice === 'work' && user
    ? shownMenu((href) => pathAllowed(href, grants) || (href === '/maintenance' && Boolean(user.maintenance_approver)), approvalsVisible, pathname)
    : null;
  if (workMenu) {
    sidebarSections.splice(0, sidebarSections.length, ...workMenu.map((group) => ({
      title: group.title,
      items: group.entries.map((entry) => ({ href: entry.href, label: entry.label, active: entry.active, Icon: WORK_ICONS[entry.label] || IconFileText })),
    })));
  }
  const sectionTabs = workMenu?.flatMap((group) => group.entries).find((entry) => entry.active)?.tabs || [];
  const allNavItems: NavItem[] = sidebarSections.flatMap((section) => section.items);
  const k8sNavActive = pathname === '/k8s' || pathname.startsWith('/k8s/');

  useEffect(() => {
    const next: Record<string, boolean> = {};
    for (const item of allNavItems) {
      if (item.children && itemIsActive(item)) next[item.href] = true;
    }
    const activeSection = sidebarSections.find((section) => section.items.some((item) => itemIsActive(item)));
    if (Object.keys(next).length === 0 && !activeSection) return;
    if (Object.keys(next).length) setOpenNavGroups((current) => ({ ...current, ...next }));
    if (activeSection) setOpenSections((current) => ({ ...current, [activeSection.title]: true }));
  }, [pathname]);

  // On a short window the open entry can be further down the menu, so bring it into view.
  useEffect(() => {
    const menu = menuRef.current;
    const open = menu?.querySelector('[aria-current="page"]');
    if (!menu || !open) return;
    const box = menu.getBoundingClientRect();
    const place = open.getBoundingClientRect();
    if (place.bottom > box.bottom) menu.scrollTop += place.bottom - box.bottom + 12;
    else if (place.top < box.top) menu.scrollTop -= box.top - place.top + 12;
  }, [pathname, Boolean(user), menuChoice]);

  useEffect(() => {
    if (!sessionReady || !user) return;
    const next = portalGrants(user);
    if (pathAllowed(pathname, next) || (user.maintenance_approver && (pathname === '/maintenance' || pathname.startsWith('/maintenance/')))) return;
    const dest = homeFor(next);
    if (pathname !== dest) {
      rememberAccessDenied(`${getPageTitle(pathname)}. ${accessRequirement(pathname)}`);
      void router.replace(dest);
    }
  }, [sessionReady, user, pathname, router]);

  const pageTitle = getPageTitle(pathname);
  const crumbProject = scopeProjects.find((item) => String(item.id) === scope.projectId);
  const crumbAsPath = (() => {
    if (router.isReady && router.asPath) return router.asPath;
    // Resolve [id] from query before asPath is ready so crumbs never flash "…".
    let resolved = pathname;
    const queryId = typeof router.query.id === 'string' ? router.query.id : '';
    if (queryId && resolved.includes('[id]')) resolved = resolved.replace('[id]', queryId);
    const queryOwner = typeof router.query.owner === 'string' ? router.query.owner : '';
    const queryRepo = typeof router.query.repo === 'string' ? router.query.repo : '';
    if (queryOwner && resolved.includes('[owner]')) resolved = resolved.replace('[owner]', queryOwner);
    if (queryRepo && resolved.includes('[repo]')) resolved = resolved.replace('[repo]', queryRepo);
    return resolved;
  })();
  const breadcrumbs = buildBreadcrumbs(pathname, crumbAsPath, PAGE_TITLES);
  const roleLabel = !user
    ? ''
    : grants.portalAccess
    ? 'Admin'
    : grants.manager
    ? 'DevOps manager'
    : grants.daily
    ? 'Operator'
    : 'Requester';
  // One chip label everywhere. Remembered accounts never show "Signing in" / "Confirming session".
  const statusLabel = user
    ? (isManager
      ? (!pendingCountKnown
        ? 'Checking approvals'
        : pendingCount > 0
          ? `${pendingCount} pending approvals`
          : 'No pending approvals')
      : (user.username || 'Active session'))
    : sessionError
      ? 'Session expired · Sign in'
      : sessionReady
        ? 'Sign in required'
        : 'Checking session…';
  const getSidebarBadge = (href: string): string | null => {
    if (href === '/incidents' && countsIncidents && openIncidents) return openIncidents > 99 ? '99+' : String(openIncidents);
    if ((href === '/approval-center' || href === '/service-desk' || href === '/tickets') && isManager && pendingCountKnown && pendingCount > 0) {
      return pendingCount > 99 ? '99+' : String(pendingCount);
    }
    return null;
  };

  const isNavActive = (href: string) => {
    const item = allNavItems.find((entry) => entry.href === href);
    if (item) return itemIsActive(item);
    return href === '/k8s' ? k8sNavActive : leafIsActive(href);
  };

  const showNavTooltip = (event: SyntheticEvent<HTMLElement>) => {
    const target = (event.target as HTMLElement | null)?.closest<HTMLElement>('[data-tooltip]');
    const text = target?.dataset.tooltip;
    if (!target || !text) {
      setNavTooltip(null);
      return;
    }
    const rect = target.getBoundingClientRect();
    setNavTooltip({ text, top: rect.top + rect.height / 2, left: rect.right + 10 });
  };

  const hideNavTooltip = () => setNavTooltip(null);

  const toggleDensity = () => {
    const value = compactRows ? 'comfortable' : 'compact';
    setCompactRows(!compactRows);
    document.documentElement.dataset.density = value;
    window.localStorage.setItem('opstrellis-density', value);
  };

  const scopedHref = (href: string) => {
    if (!href.startsWith('/') || href.startsWith('//')) return href;
    const [pathAndQuery, hash = ''] = href.split('#', 2);
    const [path, rawQuery = ''] = pathAndQuery.split('?', 2);
    const params = new URLSearchParams(rawQuery);
    if (scope.projectId && !params.has('project_id')) params.set('project_id', scope.projectId);
    if (scope.environment && !params.has('environment')) params.set('environment', scope.environment);
    const query = params.toString();
    return `${path}${query ? `?${query}` : ''}${hash ? `#${hash}` : ''}`;
  };

  const renderNavItem = (item: NavItem) => {
    const { href, label, Icon, children } = item;
    const onThisPage = item.active ?? leafIsActive(href);
    const groupActive = itemIsActive(item);
    // The waiting count sits on Approvals. Service desk carries it only when Approvals is not in the menu.
    const badge = approvalsVisible && (href === serviceDeskHref || (workMenu && href !== '/approval-center' && href !== '/incidents')) ? null : getSidebarBadge(href);
    const badgeWord = href === '/incidents' ? 'open' : 'waiting';
    const hasChildren = Boolean(children?.length) && !sidebarCollapsed;
    const groupOpen = openNavGroups[href] === undefined ? groupActive : Boolean(openNavGroups[href]);

    return (
      <div key={href} className="devops-sidebar-new__expandable">
        <div className="devops-sidebar-new__group-row">
          <Link
            href={scopedHref(href.startsWith('/cost') ? costHref(href, router.query) : href)}
            className={`devops-sidebar-new__link ${!hasChildren && onThisPage ? 'devops-sidebar-new__link--active' : groupActive ? 'devops-sidebar-new__link--current' : ''}`}
            onClick={() => {
              if (hasChildren) setOpenNavGroups((current) => ({ ...current, [href]: true }));
              setMobileMenuOpen(false);
            }}
            aria-current={!hasChildren && onThisPage ? 'page' : undefined}
            aria-label={sidebarCollapsed ? (newLook && badge ? `${label}, ${badge} ${badgeWord}` : label) : undefined}
            data-tooltip={sidebarCollapsed ? (newLook && badge ? `${label}: ${badge} ${badgeWord}` : label) : undefined}
          >
            <Icon className="devops-sidebar-new__icon" />
            {!sidebarCollapsed && <span className="devops-sidebar-new__label">{label}</span>}
            {!sidebarCollapsed && badge && <span className="devops-sidebar-new__badge">{badge}<span className="ig-sr-only"> {badgeWord}</span></span>}
          </Link>
          {hasChildren ? (
            <button
              type="button"
              className={`devops-sidebar-new__chevron ${groupOpen ? 'devops-sidebar-new__chevron--open' : ''}`}
              aria-label={groupOpen ? `Collapse ${label}` : `Expand ${label}`}
              aria-expanded={groupOpen}
              onClick={() => setOpenNavGroups((current) => ({ ...current, [href]: !groupOpen }))}
            >
              <IconChevronDown />
            </button>
          ) : null}
        </div>
        {hasChildren && groupOpen ? (
          <div className="devops-sidebar-new__sub">
            {children!.map((child) => (
              <Link
                key={child.href}
                href={scopedHref(child.href.startsWith('/cost') ? costHref(child.href, router.query) : child.href)}
                className={`devops-sidebar-new__sublink ${openChild(children!) === child.href ? 'devops-sidebar-new__sublink--active' : ''}`}
                onClick={() => setMobileMenuOpen(false)}
                aria-current={openChild(children!) === child.href ? 'page' : undefined}
              >
                {child.label}
              </Link>
            ))}
          </div>
        ) : null}
      </div>
    );
  };
  const mobileTabs: MobileTab[] = [
    { href: '/dashboard', label: 'Overview', Icon: IconWorkload },
    { href: '/service-desk', label: 'Service desk', Icon: IconFileText },
    { href: '/services', label: 'Service inventory', Icon: IconProjects },
    { href: '/k8s', label: 'Kubernetes', Icon: IconK8s },
  ].filter((tab) => !workMenu || tab.href !== '/service-desk').concat(workMenu ? [{ href: '/incidents', label: 'Incidents', Icon: IconAlertTriangle }] : []).map((tab) => ({ ...tab, href: scopedHref(tab.href), active: isNavActive(tab.href), badge: getSidebarBadge(tab.href) }));

  return (
    <div className="devops-layout devops-layout-sidebar">
      <a className="ig-skip-link" href="#main-content">
        Skip to content
      </a>
      <aside
        className={`devops-sidebar-new ${sidebarCollapsed ? 'devops-sidebar-new--collapsed' : ''} ${mobileMenuOpen ? 'devops-sidebar-new--mobile-open' : ''}`}
        onMouseOver={sidebarCollapsed ? showNavTooltip : undefined}
        onFocus={sidebarCollapsed ? showNavTooltip : undefined}
        onMouseLeave={hideNavTooltip}
        onBlur={hideNavTooltip}
      >
        <div className="devops-sidebar-new__header">
          <button
            type="button"
            className="devops-sidebar-new__hamburger"
            onClick={toggleSidebar}
            aria-label={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
            aria-expanded={!sidebarCollapsed}
            data-tooltip={sidebarCollapsed ? 'Expand sidebar' : undefined}
          >
            <IconMenu />
          </button>
          {!sidebarCollapsed && (
            <Link href={scopedHref('/dashboard')} className="devops-sidebar-new__brand">
              <img className="devops-sidebar-new__brand-mark" src="/brand/opstrellis-mark-dark.svg" alt="" aria-hidden width={28} height={28} />
              <span className="devops-sidebar-new__brand-word devops-sidebar-new__brand-word--primary">OpsTrellis</span>
            </Link>
          )}
        </div>
        <div className="devops-sidebar-new__body">
          <nav className="devops-sidebar-new__nav" aria-label="Primary" ref={menuRef}>
            {user
              ? sidebarSections.filter((section) => section.items.length > 0).map((section) => {
                  const active = section.items.some((item) => itemIsActive(item));
                  const defaultOpen = section.title === 'Daily' || section.title === 'Requests' || section.title === 'Portal Access' || Boolean(workMenu) || active;
                  // The menu grouped by work fits on the screen, so its groups have names and do not close.
                  const plainGroup = newLook && Boolean(workMenu);
                  const open = plainGroup || sidebarCollapsed || !section.title || (openSections[section.title] === undefined ? defaultOpen : openSections[section.title]);
                  return (
                    <div key={section.title}>
                      {plainGroup && section.title ? <p className={`devops-sidebar-new__section${sidebarCollapsed ? ' ig-sr-only' : ''}`}>{section.title}</p> : null}
                      {!plainGroup && !sidebarCollapsed && section.title ? (
                        <button
                          type="button"
                          className={`devops-sidebar-new__section${open ? ' is-open' : ''}`}
                          aria-expanded={open}
                          onClick={() => setOpenSections((current) => ({ ...current, [section.title]: !open }))}
                        >
                          <span>{section.title}</span>
                          <IconChevronDown />
                        </button>
                      ) : null}
                      {open ? section.items.map((item) => renderNavItem(item)) : null}
                    </div>
                  );
                })
              : null}
          </nav>
          {/* The new look has these three in the account menu at the top right only. */}
          {newLook ? null : <div className="devops-sidebar-new__footer">
            <Link
              href={scopedHref('/profile')}
              className={`devops-sidebar-new__link ${leafIsActive('/profile') ? 'devops-sidebar-new__link--active' : ''}`}
              onClick={() => setMobileMenuOpen(false)}
              aria-current={leafIsActive('/profile') ? 'page' : undefined}
              aria-label={sidebarCollapsed ? 'Settings' : undefined}
              data-tooltip={sidebarCollapsed ? 'Settings' : undefined}
            >
              <IconUser className="devops-sidebar-new__icon" />
              {!sidebarCollapsed && <span className="devops-sidebar-new__label">Settings</span>}
            </Link>
            <button
              type="button"
              className="devops-sidebar-new__link"
              onClick={() => {
                setNotifyOpen(false);
                setProfileOpen(false);
                setSupportMode('help');
                setSupportCostContext('');
                setSupportTab('docs');
                setSupportOpen(true);
                setMobileMenuOpen(false);
              }}
              aria-label={sidebarCollapsed ? 'Help & guides' : undefined}
              data-tooltip={sidebarCollapsed ? 'Help & guides' : undefined}
            >
              <IconHelpCircle className="devops-sidebar-new__icon" />
              {!sidebarCollapsed && <span className="devops-sidebar-new__label">Help & guides</span>}
            </button>
            <button
              type="button"
              className="devops-sidebar-new__link"
              onClick={handleLogout}
              aria-label={sidebarCollapsed ? 'Log out' : undefined}
              data-tooltip={sidebarCollapsed ? 'Log out' : undefined}
            >
              <IconLogout className="devops-sidebar-new__icon" />
              {!sidebarCollapsed && <span className="devops-sidebar-new__label">Log out</span>}
            </button>
          </div>}
        </div>
      </aside>

      {sidebarCollapsed && navTooltip ? (
        <div className="ot-nav-tooltip" role="tooltip" style={{ top: navTooltip.top, left: navTooltip.left }}>
          {navTooltip.text}
        </div>
      ) : null}

      {mobileMenuOpen && (
        <div className="devops-sidebar-new-overlay" onClick={() => setMobileMenuOpen(false)} aria-hidden />
      )}

      <div className="devops-main-wrapper-new">
        <header className="devops-navbar">
          <div className="devops-navbar__left">
            <button
              type="button"
              className="devops-navbar__menu-btn"
              onClick={() => setMobileMenuOpen((o) => !o)}
              aria-label={mobileMenuOpen ? 'Close navigation' : 'Open navigation'}
              aria-expanded={mobileMenuOpen}
            >
              <IconMenu />
            </button>
            <div className="devops-navbar__title-wrap">
              <span className="devops-navbar__kicker">OpsTrellis</span>
              {/* Shell context only — page content owns the single H1. */}
              <p className="devops-navbar__title">{pageTitle}</p>
            </div>
            <ScopeBar
              projects={scopeProjects}
              scope={scope}
              catalogEnvironments={catalogEnvironments}
              showFacts={isRecordDetailPath(pathname)}
              onChange={(partial) => void changeScope(partial)}
              onClear={() => void changeScope({ projectId: '', environment: '' })}
            />
            <span className={`devops-navbar__status-chip ${isManager && pendingCountKnown && pendingCount > 0 ? 'devops-navbar__status-chip--alert' : ''}`}>
              {statusLabel}
            </span>
          </div>
          <div className="devops-navbar__right">
            <SearchTrigger placeholder={newLook ? 'Search or jump to…' : 'Search tickets, services, infrastructure, people…'} />
            <div className="devops-navbar__actions">
              <div className="ig-new-menu" ref={newMenuRef}>
                <button
                  type="button"
                  className={`btn btn-sm ${newLook ? 'btn-secondary' : 'btn-primary'}`}
                  aria-haspopup="menu"
                  aria-expanded={newMenuOpen}
                  aria-label="Create new"
                  onClick={() => {
                    setNewMenuOpen((open) => !open);
                    setNotifyOpen(false);
                    setProfileOpen(false);
                  }}
                >
                  {newLook ? <><span className="ig-new-menu__plus" aria-hidden>+</span><span className="ig-new-menu__word"> New</span></> : '+ New'}
                </button>
                {newMenuOpen ? (
                  <div className="ig-new-menu__panel" role="menu" aria-label="Create new">
                    <Link href={scopedHref('/incidents/new')} role="menuitem" onClick={() => setNewMenuOpen(false)}>Raise incident</Link>
                    <Link href={scopedHref('/changes/new')} role="menuitem" onClick={() => setNewMenuOpen(false)}>New change</Link>
                    <Link href={scopedHref('/services/new')} role="menuitem" onClick={() => setNewMenuOpen(false)}>Add service</Link>
                    {[['/requests/new', 'New request'], ['/problems/new', 'Create problem']].filter(([href]) => pathAllowed(href, grants)).map(([href, label]) => (
                      <Link key={href} href={scopedHref(href)} role="menuitem" onClick={() => setNewMenuOpen(false)}>{label}</Link>
                    ))}
                  </div>
                ) : null}
              </div>
              <button
                type="button"
                className="btn btn-ghost btn-sm look-density"
                aria-pressed={compactRows}
                aria-label={compactRows ? 'Row density: compact. Switch to comfortable rows.' : 'Row density: comfortable. Switch to compact rows.'}
                title={compactRows ? 'Comfortable rows — more space between table rows' : 'Compact rows — tighter table spacing'}
                onClick={toggleDensity}
              >
                {compactRows ? 'Compact' : 'Comfortable'}
              </button>
              <ThemeToggle />
              <div className="devops-navbar__notify-wrap" ref={notifyRef}>
                <button
                  type="button"
                  className="devops-navbar__icon-btn"
                  onClick={() => {
                    setNotifyOpen((open) => !open);
                    setProfileOpen(false);
                    setSupportOpen(false);
                  }}
                  ref={notifyButtonRef}
                  title={inboxUnread > 0 ? `${inboxUnread} unread notifications` : 'Notifications'}
                  aria-label={inboxUnread > 0 ? `Notifications, ${inboxUnread} unread` : isManager && pendingCount > 0 ? `Notifications, ${pendingCount} waiting` : 'Notifications'}
                  aria-expanded={notifyOpen}
                  aria-haspopup="dialog"
                  aria-controls="devops-notify-panel"
                >
                  <IconBell />
                  {(inboxUnread > 0 || (isManager && pendingCountKnown && pendingCount > 0)) ? <span className="devops-navbar__badge devops-navbar__badge--dot" aria-hidden /> : null}
                </button>

                {notifyOpen && (
                  <div className="devops-navbar__notify-panel" id="devops-notify-panel" role="dialog" aria-label="Notifications">
                    <div className="devops-navbar__notify-header">
                      <h3 className="devops-navbar__notify-title">Notifications</h3>
                      <div className="devops-navbar__notify-header-actions">
                        {inboxUnread > 0 ? (
                          <button type="button" className="devops-navbar__notify-close" onClick={() => markInboxRead()}>
                            Mark all read
                          </button>
                        ) : null}
                        <button type="button" className="devops-navbar__notify-close" onClick={() => setNotifyOpen(false)} aria-label="Close">
                          Close
                        </button>
                      </div>
                    </div>
                    <div className="devops-navbar__notify-summary">
                      <strong>{inboxLoading ? '…' : inboxUnread > 99 ? '99+' : inboxUnread}</strong>
                      <span>
                        {inboxLoading
                          ? 'Loading notifications for this account.'
                          : inboxUnread > 0
                            ? 'Unread items stay here until opened, including older ones that were not opened yet.'
                            : 'No unread notifications. Older items remain in the list below.'}
                      </span>
                    </div>
                    <div className="devops-navbar__notify-list">
                      <h4 className="devops-navbar__notify-heading">Your account</h4>
                      {inboxLoading ? (
                        <p className="devops-navbar__notify-empty" role="status">Loading notifications…</p>
                      ) : inboxItems.length === 0 ? (
                        <p className="devops-navbar__notify-empty">No notifications are stored for this account.</p>
                      ) : (
                        inboxItems.map((item) => {
                          const href = notifyItemHref(item);
                          const unread = !item.read_at;
                          const body = (
                            <>
                              <strong>{notifyKindLabel(item.kind)}</strong>
                              <span>{item.message}</span>
                              <small>
                                {unread ? 'Unread' : 'Read'}
                                {item.project_name ? ` · ${item.project_name}` : ''}
                                {item.created_at ? ` · ${formatTime(item.created_at)}` : ''}
                              </small>
                            </>
                          );
                          if (href) {
                            return (
                              <Link
                                key={item.id}
                                href={href}
                                className={`devops-navbar__notify-ticket ${unread ? 'is-unread' : 'is-read'}`}
                                onClick={() => {
                                  markInboxRead([item.id]);
                                  setNotifyOpen(false);
                                }}
                              >
                                {body}
                              </Link>
                            );
                          }
                          return (
                            <button
                              key={item.id}
                              type="button"
                              className={`devops-navbar__notify-ticket ${unread ? 'is-unread' : 'is-read'}`}
                              onClick={() => markInboxRead([item.id])}
                            >
                              {body}
                            </button>
                          );
                        })
                      )}
                      {isManager ? (
                        <>
                          <h4 className="devops-navbar__notify-heading">Action required</h4>
                          {pendingApprovalsLoading ? (
                            <p className="devops-navbar__notify-empty" role="status">Loading approvals…</p>
                          ) : pendingApprovals.length === 0 ? (
                            <p className="devops-navbar__notify-empty">No pending approval tickets.</p>
                          ) : (
                            groupNotify(pendingApprovals, (request) => request.service || request.project_name || 'Unassigned').map((group) => (
                              <div key={group.key} className="devops-navbar__notify-group">
                                <p className="devops-navbar__notify-group-label">{group.key} · {group.items.length} waiting</p>
                                {group.items.map((request) => (
                                  <Link
                                    key={request.id}
                                    href={`/tickets?id=${request.id}`}
                                    className={`devops-navbar__notify-ticket ${seenNotifyIds.includes(String(request.id)) ? 'is-read' : 'is-unread'}`}
                                    onClick={() => {
                                      setSeenNotifyIds((current) => {
                                        if (current.includes(String(request.id))) return current;
                                        const next = [...current, String(request.id)];
                                        window.localStorage.setItem('opstrellis-notify-read', next.join(','));
                                        return next;
                                      });
                                      setNotifyOpen(false);
                                    }}
                                  >
                                    <strong>Ticket #{request.id} · {request.service || 'Service unknown'}</strong>
                                    {request.project_name ? (
                                      <span>
                                        {request.project_name}
                                        {request.project_code ? ` (${request.project_code})` : ''}
                                      </span>
                                    ) : null}
                                    <span>{request.team || 'Team'} / {request.cloud || 'Cloud'} / {request.service || 'Service'}</span>
                                    <small>Waiting for approval · {formatTime(request.created_at)} · Open the ticket to approve or reject it.</small>
                                  </Link>
                                ))}
                              </div>
                            ))
                          )}
                          <h4 className="devops-navbar__notify-heading">Updates</h4>
                          {(() => {
                            const updates = notifyItems.filter((item) => item.actionable === false);
                            if (!updates.length) {
                              return <p className="devops-navbar__notify-empty">No informational updates in this window.</p>;
                            }
                            return groupNotify(updates, (item) => item.group || item.project_name || 'Updates').map((group) => (
                              <div key={group.key} className="devops-navbar__notify-group">
                                <p className="devops-navbar__notify-group-label">{group.key} · {group.items.length}</p>
                                {group.items.map((item) => (
                                  <div key={item.id} className="devops-navbar__notify-ticket is-read">
                                    <strong>{item.title}</strong>
                                    <span>{item.message}</span>
                                    <small>Informational · {formatTime(item.created_at)} · Routed with signal settings, not emailed from this list.</small>
                                  </div>
                                ))}
                              </div>
                            ));
                          })()}
                        </>
                      ) : null}
                    </div>
                    <div className="devops-navbar__notify-links">
                      <Link href={scopedHref('/tickets')} className="devops-navbar__notify-link" onClick={() => setNotifyOpen(false)}>
                        Open requests
                      </Link>
                      <Link href={scopedHref('/profile/notifications')} className="devops-navbar__notify-link" onClick={() => setNotifyOpen(false)}>
                        Signal routing
                      </Link>
                      {isManager ? (
                        <Link href="/notification-settings" className="devops-navbar__notify-link" onClick={() => setNotifyOpen(false)}>
                          Notification settings
                        </Link>
                      ) : null}
                    </div>
                  </div>
                )}
              </div>
            </div>
            <div className="devops-navbar__profile-wrap" ref={profileRef}>
              <button
                type="button"
                ref={profileButtonRef}
                className="devops-navbar__profile-btn"
                onClick={() => {
                  setProfileOpen((open) => !open);
                  setNotifyOpen(false);
                  setSupportOpen(false);
                }}
                aria-haspopup="menu"
                aria-expanded={profileOpen}
                aria-controls="devops-profile-menu"
                aria-busy={!user && !sessionReady ? true : undefined}
              >
                <span className="ig-sr-only">
                  {user
                    ? `${user.username || 'Signed in'}${roleLabel ? ` ${roleLabel}` : ''}, account menu`
                    : sessionError
                      ? 'Account menu, session expired'
                      : sessionReady
                        ? 'Account menu, sign in required'
                        : 'Account menu, checking session'}
                </span>
                <span className="devops-navbar__avatar" aria-hidden="true">{user ? profileInitials : ''}</span>
                <span className="devops-navbar__profile-copy" aria-hidden="true">
                  <span className="devops-navbar__profile-label">
                    {user ? user.username || 'Signed in' : <span className="ot-skeleton ot-skeleton--text" />}
                  </span>
                  {roleLabel ? <span className="devops-navbar__role">{roleLabel}</span> : null}
                </span>
                <svg className="devops-navbar__profile-caret" viewBox="0 0 24 24" aria-hidden="true">
                  <path d="m6 9 6 6 6-6" />
                </svg>
              </button>
              {profileOpen ? (
                <div className="devops-navbar__profile-menu" id="devops-profile-menu" role="menu" aria-label="Account" ref={profileMenuRef}>
                  <div className="devops-navbar__profile-head" role="presentation">
                    <strong>{user ? user.username || 'Signed in' : (sessionError || sessionReady ? 'Session expired' : 'Checking session…')}</strong>
                    <span>{roleLabel || (user ? 'Role loading' : 'Session')}</span>
                  </div>
                  <Link href={scopedHref('/profile')} role="menuitem" className="devops-navbar__profile-item" onClick={() => setProfileOpen(false)}>
                    Profile settings
                  </Link>
                  {newLook ? (
                    <>
                      <button type="button" role="menuitemcheckbox" aria-checked={compactRows} className="devops-navbar__profile-item" onClick={toggleDensity}>
                        Compact rows: {compactRows ? 'on' : 'off'}
                      </button>
                      <button type="button" role="menuitem" className="devops-navbar__profile-item look-theme" onClick={() => toggleTheme()}>
                        Change light or dark
                      </button>
                    </>
                  ) : null}
                  <button
                    type="button"
                    role="menuitem"
                    className="devops-navbar__profile-item"
                    onClick={() => {
                      setProfileOpen(false);
                      setSupportMode('help');
                      setSupportCostContext('');
                      setSupportOpen(true);
                    }}
                  >
                    {newLook ? 'Help & guides' : 'Help and support'}
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    className="devops-navbar__profile-item devops-navbar__profile-item--danger"
                    onClick={() => {
                      setProfileOpen(false);
                      handleLogout();
                    }}
                  >
                    Log out
                  </button>
                </div>
              ) : null}
            </div>
          </div>
        </header>
        {(accessNotice || submission) ? (
          <div className="ops-banner-stack">
            {accessNotice ? (
              <div className="alert sd-alert" role="status">
                <span>{accessNotice} It is not available for this account. You were returned here. Ask an administrator if you need that page.</span>
                <button type="button" className="btn btn-secondary btn-sm" onClick={() => setAccessNotice('')}>Dismiss</button>
              </div>
            ) : null}
            {submission ? (
              <div className="alert alert-success sd-alert" role="status">
                <span>{submission.kind} {submission.id} is {submission.status}. {submission.next}</span>
                {submission.href ? <Link href={submission.href}>Open {submission.kind} {submission.id}</Link> : null}
                <button type="button" className="btn btn-secondary btn-sm" onClick={() => setSubmission(null)}>Dismiss</button>
              </div>
            ) : null}
          </div>
        ) : null}
        <div className="ops-crumb">
          <div className="ops-crumb__left">
            <nav aria-label="Breadcrumb">
              <ol className="ops-crumb__list">
                {breadcrumbs.map((crumb, index) => (
                  <li key={`${crumb.label}-${index}`}>
                    {crumb.href ? (
                      <Link href={scopedHref(crumb.href)}>{crumb.label}</Link>
                    ) : (
                      <span aria-current={index === breadcrumbs.length - 1 ? 'page' : undefined}>{crumb.label}</span>
                    )}
                  </li>
                ))}
              </ol>
            </nav>
            <span className="ops-crumb__context">
              {crumbProject
                ? `${typeof crumbProject.name === 'string' ? crumbProject.name : 'Project'} · ${typeof crumbProject.team === 'string' && crumbProject.team ? crumbProject.team : 'Team unknown'} · ${String(typeof crumbProject.cloud === 'string' && crumbProject.cloud ? crumbProject.cloud : 'cloud unknown').toUpperCase()}`
                : scope.projectId
                  ? `Project ${scope.projectId}`
                  : 'All projects'}
              {scope.environment ? ` · ${scope.environment}` : ''}
            </span>
          </div>
          {openRecord ? (
            <button
              type="button"
              className="ops-crumb__ask"
              onClick={() => {
                setSupportMode('help');
                setSupportCostContext('');
                setSupportTab('chat');
                setSupportOpen(true);
              }}
            >
              Ask about this {openRecord.kind}
            </button>
          ) : null}
          <ScopeChips
            projectName={typeof crumbProject?.name === 'string' ? crumbProject.name : undefined}
            onClearProject={() => void changeScope({ projectId: '' })}
            onClearEnvironment={() => void changeScope({ environment: '' })}
          />
        </div>
        <main id="main-content" tabIndex={-1} className="devops-main-new ig-page">
          {sessionError ? (
            <LoadState
              sessionExpired={!user && /session expired/i.test(sessionError)}
              failure={!user && /session expired/i.test(sessionError) ? null : { label: 'session', message: sessionError }}
              onRetry={() => window.location.reload()}
            />
          ) : null}
          {sectionTabs.length > 1 ? (
            <TabLinks items={sectionTabs.map((item) => ({ ...item, href: scopedHref(item.href) }))} current={scopedHref(tabFor(sectionTabs, pathname))} label="Pages in this section" className="section-tabs" />
          ) : null}
          <PortalErrorBoundary>{children}</PortalErrorBoundary>
        </main>
      </div>
      <MobileTabBar
        tabs={mobileTabs}
        onMore={() => setMobileMenuOpen((open) => !open)}
        moreOpen={mobileMenuOpen}
        MoreIcon={IconMenu}
      />
      <ShortcutSheet open={shortcutSheetOpen} onClose={() => setShortcutSheetOpen(false)} />
      <CommandPalette
        apiUrl={apiUrl}
        token={typeof window === 'undefined' ? null : localStorage.getItem(DEVOPS_TOKEN_KEY)}
        scope={scope}
        commands={[
          { id: 'raise-incident', label: 'Create incident', href: '/incidents/new', hint: 'Action' },
          { id: 'create-change', label: 'Create change request', href: '/changes/new', hint: 'Action' },
          { id: 'ack-incidents', label: 'Ack incidents…', href: '/incidents?mine=1', hint: 'Open your open incidents' },
          { id: 'approve-changes', label: 'Approve changes…', href: '/changes?mine=1&awaiting=1', hint: 'Changes awaiting approval' },
          {
            id: 'switch-scope',
            label: 'Switch project / environment',
            hint: 'Focus the workspace scope controls',
            onSelect: () => {
              const el = document.querySelector<HTMLElement>('.ig-scope-bar select, .ig-scope-bar__field select, [data-scope-project]');
              el?.focus();
            },
          },
          { id: 'getting-started', label: 'Getting started', href: '/getting-started', hint: 'Platform setup wizard' },
          { id: 'home', label: 'Overview', href: '/dashboard', hint: 'Home' },
          { id: 'requests', label: 'Requests', href: '/tickets', hint: 'Service desk tickets' },
          { id: 'approval-queue', label: 'Approvals', href: '/approval-center', hint: 'Waiting for a decision' },
          { id: 'promotion-history', label: 'Promotion history', href: '/gate-approvals', hint: 'Past promotion decisions' },
          { id: 'promotion-rules', label: 'Promotion rules', href: '/gate-policies', hint: 'What a promotion must pass' },
          { id: 'approval-timing', label: 'Approval timing', href: '/approval-sla', hint: 'How long approvals take' },
          { id: 'changes', label: 'Changes', href: '/changes', hint: 'Change requests' },
          { id: 'deployments', label: 'Releases', href: '/promotions', hint: 'Promotions and deployments' },
          { id: 'k8s', label: 'Kubernetes', href: '/k8s', hint: 'Clusters and workloads' },
          { id: 'gitops', label: 'GitOps', href: '/gitops-projects', hint: 'Git-backed projects' },
          { id: 'gitops-control', label: 'GitOps control', href: '/gitops-control', hint: 'Sync and drift' },
          { id: 'projects', label: 'Projects', href: '/projects', hint: 'Project catalog' },
          { id: 'change-calendar', label: 'Change calendar', href: '/change-calendar', hint: 'Scheduled changes' },
          { id: 'release-notes', label: 'Release notes', href: '/release-notes', hint: 'What shipped' },
          { id: 'cost', label: 'Cost overview', href: '/cost', hint: 'Operating bill and request estimates' },
          { id: 'integration-health', label: 'Integration health', href: '/integrations', hint: 'Connector health and recovery' },
          { id: 'services', label: 'Service inventory', href: '/services', hint: 'Production services, observability, and findings' },
          { id: 'slos', label: 'SLOs', href: '/slos', hint: 'Error and latency budgets' },
          { id: 'alert-suggestions', label: 'Alert suggestions', href: '/alert-suggestions', hint: 'Quieter alert rules, with the evidence' },
          { id: 'add-service', label: 'Add service', href: '/services/new', hint: 'Register a service' },
          { id: 'operator-activity', label: 'Operator activity', href: '/activity', hint: 'Recent operator actions' },
          { id: 'incidents', label: 'Incidents', href: '/incidents', hint: 'Open incidents' },
          { id: 'incident-notes', label: 'Incident reviews', href: '/incident-workspace', hint: 'Reviews and improvement actions' },
          { id: 'problems', label: 'Problems', href: '/problems', hint: 'Problem records' },
          { id: 'create-problem', label: 'Create problem', href: '/problems/new', hint: 'Open a problem' },
          { id: 'knowledge', label: 'Knowledge', href: '/knowledge', hint: 'Articles' },
          { id: 'delivery', label: 'Repositories', href: '/deploy-intelligence', hint: 'Delivery, pull requests, pipelines' },
          { id: 'pipelines', label: 'Pipelines', href: '/pipelines', hint: 'CI runs posted onto changes' },
        ]
          .filter((command) => !user || !command.href || pathAllowed(command.href, grants))
          .map((command) => command.href ? { ...command, href: scopedHref(command.href) } : command)}
      />
      <SupportHub
        open={supportOpen}
        initialTab={supportTab}
        onClose={() => setSupportOpen(false)}
        portalName="OpsTrellis"
        currentPath={pathname}
        currentTitle={pageTitle}
        articles={supportArticles}
        quickPrompts={supportQuickPromptsFor(pathname, openRecord?.kind)}
        record={supportMode === 'cost' ? null : openRecord}
        seedQuestion={supportSeed}
        onSeedConsumed={() => setSupportSeed('')}
        analysisMode={supportMode === 'cost'}
        analysisContext={supportCostContext}
        apiUrl={apiUrl}
        token={typeof window === 'undefined' ? null : localStorage.getItem(DEVOPS_TOKEN_KEY)}
        externalDocsHref={process.env.NEXT_PUBLIC_DOCS_URL || ''}
        escalationActions={[
          ...(supportEmailReady
            ? [{
                label: 'Email platform support',
                externalHref: `mailto:${supportEmail}?subject=${encodeURIComponent(`OpsTrellis support: ${pageTitle}`)}`,
              }]
            : []),
          { label: 'Open incidents', href: '/incidents' },
        ]}
      />
    </div>
  );
}
