const VERIFIER_KEY = 'opstrellis-sso-verifier';

function hex(bytes: Uint8Array): string {
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

/**
 * Company sign-in ends with a single-use code in the page address. Only the tab that started it
 * can use that code: it keeps a secret here and sends its SHA-256 when it starts.
 */
export async function companySignInUrl(loginUrl: string): Promise<string> {
  if (!loginUrl.includes('/api/auth/oidc/start')) return loginUrl;
  const verifier = hex(crypto.getRandomValues(new Uint8Array(32)));
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier));
  sessionStorage.setItem(VERIFIER_KEY, verifier);
  const url = new URL(loginUrl);
  url.searchParams.set('page', hex(new Uint8Array(digest)));
  return url.toString();
}

/** Swaps the code for a session, or returns null when the code is not from this tab or was used. */
export async function finishCompanySignIn(apiUrl: string, code: string): Promise<string | null> {
  const verifier = sessionStorage.getItem(VERIFIER_KEY);
  sessionStorage.removeItem(VERIFIER_KEY);
  if (!verifier) return null;
  const res = await fetch(`${apiUrl}/api/auth/oidc/exchange`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ code, verifier }),
  });
  const data: { token?: unknown } = await res.json().catch(() => ({}));
  return res.ok && typeof data.token === 'string' ? data.token : null;
}
