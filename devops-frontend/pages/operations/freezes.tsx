import Head from 'next/head';
import Link from 'next/link';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { FreshnessIndicator, LoadState, buildPortalApiUrl, portalFetch, useWorkspaceScope, type LoadFailure } from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { expireSession } from '../../lib/sessionExpiry';

const TOKEN_KEY = 'devops_token';

type FreezeRow = {
  id: number;
  project_id?: number | null;
  project_name?: string;
  environment?: string;
  reason?: string;
  starts_at?: string;
  ends_at?: string;
  active?: boolean;
  upcoming?: boolean;
  past?: boolean;
  created_by_name?: string;
  services?: string;
};

function formatWhen(value?: string): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString();
}

export default function DeploymentFreezesPage() {
  const apiUrl = useApiUrl();
  const { scope } = useWorkspaceScope();
  const [rows, setRows] = useState<FreezeRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);

  const load = useCallback(async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) {
      expireSession();
      return;
    }
    setLoading(true);
    setFailure(null);
    const params = new URLSearchParams();
    if (scope.projectId) params.set('project_id', scope.projectId);
    if (scope.environment) params.set('environment', scope.environment);
    const path = `/api/devops/freezes${params.toString() ? `?${params}` : ''}`;
    const url = buildPortalApiUrl(apiUrl, path);
    try {
      const response = await portalFetch(url, { token, timeoutMs: 12000 });
      if (response.status === 401 || response.status === 403) {
        expireSession();
        return;
      }
      if (!response.ok) {
        setFailure({ label: 'freezes', status: response.status, url });
        setRows([]);
        return;
      }
      const body = await response.json().catch(() => ({}));
      setRows(Array.isArray(body.freezes) ? body.freezes : []);
      setUpdatedAt(new Date());
    } catch (err) {
      const timedOut = err instanceof DOMException && err.name === 'AbortError';
      setFailure({ label: 'freezes', status: timedOut ? 'timed out' : undefined, url, message: err instanceof Error ? err.message : 'request failed' });
      setRows([]);
    } finally {
      setLoading(false);
    }
  }, [apiUrl, scope.environment, scope.projectId]);

  useEffect(() => {
    if (!apiUrl) return;
    void load();
  }, [apiUrl, load]);

  const buckets = useMemo(() => {
    const active = rows.filter((row) => row.active);
    const upcoming = rows.filter((row) => row.upcoming && !row.active);
    const past = rows.filter((row) => row.past || (!row.active && !row.upcoming));
    return { active, upcoming, past };
  }, [rows]);

  const renderList = (title: string, items: FreezeRow[]) => (
    <section className="portal-surface" style={{ marginTop: 16 }}>
      <div className="portal-surface__header">
        <div>
          <h2 className="portal-surface__title">{title}</h2>
          <p className="portal-surface__subtitle">{items.length ? `${items.length} freeze${items.length === 1 ? '' : 's'}` : 'None'}</p>
        </div>
      </div>
      {items.length === 0 ? (
        <p className="work-empty">No freezes in this group.</p>
      ) : (
        <ul className="work-list">
          {items.map((row) => (
            <li key={row.id}>
              <span>
                <strong>{row.environment || 'all envs'}</strong>
                {row.project_name ? ` · ${row.project_name}` : ''}
                <small>
                  {row.reason || 'No reason'} · {formatWhen(row.starts_at)} → {formatWhen(row.ends_at)}
                  {row.created_by_name ? ` · ${row.created_by_name}` : ''}
                  {row.services ? ` · ${row.services}` : ''}
                </small>
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  );

  return (
    <DevOpsLayout>
      <Head>
        <title>Deployment freezes · OpsTrellis</title>
      </Head>
      <div className="portal-page">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">Operations</span>
            <h1 className="portal-page__title">Deployment freezes</h1>
            <p className="portal-page__subtitle">Active, upcoming, and past freezes for the current scope.</p>
          </div>
          <div className="portal-page__actions">
            <FreshnessIndicator updatedAt={updatedAt} live={!failure} loading={loading} onRefresh={() => void load()} label="Freezes" />
            <Link href="/changes/new" className="btn btn-secondary">Create change</Link>
          </div>
        </div>
        {failure ? <LoadState failure={failure} onRetry={() => void load()} /> : null}
        {loading && !rows.length ? <p className="work-empty">Loading freezes…</p> : null}
        {!loading || rows.length ? (
          <>
            {renderList('Active', buckets.active)}
            {renderList('Upcoming', buckets.upcoming)}
            {renderList('Past', buckets.past)}
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
