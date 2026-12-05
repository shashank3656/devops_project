import { createContext, useContext, useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { RAILWAY_PRODUCTION_API_URL, resolveRuntimeApiUrl } from '@infragate/ui';

const BUILT_API_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

const ApiUrlContext = createContext<string>('');

function fallbackApiUrl(): string {
  // Never leave prod pages pointing at localhost when /api/config is slow or empty.
  if (typeof window !== 'undefined') {
    return resolveRuntimeApiUrl(BUILT_API_URL) || RAILWAY_PRODUCTION_API_URL;
  }
  return String(BUILT_API_URL || RAILWAY_PRODUCTION_API_URL).replace(/\/+$/, '');
}

/**
 * Seed the API URL on the first client paint so Overview / My work can fetch immediately.
 * `/api/config` may still refine the value; until then deployed hosts use the production API,
 * never a hanging localhost default.
 */
export function ApiUrlProvider({ children }: { children: ReactNode }) {
  const [apiUrl, setApiUrl] = useState(() => (
    typeof window !== 'undefined' ? fallbackApiUrl() : ''
  ));

  useEffect(() => {
    let cancelled = false;
    const apply = (value: string) => {
      if (cancelled) return;
      const trimmed = String(value || '').replace(/\/+$/, '');
      setApiUrl(resolveRuntimeApiUrl(trimmed || fallbackApiUrl()));
    };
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
