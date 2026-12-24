import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import {
  LoadState,
  StatusBadge,
  buildPortalApiUrl,
  formatOperationalTime,
  portalFetch,
  useConfirm,
  type LoadFailure,
} from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import { confirmGuardedDay2Action } from '../lib/guardedDay2Action';
import { recordReference } from '../lib/recordRef';
import { expireSession } from '../lib/sessionExpiry';

const TOKEN_KEY = 'devops_token';

type RecentChange = {
  id: number;
  change_number?: string;
  title?: string;
  status?: string;
  author?: string;
  environment?: string;
  deployed_at?: string;
  minutes_before?: number;
  relative_before?: string;
  likely_cause?: boolean;
  likely_cause_reason?: string;
  previous_sha?: string;
  rollback_hint?: string;
  rollback_plan?: { allowed?: boolean; previous_sha?: string; block_reason?: string };
  linked_as_cause?: boolean;
  ruled_out?: boolean;
};

export function isProdLikeEnvironment(environment?: string): boolean {
  const env = (environment || '').trim().toLowerCase();
  return env === 'prod' || env === 'production' || env === 'uat' || env === 'stage' || env === 'staging' || env === 'preprod' || env === 'pre-production';
}

function normalizeRow(raw: unknown): RecentChange | null {
  if (!raw || typeof raw !== 'object') return null;
  const item = raw as Record<string, unknown>;
  const id = typeof item.id === 'number' ? item.id : 0;
  if (id <= 0) return null;
  const plan = item.rollback_plan && typeof item.rollback_plan === 'object' ? (item.rollback_plan as Record<string, unknown>) : null;
  return {
    id,
    change_number: typeof item.change_number === 'string' ? item.change_number : '',
    title: typeof item.title === 'string' ? item.title : '',
    status: typeof item.status === 'string' ? item.status : '',
    author: typeof item.author === 'string' ? item.author : '',
    environment: typeof item.environment === 'string' ? item.environment : '',
    deployed_at: typeof item.deployed_at === 'string' ? item.deployed_at : '',
    minutes_before: typeof item.minutes_before === 'number' ? item.minutes_before : undefined,
    relative_before: typeof item.relative_before === 'string' ? item.relative_before : '',
    likely_cause: Boolean(item.likely_cause),
    likely_cause_reason: typeof item.likely_cause_reason === 'string' ? item.likely_cause_reason : '',
    previous_sha: typeof item.previous_sha === 'string' ? item.previous_sha : '',
    rollback_hint: typeof item.rollback_hint === 'string' ? item.rollback_hint : '',
    rollback_plan: plan
      ? {
          allowed: Boolean(plan.allowed),
          previous_sha: typeof plan.previous_sha === 'string' ? plan.previous_sha : '',
          block_reason: typeof plan.block_reason === 'string' ? plan.block_reason : '',
        }
      : undefined,
    linked_as_cause: Boolean(item.linked_as_cause),
    ruled_out: Boolean(item.ruled_out),
  };
}

/** Recent deploys on the incident's service + one-click link as cause (SHA-54). */
export default function IncidentRecentChanges({
  incidentId,
  linkedChangeId,
  canUpdate = true,
  onLinked,
  turn = 0,
  onRuleOut,
}: {
  incidentId: number;
  linkedChangeId?: number;
  canUpdate?: boolean;
  onLinked?: (changeId: number, changeNumber?: string) => void;
  /** Goes up when the causes changed somewhere else on the page. */
  turn?: number;
  /** Marks a change as not the cause, or takes that back. Returns what went wrong, if anything. */
  onRuleOut?: (changeId: number, undo: boolean) => Promise<string>;
}) {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const confirm = useConfirm();
  const [rows, setRows] = useState<RecentChange[]>([]);
  const [loading, setLoading] = useState(true);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [busyKind, setBusyKind] = useState<'link' | 'rollback' | 'rule-out' | ''>('');
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    if (!apiUrl || incidentId <= 0) return;
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) {
      expireSession();
      return;
    }
    setLoading(true);
    setFailure(null);
    const url = buildPortalApiUrl(apiUrl, `/api/devops/incidents/${incidentId}/recent-changes`);
    try {
      const response = await portalFetch(url, { token, timeoutMs: 12000 });
      if (response.status === 401) {
        expireSession();
        return;
      }
      if (!response.ok) {
        setFailure({ label: 'recent changes', status: response.status, url });
        setRows([]);
        return;
      }
      const body = await response.json().catch(() => ({}));
      const next = Array.isArray(body.changes)
        ? body.changes.map(normalizeRow).filter((row: RecentChange | null): row is RecentChange => Boolean(row))
        : [];
      setRows(next);
    } catch (err) {
      const timedOut = err instanceof DOMException && err.name === 'AbortError';
      setFailure({
        label: 'recent changes',
        status: timedOut ? 'timed out' : undefined,
        url,
        message: err instanceof Error ? err.message : 'request failed',
      });
      setRows([]);
    } finally {
      setLoading(false);
    }
  }, [apiUrl, incidentId]);

  useEffect(() => {
    void load();
  }, [load, turn]);

  const ruleOut = async (change: RecentChange) => {
    if (!onRuleOut) return;
    const ref = change.change_number || recordReference('CHG', change.id);
    setBusyId(change.id);
    setBusyKind('rule-out');
    setMessage('');
    const problem = await onRuleOut(change.id, Boolean(change.ruled_out));
    setError(problem);
    if (!problem) setMessage(change.ruled_out ? `${ref} can be suggested as the cause again.` : `${ref} is marked as not the cause.`);
    setBusyId(null);
    setBusyKind('');
  };

  const linkCause = async (change: RecentChange) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !apiUrl) return;
    setBusyId(change.id);
    setBusyKind('link');
    setMessage('');
    setError('');
    try {
      const response = await portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/incidents/${incidentId}/link-change`), {
        method: 'POST',
        token,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ change_id: change.id }),
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) {
        setError(typeof body.error === 'string' ? body.error : 'Could not link this change.');
        return;
      }
      const linkedNumber =
        typeof body?.incident?.suspected_change_number === 'string'
          ? body.incident.suspected_change_number
          : change.change_number;
      onLinked?.(change.id, linkedNumber);
      setMessage(`Linked ${linkedNumber || recordReference('CHG', change.id)} as the suspected cause.`);
      await load();
    } catch {
      setError('Could not link this change.');
    } finally {
      setBusyId(null);
      setBusyKind('');
    }
  };

  const rollBack = async (change: RecentChange) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || !apiUrl) return;
    const previous = change.rollback_plan?.previous_sha || change.previous_sha || '';
    if (!previous) return;

    setError('');
    setMessage('');
    const ref = change.change_number || recordReference('CHG', change.id);
    if (isProdLikeEnvironment(change.environment)) {
      const gate = await confirmGuardedDay2Action({
        apiUrl,
        token,
        confirm,
        action: 'rollback',
        params: { change_id: String(change.id) },
        title: 'Roll back change',
        message: `Record an emergency rollback of ${ref} to ${previous.slice(0, 7)}?`,
        confirmLabel: 'Roll back',
        destructive: true,
      });
      if (gate.blocked) {
        setError(gate.blocked);
        return;
      }
      if (!gate.confirmed) return;
    } else {
      const ok = await confirm({
        title: 'Roll back change',
        message: `Record an emergency rollback of ${ref} to ${previous.slice(0, 7)}?`,
        confirmLabel: 'Roll back',
        destructive: true,
      });
      if (!ok) return;
    }

    setBusyId(change.id);
    setBusyKind('rollback');
    try {
      const response = await portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/changes/${change.id}/rollback`), {
        method: 'POST',
        token,
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) {
        setError(typeof body.error === 'string' ? body.error : 'Failed to record rollback.');
        return;
      }
      const nextId = body?.change?.id;
      if (typeof nextId === 'number' && nextId > 0) {
        void router.push(`/changes/${nextId}`);
        return;
      }
      setMessage('Rollback change recorded.');
    } catch {
      setError('Failed to record rollback.');
    } finally {
      setBusyId(null);
      setBusyKind('');
    }
  };

  return (
    <section id="recent-changes" tabIndex={-1} className="portal-surface" style={{ marginTop: 16 }} aria-label="Recent changes">
      <div className="portal-surface__header">
        <div>
          <h2 className="portal-surface__title">Recent changes</h2>
          <p className="portal-surface__subtitle">Deploys on this service in the 24 hours before the incident started.</p>
        </div>
      </div>
      {failure ? <LoadState failure={failure} onRetry={() => void load()} /> : null}
      {error ? <div className="alert alert-error">{error}</div> : null}
      {message ? <p className="access-hint">{message}</p> : null}
      {loading && rows.length === 0 ? <p className="work-empty">Loading recent changes…</p> : null}
      {!loading && !failure && rows.length === 0 ? <p className="work-empty">No recent changes on this service.</p> : null}
      {rows.length > 0 ? (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>Change</th>
                <th>Status</th>
                <th>Author</th>
                <th>Deployed</th>
                <th>Timing</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const ref = row.change_number || recordReference('CHG', row.id);
                const linked = linkedChangeId === row.id || Boolean(row.linked_as_cause);
                const previous = row.rollback_plan?.previous_sha || row.previous_sha || '';
                const canRollback = canUpdate && Boolean(previous);
                const rollbackBlocked = row.rollback_plan && row.rollback_plan.allowed === false;
                const linking = busyId === row.id && busyKind === 'link';
                const ruling = busyId === row.id && busyKind === 'rule-out';
                const rollingBack = busyId === row.id && busyKind === 'rollback';
                return (
                  <tr key={row.id}>
                    <td>
                      <div>
                        <Link href={`/changes/${row.id}`}>{ref}</Link>
                        {row.likely_cause ? (
                          <span className="portal-pill" style={{ marginLeft: 8 }} title={row.likely_cause_reason || 'Most likely cause'}>
                            Likely cause
                          </span>
                        ) : null}
                        {linked ? (
                          <span className="portal-pill" style={{ marginLeft: 8 }}>
                            Linked
                          </span>
                        ) : null}
                        {row.ruled_out ? (
                          <span className="portal-pill" style={{ marginLeft: 8 }}>
                            Not the cause
                          </span>
                        ) : null}
                      </div>
                      <div style={{ marginTop: 4 }}>{row.title || '—'}</div>
                      {row.likely_cause && row.likely_cause_reason ? (
                        <small style={{ display: 'block', marginTop: 4 }}>{row.likely_cause_reason}</small>
                      ) : null}
                    </td>
                    <td>
                      <StatusBadge kind="status" value={row.status || 'unknown'} />
                    </td>
                    <td>{row.author || '—'}</td>
                    <td>{row.deployed_at ? formatOperationalTime(row.deployed_at) : '—'}</td>
                    <td>{row.relative_before || '—'}</td>
                    <td>
                      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                        {linked ? (
                          <span className="muted">Linked as cause</span>
                        ) : !canUpdate ? null : (
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            disabled={linking || rollingBack || ruling}
                            onClick={() => void linkCause(row)}
                          >
                            {linking ? 'Linking…' : 'Link as cause'}
                          </button>
                        )}
                        {canUpdate && onRuleOut ? (
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            disabled={linking || rollingBack || ruling}
                            aria-label={row.ruled_out ? `Undo: ${ref} is not the cause` : `${ref} is not the cause`}
                            onClick={() => void ruleOut(row)}
                          >
                            {ruling ? 'Saving…' : row.ruled_out ? 'Undo' : 'Not the cause'}
                          </button>
                        ) : null}
                        {canRollback ? (
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            disabled={linking || rollingBack || ruling || Boolean(rollbackBlocked)}
                            title={rollbackBlocked ? row.rollback_plan?.block_reason || 'Rollback blocked' : row.rollback_hint || undefined}
                            onClick={() => void rollBack(row)}
                          >
                            {rollingBack ? 'Recording…' : `Roll back to ${previous.slice(0, 7)}`}
                          </button>
                        ) : null}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : null}
    </section>
  );
}
