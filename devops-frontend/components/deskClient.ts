import { navigateTo } from '../lib/navigate';

export function actorId(): number {
  if (typeof window === 'undefined') return 0;
  try {
    const raw = localStorage.getItem('devops_user');
    const id = raw ? Number((JSON.parse(raw) as { id?: number }).id) : 0;
    return Number.isInteger(id) && id > 0 ? id : 0;
  } catch {
    return 0;
  }
}

export function sessionRole(): 'viewer' | 'operator' {
  if (typeof window === 'undefined') return 'operator';
  try {
    const raw = localStorage.getItem('devops_user');
    const user = raw ? (JSON.parse(raw) as { user_type?: string; role?: string }) : {};
    const role = String(user.user_type || user.role || '').toLowerCase();
    return role === 'viewer' ? 'viewer' : 'operator';
  } catch {
    return 'operator';
  }
}

export async function deskCall(apiUrl: string, path: string, method: 'GET' | 'POST', body?: unknown): Promise<{ status: number; body: unknown }> {
  const token = localStorage.getItem('devops_token');
  if (!token) {
    navigateTo('/login');
    return { status: 401, body: null };
  }
  const response = await fetch(`${apiUrl}${path}`, {
    method,
    headers: {
      Authorization: `Bearer ${token}`,
      ...(method === 'POST' ? { 'Content-Type': 'application/json' } : {}),
    },
    body: method === 'POST' ? JSON.stringify(body ?? {}) : undefined,
  });
  const payload = await response.json().catch(() => null);
  if (response.status === 401) navigateTo('/login');
  return { status: response.status, body: payload };
}
