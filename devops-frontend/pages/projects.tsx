import { useEffect, useMemo, useState } from 'react';
import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import {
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
import BlockedAction from '../components/BlockedAction';
import DevOpsLayout from '../components/DevOpsLayout';
import { useApiUrl } from '../context/ApiUrlContext';
import { asRecord, getString } from '../lib/payload';
import { expireIfUnauthorized, expireSession } from '../lib/sessionExpiry';
import { statTileValue } from '../lib/statDisplay';

const DEVOPS_TOKEN_KEY = 'devops_token';
const DEVOPS_USER_KEY = 'devops_user';

const CLOUD_OPTIONS = [
  { value: 'aws', label: 'AWS' },
  { value: 'azure', label: 'Azure' },
  { value: 'gcp', label: 'GCP' },
];

type ProjectStatus = 'active' | 'inactive' | 'archived';

interface TeamOption {
  id: number;
  name: string;
  slug: string;
  team_type?: string;
}

interface ProjectServiceOption {
  cloud: string;
  service: string;
}

interface ProjectApprovalRule {
  environment: string;
  require_manager_approval: boolean;
  require_devops_approval: boolean;
}

interface ProjectTeamAccess {
  team_id: number;
  team_name?: string;
  team_slug?: string;
  environments: string[];
}

interface ProjectOption {
  id: number;
  name: string;
  code: string;
  description: string;
  status: ProjectStatus;
  onboarding_stage?: string;
  ready_for_requests?: boolean;
  service_count?: number;
  team_count?: number;
  owner_team_id?: number | null;
  owner_team?: string;
  environments: string[];
  clouds: string[];
  services: ProjectServiceOption[];
  team_access: ProjectTeamAccess[];
  approval_rules: ProjectApprovalRule[];
}

interface ProjectFormState {
  name: string;
  code: string;
  description: string;
  status: ProjectStatus;
  owner_team_id: string;
  environments: string[];
  clouds: string[];
  services: ProjectServiceOption[];
  team_access: ProjectTeamAccess[];
  approval_rules: ProjectApprovalRule[];
}

const DEFAULT_ENVIRONMENTS = ['dev', 'uat', 'prod'];

function createEmptyForm(): ProjectFormState {
  return {
    name: '',
    code: '',
    description: '',
    status: 'active',
    owner_team_id: '',
    environments: [...DEFAULT_ENVIRONMENTS],
    clouds: ['aws'],
    services: [{ cloud: 'aws', service: 'eks' }],
    team_access: [],
    approval_rules: [
      { environment: 'dev', require_manager_approval: false, require_devops_approval: true },
      { environment: 'uat', require_manager_approval: true, require_devops_approval: true },
      { environment: 'prod', require_manager_approval: true, require_devops_approval: true },
    ],
  };
}

function normalizeCode(value: string): string {
  return value
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

export default function DevOpsProjectsPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [activePanel, setActivePanel] = useState<'onboard' | 'bulk-import' | 'bulk-access' | null>(null);
  const [projects, setProjects] = useState<ProjectOption[]>([]);
  const [portalTeams, setPortalTeams] = useState<TeamOption[]>([]);
  const [ownerTeams, setOwnerTeams] = useState<TeamOption[]>([]);
  const [form, setForm] = useState<ProjectFormState>(createEmptyForm());
  const [editingId, setEditingId] = useState<number | null>(null);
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
  const [saving, setSaving] = useState(false);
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
        setProjects(Array.isArray(data.projects) ? (data.projects as ProjectOption[]) : []);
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

  const updateForm = (patch: Partial<ProjectFormState>) => {
    setForm((current) => ({ ...current, ...patch }));
  };

  const resetForm = () => {
    setEditingId(null);
    setForm(createEmptyForm());
    setNotice('');
    setError('');
    setActivePanel(null);
  };

  const openCreatePanel = () => {
    setEditingId(null);
    setForm(createEmptyForm());
    setNotice('');
    setError('');
    setActivePanel('onboard');
  };

  const selectedProjectKeys = useMemo(() => new Set<RowKey>(selectedProjectIds), [selectedProjectIds]);

  const projectColumns: DataTableColumn<ProjectOption>[] = [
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
        <div className="ig-cell-stack">
          <span className={`ig-chip ig-chip--${project.onboarding_stage === 'ready' ? 'low' : project.status === 'active' ? 'medium' : 'muted'}`}>
            {(project.onboarding_stage || 'configured').replace(/_/g, ' ')}
          </span>
          {project.status !== 'active' ? <span className="ig-cell-meta">{project.status}</span> : null}
        </div>
      ),
    },
    {
      id: 'services',
      header: 'Services',
      cell: (project) => (
        <span className="ig-cell-chips">
          {project.services.length === 0 ? <span className="ig-cell-meta">None yet</span> : null}
          {project.services.map((service) => (
            <span key={`${service.cloud}:${service.service}`} className="ig-chip ig-chip--muted">
              {service.cloud}:{service.service}
            </span>
          ))}
        </span>
      ),
    },
    {
      id: 'access',
      header: 'Team access',
      cell: (project) => (
        <div className="ig-cell-stack">
          {project.team_access.length === 0 ? <span className="ig-cell-meta">No teams mapped</span> : null}
          {project.team_access.map((access) => (
            <span key={access.team_id} className="ig-cell-meta">
              <span className="ig-cell-title">{access.team_name || access.team_slug}</span> · {access.environments.join(' / ')}
            </span>
          ))}
        </div>
      ),
    },
    {
      id: 'approvals',
      header: 'Approval rules',
      cell: (project) =>
        project.approval_rules?.length ? (
          <div className="ig-cell-stack">
            {project.approval_rules.map((rule) => (
              <span key={rule.environment} className="ig-cell-meta">
                <strong>{rule.environment}</strong>: {[rule.require_manager_approval ? 'manager' : '', rule.require_devops_approval ? 'DevOps' : 'admin'].filter(Boolean).join(' + ')}
              </span>
            ))}
          </div>
        ) : (
          <span className="ig-cell-meta">Default</span>
        ),
    },
    {
      id: 'actions',
      header: <span className="ig-sr-only">Actions</span>,
      align: 'right',
      cell: (project) => (
        <div className="ig-row-actions">
          <Link href={`/projects/${project.id}`} className="btn btn-secondary btn-sm">
            View
          </Link>
          <Link href={`/projects/${project.id}/edit`} className="btn btn-secondary btn-sm">
            Edit
          </Link>
        </div>
      ),
    },
  ];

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

  const toggleEnvironment = (environment: string) => {
    setForm((current) => {
      const exists = current.environments.includes(environment);
      const nextEnvironments = exists
        ? current.environments.filter((value) => value !== environment)
        : [...current.environments, environment];
      const normalizedEnvironments = nextEnvironments.length > 0 ? nextEnvironments : [environment];
      return {
        ...current,
        environments: normalizedEnvironments,
        approval_rules: normalizedEnvironments.map((environment) => {
          const existing = current.approval_rules.find((rule) => rule.environment === environment);
          return existing || {
            environment,
            require_manager_approval: environment !== 'dev',
            require_devops_approval: true,
          };
        }),
        team_access: current.team_access.map((access) => ({
          ...access,
          environments: access.environments.filter((value) => normalizedEnvironments.includes(value)),
        })),
      };
    });
  };

  const toggleCloud = (cloud: string) => {
    setForm((current) => {
      const exists = current.clouds.includes(cloud);
      const nextClouds = exists ? current.clouds.filter((value) => value !== cloud) : [...current.clouds, cloud];
      const normalizedClouds = nextClouds.length > 0 ? nextClouds : [cloud];
      return {
        ...current,
        clouds: normalizedClouds,
        services: current.services.filter((service) => normalizedClouds.includes(service.cloud)),
      };
    });
  };

  const toggleService = (cloud: string, service: string) => {
    setForm((current) => {
      const exists = current.services.some((entry) => entry.cloud === cloud && entry.service === service);
      return {
        ...current,
        services: exists
          ? current.services.filter((entry) => !(entry.cloud === cloud && entry.service === service))
          : [...current.services, { cloud, service }],
      };
    });
  };

  const toggleTeamAccess = (teamID: number) => {
    setForm((current) => {
      const exists = current.team_access.some((access) => access.team_id === teamID);
      return {
        ...current,
        team_access: exists
          ? current.team_access.filter((access) => access.team_id !== teamID)
          : [...current.team_access, { team_id: teamID, environments: [...current.environments] }],
      };
    });
  };

  const toggleTeamEnvironment = (teamID: number, environment: string) => {
    setForm((current) => ({
      ...current,
      team_access: current.team_access.map((access) => {
        if (access.team_id !== teamID) return access;
        const exists = access.environments.includes(environment);
        const nextEnvironments = exists
          ? access.environments.filter((value) => value !== environment)
          : [...access.environments, environment];
        return { ...access, environments: nextEnvironments.length > 0 ? nextEnvironments : [environment] };
      }),
    }));
  };

  const startEdit = (project: ProjectOption) => {
    setEditingId(project.id);
    setActivePanel('onboard');
    setForm({
      name: project.name,
      code: project.code,
      description: project.description,
      status: project.status,
      owner_team_id: project.owner_team_id ? String(project.owner_team_id) : '',
      environments: [...project.environments],
      clouds: [...project.clouds],
      services: [...project.services],
      team_access: project.team_access.map((access) => ({
        team_id: access.team_id,
        environments: [...access.environments],
      })),
      approval_rules: project.approval_rules?.length
        ? project.approval_rules.map((rule) => ({ ...rule }))
        : project.environments.map((environment) => ({
            environment,
            require_manager_approval: environment !== 'dev',
            require_devops_approval: true,
          })),
    });
    setNotice('');
    setError('');
  };

  const updateApprovalRule = (environment: string, field: 'require_manager_approval' | 'require_devops_approval', checked: boolean) => {
    setForm((current) => ({
      ...current,
      approval_rules: current.approval_rules.map((rule) =>
        rule.environment === environment ? { ...rule, [field]: checked } : rule,
      ),
    }));
  };

  const submitForm = async (event: React.FormEvent) => {
    event.preventDefault();
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    setSaving(true);
    setError('');
    setNotice('');
    const payload = {
      ...form,
      code: normalizeCode(form.code || form.name),
      owner_team_id: form.owner_team_id ? Number(form.owner_team_id) : null,
      services: form.services,
      team_access: form.team_access,
    };
    try {
      const response = await fetch(
        editingId ? `${apiUrl}/api/devops/projects/${editingId}` : `${apiUrl}/api/devops/projects`,
        {
          method: editingId ? 'PUT' : 'POST',
          headers: {
            'Content-Type': 'application/json',
            Authorization: `Bearer ${token}`,
          },
          body: JSON.stringify(payload),
        },
      );
      if (response.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      const data = asRecord(await response.json().catch(() => ({})));
      if (!response.ok) {
        throw new Error(getString(data.cause) || getString(data.error, 'Failed to save project'));
      }
      setEditingId(null);
      setForm(createEmptyForm());
      setActivePanel(null);
      setNotice(editingId ? 'Project updated.' : 'Project created.');
      fetchData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save project');
    } finally {
      setSaving(false);
    }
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

  const selectedOwnerTeamName = ownerTeams.find((team) => String(team.id) === form.owner_team_id)?.name || 'Not set';
  const projectSummary = useMemo(() => {
    const active = projects.filter((project) => project.status === 'active').length;
    const ready = projects.filter((project) => project.ready_for_requests).length;
    const onboarding = projects.filter((project) => (project.onboarding_stage || '').trim().toLowerCase() !== 'configured').length;
    const mappedTeams = projects.reduce((count, project) => count + project.team_access.length, 0);
    return {
      total: projects.length,
      active,
      ready,
      onboarding,
      mappedTeams,
    };
  }, [projects]);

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
            <BlockedAction
              blocked={!loading && projects.length === 0}
              reason={loading ? 'Projects are still loading.' : 'No projects to export yet.'}
            >
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => void exportProjects()}
                disabled={exporting || loading || projects.length === 0}
                title={
                  loading
                    ? 'Loading…'
                    : projects.length === 0
                      ? 'No projects to export yet.'
                      : 'Export projects as CSV'
                }
              >
                {exporting ? 'Exporting...' : 'Export CSV'}
              </button>
            </BlockedAction>
            {loading || error || loadFailure || projects.length ? <button type="button" className={activePanel ? 'btn btn-secondary' : 'btn btn-primary'} onClick={() => void router.push('/projects/new')}>
              Onboard project
            </button> : null}
            <button
              type="button"
              className="btn btn-secondary"
              onClick={() => {
                setNotice('');
                setError('');
                setActivePanel((current) => (current === 'bulk-import' ? null : 'bulk-import'));
              }}
            >
              {activePanel === 'bulk-import' ? 'Hide import' : 'Bulk import'}
            </button>
            <button
              type="button"
              className="btn btn-secondary"
              onClick={() => {
                setNotice('');
                setError('');
                setActivePanel((current) => (current === 'bulk-access' ? null : 'bulk-access'));
              }}
            >
              {activePanel === 'bulk-access' ? 'Hide team access' : 'Bulk team access'}
            </button>
          </div>
        </div>

        <section className="devops-project-strip" aria-busy={loading}>
          <div className="devops-project-pill">
            <span className="devops-project-pill__label">Managed projects</span>
            <strong className="devops-project-pill__value">{statTileValue(loading, projectSummary.total, { error: loadFailure ? 'failed' : error })}</strong>
          </div>
          <div className="devops-project-pill">
            <span className="devops-project-pill__label">Active</span>
            <strong className="devops-project-pill__value">{statTileValue(loading, projectSummary.active, { error: loadFailure ? 'failed' : error })}</strong>
          </div>
          <div className="devops-project-pill">
            <span className="devops-project-pill__label">Ready for requests</span>
            <strong className="devops-project-pill__value">{statTileValue(loading, projectSummary.ready, { error: loadFailure ? 'failed' : error })}</strong>
          </div>
          <div className="devops-project-pill">
            <span className="devops-project-pill__label">Still onboarding</span>
            <strong className="devops-project-pill__value">{statTileValue(loading, projectSummary.onboarding, { error: loadFailure ? 'failed' : error })}</strong>
          </div>
          <div className="devops-project-pill">
            <span className="devops-project-pill__label">Team mappings</span>
            <strong className="devops-project-pill__value">{statTileValue(loading, projectSummary.mappedTeams, { error: loadFailure ? 'failed' : error })}</strong>
          </div>
        </section>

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
              {bulkImporting ? 'Importing...' : 'Import projects'}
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
                {bulkSaving ? 'Applying...' : 'Apply bulk update'}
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
              <p className="portal-surface__subtitle">Projects listed here will appear in the user portal for mapped teams only.</p>
            </div>
          </div>

          {!loading && error && projects.length === 0 ? (
            <div className="alert alert-error" role="alert">{error}</div>
          ) : (
            <DataTable<ProjectOption>
              label="Managed projects"
              columns={projectColumns}
              rows={projects}
              rowKey={(project) => project.id}
              loading={loading}
              skeletonRows={6}
              selectable
              selectedKeys={selectedProjectKeys}
              onSelectionChange={(next) => setSelectedProjectIds(Array.from(next).map(Number))}
              onRowOpen={(project) => void router.push(`/projects/${project.id}`)}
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
