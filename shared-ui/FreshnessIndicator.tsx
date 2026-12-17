import { useEffect, useState } from 'react';
import { formatRelativeTime } from './time';

export default function FreshnessIndicator({
  updatedAt,
  live = false,
  loading = false,
  refreshFailed = false,
  onRefresh,
  label = 'Data',
}: {
  updatedAt: Date | number | string | null;
  live?: boolean;
  loading?: boolean;
  /** Keep showing the last good timestamp when a background refresh fails (SHA-51). */
  refreshFailed?: boolean;
  onRefresh?: () => void;
  label?: string;
}) {
  const [, setTick] = useState(0);
  useEffect(() => {
    if (!updatedAt) return undefined;
    const id = window.setInterval(() => setTick((value) => value + 1), 30_000);
    return () => window.clearInterval(id);
  }, [updatedAt]);

  const iso =
    updatedAt instanceof Date
      ? updatedAt.toISOString()
      : typeof updatedAt === 'number'
        ? new Date(updatedAt).toISOString()
        : updatedAt || '';
  const relative = iso ? formatRelativeTime(iso) : '';
  const clock =
    updatedAt instanceof Date
      ? updatedAt.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
      : typeof updatedAt === 'number'
        ? new Date(updatedAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
        : updatedAt
          ? new Date(updatedAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
          : '';
  const text = loading
    ? 'Refreshing…'
    : refreshFailed && clock
      ? `Last updated ${clock} · refresh failed`
      : live
        ? `Live · Updated ${relative || 'just now'}`
        : relative
          ? `Updated ${relative}`
          : 'Not refreshed yet';

  // Only put "·" before Refresh when the text already carries a timestamp (not while "Refreshing…").
  const showRefreshSep = Boolean(onRefresh) && !loading && Boolean(relative || live);

  return (
    <div className="ig-freshness" aria-live="polite" aria-label={`${label} freshness`}>
      <span className={`ig-freshness__dot${live && !loading ? ' is-live' : ''}`} aria-hidden />
      <span className="ig-freshness__text">{text}</span>
      {onRefresh ? (
        <>
          {showRefreshSep ? (
            <span className="ig-freshness__sep" aria-hidden>
              ·
            </span>
          ) : null}
          <button type="button" className="ig-freshness__refresh" onClick={onRefresh} disabled={loading}>
            Refresh
          </button>
        </>
      ) : null}
    </div>
  );
}
