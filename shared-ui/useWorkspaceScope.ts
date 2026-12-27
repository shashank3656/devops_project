import {
  createContext,
  createElement,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';
import { parseScope, scopeCookie, scopeFromCookies, WORKSPACE_SCOPE_KEY } from './scopeCookie';
import useHydrated from './useHydrated';

export { WORKSPACE_SCOPE_KEY };
export const WORKSPACE_SCOPE_EVENT = 'opstrellis-scope';

export type WorkspaceScope = {
  projectId: string;
  environment: string;
};

const EMPTY_SCOPE: WorkspaceScope = { projectId: '', environment: '' };

type WorkspaceScopeContextValue = {
  scope: WorkspaceScope;
  updateScope: (partial: Partial<WorkspaceScope>) => WorkspaceScope;
};

const WorkspaceScopeContext = createContext<WorkspaceScopeContextValue | null>(null);

function asRecord(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : {};
}

function asQueryValue(raw: string | string[] | undefined): string | undefined {
  if (Array.isArray(raw)) return typeof raw[0] === 'string' ? raw[0] : raw[0] != null ? String(raw[0]) : undefined;
  if (typeof raw === 'string') return raw;
  if (raw == null) return undefined;
  return String(raw);
}

export function readWorkspaceScope(): WorkspaceScope {
  if (typeof window === 'undefined') return EMPTY_SCOPE;
  try {
    return parseScope(localStorage.getItem(WORKSPACE_SCOPE_KEY));
  } catch {
    return EMPTY_SCOPE;
  }
}

/** The scope the server draws a page in. As in the browser, the address wins over the remembered scope. */
export function serverScope(
  cookieHeader: string | undefined,
  query: Record<string, string | string[] | undefined>,
): WorkspaceScope {
  return { ...scopeFromCookies(cookieHeader), ...queryToScope(query) };
}

export function writeWorkspaceScope(scope: WorkspaceScope) {
  if (typeof window === 'undefined') return;
  localStorage.setItem(WORKSPACE_SCOPE_KEY, JSON.stringify(scope));
  document.cookie = scopeCookie(scope, window.location.protocol === 'https:');
  window.dispatchEvent(new CustomEvent(WORKSPACE_SCOPE_EVENT, { detail: scope }));
}

export function clearWorkspaceScope(): WorkspaceScope {
  writeWorkspaceScope(EMPTY_SCOPE);
  return EMPTY_SCOPE;
}

/** Read shareable scope from the current browser URL. Null when the URL sets neither key. */
export function readScopeFromLocation(): Partial<WorkspaceScope> | null {
  if (typeof window === 'undefined') return null;
  const params = new URLSearchParams(window.location.search);
  const hasProject = params.has('project_id');
  const hasEnvironment = params.has('environment');
  if (!hasProject && !hasEnvironment) return null;
  const next: Partial<WorkspaceScope> = {};
  if (hasProject) next.projectId = (params.get('project_id') || '').trim();
  if (hasEnvironment) next.environment = (params.get('environment') || '').trim();
  return next;
}

/**
 * Active scope for this page load: URL wins over localStorage for any key the URL sets.
 * Shared links like `/dashboard?project_id=12&environment=prod` must open in that scope.
 */
export function resolveActiveScope(stored: WorkspaceScope = readWorkspaceScope()): WorkspaceScope {
  const fromUrl = readScopeFromLocation();
  if (!fromUrl) return stored;
  return {
    projectId: fromUrl.projectId !== undefined ? fromUrl.projectId : stored.projectId,
    environment: fromUrl.environment !== undefined ? fromUrl.environment : stored.environment,
  };
}

export function mergeScopeQuery(
  query: Record<string, string | string[] | undefined>,
  scope: WorkspaceScope,
): Record<string, string | string[] | undefined> {
  const next: Record<string, string | string[] | undefined> = { ...query };
  if (scope.projectId) next.project_id = scope.projectId;
  else delete next.project_id;
  if (scope.environment) next.environment = scope.environment;
  else delete next.environment;
  return next;
}

export function queryString(query: Record<string, string | string[] | undefined> | undefined, key: string): string {
  const raw = query?.[key];
  if (Array.isArray(raw)) return typeof raw[0] === 'string' ? raw[0] : '';
  return typeof raw === 'string' ? raw : '';
}

export function defaultEnvironmentForProject(projects: ScopeProject[], projectId: string, current?: string): string {
  if (!projectId) return '';
  const project = projects.find((item) => String(item.id) === String(projectId));
  const environments = (project?.environments || []).map((item) => String(item || '').trim()).filter(Boolean);
  if (current && environments.includes(current)) return current;
  return environments[0] || current || '';
}

function useWorkspaceScopeState(ssrScope?: WorkspaceScope | null): WorkspaceScopeContextValue {
  // The first render must match the server's, so it uses the server's scope and never reads browser storage.
  // The effect below then applies the remembered scope before the browser paints. The two differ only when
  // the cookie is missing or old, such as the first visit after it was introduced.
  const [scope, setScope] = useState<WorkspaceScope>(ssrScope || EMPTY_SCOPE);

  useLayoutEffect(() => {
    const active = resolveActiveScope();
    writeWorkspaceScope(active);
    setScope((current) => (
      current.projectId === active.projectId && current.environment === active.environment ? current : active
    ));
  }, []);

  useEffect(() => {
    const syncFromUrl = () => {
      const active = resolveActiveScope();
      writeWorkspaceScope(active);
      setScope(active);
    };
    const refresh = () => setScope(readWorkspaceScope());
    window.addEventListener('storage', refresh);
    window.addEventListener(WORKSPACE_SCOPE_EVENT, refresh);
    window.addEventListener('popstate', syncFromUrl);
    return () => {
      window.removeEventListener('storage', refresh);
      window.removeEventListener(WORKSPACE_SCOPE_EVENT, refresh);
      window.removeEventListener('popstate', syncFromUrl);
    };
  }, []);

  const updateScope = useCallback((partial: Partial<WorkspaceScope>) => {
    const baseline = resolveActiveScope(readWorkspaceScope());
    const next = { ...baseline, ...partial };
    writeWorkspaceScope(next);
    setScope(next);
    return next;
  }, []);

  return useMemo(() => ({ scope, updateScope }), [scope, updateScope]);
}

/** One shared scope for the whole portal so SSR query params and the top bar stay in sync. */
export function WorkspaceScopeProvider({
  children,
  ssrScope = null,
}: {
  children: ReactNode;
  ssrScope?: WorkspaceScope | null;
}) {
  const value = useWorkspaceScopeState(ssrScope);
  return createElement(WorkspaceScopeContext.Provider, { value }, children);
}

export function useWorkspaceScope() {
  const ctx = useContext(WorkspaceScopeContext);
  if (!ctx) {
    throw new Error('useWorkspaceScope requires WorkspaceScopeProvider');
  }
  return ctx;
}

/** The scope for the page frame: empty until hydration, then the active scope. */
export function useShownScope(): WorkspaceScope {
  const { scope } = useWorkspaceScope();
  return useHydrated() ? scope : EMPTY_SCOPE;
}

export type ScopeProject = {
  id: number | string;
  name: string;
  code?: string;
  environments?: string[];
  team?: string;
  cloud?: string;
};

export function scopeToQuery(scope: WorkspaceScope): Record<string, string> {
  const query: Record<string, string> = {};
  if (scope.projectId) query.project_id = scope.projectId;
  if (scope.environment) query.environment = scope.environment;
  return query;
}

export function queryToScope(query: Record<string, string | string[] | undefined>): Partial<WorkspaceScope> {
  const next: Partial<WorkspaceScope> = {};
  if (Object.prototype.hasOwnProperty.call(query, 'project_id')) {
    next.projectId = (asQueryValue(query.project_id) || '').trim();
  }
  if (Object.prototype.hasOwnProperty.call(query, 'environment')) {
    next.environment = (asQueryValue(query.environment) || '').trim();
  }
  return next;
}

export function normalizeScopeProjects(value: unknown): ScopeProject[] {
  if (!Array.isArray(value)) return [];
  const projects: ScopeProject[] = [];
  for (const item of value) {
    const row = asRecord(item);
    const rawId = row.id ?? row.project_id;
    if (typeof rawId !== 'number' && typeof rawId !== 'string') continue;
    const clouds = Array.isArray(row.clouds)
      ? row.clouds.filter((entry): entry is string => typeof entry === 'string' && Boolean(entry))
      : [];
    projects.push({
      id: rawId,
      name: typeof row.name === 'string' ? row.name : typeof row.project_name === 'string' ? row.project_name : `Project ${rawId}`,
      code: typeof row.code === 'string' ? row.code : typeof row.project_code === 'string' ? row.project_code : '',
      environments: Array.isArray(row.environments)
        ? row.environments.filter((entry): entry is string => typeof entry === 'string' && Boolean(entry))
        : [],
      team: typeof row.owner_team === 'string' ? row.owner_team : typeof row.team === 'string' ? row.team : '',
      cloud: clouds.join(', ') || (typeof row.cloud === 'string' ? row.cloud : ''),
    });
  }
  return projects;
}
