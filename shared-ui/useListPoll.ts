import { useCallback, useEffect, useRef, useState } from 'react';

export interface UseListPollOptions {
  intervalMs?: number;
  enabled?: boolean;
  onNewIds?: (ids: string[]) => void;
  idKey?: (item: unknown) => string;
}

export function useListPoll<T>(
  load: () => Promise<T[] | { items: T[]; updatedAt?: Date }>,
  options: UseListPollOptions = {},
) {
  const { intervalMs = 45_000, enabled = true, onNewIds, idKey } = options;
  const [items, setItems] = useState<T[]>([]);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const knownIds = useRef<Set<string>>(new Set());
  const loadRef = useRef(load);
  loadRef.current = load;
  const onNewIdsRef = useRef(onNewIds);
  onNewIdsRef.current = onNewIds;

  const resolveId = useCallback(
    (item: unknown) => {
      if (idKey) return idKey(item);
      if (item && typeof item === 'object' && 'id' in item) return String((item as { id: unknown }).id);
      return '';
    },
    [idKey],
  );

  const refresh = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const result = await loadRef.current();
      const nextItems = Array.isArray(result) ? result : result.items;
      const nextUpdated = Array.isArray(result) ? new Date() : result.updatedAt || new Date();
      const nextIds = nextItems.map(resolveId).filter(Boolean);
      if (knownIds.current.size > 0) {
        const fresh = nextIds.filter((id) => !knownIds.current.has(id));
        if (fresh.length) onNewIdsRef.current?.(fresh);
      }
      knownIds.current = new Set(nextIds);
      setItems(nextItems);
      setUpdatedAt(nextUpdated);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not refresh.');
    } finally {
      setLoading(false);
    }
  }, [resolveId]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  useEffect(() => {
    if (!enabled) return undefined;
    const id = window.setInterval(() => {
      void refresh();
    }, intervalMs);
    return () => window.clearInterval(id);
  }, [enabled, intervalMs, refresh]);

  return { items, updatedAt, loading, error, refresh, setItems };
}

export default useListPoll;
