import Link from 'next/link';

export type LoadFailure = {
  label: string;
  status?: number | 'timed out';
  url?: string;
  message?: string;
};

/** Shared error + Retry block for timed-out or failed portal loads (SHA-51). */
export default function LoadState({
  failure,
  onRetry,
  sessionExpired = false,
}: {
  failure: LoadFailure | null;
  onRetry?: () => void;
  sessionExpired?: boolean;
}) {
  if (sessionExpired) {
    return (
      <div className="ig-load-state" role="alert">
        <p>
          Session expired · <Link href="/login">Sign in</Link>
        </p>
      </div>
    );
  }
  if (!failure) return null;
  if (failure.status === 403) {
    return (
      <div className="ig-load-state" role="alert">
        <p>You do not have access to {failure.label}.</p>
        <p className="ig-load-state__meta">
          <span>{failure.message || 'Ask an administrator if you need it. You are still signed in.'}</span>
        </p>
      </div>
    );
  }
  // The reason the server gave helps more than its number.
  const reason = failure.message && failure.message !== 'request failed' ? failure.message : '';
  const detail =
    reason && typeof failure.status === 'number'
      ? `${reason} (HTTP ${failure.status})`
      : failure.status === 'timed out'
        ? 'timed out'
        : typeof failure.status === 'number'
          ? `HTTP ${failure.status}`
          : failure.message || 'request failed';
  return (
    <div className="ig-load-state" role="alert">
      <p>
        Couldn&apos;t load {failure.label} ·{' '}
        {onRetry ? (
          <button type="button" className="ig-load-state__retry" onClick={onRetry}>
            Retry
          </button>
        ) : (
          <span>{detail}</span>
        )}
      </p>
      <p className="ig-load-state__meta">
        <span>{detail}</span>
        {failure.url ? (
          <>
            {' '}
            ·{' '}
            <a className="ig-load-state__details" href={failure.url} target="_blank" rel="noreferrer">
              Details
            </a>
          </>
        ) : null}
      </p>
    </div>
  );
}
