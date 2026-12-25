import type { WorkspaceScope } from './useWorkspaceScope';

/** One name for the remembered scope, in browser storage and in the cookie that mirrors it. */
export const WORKSPACE_SCOPE_KEY = 'opstrellis-workspace-scope';

const YEAR_SECONDS = 31_536_000;

export function parseScope(raw: string | null | undefined): WorkspaceScope {
  let data: Record<string, unknown> = {};
  try {
    const value: unknown = JSON.parse(raw || '{}');
    if (value && typeof value === 'object') data = value as Record<string, unknown>;
  } catch {
    // Damaged text counts as nothing remembered.
  }
  return {
    projectId: typeof data.projectId === 'string' ? data.projectId : '',
    environment: typeof data.environment === 'string' ? data.environment : '',
  };
}

/** The remembered scope as a cookie, so the server can draw the page in the same scope as the browser. */
export function scopeCookie(scope: WorkspaceScope, secure: boolean): string {
  const value = encodeURIComponent(JSON.stringify(scope));
  return `${WORKSPACE_SCOPE_KEY}=${value}; Path=/; Max-Age=${YEAR_SECONDS}; SameSite=Lax${secure ? '; Secure' : ''}`;
}

export function scopeFromCookies(header: string | undefined): WorkspaceScope {
  const prefix = `${WORKSPACE_SCOPE_KEY}=`;
  const cookie = (header || '').split(';').map((part) => part.trim()).find((part) => part.startsWith(prefix));
  try {
    return parseScope(decodeURIComponent(cookie?.slice(prefix.length) || ''));
  } catch {
    return parseScope('');
  }
}
