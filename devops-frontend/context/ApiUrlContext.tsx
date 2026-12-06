import { createContext, useContext, useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { RAILWAY_PRODUCTION_API_URL, resolveRuntimeApiUrl } from '@infragate/ui';

const BUILT_API_URL = process.env.NEXT_PUBLIC_API_URL || '';

const ApiUrlContext = createContext<string>('');

function fallbackApiUrl(): string {
  // Prefer the build-time public URL, then the known production API.
  // Never leave prod shells waiting on an empty string or localhost.
  const built = String(BUILT_API_URL || '').replace(/\/+$/, '');
  if (typeof window !== 'undefined') {
    return resolveRuntimeApiUrl(built || RAILWAY_PRODUCTION_API_URL) || RAILWAY_PRODUCTION_API_URL;
  }
  if (built && !/localhost|127\.0\.0\.1/i.test(built)) return built;
  return RAILWAY_PRODUCTION_API_URL;
}

/**
 * Seed the API URL on the first paint (SSR + client) so Overview / My work can fetch immediately.
 * `/api/config` may still refine the value; until then deployed hosts use the production API.
 */
export function ApiUrlProvider({ children }: { children: ReactNode }) {
  const [apiUrl, setApiUrl] = useState(() => fallbackApiUrl());

  useEffect(() => {
    let cancelled = false;
    const apply = (value: string) => {
      if (cancelled) return;
      const trimmed = String(value || '').replace(/\/+$/, '');
      setApiUrl(resolveRuntimeApiUrl(trimmed || fallbackApiUrl()) || fallbackApiUrl());
    };
    // Re-resolve on the client in case SSR used the production default.
    apply(fallbackApiUrl());
    fetch('/api/config')
      .then((response) => (response.ok ? response.json() : null))
      .then((data) => {
        if (data?.apiUrl) apply(String(data.apiUrl));
        else apply(fallbackApiUrl());
      })
      .catch(() => apply(fallbackApiUrl()));
    return () => {
      cancelled = true;
    };
  }, []);

  return <ApiUrlContext.Provider value={apiUrl}>{children}</ApiUrlContext.Provider>;
}

export function useApiUrl() {
  return useContext(ApiUrlContext);
}
