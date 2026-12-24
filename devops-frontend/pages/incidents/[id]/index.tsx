import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useEffect, useRef, useState } from 'react';
import DevOpsLayout from '../../../components/DevOpsLayout';
import IncidentRecentChanges from '../../../components/IncidentRecentChanges';
import IncidentSimilar from '../../../components/IncidentSimilar';
import { useApiUrl } from '../../../context/ApiUrlContext';
import ITSMClock from '../../../components/ITSMClock';
import { INCIDENT_LIFECYCLE_STEPS, INCIDENT_STATES, ITSM_PRIORITIES, IncidentSLA, incidentLifecycleStep, incidentNextAction, incidentStateValue, normalizeSLA, personLabel, severityToPriority } from '../../../lib/itsm';
import { CopyButton, RecordActionHeader, StatusBadge, StatusStepper } from '@infragate/ui';
import { recordReference } from '../../../lib/recordRef';
import { expireSession } from '../../../lib/sessionExpiry';

const DEVOPS_TOKEN_KEY = 'devops_token';

interface IncidentView {
  id: number;
  incident_number?: string;
  request_id: number;
  request_service?: string;
  severity: string;
  status: string;
  escalation_level: string;
  owner_user_id?: number | null;
  owner_username?: string;
  caller_username?: string;
  summary: string;
  notes: string;
  source?: string;
  alert_source?: string;
  fingerprint?: string;
  suspected_change_id?: number;
  suspected_change_number?: string;
  category?: string;
  subcategory?: string;
  conference_url?: string;
  conference_notes?: string;
  problem_id?: number;
  parent_incident_id?: number | null;
  parent_incident_number?: string;
  child_incidents?: { id: number; incident_number?: string; summary?: string; status?: string }[];
  sla?: IncidentSLA | null;
}

function labelFor(value: string, options: readonly { value: string; label: string }[]): string {
  return options.find((item) => item.value === value)?.label || value || '—';
}

function normalizeIncident(raw: unknown): IncidentView {
  const item = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {};
  return {
    id: typeof item.id === 'number' ? item.id : 0,
    incident_number: typeof item.incident_number === 'string' ? item.incident_number : '',
    request_id: typeof item.request_id === 'number' ? item.request_id : 0,
    request_service: typeof item.request_service === 'string' ? item.request_service : typeof item.service === 'string' ? item.service : '',
    severity: typeof item.severity === 'string' ? item.severity : 'medium',
    status: typeof item.status === 'string' ? item.status : 'open',
    escalation_level: typeof item.escalation_level === 'string' ? item.escalation_level : 'monitoring',
    owner_user_id: typeof item.owner_user_id === 'number' ? item.owner_user_id : null,
    owner_username: typeof item.owner_username === 'string' ? item.owner_username : '',
    caller_username: typeof item.caller_username === 'string' ? item.caller_username : '',
    summary: typeof item.summary === 'string' ? item.summary : '',
    notes: typeof item.notes === 'string' ? item.notes : '',
    source: typeof item.source === 'string' ? item.source : 'ticket',
    alert_source: typeof item.alert_source === 'string' ? item.alert_source : '',
    fingerprint: typeof item.fingerprint === 'string' ? item.fingerprint : '',
    suspected_change_id: typeof item.suspected_change_id === 'number' ? item.suspected_change_id : 0,
    suspected_change_number: typeof item.suspected_change_number === 'string' ? item.suspected_change_number : '',
    category: typeof item.category === 'string' ? item.category : '',
    subcategory: typeof item.subcategory === 'string' ? item.subcategory : '',
    conference_url: typeof item.conference_url === 'string' ? item.conference_url : '',
    conference_notes: typeof item.conference_notes === 'string' ? item.conference_notes : '',
    problem_id: typeof item.problem_id === 'number' ? item.problem_id : 0,
    parent_incident_id: typeof item.parent_incident_id === 'number' ? item.parent_incident_id : null,
    parent_incident_number: typeof item.parent_incident_number === 'string' ? item.parent_incident_number : '',
    child_incidents: Array.isArray(item.child_incidents) ? (item.child_incidents as IncidentView['child_incidents']) : [],
    sla: normalizeSLA(item.sla),
  };
}

export default function IncidentReadPage() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const incidentId = Number(Array.isArray(router.query.id) ? router.query.id[0] : router.query.id) || 0;
  const [item, setItem] = useState<IncidentView | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [canUpdate, setCanUpdate] = useState(false);
  const [busy, setBusy] = useState(false);
  const [resolving, setResolving] = useState(false);
  const [recoveryNote, setRecoveryNote] = useState('');
  const [actionError, setActionError] = useState('');
  const [notice, setNotice] = useState('');
  const noteRef = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    if (!router.isReady || incidentId <= 0) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      void router.replace('/login');
      return;
    }
    let cancel = false;
    setLoading(true);
    setError('');
    setCanUpdate(false);
    setResolving(false);
    setRecoveryNote('');
    setActionError('');
    setNotice('');
    fetch(`${apiUrl}/api/devops/incidents/${incidentId}`, { headers: { Authorization: `Bearer ${token}` } })
      .then(async (response) => {
        if (response.status === 401) {
          expireSession();
          void router.replace('/login');
          return null;
        }
        const body = await response.json().catch(() => ({}));
        if (!response.ok) {
          throw new Error(typeof body.error === 'string' ? body.error : 'Incident could not be loaded.');
        }
        if (!cancel) setCanUpdate(body.can_update === true);
        return normalizeIncident(body.incident || body);
      })
      .then((incident) => {
        if (cancel || !incident) return;
        if (!incident.id) {
          setError('Incident could not be loaded.');
          setItem(null);
          return;
        }
        setItem(incident);
      })
      .catch((err: Error) => {
        if (cancel) return;
        setError(err.message || 'Incident could not be loaded.');
        setItem(null);
      })
      .finally(() => {
        if (!cancel) setLoading(false);
      });
    return () => {
      cancel = true;
    };
  }, [apiUrl, incidentId, router]);

  useEffect(() => {
    if (resolving) noteRef.current?.focus();
  }, [resolving]);

  const nextAction = item && canUpdate ? incidentNextAction(item.status) : '';

  const runAction = async (action: 'acknowledge' | 'resolve') => {
    if (busy) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      expireSession();
      return;
    }
    const note = recoveryNote.trim();
    if (action === 'resolve' && !note) {
      setActionError('Say how the service recovered before resolving.');
      noteRef.current?.focus();
      return;
    }
    setBusy(true);
    setActionError('');
    setNotice('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/incidents/${incidentId}/${action}`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify(action === 'resolve' ? { note } : {}),
      });
      if (response.status === 401) {
        expireSession();
        return;
      }
      const body = await response.json().catch(() => ({}));
      if (!response.ok) {
        throw new Error(typeof body.error === 'string' && body.error ? body.error : 'The incident could not be updated. Try again.');
      }
      setItem(normalizeIncident(body.incident));
      setResolving(false);
      setRecoveryNote('');
      setNotice(action === 'resolve' ? 'Incident resolved.' : 'Incident acknowledged.');
    } catch (err) {
      setActionError(err instanceof Error ? err.message : 'The incident could not be updated. Try again.');
    } finally {
      setBusy(false);
    }
  };

  const number = item?.incident_number || (incidentId ? recordReference('INC', incidentId) : 'Incident');

  return (
    <DevOpsLayout>
      <Head>
        <title>{number} · OpsTrellis</title>
      </Head>
      <div className="portal-page">
        <RecordActionHeader
          idLabel={
            <>
              {number}
              {item?.incident_number ? <CopyButton value={item.incident_number} label="incident number" /> : null}
            </>
          }
          title={item?.summary?.trim() || 'Incident'}
          badges={
            item ? (
              <>
                <StatusBadge kind="severity" value={severityToPriority(item.severity)} label={labelFor(severityToPriority(item.severity), ITSM_PRIORITIES)} />
                <StatusBadge
                  kind="status"
                  value={incidentStateValue(item.status) === 'cancelled' ? 'cancelled' : incidentLifecycleStep(item.status)}
                  label={labelFor(incidentStateValue(item.status), INCIDENT_STATES)}
                />
              </>
            ) : null
          }
          meta={loading ? 'Loading this incident.' : item ? (item.owner_user_id ? `Owner: ${personLabel(item.owner_username, 'Name unavailable')}` : 'Unassigned') : 'Incident record'}
          actions={
            <>
              {nextAction === 'acknowledge' ? (
                <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void runAction('acknowledge')}>
                  {busy ? 'Acknowledging…' : 'Acknowledge'}
                </button>
              ) : null}
              {nextAction === 'resolve' ? (
                <button type="button" className="btn btn-primary" disabled={busy} aria-expanded={resolving} aria-controls="incident-resolve" onClick={() => setResolving(true)}>
                  Resolve
                </button>
              ) : null}
              {incidentId > 0 ? (
                <Link href={`/incidents/${incidentId}/edit`} className="btn btn-secondary">
                  Edit
                </Link>
              ) : null}
              {incidentId > 0 ? (
                <Link href={`/incident-workspace?incident_id=${incidentId}`} className="btn btn-secondary">
                  Workspace
                </Link>
              ) : null}
              <Link href="/incidents" className="btn btn-secondary">
                Back to incidents
              </Link>
            </>
          }
        />
        {item ? (
          <StatusStepper steps={INCIDENT_LIFECYCLE_STEPS} current={incidentLifecycleStep(item.status)} label="Incident lifecycle" />
        ) : null}

        {error ? <div className="alert alert-error">{error}</div> : null}
        <div role="status">{notice ? <div className="alert alert-success">{notice}</div> : null}</div>
        {actionError ? <div className="alert alert-error" role="alert" id="incident-action-error">{actionError}</div> : null}
        {resolving && nextAction === 'resolve' ? (
          <form
            id="incident-resolve"
            className="portal-surface"
            style={{ marginBottom: 16 }}
            onSubmit={(event) => {
              event.preventDefault();
              void runAction('resolve');
            }}
          >
            <label className="label" htmlFor="incident-recovery-note">
              How did the service recover?
            </label>
            <textarea
              ref={noteRef}
              id="incident-recovery-note"
              className="input"
              rows={3}
              value={recoveryNote}
              onChange={(event) => setRecoveryNote(event.target.value)}
              aria-invalid={Boolean(actionError)}
              aria-describedby={actionError ? 'incident-action-error' : undefined}
              placeholder="For example: rolled back CHG0000123, error rate back to normal at 14:20."
            />
            <div className="ig-record-header__actions" style={{ marginTop: 12 }}>
              <button type="submit" className="btn btn-primary" disabled={busy}>
                {busy ? 'Resolving…' : 'Resolve incident'}
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                disabled={busy}
                onClick={() => {
                  setResolving(false);
                  setActionError('');
                }}
              >
                Cancel
              </button>
            </div>
          </form>
        ) : null}
        {loading ? <p className="work-empty">Loading incident…</p> : null}

        {!loading && item ? (
          <section className="work-board" aria-label="Incident record">
            <div className="request-facts">
              <div>
                <span>Reference</span>
                <strong>{number}</strong>
              </div>
              <div>
                <span>Linked request</span>
                <strong>{item.request_id ? recordReference('REQ', item.request_id) : 'Not linked'}</strong>
              </div>
              <div>
                <span>Service</span>
                <strong>{item.request_service || '—'}</strong>
              </div>
              <div>
                <span>Source</span>
                <strong>
                  {item.source === 'alert'
                    ? `${item.alert_source || 'alert'}${item.fingerprint ? ` · ${item.fingerprint}` : ''}`
                    : item.source || 'Unknown'}
                </strong>
              </div>
              <div>
                <span>Suspected change</span>
                <strong>
                  {item.suspected_change_id ? (
                    <Link href={`/changes/${item.suspected_change_id}`}>
                      {item.suspected_change_number || recordReference('CHG', item.suspected_change_id)}
                    </Link>
                  ) : (
                    'Not linked'
                  )}
                </strong>
              </div>
              <div>
                <span>Caller</span>
                <strong>{item.caller_username || '—'}</strong>
              </div>
              <div>
                <span>Category</span>
                <strong>{[item.category, item.subcategory].filter(Boolean).join(' / ') || '—'}</strong>
              </div>
              <div>
                <span>Escalation</span>
                <strong>{item.escalation_level || '—'}</strong>
              </div>
              <ITSMClock sla={item.sla} />
            </div>

            <IncidentRecentChanges
              incidentId={item.id}
              linkedChangeId={item.suspected_change_id || undefined}
              onLinked={(changeId, changeNumber) => {
                setItem((current) =>
                  current
                    ? {
                        ...current,
                        suspected_change_id: changeId,
                        suspected_change_number:
                          changeNumber || current.suspected_change_number || recordReference('CHG', changeId),
                      }
                    : current,
                );
              }}
            />

            {['resolved', 'closed', 'cancelled'].includes(incidentStateValue(item.status)) ? null : <IncidentSimilar incidentId={item.id} />}

            {item.notes ? (
              <section className="portal-surface" style={{ marginTop: 16 }}>
                <h2 className="portal-surface__title">Notes</h2>
                <p style={{ whiteSpace: 'pre-wrap' }}>{item.notes}</p>
              </section>
            ) : null}

            {item.conference_url || item.conference_notes ? (
              <section className="portal-surface" style={{ marginTop: 16 }}>
                <h2 className="portal-surface__title">Conference</h2>
                {item.conference_url ? (
                  <p>
                    <a href={item.conference_url} target="_blank" rel="noreferrer">
                      {item.conference_url}
                    </a>
                  </p>
                ) : null}
                {item.conference_notes ? <p style={{ whiteSpace: 'pre-wrap' }}>{item.conference_notes}</p> : null}
              </section>
            ) : null}

            {item.parent_incident_id || (item.child_incidents && item.child_incidents.length > 0) ? (
              <section className="portal-surface" style={{ marginTop: 16 }}>
                <h2 className="portal-surface__title">Related incidents</h2>
                {item.parent_incident_id ? (
                  <p>
                    Parent:{' '}
                    <Link href={`/incidents/${item.parent_incident_id}`}>
                      {item.parent_incident_number || recordReference('INC', item.parent_incident_id)}
                    </Link>
                  </p>
                ) : null}
                {item.child_incidents?.length ? (
                  <ul>
                    {item.child_incidents.map((child) => (
                      <li key={child.id}>
                        <Link href={`/incidents/${child.id}`}>
                          {child.incident_number || recordReference('INC', child.id)}
                        </Link>
                        {child.summary ? ` · ${child.summary}` : ''}
                        {child.status ? ` · ${child.status}` : ''}
                      </li>
                    ))}
                  </ul>
                ) : null}
              </section>
            ) : null}

            {item.problem_id ? (
              <p style={{ marginTop: 16 }}>
                Linked problem: <Link href={`/problems/${item.problem_id}`}>{recordReference('PRB', item.problem_id)}</Link>
              </p>
            ) : null}
          </section>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
