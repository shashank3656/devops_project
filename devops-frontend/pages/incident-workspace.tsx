import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useRef, useState } from 'react';
import { Counts, EmptyState, NothingFound, FilterBar, options, StatusBadge, formatOperationalTime } from '@infragate/ui';
import DevOpsLayout from '../components/DevOpsLayout';
import { useApiUrl } from '../context/ApiUrlContext';
import { incidentAddress } from '../lib/incidentEdit';
import { incidentStateLabel, personLabel, priorityLabel, severityToPriority } from '../lib/itsm';
import { asRecord, getString } from '../lib/payload';
import { recordReference } from '../lib/recordRef';
import { expireSession } from '../lib/sessionExpiry';

type Row = {
  id: number;
  incident_number?: string;
  project_name?: string;
  request_env?: string;
  request_service?: string;
  service?: string;
  environment?: string;
  severity: string;
  status: string;
  owner_username?: string;
  summary: string;
  updated_at: string;
};
type Workspace = {
  projects?: { id: number; name: string; code?: string }[];
  summary?: { open_incidents: number; critical_incidents: number; postmortem_drafts: number; completed_postmortems: number };
  incidents?: Row[];
};

const STATES = ['open', 'acknowledged', 'investigating', 'mitigating', 'resolved', 'closed'];

/** Finds incidents whose review needs work. Each one opens on its own page. */
export default function IncidentReviewsPage() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const [workspace, setWorkspace] = useState<Workspace | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const latest = useRef(0);
  const one = (value: string | string[] | undefined) => (Array.isArray(value) ? value[0] : value) || '';
  const incident = one(router.query.incident_id);
  const project = one(router.query.project_id);
  const status = one(router.query.status);

  const load = useCallback(async () => {
    const token = localStorage.getItem('devops_token');
    if (!token) {
      expireSession();
      return;
    }
    const turn = ++latest.current;
    setLoading(true);
    setError('');
    const query = new URLSearchParams();
    if (project) query.set('project_id', project);
    if (status) query.set('status', status);
    try {
      const response = await fetch(`${apiUrl}/api/devops/incident-workspace?${query.toString()}`, { headers: { Authorization: `Bearer ${token}` } });
      if (turn !== latest.current) return;
      if (response.status === 401) {
        expireSession();
        return;
      }
      const body = asRecord(await response.json().catch(() => ({})));
      if (turn !== latest.current) return;
      if (!response.ok) throw new Error(getString(body.error, 'Incident reviews could not be loaded.'));
      setWorkspace(asRecord(body.workspace) as Workspace);
    } catch (err) {
      if (turn === latest.current) setError(err instanceof Error ? err.message : 'Incident reviews could not be loaded.');
    } finally {
      if (turn === latest.current) setLoading(false);
    }
  }, [apiUrl, project, status]);

  useEffect(() => {
    if (!router.isReady) return;
    // Links to one incident's workspace now open that incident.
    if (incident) void router.replace(incidentAddress(incident, 'review', window.location.hash));
    else void load();
  }, [incident, load, router]);

  const filter = (key: 'project_id' | 'status', value: string) => {
    const query = { ...router.query };
    if (value) query[key] = value;
    else delete query[key];
    void router.replace({ pathname: '/incident-workspace', query }, undefined, { shallow: true });
  };

  if (incident) return <p className="work-empty">Opening the incident…</p>;
  const rows = workspace?.incidents || [];
  const counts = workspace?.summary;

  return (
    <DevOpsLayout>
      <Head>
        <title>Incident reviews - OpsTrellis</title>
      </Head>
      <div className="portal-page">
        <div className="portal-page__header">
          <div>
            <h1 className="portal-page__title">Incident reviews</h1>
            <p className="portal-page__subtitle">Open an incident to read what happened, write its review and follow up on the actions.</p>
          </div>
          <div className="portal-page__actions">
            <Link href="/incidents" className="btn btn-secondary">
              Incidents
            </Link>
          </div>
        </div>
        {error ? (
          <div className="alert alert-error" role="alert">
            {error}{' '}
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => void load()}>
              Try again
            </button>
          </div>
        ) : null}
        {counts ? (
          <Counts
            label="Incident review counts"
            items={[
              { label: 'Open incidents', value: counts.open_incidents, act: true },
              { label: 'Critical', value: counts.critical_incidents, act: true },
              { label: 'Reviews to finish', value: counts.postmortem_drafts, act: true },
              { label: 'Reviews completed', value: counts.completed_postmortems },
            ]}
          />
        ) : null}
        <section className="portal-surface incident-section" aria-label="Incidents to review">
          <FilterBar
            noun="incident"
            count={loading ? null : rows.length}
            fields={[
              { key: 'project', label: 'Project', value: project, options: (workspace?.projects || []).map((entry) => ({ value: String(entry.id), label: entry.code ? `${entry.name} (${entry.code})` : entry.name })), onChange: (value) => filter('project_id', value) },
              { key: 'status', label: 'State', value: status, options: options(STATES, (item) => item[0].toUpperCase() + item.slice(1)), onChange: (value) => filter('status', value) },
            ]}
            old={
              <div className="incident-reviews__filters">
                <label className="label">
                  Project
                  <select className="input" value={project} onChange={(event) => filter('project_id', event.target.value)}>
                    <option value="">All projects</option>
                    {(workspace?.projects || []).map((entry) => (
                      <option key={entry.id} value={entry.id}>
                        {entry.name}
                        {entry.code ? ` (${entry.code})` : ''}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="label">
                  State
                  <select className="input" value={status} onChange={(event) => filter('status', event.target.value)}>
                    <option value="">All states</option>
                    {STATES.map((state) => (
                      <option key={state} value={state}>
                        {state[0].toUpperCase() + state.slice(1)}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
            }
          />
          {loading && !workspace ? <p className="work-empty">Loading incident reviews…</p> : null}
          {workspace && !rows.length && (project || status) ? (
            <NothingFound nouns="incidents" onClear={() => {
              const query = { ...router.query };
              delete query.project_id;
              delete query.status;
              void router.replace({ pathname: '/incident-workspace', query }, undefined, { shallow: true });
            }} />
          ) : null}
          {workspace && !rows.length && !project && !status ? (
            <EmptyState
              title="No incidents to review"
              body="An incident appears here after someone reports it. Its review starts from there."
              action={<Link href="/incidents" className="btn btn-secondary">Open incidents</Link>}
            />
          ) : null}
          <ul className="incident-list">
            {rows.map((row) => (
              <li key={row.id}>
                <div className="incident-reviews__row">
                  <Link href={`/incidents/${row.id}#review`}>
                    {row.incident_number || recordReference('INC', row.id)} · {row.summary || 'No summary'}
                  </Link>
                  <StatusBadge kind="severity" value={severityToPriority(row.severity)} label={priorityLabel(row.severity)} />
                  <StatusBadge kind="status" value={row.status} label={incidentStateLabel(row.status)} />
                </div>
                <p className="incident-muted">
                  {[row.project_name || 'No project', row.service || row.request_service || 'No service', row.environment || row.request_env, `Owner: ${personLabel(row.owner_username, 'Unassigned')}`, `Updated ${formatOperationalTime(row.updated_at)}`]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              </li>
            ))}
          </ul>
        </section>
      </div>
    </DevOpsLayout>
  );
}
