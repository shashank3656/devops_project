import { useCallback, useEffect, useRef, useState } from 'react';
import type { LoadFailure } from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import { answerError } from './appCheck';
import { vulnRequest } from './securityVuln';

const FAILED = { status: 0, body: {} as Record<string, unknown> };

/** Loads one address, and sends changes to the API. An empty path loads nothing. */
export function usePlatform<T>(path: string, label: string) {
  const apiUrl = useApiUrl();
  const [data, setData] = useState<T | null>(null);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const latest = useRef('');

  const load = useCallback(async () => {
    latest.current = path;
    if (!path) return;
    const got = await vulnRequest(apiUrl, path).catch(() => FAILED);
    if (latest.current !== path) return; // Another choice was made while this one loaded.
    if (got.status !== 200) {
      setFailure({ label, status: got.status || undefined, message: answerError(got.body, 'request failed') });
      return;
    }
    setFailure(null);
    setData(got.body as unknown as T);
  }, [apiUrl, label, path]);

  useEffect(() => {
    setData(null);
    setFailure(null);
    void load();
  }, [load]);

  const send = useCallback(async (name: string, address: string, body?: unknown, method: 'GET' | 'POST' | 'PUT' | 'DELETE' = 'POST'): Promise<Record<string, unknown> | null> => {
    setBusy(name);
    setError('');
    const got = await (method === 'GET' ? vulnRequest(apiUrl, address) : vulnRequest(apiUrl, address, method, body)).catch(() => FAILED);
    setBusy('');
    if (got.status < 200 || got.status > 299) {
      setError(answerError(got.body, 'That did not work. Try again.'));
      return null;
    }
    return got.body;
  }, [apiUrl]);

  return { data, failure, load, send, busy, error };
}
