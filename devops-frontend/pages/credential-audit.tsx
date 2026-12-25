import { useCallback, useEffect, useState } from 'react';
import { useRouter } from 'next/router';
import Head from 'next/head';
import Link from 'next/link';
import CalendarDateInput from '../components/CalendarDateInput';
import { Counts, EmptyState, FilterBar, exactTimeTitle, formatCalendarDate, formatShortTime, options } from '@infragate/ui';
import DevOpsLayout from '../components/DevOpsLayout';
import { useApiUrl } from '../context/ApiUrlContext';
import { asRecord, getString } from '../lib/payload';

const DEVOPS_TOKEN_KEY = 'devops_token';

interface CredentialAuditEntry {
  id: number;
  request_id?: number;
  project_id?: number;
  project_name?: string;
  project_code?: string;
  cloud: string;
  credential_type: string;
  team: string;
  env: string;
  created_by_user_id?: number;
  created_by_username?: string;
  approved_by_user_id?: number;
  approved_by_username?: string;
  created_at: string;
}

interface ProjectSummary {
  id: number;
  name: string;
  code: string;
}

interface ExpiryTrackerSummary {
  total_items: number;
  actionable_count: number;
  acknowledged_count: number;
  in_progress_count: number;
  rotated_count: number;
  credential_items: number;
  secret_items: number;
  certificate_items: number;
  expired_count: number;
  expiring_within_30_days: number;
  expiring_within_60_days: number;
  healthy_count: number;
}

interface ExpiryTrackerItem {
  item_key: string;
  category: string;
  source: string;
  project_id?: number;
  project_name?: string;
  project_code?: string;
  cloud?: string;
  environment?: string;
  cluster_name?: string;
  namespace?: string;
  resource_name: string;
  resource_type: string;
  owner?: string;
  created_at?: string;
  expires_at?: string;
  days_remaining: number;
  status: string;
  recommendation: string;
  workflow_state: string;
  workflow_note?: string;
  workflow_updated_at?: string;
  workflow_updated_by_username?: string;
}

interface ExpiryTrackerPayload {
  summary: ExpiryTrackerSummary;
  items: ExpiryTrackerItem[];
}

export default function CredentialAuditPage() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const [activePanel, setActivePanel] = useState<'audit' | null>(null);
  const [entries, setEntries] = useState<CredentialAuditEntry[]>([]);
  const [expiryTracker, setExpiryTracker] = useState<ExpiryTrackerPayload | null>(null);
  const [projects, setProjects] = useState<ProjectSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [workflowSavingKey, setWorkflowSavingKey] = useState('');
  const [cloudFilter, setCloudFilter] = useState('');
  const [projectId, setProjectId] = useState('');
  const [fromDate, setFromDate] = useState('');
  const [toDate, setToDate] = useState('');

  const selectedProject = projectId
    ? projects.find((project) => String(project.id) === projectId) || null
    : null;
  const hasActiveScope = Boolean(cloudFilter || projectId || fromDate || toDate);

  const fetchEntries = useCallback(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      router.replace('/login');
      return;
    }
    setLoading(true);
    setError('');
    setNotice('');
    setExpiryTracker(null);
    const params = new URLSearchParams();
    params.set('limit', '100');
    if (cloudFilter) params.set('cloud', cloudFilter);
    if (projectId) params.set('project_id', projectId);
    if (fromDate) params.set('from', fromDate);
    if (toDate) params.set('to', toDate);
    fetch(`${apiUrl}/api/devops/credential-audit?${params}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then((res) => {
        if (res.status === 401) {
          router.replace('/login');
          return null;
        }
        return res.json().catch(() => ({}));
      })
      .then((rawData) => {
        const data = asRecord(rawData);
        setEntries(Array.isArray(data.entries) ? (data.entries as CredentialAuditEntry[]) : []);
        const tracker = data.expiry_tracker;
        setExpiryTracker(tracker && typeof tracker === 'object' ? (tracker as ExpiryTrackerPayload) : null);
        const nextError = getString(data.error);
        if (nextError) setError(nextError);
      })
      .catch(() => setError('Failed to load credential audit'))
      .finally(() => setLoading(false));
  }, [router, apiUrl, cloudFilter, projectId, fromDate, toDate]);

  useEffect(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    fetch(`${apiUrl}/api/devops/projects`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then((res) => (res.ok ? res.json() : null))
      .then((rawData) => {
        const data = asRecord(rawData);
        setProjects(Array.isArray(data.projects) ? (data.projects as ProjectSummary[]) : []);
      })
      .catch(() => setProjects([]));
  }, [apiUrl]);

  useEffect(() => {
    fetchEntries();
  }, [fetchEntries]);

  const exportCsv = () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    const params = new URLSearchParams();
    params.set('format', 'csv');
    if (cloudFilter) params.set('cloud', cloudFilter);
    if (projectId) params.set('project_id', projectId);
    if (fromDate) params.set('from', fromDate);
    if (toDate) params.set('to', toDate);
    fetch(`${apiUrl}/api/devops/credential-audit?${params}`, { headers: { Authorization: `Bearer ${token}` } })
      .then((response) => response.text())
      .then((csv) => {
        const blob = new Blob([csv], { type: 'text/csv' });
        const url = URL.createObjectURL(blob);
        const anchor = document.createElement('a');
        anchor.href = url;
        anchor.download = `credential-audit-${new Date().toISOString().slice(0, 10)}.csv`;
        anchor.click();
        URL.revokeObjectURL(url);
      })
      .catch(() => {});
  };

  const statusLabel = (status?: string): string => ({ expired: 'Expired', expiring_30d: 'Within 30 days', expiring_60d: 'Within 60 days', healthy: 'Healthy' })[status || ''] || (status || 'Unknown').replace(/_/g, ' ');
  const statusTone = (status?: string): string => ({ expired: 'danger', expiring_30d: 'medium', expiring_60d: 'medium' })[status || ''] || 'neutral';
  const workflowTone = (state?: string): string => ({ acknowledged: 'info', in_progress: 'info', rotated: 'low' })[state || ''] || 'neutral';

  const workflowLabel = (state?: string): string => {
    switch (state) {
      case 'acknowledged':
        return 'Acknowledged';
      case 'in_progress':
        return 'In progress';
      case 'rotated':
        return 'Rotated';
      default:
        return 'Open';
    }
  };

  const updateWorkflow = async (item: ExpiryTrackerItem, nextState: string) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      router.replace('/login');
      return;
    }

    const nextLabel = workflowLabel(nextState);
    const defaultNote =
      nextState === 'rotated'
        ? 'Rotation completed'
        : nextState === 'in_progress'
          ? 'Rotation work started'
          : nextState === 'acknowledged'
            ? 'Owner notified'
            : 'Reopened for follow-up';
    const note = window.prompt(`Add a note for "${nextLabel}"`, item.workflow_note || defaultNote);
    if (note === null) {
      return;
    }

    setWorkflowSavingKey(item.item_key);
    setError('');
    setNotice('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/expiry-tracker/actions`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${token}`,
        },
        body: JSON.stringify({
          item_key: item.item_key,
          workflow_state: nextState,
          note,
        }),
      });
      if (response.status === 401) {
        router.replace('/login');
        return;
      }
      const payload = asRecord(await response.json().catch(() => ({})));
      if (!response.ok) {
        throw new Error(getString(payload.error, 'Failed to update expiry workflow'));
      }
      setNotice(`Workflow updated: ${item.resource_name} is now ${nextLabel.toLowerCase()}.`);
      fetchEntries();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update expiry workflow');
    } finally {
      setWorkflowSavingKey('');
    }
  };

  return (
    <>
      <Head>
        <title>Credential Audit - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <div className="portal-page">
          <header className="portal-page__header">
            <div className="portal-page__header-main">
              <span className="portal-page__eyebrow">Credential Audit</span>
              <h1 className="portal-page__title">Secrets & Certificates</h1>
              <p className="portal-page__subtitle">
                Track expiry risk first with compact filters, then open the raw audit log only when you need deeper evidence.
              </p>
            </div>
            <div className="portal-page__actions">
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => setActivePanel((current) => (current === 'audit' ? null : 'audit'))}
              >
                {activePanel === 'audit' ? 'Hide audit log' : 'Open audit log'}
              </button>
              <button type="button" className="btn btn-primary" onClick={exportCsv}>
                Export CSV
              </button>
            </div>
          </header>

          <section className="portal-surface portal-surface--tight">
            <FilterBar
              noun="entry"
              nouns="entries"
              count={loading || (error && !entries.length) ? null : entries.length}
              fields={[
                { key: 'cloud', label: 'Cloud', value: cloudFilter, options: options(['AWS', 'GCP', 'Azure']), onChange: setCloudFilter },
                { key: 'project', label: 'Project', value: projectId, options: projects.map((project) => ({ value: String(project.id), label: project.code ? `${project.name} (${project.code})` : project.name })), onChange: setProjectId },
                { key: 'from', label: 'From date', value: fromDate, kind: 'date', onChange: setFromDate },
                { key: 'to', label: 'To date', value: toDate, kind: 'date', onChange: setToDate },
              ]}
              actions={<button type="button" className="btn btn-secondary" onClick={fetchEntries}>Refresh</button>}
              old={
                <div className="portal-toolbar">
                  <div className="portal-toolbar__group">
                    <div className="portal-toolbar__item">
                      <label className="credential-audit-label" htmlFor="credential-audit-cloud-filter">Cloud</label>
                      <select
                        id="credential-audit-cloud-filter"
                        value={cloudFilter}
                        onChange={(event) => setCloudFilter(event.target.value)}
                        className="input"
                      >
                        <option value="">All</option>
                        <option value="AWS">AWS</option>
                        <option value="GCP">GCP</option>
                        <option value="Azure">Azure</option>
                      </select>
                    </div>
                    <div className="portal-toolbar__item">
                      <label className="credential-audit-label" htmlFor="credential-audit-project-filter">Project</label>
                      <select
                        id="credential-audit-project-filter"
                        value={projectId}
                        onChange={(event) => setProjectId(event.target.value)}
                        className="input"
                      >
                        <option value="">All projects</option>
                        {projects.map((project) => (
                          <option key={project.id} value={project.id}>
                            {project.name}{project.code ? ` (${project.code})` : ''}
                          </option>
                        ))}
                      </select>
                    </div>
                    <div className="portal-toolbar__item">
                      <label className="credential-audit-label" htmlFor="credential-audit-from-date">From date</label>
                      <CalendarDateInput id="credential-audit-from-date" value={fromDate} onChange={setFromDate} />
                    </div>
                    <div className="portal-toolbar__item">
                      <label className="credential-audit-label" htmlFor="credential-audit-to-date">To date</label>
                      <CalendarDateInput id="credential-audit-to-date" value={toDate} onChange={setToDate} />
                    </div>
                  </div>
                  <div className="portal-page__actions">
                    <button type="button" className="btn btn-secondary" onClick={fetchEntries}>
                      Refresh
                    </button>
                    {hasActiveScope ? (
                      <button
                        type="button"
                        className="btn btn-secondary"
                        onClick={() => {
                          setCloudFilter('');
                          setProjectId('');
                          setFromDate('');
                          setToDate('');
                        }}
                      >
                        Clear
                      </button>
                    ) : null}
                  </div>
                </div>
              }
            />
          </section>

          {error && <div className="alert alert-error">{error}</div>}
          {notice && <div className="alert alert-success">{notice}</div>}
          {hasActiveScope ? (
            <div className="alert alert-info">
              <div className="credential-audit__scope-row">
                <span>
                  Reviewing
                  {cloudFilter ? <> <strong>{cloudFilter}</strong></> : <> all clouds</>}
                  {selectedProject ? <> for <strong>{selectedProject.name}{selectedProject.code ? ` (${selectedProject.code})` : ''}</strong></> : <> across all projects</>}
                  {fromDate || toDate ? <> with a custom date range</> : null}.
                </span>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={() => {
                    setCloudFilter('');
                    setProjectId('');
                    setFromDate('');
                    setToDate('');
                  }}
                >
                  Clear filters
                </button>
              </div>
            </div>
          ) : null}

          {expiryTracker ? (
            <>
              <section className="portal-surface">
                <div className="portal-surface__header">
                  <div>
                    <span className="portal-surface__eyebrow">Expiry Tracker</span>
                    <h2 className="portal-surface__title">Expiry watchlist</h2>
                    <p className="portal-surface__subtitle">
                      Focus on stored credential and secret review windows. Public TLS endpoints and domain registration expiry live in <Link href="/certificates">Certificates & domains</Link>.
                    </p>
                  </div>
                </div>
                <Counts
                  label="Secret expiry counts"
                  items={[
                    { label: 'Tracked', value: expiryTracker.summary.total_items },
                    { label: 'To act on', value: expiryTracker.summary.actionable_count, act: true },
                    { label: 'Expired', value: expiryTracker.summary.expired_count, act: true },
                    { label: 'Within 30 days', value: expiryTracker.summary.expiring_within_30_days, act: true },
                    { label: 'Within 60 days', value: expiryTracker.summary.expiring_within_60_days },
                    { label: 'In progress', value: expiryTracker.summary.in_progress_count },
                    { label: 'Rotated', value: expiryTracker.summary.rotated_count },
                  ]}
                />
              </section>

              <section className="portal-surface portal-surface--table">
                <div className="portal-surface__header">
                  <div>
                    <span className="portal-surface__eyebrow">Rotation Queue</span>
                    <h2 className="portal-surface__title">Priority items</h2>
                  </div>
                </div>
                <div className="table-wrap">
                  <table className="credential-audit-table">
                    <thead>
                      <tr>
                        <th>Resource</th>
                        <th>Where</th>
                        <th>Expires</th>
                        <th>Progress</th>
                        <th>Recommendation</th>
                        <th>Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {expiryTracker.items.map((item) => {
                        const saving = workflowSavingKey === item.item_key;
                        return (
                          <tr key={`${item.category}-${item.resource_name}-${item.namespace || item.project_code || 'global'}`}>
                            <td>
                              <strong>{item.resource_name}</strong>
                              <div className="credential-audit__meta credential-audit__meta--minor">{[item.resource_type, item.category].filter(Boolean).join(' · ')}</div>
                            </td>
                            <td>
                              {item.project_name ? <strong>{item.project_name}{item.project_code ? ` (${item.project_code})` : ''}</strong> : null}
                              <div className="credential-audit__meta credential-audit__meta--minor">
                                {[item.cloud, item.environment, item.namespace || item.cluster_name].filter(Boolean).join(' · ') || (item.project_name ? '' : 'Not recorded')}
                              </div>
                            </td>
                            <td>
                              <span className={`ig-chip ig-chip--${statusTone(item.status)}`}>{statusLabel(item.status)}</span>
                              <div className="credential-audit__meta credential-audit__meta--minor">
                                {item.expires_at ? `${formatCalendarDate(item.expires_at)}${item.status === 'expired' ? '' : ` · ${item.days_remaining} days left`}` : 'No expiry date recorded'}
                              </div>
                            </td>
                            <td>
                              <span className={`ig-chip ig-chip--${workflowTone(item.workflow_state)}`}>{workflowLabel(item.workflow_state)}</span>
                              <div className="credential-audit__meta credential-audit__meta--minor credential-audit__note" title={exactTimeTitle(item.workflow_updated_at)}>
                                {[item.workflow_note, item.workflow_updated_at ? formatShortTime(item.workflow_updated_at) : '', item.workflow_updated_by_username ? `by ${item.workflow_updated_by_username}` : ''].filter(Boolean).join(' · ')}
                              </div>
                            </td>
                            <td className="credential-audit__recommendation-col">{item.recommendation}</td>
                            <td className="credential-audit__actions-col">
                              <div className="credential-audit__action-row">
                                {item.workflow_state !== 'acknowledged' ? (
                                  <button type="button" className="btn btn-secondary btn-sm" disabled={saving} onClick={() => updateWorkflow(item, 'acknowledged')}>
                                    {saving ? 'Saving...' : 'Acknowledge'}
                                  </button>
                                ) : null}
                                {item.workflow_state !== 'in_progress' ? (
                                  <button type="button" className="btn btn-secondary btn-sm" disabled={saving} onClick={() => updateWorkflow(item, 'in_progress')}>
                                    {saving ? 'Saving...' : 'Start rotation'}
                                  </button>
                                ) : null}
                                {item.workflow_state !== 'rotated' ? (
                                  <button type="button" className="btn btn-secondary btn-sm" disabled={saving} onClick={() => updateWorkflow(item, 'rotated')}>
                                    {saving ? 'Saving...' : 'Mark rotated'}
                                  </button>
                                ) : null}
                                {item.workflow_state !== 'open' ? (
                                  <button type="button" className="btn btn-secondary btn-sm" disabled={saving} onClick={() => updateWorkflow(item, 'open')}>
                                    {saving ? 'Saving...' : 'Reopen'}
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
              </section>
            </>
          ) : null}

          {activePanel === 'audit' ? (
            loading ? (
              <section className="portal-surface">
                <div className="portal-surface__header">
                  <div>
                    <span className="portal-surface__eyebrow">Audit log</span>
                    <h2 className="portal-surface__title">Credential creation history</h2>
                  </div>
                  <div className="portal-page__actions">
                    <button type="button" className="btn btn-secondary" onClick={() => setActivePanel(null)}>
                      Close
                    </button>
                  </div>
                </div>
                <div className="portal-empty">
                  <p>Loading credential audit...</p>
                </div>
              </section>
            ) : entries.length === 0 ? (
              <section className="portal-surface">
                <div className="portal-surface__header">
                  <div>
                    <span className="portal-surface__eyebrow">Audit log</span>
                    <h2 className="portal-surface__title">Credential creation history</h2>
                  </div>
                  <div className="portal-page__actions">
                    <button type="button" className="btn btn-secondary" onClick={() => setActivePanel(null)}>
                      Close
                    </button>
                  </div>
                </div>
                <EmptyState
                  title="No credential audit entries yet"
                  body="An entry is added when a request creates a credential. The secret value is never shown."
                  action={<Link href="/tickets" className="btn btn-secondary btn-sm">Open requests</Link>}
                />
              </section>
            ) : (
            <section className="portal-surface portal-surface--table">
              <div className="portal-surface__header">
                <div>
                  <span className="portal-surface__eyebrow">Audit log</span>
                  <h2 className="portal-surface__title">Credential creation history</h2>
                  <p className="portal-surface__subtitle">
                    Review the raw evidence only when you need to trace who created, approved, and linked a credential request.
                  </p>
                </div>
                <div className="portal-page__actions">
                  <button type="button" className="btn btn-secondary" onClick={() => setActivePanel(null)}>
                    Close
                  </button>
                </div>
              </div>
              <div className="table-wrap">
                <table className="credential-audit-table">
                  <thead>
                    <tr>
                      <th>Date</th>
                      <th>Cloud</th>
                      <th>Project</th>
                      <th>Credential type</th>
                      <th>Team</th>
                      <th>Env</th>
                      <th>Request author</th>
                      <th>Approved by</th>
                      <th>Request</th>
                    </tr>
                  </thead>
                  <tbody>
                    {entries.map((entry) => {
                      const cloudBadgeClass = `credential-audit-cloud-badge credential-audit-cloud-badge--${entry.cloud.toLowerCase()}`;
                      return (
                        <tr key={entry.id}>
                          <td className="credential-audit__date-col credential-audit__meta credential-audit__meta--minor">
                            {new Date(entry.created_at).toLocaleString()}
                          </td>
                          <td>
                            <span className={cloudBadgeClass}>
                              {entry.cloud}
                            </span>
                          </td>
                          <td>
                            {entry.project_name ? (
                              <div className="credential-audit__stack">
                                <strong>{entry.project_name}</strong>
                                {entry.project_code ? <div className="credential-audit__meta credential-audit__meta--minor">{entry.project_code}</div> : null}
                              </div>
                            ) : (
                              '-'
                            )}
                          </td>
                          <td>{entry.credential_type}</td>
                          <td>{entry.team || '-'}</td>
                          <td>{entry.env || '-'}</td>
                          <td>{entry.created_by_username || '-'}</td>
                          <td>{entry.approved_by_username || '-'}</td>
                          <td>
                            {entry.request_id ? (
                              <Link
                                href={`/tickets?id=${entry.request_id}${entry.project_id ? `&project_id=${entry.project_id}` : ''}`}
                                className="credential-audit-link"
                                title="View request"
                              >
                                #{entry.request_id}
                              </Link>
                            ) : (
                              '-'
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </section>
            )
          ) : null}
        </div>
      </DevOpsLayout>
    </>
  );
}
