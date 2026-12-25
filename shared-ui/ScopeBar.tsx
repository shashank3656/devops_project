import { useMemo, useRef, useState } from 'react';
import { Popover } from './FilterBar';
import { useNewLook } from './useNewLook';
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

type Choice = { value: string; label: string; note?: string; production?: boolean };

/** The code only helps when it says more than the name does. */
function extraCode(project: ScopeProject): string {
  const plain = (text: unknown) => String(text || '').toLowerCase().replace(/[^a-z0-9]/g, '');
  return project.code && plain(project.code) !== plain(project.name) ? String(project.code) : '';
}

/** One choice of the top bar: a quiet button that opens a list. `find` adds a box to search it. */
function ScopePick({ label, find, value, choices, onPick }: { label: string; find?: string; value: string; choices: Choice[]; onPick: (value: string) => void }) {
  const [open, setOpen] = useState(false);
  const [words, setWords] = useState('');
  const button = useRef<HTMLButtonElement>(null);
  const current = choices.find((choice) => choice.value === value) || choices[0];
  const found = choices.filter((choice) => `${choice.label} ${choice.note || ''}`.toLowerCase().includes(words.trim().toLowerCase()));
  const close = () => {
    setOpen(false);
    setWords('');
    button.current?.focus();
  };
  const pick = (next: string) => {
    close();
    if (next !== value) onPick(next);
  };
  return (
    <div className="scope-pick">
      <button ref={button} type="button" className={`scope-pick__button${current.production ? ' is-production' : ''}`} aria-haspopup="dialog" aria-expanded={open} aria-label={`${label}: ${current.label}`} title={current.label} onClick={() => (open ? close() : setOpen(true))}>
        <span className="scope-pick__mark" aria-hidden />
        <span className="scope-pick__text">{current.label}</span>
      </button>
      {open ? (
        <Popover label={label} onClose={close}>
          {find ? (
            <input className="input" type="search" aria-label={find} placeholder={find} value={words} onChange={(event) => setWords(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter' && words.trim() && found[0]) { event.preventDefault(); pick(found[0].value); } }} />
          ) : null}
          <ul className="filter-list">
            {found.map((choice) => (
              <li key={choice.value}>
                <button type="button" aria-pressed={choice.value === value} onClick={() => pick(choice.value)}>
                  <span className="filter-list__mark" aria-hidden>{choice.value === value ? '✓' : ''}</span>
                  <span className="filter-list__label">{choice.label}</span>
                  {choice.note ? <span className="filter-list__count">{choice.note}</span> : null}
                </button>
              </li>
            ))}
          </ul>
          {found.length === 0 ? <p className="filter-list__none">Nothing matches those words.</p> : null}
        </Popover>
      ) : null}
    </div>
  );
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
  const newLook = useNewLook();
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

  const pickProject = (nextProjectId: string) => onChange({
    projectId: nextProjectId,
    environment: defaultEnvironmentForProject(projectsForSelect, nextProjectId, environmentName),
  });

  if (newLook) {
    return (
      <div className="scope-picks" role="group" aria-label="Workspace filter">
        <ScopePick
          label="Project"
          find="Find a project"
          value={projectId}
          choices={[{ value: '', label: 'All projects' }, ...projectsForSelect.map((project) => ({ value: String(project.id), label: project.name || 'Project', note: extraCode(project) }))]}
          onPick={pickProject}
        />
        <ScopePick
          label="Environment"
          value={environmentName}
          choices={[{ value: '', label: 'All envs' }, ...environments.map((environment) => ({ value: environment, label: environment, production: /^prod/i.test(environment) }))]}
          onPick={(environment) => onChange({ environment })}
        />
      </div>
    );
  }

  return (
    <div className="ig-scope-bar" role="group" aria-label="Workspace filter">
      <label className="ig-scope-bar__field">
        <span className="ig-scope-bar__label">Workspace project {projectLabel}</span>
        <select
          className="ig-scope-bar__control"
          title={projectLabel}
          aria-label={`Workspace project ${projectLabel}`}
          value={projectId}
          onChange={(event) => pickProject(event.target.value)}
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
