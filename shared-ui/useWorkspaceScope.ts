import { useCallback, useEffect, useLayoutEffect, useState } from 'react';

export const WORKSPACE_SCOPE_KEY = 'opstrellis-workspace-scope';
export const WORKSPACE_SCOPE_EVENT = 'opstrellis-scope';

export type WorkspaceScope = {
  projectId: string;
  environment: string;
};

const EMPTY_SCOPE: WorkspaceScope = { projectId: '', environment: '' };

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
    const raw = localStorage.getItem(WORKSPACE_SCOPE_KEY);
    if (!raw) return EMPTY_SCOPE;
    const data = asRecord(JSON.parse(raw));
    return {
      projectId: typeof data.projectId === 'string' ? data.projectId : '',
      environment: typeof data.environment === 'string' ? data.environment : '',
    };
  } catch {
    return EMPTY_SCOPE;
  }
}

export function writeWorkspaceScope(scope: WorkspaceScope) {
  if (typeof window === 'undefined') return;
  localStorage.setItem(WORKSPACE_SCOPE_KEY, JSON.stringify(scope));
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

export function useWorkspaceScope() {
  // Seed from the URL on the first client render so shared links never flash "All projects".
  // Note: SSR still starts EMPTY; useLayoutEffect below applies the URL before paint.
  const [scope, setScope] = useState<WorkspaceScope>(() => (
    typeof window !== 'undefined' ? resolveActiveScope() : EMPTY_SCOPE
  ));

  useLayoutEffect(() => {
    // Apply shareable ?project_id=&environment= before the browser paints the shell.
    const active = resolveActiveScope();
    writeWorkspaceScope(active);
    setScope(active);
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
    // Preserve any URL keys that are already active when a partial update omits them.
    const baseline = resolveActiveScope(readWorkspaceScope());
    const next = { ...baseline, ...partial };
    writeWorkspaceScope(next);
    setScope(next);
    return next;
  }, []);

  return { scope, updateScope };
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
