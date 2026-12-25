import Head from 'next/head';
import Link from 'next/link';
import { FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import { EmptyState, FreshnessIndicator, LoadState, buildPortalApiUrl, portalFetch, useWorkspaceScope, type LoadFailure } from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { FALLBACK_ENVIRONMENTS, shortEnvironmentName } from '../../lib/operationalViews';
import { expireSession } from '../../lib/sessionExpiry';

const TOKEN_KEY = 'devops_token';
const USER_KEY = 'devops_user';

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

function toLocalInputValue(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function canScheduleFreeze(): boolean {
  try {
    const raw = localStorage.getItem(USER_KEY);
    if (!raw) return true;
    const user = JSON.parse(raw) as {
      role?: string;
      grants?: { manager?: boolean };
      devops_profile?: { is_manager?: boolean };
    };
    if (user.role === 'admin') return true;
    if (user.grants?.manager) return true;
    if (user.devops_profile?.is_manager) return true;
    // Unknown role shape — show the action and let the API 403.
    return true;
  } catch {
    return true;
  }
}

export default function DeploymentFreezesPage() {
  const apiUrl = useApiUrl();
  const { scope } = useWorkspaceScope();
  const [rows, setRows] = useState<FreezeRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [scheduling, setScheduling] = useState(false);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState('');
  const [formNotice, setFormNotice] = useState('');
  const [reason, setReason] = useState('Deployment freeze');
  const [environment, setEnvironment] = useState(shortEnvironmentName(scope.environment) || 'prod');
  const [startsAt, setStartsAt] = useState(() => toLocalInputValue(new Date()));
  const [endsAt, setEndsAt] = useState(() => toLocalInputValue(new Date(Date.now() + 24 * 60 * 60 * 1000)));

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
      if (response.status === 401) {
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

  useEffect(() => {
    if (scope.environment) setEnvironment(shortEnvironmentName(scope.environment) || scope.environment);
  }, [scope.environment]);

  const buckets = useMemo(() => {
    const active = rows.filter((row) => row.active);
    const upcoming = rows.filter((row) => row.upcoming && !row.active);
    const past = rows.filter((row) => row.past || (!row.active && !row.upcoming));
    return { active, upcoming, past };
  }, [rows]);

  const envOptions = useMemo(() => {
    const values = new Set<string>([...FALLBACK_ENVIRONMENTS]);
    if (environment) values.add(environment);
    rows.forEach((row) => {
      const env = shortEnvironmentName(row.environment) || (row.environment || '').trim();
      if (env) values.add(env);
    });
    return Array.from(values);
  }, [environment, rows]);

  const submitFreeze = async (event: FormEvent) => {
    event.preventDefault();
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) {
      expireSession();
      return;
    }
    setSaving(true);
    setFormError('');
    setFormNotice('');
    const body: Record<string, unknown> = {
      environment: environment.trim() || 'prod',
      reason: reason.trim() || 'Deployment freeze',
      starts_at: new Date(startsAt).toISOString(),
      ends_at: new Date(endsAt).toISOString(),
    };
    if (scope.projectId && Number(scope.projectId) > 0) body.project_id = Number(scope.projectId);
    try {
      const response = await portalFetch(buildPortalApiUrl(apiUrl, '/api/devops/freezes'), {
        token,
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
        timeoutMs: 12000,
      });
      if (response.status === 401) {
        setFormError('Managers can schedule freezes. Your account does not have permission.');
        return;
      }
      const payload = await response.json().catch(() => ({}));
      if (!response.ok) {
        throw new Error(typeof payload.error === 'string' ? payload.error : 'Could not schedule freeze');
      }
      setFormNotice('Freeze scheduled.');
      setScheduling(false);
      await load();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Could not schedule freeze');
    } finally {
      setSaving(false);
    }
  };

  const noneYet = !loading && !failure && !buckets.active.length && !buckets.upcoming.length && !buckets.past.length;

  const renderList = (title: string, items: FreezeRow[]) => (
    <section className="portal-surface" style={{ marginTop: 16 }}>
      <div className="portal-surface__header">
        <div>
          <h2 className="portal-surface__title">{title}</h2>
          <p className="portal-surface__subtitle">{items.length ? `${items.length} freeze${items.length === 1 ? '' : 's'}` : 'None'}</p>
        </div>
      </div>
      {items.length === 0 ? (
        <p className="work-empty">Nothing here now.</p>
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
            {canScheduleFreeze() && (!noneYet || scheduling) ? (
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => {
                  setScheduling((value) => !value);
                  setFormError('');
                  setFormNotice('');
                }}
              >
                {scheduling ? 'Hide form' : 'Schedule freeze'}
              </button>
            ) : null}
          </div>
        </div>
        {failure ? <LoadState failure={failure} onRetry={() => void load()} /> : null}
        {formNotice ? <div className="alert alert-success">{formNotice}</div> : null}
        {formError ? <div className="alert alert-error">{formError}</div> : null}
        {scheduling ? (
          <section className="portal-surface" style={{ marginBottom: 16 }}>
            <div className="portal-surface__header">
              <div>
                <span className="portal-surface__eyebrow">New freeze</span>
                <h2 className="portal-surface__title">Schedule a deployment freeze</h2>
                <p className="portal-surface__subtitle">Managers can block deploys for a window. API rejects non-managers.</p>
              </div>
            </div>
            <form className="ig-form-grid" onSubmit={(event) => void submitFreeze(event)}>
              <label className="form-group">
                <span className="label">Environment</span>
                <select className="input" value={environment} onChange={(event) => setEnvironment(event.target.value)} required>
                  {envOptions.map((env) => (
                    <option key={env} value={env}>{env}</option>
                  ))}
                </select>
              </label>
              <label className="form-group">
                <span className="label">Reason</span>
                <input className="input" value={reason} onChange={(event) => setReason(event.target.value)} required />
              </label>
              <label className="form-group">
                <span className="label">Starts</span>
                <input className="input" type="datetime-local" value={startsAt} onChange={(event) => setStartsAt(event.target.value)} required />
              </label>
              <label className="form-group">
                <span className="label">Ends</span>
                <input className="input" type="datetime-local" value={endsAt} onChange={(event) => setEndsAt(event.target.value)} required />
              </label>
              <div className="portal-page__actions">
                <button type="button" className="btn btn-secondary" onClick={() => setScheduling(false)}>Cancel</button>
                <button type="submit" className="btn btn-primary" disabled={saving}>{saving ? 'Scheduling…' : 'Schedule freeze'}</button>
              </div>
            </form>
          </section>
        ) : null}
        {loading && !rows.length ? <p className="work-empty">Loading freezes…</p> : null}
        {!loading || rows.length ? (
          <>
            {noneYet ? (
              <EmptyState
                title="No deployment freezes in this scope"
                body="A freeze stops deployments to one environment between two times."
                blockedHint={canScheduleFreeze() ? undefined : 'Only managers can schedule a freeze. Ask a DevOps manager if you need one.'}
                action={canScheduleFreeze() && !scheduling ? <button type="button" className="btn btn-primary" onClick={() => setScheduling(true)}>Schedule freeze</button> : undefined}
              />
            ) : (
              <>
                {renderList('Active', buckets.active)}
                {renderList('Upcoming', buckets.upcoming)}
                {renderList('Past', buckets.past)}
              </>
            )}
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
