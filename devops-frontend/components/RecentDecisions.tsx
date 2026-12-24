import Link from 'next/link';
import { useCallback, useEffect, useRef, useState } from 'react';
import { LoadState, buildPortalApiUrl, portalFetch, type LoadFailure } from '@infragate/ui';
import { readRecentDecisions } from '../lib/recentDecisions';
import { recordReference } from '../lib/recordRef';
import { formatDateOnly, formatStatus, type TicketRow } from '../lib/requestReview';
import { expireSession } from '../lib/sessionExpiry';

const TOKEN_KEY = 'devops_token';
const TONES: Record<string, string> = { in_progress: 'info', completed: 'low', rejected: 'danger' };

type Props = {
  apiUrl: string;
  projectId: string;
  environment: string;
  selectedId: number;
  hrefFor: (id: number) => { pathname: string; query: Record<string, string> };
  onOpen: () => void;
};

/** Fills the Approvals page when nothing is waiting, so past requests are one click away. */
export default function RecentDecisions({ apiUrl, projectId, environment, selectedId, hrefFor, onOpen }: Props) {
  const [rows, setRows] = useState<TicketRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const latest = useRef(0);

  const load = useCallback(async () => {
    // Read when needed: the portal renews the token on every address change, which must not reload the list.
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    const call = ++latest.current;
    setLoading(true);
    setFailure(null);
    const params = new URLSearchParams({ sort_by: 'updated_at', sort_order: 'desc', limit: '20' });
    if (projectId) params.set('project_id', projectId);
    if (environment) params.set('environment', environment);
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/requests?${params.toString()}`), { token });
      if (call !== latest.current) return;
      if (res.status === 401) {
        expireSession();
        return;
      }
      const decided = res.ok ? readRecentDecisions(await res.json().catch(() => null)) : null;
      if (call !== latest.current) return;
      setRows(decided || []);
      if (!decided) setFailure({ label: 'recent requests', status: res.status });
    } catch {
      if (call !== latest.current) return;
      setRows([]);
      setFailure({ label: 'recent requests' });
    } finally {
      if (call === latest.current) setLoading(false);
    }
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    void load();
    return () => {
      latest.current += 1;
    };
  }, [load]);

  return (
    <section className="approval-review__recent" aria-labelledby="recent-decisions-title" aria-busy={loading}>
      <header className="approval-review__list-header">
        <h2 id="recent-decisions-title">Recently decided</h2>
        <Link href="/tickets">All requests</Link>
      </header>
      {failure ? <LoadState failure={failure} onRetry={() => void load()} /> : null}
      {loading ? <p className="approval-review__note" role="status">Loading recent requests…</p> : null}
      {!loading && !failure && rows.length === 0 ? <p className="approval-review__note">No requests have been decided yet.</p> : null}
      <ul>
        {rows.map((row) => (
          <li key={row.id}>
            <Link
              id={`approval-item-${row.id}`}
              href={hrefFor(row.id)}
              shallow
              className="approval-review__item approval-review__item--recent"
              aria-current={row.id === selectedId ? 'true' : undefined}
              onClick={onOpen}
            >
              <span className="approval-review__item-title">
                <strong>{row.service || 'Request'}</strong>
                <span className={`ig-chip ig-chip--${TONES[row.status] || 'neutral'}`}>{formatStatus(row.status)}</span>
              </span>
              <span className="approval-review__item-meta">
                {[recordReference('REQ', row.id), row.project_name, row.env, row.created_by_username].filter(Boolean).join(' · ')}
              </span>
              <span className="approval-review__item-meta approval-review__item-date">Updated {formatDateOnly(row.updated_at)}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
