import { navigateTo } from './navigate';
import { rememberReturn } from './returnPath';

const NOTICE_KEY = 'opstrellis-auth-notice';
const ACCESS_KEY = 'opstrellis-access-notice';

/** Clears the portal session, remembers the current page, and opens login with an expiry notice. */
export function expireSession(returnTo?: string) {
  if (typeof window === 'undefined') return;
  const path = returnTo || `${window.location.pathname}${window.location.search}`;
  rememberReturn(path);
  sessionStorage.setItem(NOTICE_KEY, 'expired');
  const recoverable = ['opstrellis-form-dirty', 'opstrellis-request-draft', 'opstrellis-incident-draft', 'opstrellis-change-idempotency'].some(
    (key) => sessionStorage.getItem(key),
  );
  if (recoverable) sessionStorage.setItem('opstrellis-auth-draft', '1');
  localStorage.removeItem('devops_token');
  localStorage.removeItem('devops_user');
  navigateTo('/login');
}

/**
 * Only 401 ends a session. A 403 means signed in but not allowed: show the server's reason and stay on the page.
 * Soft `/login` redirects leave a stale token/user and bounce back into Loading shells.
 */
export function expireIfUnauthorized(status: number, returnTo?: string): boolean {
  if (status !== 401) return false;
  expireSession(returnTo);
  return true;
}

export function readAuthNotice(): 'expired' | '' {
  if (typeof window === 'undefined') return '';
  const value = sessionStorage.getItem(NOTICE_KEY) === 'expired' ? 'expired' : '';
  sessionStorage.removeItem(NOTICE_KEY);
  return value;
}

/** Reads the expiry notice without removing it, so a development remount can still show it. */
export function peekAuthNotice(): 'expired' | '' {
  if (typeof window === 'undefined') return '';
  return sessionStorage.getItem(NOTICE_KEY) === 'expired' ? 'expired' : '';
}

export function clearAuthNotice() {
  if (typeof window === 'undefined') return;
  sessionStorage.removeItem(NOTICE_KEY);
}

export function rememberAccessDenied(page: string) {
  if (typeof window === 'undefined' || !page.trim()) return;
  sessionStorage.setItem(ACCESS_KEY, page.trim());
}

export function readAccessDenied(): string {
  if (typeof window === 'undefined') return '';
  const value = sessionStorage.getItem(ACCESS_KEY) || '';
  sessionStorage.removeItem(ACCESS_KEY);
  return value;
}
