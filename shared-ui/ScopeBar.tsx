import { useMemo } from 'react';
import { defaultEnvironmentForProject, type ScopeProject, type WorkspaceScope } from './useWorkspaceScope';

const FALLBACK_ENVIRONMENTS = ['dev', 'uat', 'prod'];

/** Short catalog names (prod / uat / dev) so Production and prod collapse to one option. */
function shortEnv(value: unknown): string {
  const raw = String(value || '').trim();
  const key = raw.toLowerCase();
  if (key === 'production' || key === 'prod') return 'prod';
  if (key === 'development' || key === 'dev') return 'dev';
  return key === 'uat' ? 'uat' : raw;
}

function uniqueShort(values: unknown[]): string[] {
  return Array.from(new Set(values.map(shortEnv).filter(Boolean)));
}

export default function ScopeBar({
  projects,
  scope,
  onChange,
  onClear,
  catalogEnvironments,
  showFacts = false,
}: {
  projects: ScopeProject[];
  scope: WorkspaceScope;
  onChange: (next: Partial<WorkspaceScope>) => void;
  onClear?: () => void;
  /** NF-03: when set for the selected project, overrides project.environments */
  catalogEnvironments?: string[];
  /** Review screens keep the full project, team, and environment visible. */
  showFacts?: boolean;
}) {
  const projectId = typeof scope?.projectId === 'string' ? scope.projectId : '';
  const environmentName = shortEnv(typeof scope?.environment === 'string' ? scope.environment : '');

  const projectsForSelect = useMemo(() => {
    if (!projectId) return projects;
    if (projects.some((project) => String(project.id) === String(projectId))) return projects;
    // Keep the shared-link project visible even when the catalog has not loaded yet.
    return [
      {
        id: projectId,
        name: `Project ${projectId}`,
        environments: environmentName ? [environmentName] : [],
      },
      ...projects,
    ];
  }, [environmentName, projectId, projects]);

  const selected = useMemo(
    () => projectsForSelect.find((project) => String(project.id) === String(projectId)) || null,
    [projectsForSelect, projectId],
  );
  const environments = useMemo(() => {
    const fromCatalog = uniqueShort(catalogEnvironments || []);
    let base: string[];
    if (projectId && fromCatalog.length) {
      base = fromCatalog;
    } else {
      const fromProject = selected?.environments?.length ? selected.environments : [];
      const fromAll = projectsForSelect.flatMap((project) => project.environments || []);
      const unique = uniqueShort(fromProject.length ? fromProject : fromAll);
      base = unique.length ? unique : FALLBACK_ENVIRONMENTS;
    }
    if (environmentName && !base.includes(environmentName)) {
      return [environmentName, ...base];
    }
    return base;
  }, [catalogEnvironments, environmentName, projectId, projectsForSelect, selected]);
  const hasScope = Boolean(projectId || environmentName);
  // The selected project may be a placeholder until the project catalog hydrates; don't claim "Unknown" meanwhile.
  const catalogLoading = Boolean(selected) && !projects.some((project) => String(project.id) === String(projectId));
  const factTeam = typeof selected?.team === 'string' && selected.team ? selected.team : catalogLoading ? '—' : 'Unknown';
  const factCloud = typeof selected?.cloud === 'string' && selected.cloud ? selected.cloud : catalogLoading ? '—' : 'Unknown';
  const factEnvironments = catalogLoading
    ? '—'
    : selected?.environments?.length ? uniqueShort(selected.environments).join(', ') : 'Unknown';
  const projectLabel = selected
    ? (selected.code ? `${selected.name} (${selected.code})` : selected.name || 'Project')
    : 'All projects';
  const isProduction = /^prod/i.test(environmentName.trim());

  return (
    <div className="ig-scope-bar" role="group" aria-label="Workspace filter">
      <label className="ig-scope-bar__field">
        <span className="ig-scope-bar__label">Workspace project {projectLabel}</span>
        <select
          className="ig-scope-bar__control"
          title={projectLabel}
          aria-label={`Workspace project ${projectLabel}`}
          value={projectId}
          onChange={(event) => {
            const nextProjectId = event.target.value;
            onChange({
              projectId: nextProjectId,
              environment: defaultEnvironmentForProject(projectsForSelect, nextProjectId, environmentName),
            });
          }}
        >
          <option value="">All projects</option>
          {projectsForSelect.map((project) => (
            <option key={String(project.id)} value={String(project.id)}>
              {project.code ? `${project.name} (${project.code})` : project.name}
            </option>
          ))}
        </select>
      </label>
      <label className={`ig-scope-bar__field${isProduction ? ' ig-scope-bar__field--prod' : ''}`} data-env={isProduction ? 'production' : undefined}>
        <span className="ig-scope-bar__label">Workspace environment</span>
        <select
          className="ig-scope-bar__control"
          title={environmentName || 'All environments'}
          aria-label={`Workspace environment ${environmentName || 'All environments'}`}
          value={environmentName}
          onChange={(event) => onChange({ environment: event.target.value })}
        >
          <option value="">All envs</option>
          {environments.map((environment) => (
            <option key={environment} value={environment}>
              {environment}
            </option>
          ))}
        </select>
      </label>
      {isProduction ? (
        <span className="ig-scope-bar__prod" role="status">
          Production
        </span>
      ) : null}
      <span className="ig-scope-bar__kicker">Workspace filter</span>
      {onClear && hasScope ? (
        <button type="button" className="ig-scope-bar__clear" onClick={onClear}>
          Clear
        </button>
      ) : null}
      {selected ? (
        <p className={`ig-scope-bar__facts${showFacts ? ' is-visible' : ''}`}>
          Workspace filter · Team {factTeam} · Cloud {factCloud} · Configured environments {factEnvironments}
        </p>
      ) : null}
    </div>
  );
}
