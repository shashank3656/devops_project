import { useCallback, useRef, useState } from 'react';
import { portalFetch } from './apiRuntime';
import type { LoadFailure } from './LoadState';

const DEFAULT_TIMEOUT_MS = 12_000;

export type PortalLoadResult<T> = {
  data: T | null;
  error: LoadFailure | null;
  loading: boolean;
  updatedAt: Date | null;
  refreshFailed: boolean;
  reload: (opts?: { silent?: boolean }) => Promise<T | null>;
};

type Loader<T> = (signal: AbortSignal) => Promise<T>;

/**
 * Shared load helper: 12s timeout by default, keeps prior data on silent refresh failure,
 * and surfaces a typed LoadFailure for LoadState (SHA-51).
 */
export function usePortalLoad<T>(label: string): PortalLoadResult<T> & { run: (loader: Loader<T>, opts?: { silent?: boolean; url?: string }) => Promise<T | null> } {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<LoadFailure | null>(null);
  const [loading, setLoading] = useState(false);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [refreshFailed, setRefreshFailed] = useState(false);
  const loaderRef = useRef<Loader<T> | null>(null);
  const urlRef = useRef<string>('');
  const abortRef = useRef<AbortController | null>(null);

  const run = useCallback(
    async (loader: Loader<T>, opts?: { silent?: boolean; url?: string }) => {
      loaderRef.current = loader;
      if (opts?.url) urlRef.current = opts.url;
      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;
      if (!opts?.silent) {
        setLoading(true);
        setError(null);
      }
      try {
        const value = await loader(controller.signal);
        if (controller.signal.aborted) return null;
        setData(value);
        setUpdatedAt(new Date());
        setError(null);
        setRefreshFailed(false);
        return value;
      } catch (err) {
        if (controller.signal.aborted) return null;
        const timedOut =
          (err instanceof DOMException && err.name === 'AbortError')
          || (err instanceof Error && err.name === 'AbortError');
        const statusCode = typeof (err as { status?: unknown })?.status === 'number'
          ? (err as { status: number }).status
          : undefined;
        const failure: LoadFailure = {
          label,
          status: timedOut ? 'timed out' : statusCode,
          url: urlRef.current || undefined,
          message: err instanceof Error ? err.message : 'request failed',
        };
        if (opts?.silent && data !== null) {
          setRefreshFailed(true);
        } else {
          setError(failure);
          if (!opts?.silent) setData(null);
        }
        return null;
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    },
    [data, label],
  );

  const reload = useCallback(
    async (opts?: { silent?: boolean }) => {
      if (!loaderRef.current) return null;
      return run(loaderRef.current, { ...opts, url: urlRef.current });
    },
    [run],
  );

  return { data, error, loading, updatedAt, refreshFailed, reload, run };
}

/** Fetch JSON via portalFetch with a shared timeout; throws on non-2xx or abort. */
export async function portalLoadJson<T>(
  url: string,
  init: { token?: string | null; timeoutMs?: number; signal?: AbortSignal; method?: string; body?: unknown } = {},
): Promise<T> {
  const response = await portalFetch(url, {
    method: init.method || 'GET',
    token: init.token,
    timeoutMs: init.timeoutMs ?? DEFAULT_TIMEOUT_MS,
    signal: init.signal,
    headers: init.body ? { 'Content-Type': 'application/json' } : undefined,
    body: init.body ? JSON.stringify(init.body) : undefined,
  });
  if (response.status === 401 || response.status === 403) {
    const err = new Error(`HTTP ${response.status}`);
    (err as Error & { status?: number }).status = response.status;
    throw err;
  }
  if (!response.ok) {
    const err = new Error(`HTTP ${response.status}`);
    (err as Error & { status?: number }).status = response.status;
    throw err;
  }
  return (await response.json()) as T;
}

export const PORTAL_LOAD_TIMEOUT_MS = DEFAULT_TIMEOUT_MS;
