import { useCallback, useEffect, useMemo, useState } from 'react';
import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import {
  Button,
  EmptyState,
  BulkBar,
  DataTable,
  FreshnessIndicator,
  LoadState,
  PORTAL_LOAD_TIMEOUT_MS,
  buildPortalApiUrl,
  portalFetch,
  type DataTableColumn,
  type LoadFailure,
  type RowKey,
} from '@infragate/ui';
import DevOpsLayout from '../components/DevOpsLayout';
import MoreMenu from '../components/MoreMenu';
import ProjectPanel from '../components/ProjectPanel';
import { useApiUrl } from '../context/ApiUrlContext';
import { asRecord, getString } from '../lib/payload';
import { approvalText, plural, readProject, servicesText, stageOf, summaryText } from '../lib/projectList';
import type { Project, TeamOption } from '../lib/projectList';
import { expireIfUnauthorized, expireSession } from '../lib/sessionExpiry';

const DEVOPS_TOKEN_KEY = 'devops_token';
const DEVOPS_USER_KEY = 'devops_user';

const DEFAULT_ENVIRONMENTS = ['dev', 'uat', 'prod'];

export default function DevOpsProjectsPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [activePanel, setActivePanel] = useState<'bulk-import' | 'bulk-access' | null>(null);
  const [projects, setProjects] = useState<Project[]>([]);
  const [portalTeams, setPortalTeams] = useState<TeamOption[]>([]);
  const [ownerTeams, setOwnerTeams] = useState<TeamOption[]>([]);
  const [openId, setOpenId] = useState<number | null>(null);
  const [selectedProjectIds, setSelectedProjectIds] = useState<number[]>([]);
  const [bulkTeamIds, setBulkTeamIds] = useState<number[]>([]);
  const [bulkEnvironments, setBulkEnvironments] = useState<string[]>([...DEFAULT_ENVIRONMENTS]);
  const [bulkAction, setBulkAction] = useState<'grant' | 'replace' | 'revoke'>('grant');
  const [bulkSaving, setBulkSaving] = useState(false);
  const [bulkInput, setBulkInput] = useState('');
  const [bulkImporting, setBulkImporting] = useState(false);
  const [bulkResults, setBulkResults] = useState<Array<{ index: number; project?: { id: number; name: string; code: string }; error?: string }>>([]);
  const [exporting, setExporting] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadFailure, setLoadFailure] = useState<LoadFailure | null>(null);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [error, setError] = useState('');
  const [teamOptionsError, setTeamOptionsError] = useState('');
  const [notice, setNotice] = useState('');

  const clearSessionAndRedirect = () => {
    localStorage.removeItem(DEVOPS_TOKEN_KEY);
    localStorage.removeItem(DEVOPS_USER_KEY);
    expireSession();
  };

  const validateDevOpsSession = async (): Promise<string | null> => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return null;
    }

    const response = await portalFetch(buildPortalApiUrl(apiUrl, '/api/devops/me'), {
      token,
      timeoutMs: PORTAL_LOAD_TIMEOUT_MS,
    });
    if (expireIfUnauthorized(response.status)) return null;
    const data = asRecord(await response.json().catch(() => ({})));
    if (!response.ok || !data.user) {
      throw new Error(getString(data.error, 'Failed to validate DevOps session'));
    }
    localStorage.setItem(DEVOPS_USER_KEY, JSON.stringify(data.user));
    const nextToken = typeof data.token === 'string' && data.token.trim() ? data.token.trim() : token;
    localStorage.setItem(DEVOPS_TOKEN_KEY, nextToken);
    return nextToken;
  };

  const fetchProjectOptions = (token: string) => {
    return portalFetch(buildPortalApiUrl(apiUrl, '/api/devops/project-options'), {
      token,
      timeoutMs: PORTAL_LOAD_TIMEOUT_MS,
    })
      .then(async (res) => {
        if (expireIfUnauthorized(res.status)) return null;
        const data = asRecord(await res.json().catch(() => ({})));
        if (!res.ok) {
          throw new Error(getString(data.error, 'Failed to load team options'));
        }
        setPortalTeams(Array.isArray(data.portal_teams) ? (data.portal_teams as TeamOption[]) : []);
        setOwnerTeams(Array.isArray(data.owner_teams) ? (data.owner_teams as TeamOption[]) : []);
        setTeamOptionsError('');
        return data;
      })
      .catch((err: Error) => {
        setTeamOptionsError(err.message || 'Failed to load team options');
        return null;
      });
  };

  const fetchData = () => {
    setLoading(true);
    setError('');
    setLoadFailure(null);
    const projectsUrl = buildPortalApiUrl(apiUrl, '/api/devops/projects');
    void validateDevOpsSession()
      .then((token) => {
        if (!token) {
          setLoading(false);
          return null;
        }
        void fetchProjectOptions(token);
        return portalFetch(projectsUrl, { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS });
      })
      .then(async (res) => {
        if (!res) return null;
        if (expireIfUnauthorized(res.status)) return null;
        const data = asRecord(await res.json().catch(() => ({})));
        if (!res.ok) {
          setLoadFailure({
            label: 'projects',
            status: res.status,
            url: projectsUrl,
            message: getString(data.error, 'Failed to load projects'),
          });
          setProjects([]);
          return null;
        }
        setProjects(Array.isArray(data.projects) ? (data.projects as Project[]).map(readProject) : []);
        setLoadFailure(null);
        setUpdatedAt(new Date());
        if (!teamOptionsError) {
          setPortalTeams(Array.isArray(data.portal_teams) ? (data.portal_teams as TeamOption[]) : []);
          setOwnerTeams(
            Array.isArray(data.owner_teams)
              ? (data.owner_teams as TeamOption[])
              : Array.isArray(data.portal_teams)
                ? (data.portal_teams as TeamOption[])
                : [],
          );
        }
        return data;
      })
      .catch((err: Error) => {
        const timedOut = err?.name === 'AbortError';
        setLoadFailure({
          label: 'projects',
          status: timedOut ? 'timed out' : undefined,
          url: projectsUrl,
          message: timedOut ? 'timed out' : (err.message || 'Failed to load projects'),
        });
        setProjects([]);
      })
      .finally(() => setLoading(false));
  };

  useEffect(() => {
    fetchData();
  }, [apiUrl, router]);

  const selectedProjectKeys = useMemo(() => new Set<RowKey>(selectedProjectIds), [selectedProjectIds]);

  const projectColumns: DataTableColumn<Project>[] = [
    {
      id: 'project',
      header: 'Project',
      cell: (project) => (
        <div className="ig-cell-stack">
          <span className="ig-cell-title">{project.name}</span>
          <span className="ig-cell-meta">
            <span className="ig-mono">{project.code}</span> · {project.owner_team || 'No owner team'}
          </span>
        </div>
      ),
    },
    {
      id: 'stage',
      header: 'Stage',
      cell: (project) => (
        <span className={`ig-chip ig-chip--${stageOf(project).tone}`}>{stageOf(project).text}</span>
      ),
    },
    { id: 'services', header: 'Services', cell: (project) => servicesText(project.services) },
    { id: 'environments', header: 'Environments', cell: (project) => project.environments.join(', ') || 'None yet' },
    { id: 'access', header: 'Team access', cell: (project) => (project.team_access.length ? plural(project.team_access.length, 'team') : 'No team yet') },
    { id: 'approvals', header: 'Approval', cell: (project) => approvalText(project.approval_rules) },
  ];

  const showPanel = (panel: 'bulk-import' | 'bulk-access') => {
    setNotice('');
    setError('');
    setActivePanel(panel);
  };

  const closeProject = useCallback(() => setOpenId(null), []);

  const toggleBulkTeam = (teamID: number) => {
    setBulkTeamIds((current) =>
      current.includes(teamID) ? current.filter((id) => id !== teamID) : [...current, teamID],
    );
  };

  const toggleBulkEnvironment = (environment: string) => {
    setBulkEnvironments((current) =>
      current.includes(environment) ? current.filter((value) => value !== environment) : [...current, environment],
    );
  };

  const submitBulkTeamAccess = async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    if (selectedProjectIds.length === 0) {
      setError('Select at least one project for bulk team access.');
      return;
    }
    if (bulkTeamIds.length === 0) {
      setError('Select at least one team for bulk team access.');
      return;
    }
    if (bulkAction !== 'revoke' && bulkEnvironments.length === 0) {
      setError('Select at least one environment for grant or replace.');
      return;
    }
    setBulkSaving(true);
    setError('');
    setNotice('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/projects/team-access/bulk`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${token}`,
        },
        body: JSON.stringify({
          project_ids: selectedProjectIds,
          team_ids: bulkTeamIds,
          environments: bulkEnvironments,
          action: bulkAction,
        }),
      });
      if (response.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      const data = asRecord(await response.json().catch(() => ({})));
      if (!response.ok) {
        throw new Error(getString(data.error, 'Failed to apply bulk team access'));
      }
      setNotice(`Bulk ${bulkAction} applied to ${selectedProjectIds.length} project${selectedProjectIds.length === 1 ? '' : 's'}.`);
      fetchData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to apply bulk team access');
    } finally {
      setBulkSaving(false);
    }
  };

  const exportProjects = async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    setExporting(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/projects?format=csv`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      if (response.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      if (!response.ok) {
        const data = asRecord(await response.json().catch(() => ({})));
        throw new Error(getString(data.error, 'Failed to export projects'));
      }
      const blob = await response.blob();
      const url = window.URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = 'devops-projects.csv';
      anchor.click();
      window.URL.revokeObjectURL(url);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to export projects');
    } finally {
      setExporting(false);
    }
  };

  const submitBulkProjects = async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    setError('');
    setNotice('');
    setBulkResults([]);
    let parsedProjects: unknown;
    try {
      parsedProjects = JSON.parse(bulkInput);
    } catch {
      setError('Bulk onboarding input must be valid JSON.');
      return;
    }
    if (!Array.isArray(parsedProjects) || parsedProjects.length === 0) {
      setError('Bulk onboarding input must be a non-empty JSON array.');
      return;
    }
    setBulkImporting(true);
    try {
      const response = await fetch(`${apiUrl}/api/devops/projects/bulk`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${token}`,
        },
        body: JSON.stringify({ projects: parsedProjects }),
      });
      if (response.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      const data = asRecord(await response.json().catch(() => ({})));
      if (!response.ok && !Array.isArray(data.results)) {
        throw new Error(getString(data.error, 'Failed to import projects'));
      }
      const createdCount = typeof data.created_count === 'number' ? data.created_count : 0;
      const errorCount = typeof data.error_count === 'number' ? data.error_count : 0;
      setBulkResults(
        Array.isArray(data.results)
          ? (data.results as Array<{ index: number; project?: { id: number; name: string; code: string }; error?: string }>)
          : [],
      );
      setNotice(`Bulk onboarding finished: ${createdCount} created, ${errorCount} errors.`);
      if (createdCount > 0) {
        setBulkInput('');
        fetchData();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to import projects');
    } finally {
      setBulkImporting(false);
    }
  };


  return (
    <DevOpsLayout>
      <Head>
        <title>Projects - OpsTrellis</title>
      </Head>
      <div className="portal-page">
        <div className="portal-page__header">
          <div>
            <span className="portal-page__eyebrow">Infrastructure</span>
            <h1 className="portal-page__title">Projects</h1>
            <p className="portal-page__subtitle">
              Teams, clouds and environments with clear ownership.
            </p>
          </div>
          <div className="portal-page__actions">
            <FreshnessIndicator
              updatedAt={updatedAt}
              live={!loadFailure}
              loading={loading}
              onRefresh={() => fetchData()}
              label="Projects"
            />
            {loading || error || loadFailure || projects.length ? <button type="button" className={activePanel ? 'btn btn-secondary' : 'btn btn-primary'} onClick={() => void router.push('/projects/new')}>
              Onboard project
            </button> : null}
            <MoreMenu>
              <Button small onClick={() => void exportProjects()} disabled={exporting || projects.length === 0} title={projects.length === 0 ? 'No projects to export yet.' : undefined}>
                {exporting ? 'Exporting…' : 'Export CSV'}
              </Button>
              <Button small onClick={() => showPanel('bulk-import')}>Bulk import</Button>
              <Button small onClick={() => showPanel('bulk-access')}>Bulk team access</Button>
            </MoreMenu>
          </div>
        </div>


        {notice ? <div className="alert alert-success" role="status">{notice}</div> : null}
        {error && projects.length > 0 ? <div className="alert alert-error" role="alert">{error}</div> : null}
        {loadFailure && !loading ? <LoadState failure={loadFailure} onRetry={() => fetchData()} /> : null}

        {activePanel === 'bulk-import' && (
          <section className="portal-surface">
          <div className="portal-surface__header">
            <div>
              <span className="portal-surface__eyebrow">Bulk onboarding</span>
              <h2 className="portal-surface__title">Import multiple projects</h2>
              <p className="portal-surface__subtitle">
                Paste a JSON array of project definitions to onboard multiple catalogs, environments, clouds, and team mappings in one step.
              </p>
            </div>
            <div className="portal-page__actions">
              <button type="button" className="btn btn-secondary" onClick={() => setActivePanel(null)}>
                Close
              </button>
            </div>
          </div>
          <div className="form-group">
            <label className="label" htmlFor="projects-bulk-project-json">Bulk project JSON</label>
            <textarea id="projects-bulk-project-json"
              className="textarea"
              rows={10}
              value={bulkInput}
              onChange={(e) => setBulkInput(e.target.value)}
              placeholder={`[
  {
    "name": "Payments Core",
    "code": "payments-core",
    "description": "Shared payments infrastructure",
    "status": "active",
    "owner_team_id": 1,
    "environments": ["dev", "uat", "prod"],
    "clouds": ["aws"],
    "services": [{ "cloud": "aws", "service": "eks" }, { "cloud": "aws", "service": "rds" }],
    "team_access": [{ "team_id": 2, "environments": ["dev", "uat"] }],
    "approval_rules": [{ "environment": "prod", "require_manager_approval": true, "require_devops_approval": true }]
  }
]`}
            />
          </div>
          <div style={{ display: 'flex', gap: 12, alignItems: 'center', flexWrap: 'wrap' }}>
            <button type="button" className="btn btn-primary" onClick={() => void submitBulkProjects()} disabled={bulkImporting}>
              {bulkImporting ? 'Importing…' : 'Import projects'}
            </button>
            <span style={{ color: 'var(--text-muted)' }}>
              Use owner team IDs and portal team IDs from the existing team catalog.
            </span>
          </div>
          {bulkResults.length > 0 && (
            <div style={{ overflowX: 'auto', marginTop: 16 }}>
              <table className="templates-table">
                <thead>
                  <tr>
                    <th>Index</th>
                    <th>Result</th>
                    <th>Project</th>
                  </tr>
                </thead>
                <tbody>
                  {bulkResults.map((result) => (
                    <tr key={`bulk-result-${result.index}`}>
                      <td>{result.index + 1}</td>
                      <td>{result.error ? result.error : 'Created'}</td>
                      <td>{result.project ? `${result.project.name} (${result.project.code})` : '-'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          </section>
        )}

        {activePanel === 'bulk-access' && (
          <section id="bulk-access-panel" className="portal-surface">
          <div className="portal-surface__header">
            <div>
              <span className="portal-surface__eyebrow">Bulk access</span>
              <h2 className="portal-surface__title">Bulk team mapping editor</h2>
              <p className="portal-surface__subtitle">
                Select multiple projects, choose portal teams, then grant, replace, or revoke environment access in one action.
              </p>
            </div>
            <div className="portal-page__actions">
              <button type="button" className="btn btn-secondary" onClick={() => setActivePanel(null)}>
                Close
              </button>
            </div>
          </div>
          <div style={{ display: 'grid', gap: 16 }}>
            <div>
              <strong>Selected projects</strong>
              <p style={{ color: 'var(--text-secondary)', marginTop: 8 }}>
                {selectedProjectIds.length === 0 ? 'No projects selected yet.' : `${selectedProjectIds.length} project${selectedProjectIds.length === 1 ? '' : 's'} selected for bulk updates.`}
              </p>
            </div>
            <div>
              <strong>Portal teams</strong>
              <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', marginTop: 10 }}>
                {portalTeams.map((team) => (
                  <label key={`bulk-team-${team.id}`} style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                    <input type="checkbox" checked={bulkTeamIds.includes(team.id)} onChange={() => toggleBulkTeam(team.id)} />
                    <span>{team.name}</span>
                  </label>
                ))}
              </div>
            </div>
            <div>
              <strong>Environment scope</strong>
              <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', marginTop: 10 }}>
                {DEFAULT_ENVIRONMENTS.map((environment) => (
                  <label key={`bulk-env-${environment}`} style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                    <input type="checkbox" checked={bulkEnvironments.includes(environment)} onChange={() => toggleBulkEnvironment(environment)} disabled={bulkAction === 'revoke'} />
                    <span>{environment.toUpperCase()}</span>
                  </label>
                ))}
              </div>
            </div>
            <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'center' }}>
              <select aria-label="Bulk action" className="select" value={bulkAction} onChange={(e) => setBulkAction(e.target.value as 'grant' | 'replace' | 'revoke')}>
                <option value="grant">Grant environments</option>
                <option value="replace">Replace environments</option>
                <option value="revoke">Revoke team access</option>
              </select>
              <button type="button" className="btn btn-primary" onClick={() => void submitBulkTeamAccess()} disabled={bulkSaving}>
                {bulkSaving ? 'Applying…' : 'Apply bulk update'}
              </button>
            </div>
          </div>
          </section>
        )}

        <section className="portal-surface">
          <div className="portal-surface__header">
            <div>
              <span className="portal-surface__eyebrow">Catalog</span>
              <h2 className="portal-surface__title">Managed projects</h2>
              <p>{loading && projects.length === 0 ? 'Loading projects…' : loadFailure ? 'Unknown' : summaryText(projects)}</p>
              <p className="portal-surface__subtitle">Open a project to read or change it. People see a project only when their team has access.</p>
            </div>
          </div>

          {!loading && error && projects.length === 0 ? (
            <div className="alert alert-error" role="alert">{error}</div>
          ) : (
            <DataTable<Project>
              label="Managed projects"
              columns={projectColumns}
              rows={projects}
              rowKey={(project) => project.id}
              loading={loading}
              skeletonRows={6}
              selectable
              selectedKeys={selectedProjectKeys}
              onSelectionChange={(next) => setSelectedProjectIds(Array.from(next).map(Number))}
              onRowOpen={(project) => setOpenId(project.id)}
              empty={
                <EmptyState
                  title="No projects yet"
                  body="Onboard a project and choose its teams. Those teams can then raise requests for it."
                  action={<Link href="/projects/new" className="btn btn-primary">Onboard project</Link>}
                />
              }
            />
          )}
        </section>

        <ProjectPanel
          project={projects.find((project) => project.id === openId) || null}
          ownerTeams={ownerTeams}
          portalTeams={portalTeams}
          teamsError={teamOptionsError}
          onClose={closeProject}
          onSaved={(saved) => setProjects((current) => current.map((project) => (project.id === saved.id ? readProject(saved) : project)))}
        />

        <BulkBar count={selectedProjectIds.length} noun="project" onClear={() => setSelectedProjectIds([])}>
          <button
            type="button"
            className="btn btn-primary btn-sm"
            onClick={() => {
              setActivePanel('bulk-access');
              window.requestAnimationFrame(() =>
                document.getElementById('bulk-access-panel')?.scrollIntoView({ behavior: 'smooth', block: 'start' }),
              );
            }}
          >
            Edit team access
          </button>
        </BulkBar>
      </div>
    </DevOpsLayout>
  );
}
