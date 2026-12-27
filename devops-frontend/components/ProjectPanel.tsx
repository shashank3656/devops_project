import { Fragment, useCallback, useEffect, useRef, useState } from 'react';
import type { FormEvent, RefObject } from 'react';
import Link from 'next/link';
import { Button, ButtonLink, Field, InspectorDrawer } from '@infragate/ui';
import { CLOUD_SERVICES, servicesByArea, servicesForCloud } from '../lib/cloudServices';
import { approversOf, cloudName, editOf, flipService, plural, readProject, sameEdit, saveBody, stageOf } from '../lib/projectList';
import type { ApprovalRule, Project, ProjectEdit, ProjectService, ProjectStatus, TeamOption } from '../lib/projectList';
import { usePlatform } from '../lib/usePlatform';
import { useUnsavedChanges } from '../lib/useUnsavedChanges';

type Props = { project: Project | null; ownerTeams: TeamOption[]; portalTeams: TeamOption[]; teamsError: string; onClose: () => void; onSaved: (project: Project) => void };

/** One project beside the list: read first, and Edit turns it into a form. */
export default function ProjectPanel({ project, ownerTeams, portalTeams, teamsError, onClose, onSaved }: Props) {
  const [opened, setOpened] = useState<ProjectEdit | null>(null);
  const [form, setForm] = useState<ProjectEdit | null>(null);
  const [asking, setAsking] = useState<'close' | 'cancel' | null>(null);
  const [saved, setSaved] = useState(false);
  const { send, busy, error } = usePlatform<never>('', 'project');
  const editButton = useRef<HTMLButtonElement>(null);
  const wasEditing = useRef(false);
  const servicesNote = useRef<HTMLParagraphElement>(null);
  const dirty = Boolean(form && opened && !sameEdit(form, opened));
  useUnsavedChanges(dirty);

  const leaveForm = useCallback(() => {
    setForm(null);
    setOpened(null);
    setAsking(null);
  }, []);

  useEffect(() => {
    leaveForm();
    setSaved(false);
  }, [leaveForm, project?.id]);

  // The button that was pressed is gone, so the keyboard goes to the one that took its place.
  useEffect(() => {
    if (wasEditing.current && !form) editButton.current?.focus();
    wasEditing.current = Boolean(form);
  }, [form]);

  const close = useCallback(() => {
    if (busy) return;
    if (asking) setAsking(null);
    else if (dirty) setAsking('close');
    else {
      leaveForm();
      onClose();
    }
  }, [asking, busy, dirty, leaveForm, onClose]);

  const discard = () => {
    const closing = asking === 'close';
    leaveForm();
    if (closing) onClose();
  };

  const save = async (event: FormEvent) => {
    event.preventDefault();
    if (!project || !form || !opened) return;
    if (!dirty) return leaveForm();
    if (form.services.length === 0) return servicesNote.current?.focus();
    const path = `/api/devops/projects/${project.id}`;
    const latest = (await send('save', path, undefined, 'GET'))?.project as Project | undefined;
    if (!latest) return;
    const body = await send('save', path, saveBody(opened, form, readProject(latest)), 'PUT');
    if (!body) return;
    onSaved((body.project as Project | undefined) || latest);
    leaveForm();
    setSaved(true);
  };

  // Each set of buttons has its own key. Without it the pressed Edit button becomes Save, and the same press saves.
  const footer = asking ? (
    <Fragment key="ask">
      <span role="alert" className="project-panel__ask">Discard your changes?</span>
      <Button onClick={() => setAsking(null)} autoFocus>Keep editing</Button>
      <Button look="danger" onClick={discard}>Discard changes</Button>
    </Fragment>
  ) : form ? (
    <Fragment key="edit">
      <Button disabled={Boolean(busy)} onClick={() => (dirty ? setAsking('cancel') : leaveForm())}>Cancel</Button>
      <Button look="primary" type="submit" form="project-panel-form" busy={Boolean(busy)}>{busy ? 'Saving…' : 'Save'}</Button>
    </Fragment>
  ) : project ? (
    <Fragment key="read">
      <ButtonLink href={`/projects/${project.id}`}>Open full page</ButtonLink>
      <Button
        ref={editButton}
        look="primary"
        onClick={() => {
          setOpened(editOf(project));
          setForm(editOf(project));
          setSaved(false);
        }}
      >
        Edit
      </Button>
    </Fragment>
  ) : null;

  return (
    <InspectorDrawer
      open={Boolean(project)}
      onClose={close}
      resetKey={`${project?.id}-${Boolean(form)}`}
      returnFocusId={project ? `ig-row-${project.id}` : undefined}
      label="Project"
      eyebrow="Project"
      title={form ? `Edit ${project?.name}` : project?.name}
      subtitle={project ? `${project.code} · ${stageOf(project).text}` : undefined}
      footer={footer}
    >
      {error && form ? <div className="alert alert-error" role="alert">{error}</div> : null}
      {saved ? <div className="alert alert-success" role="status">Project saved.</div> : null}
      {project && form ? (
        <EditForm project={project} form={form} setForm={setForm} ownerTeams={ownerTeams} portalTeams={portalTeams} teamsError={teamsError} servicesNote={servicesNote} onSubmit={save} />
      ) : project ? (
        <Facts project={project} />
      ) : null}
    </InspectorDrawer>
  );
}

function Facts({ project }: { project: Project }) {
  return (
    <>
      {project.description ? <p>{project.description}</p> : null}
      {stageOf(project).tone === 'medium' && project.next_action ? <p>Next step: {project.next_action}</p> : null}
      <dl className="project-panel__facts">
        <dt>Owner team</dt>
        <dd>{project.owner_team || 'Not set'}</dd>
        <dt>Who can use it</dt>
        {project.team_access.length === 0 ? <dd>No team yet</dd> : project.team_access.map((team) => (
          <dd key={team.team_id}>{team.team_name || team.team_slug || 'Unknown team'}: {team.environments.join(', ')}</dd>
        ))}
        <dt>Who approves</dt>
        {project.approval_rules.length === 0 ? <dd>Unknown</dd> : project.approval_rules.map((rule) => (
          <dd key={rule.environment}>{rule.environment}: {approversOf(rule)}</dd>
        ))}
      </dl>
      <Services key={project.id} project={project} />
    </>
  );
}

function Services({ project }: { project: Project }) {
  const [search, setSearch] = useState('');
  const words = search.trim().toLowerCase();
  const clouds = [...new Set(project.services.map((one) => one.cloud))];
  const groups = clouds.flatMap((cloud) =>
    servicesByArea(cloud, project.services.filter((one) => one.cloud === cloud).map((one) => one.service))
      .map(({ area, services }) => ({ name: clouds.length > 1 ? `${cloudName(cloud)}: ${area}` : area, services: services.filter((one) => `${one.label} ${one.id}`.toLowerCase().includes(words)) }))
      .filter((group) => group.services.length > 0),
  );
  if (project.services.length === 0) return <p>No services yet. Press Edit to add them.</p>;
  return (
    <section>
      <Field label={plural(project.services.length, 'service')}>
        <input className="input" type="search" value={search} placeholder="Find a service" onChange={(event) => setSearch(event.target.value)} />
      </Field>
      {groups.length === 0 ? <p role="status">No service matches that search.</p> : groups.map((group) => (
        <div key={group.name} className="project-panel__group">
          <h3>{group.name} · {group.services.length}</h3>
          <ul className="ig-cell-chips">
            {group.services.map((one) => <li key={one.id} className="ig-chip ig-chip--muted">{one.label}</li>)}
          </ul>
        </div>
      ))}
    </section>
  );
}

type FormProps = { project: Project; form: ProjectEdit; setForm: (form: ProjectEdit) => void; ownerTeams: TeamOption[]; portalTeams: TeamOption[]; teamsError: string; servicesNote: RefObject<HTMLParagraphElement | null>; onSubmit: (event: FormEvent) => void };

function EditForm({ project, form, setForm, ownerTeams, portalTeams, teamsError, servicesNote, onSubmit }: FormProps) {
  const [search, setSearch] = useState('');
  const change = (part: Partial<ProjectEdit>) => setForm({ ...form, ...part });
  const setRule = (environment: string, part: Partial<ApprovalRule>) => change({ approval_rules: form.approval_rules.map((rule) => (rule.environment === environment ? { ...rule, ...part } : rule)) });
  const flip = (list: string[], one: string) => project.environments.filter((item) => (item === one ? !list.includes(one) : list.includes(item)));
  // The list of teams can be missing or shorter. A team that is already chosen always stays in sight.
  const owners = project.owner_team_id && !ownerTeams.some((team) => team.id === project.owner_team_id) ? [{ id: project.owner_team_id, name: project.owner_team || 'Unknown team' }, ...ownerTeams] : ownerTeams;
  const teams = [
    ...project.team_access.map((team) => ({ id: team.team_id, name: team.team_name || team.team_slug || 'Unknown team' })),
    ...portalTeams.filter((team) => !project.team_access.some((one) => one.team_id === team.id)),
  ];
  const shown = teams.filter((team) => team.name.toLowerCase().includes(search.trim().toLowerCase()));
  const setTeam = (id: number, environments: string[]) => {
    const known = form.team_access.some((team) => team.team_id === id);
    change({ team_access: known ? form.team_access.map((team) => (team.team_id === id ? { ...team, environments } : team)).filter((team) => team.environments.length > 0) : [...form.team_access, { team_id: id, environments }] });
  };
  return (
    <form id="project-panel-form" className="project-edit project-panel__form" onSubmit={onSubmit}>
      <Field label="Project name" required>
        <input className="input" value={form.name} required autoFocus onChange={(event) => change({ name: event.target.value })} />
      </Field>
      <Field label="Description">
        <textarea className="textarea" rows={2} value={form.description} onChange={(event) => change({ description: event.target.value })} />
      </Field>
      <Field label="Status">
        <select className="input" value={form.status} onChange={(event) => change({ status: event.target.value as ProjectStatus })}>
          <option value="active">Active</option>
          <option value="inactive">Inactive</option>
          <option value="archived">Archived</option>
        </select>
      </Field>
      <Field label="Owner team">
        <select className="input" value={form.owner_team_id || ''} onChange={(event) => change({ owner_team_id: Number(event.target.value) || null })}>
          <option value="">Not set</option>
          {owners.map((team) => <option key={team.id} value={team.id}>{team.name}</option>)}
        </select>
      </Field>
      <ServiceChoice saved={project.services} chosen={form.services} setChosen={(services) => change({ services })} note={servicesNote} />
      <fieldset>
        <legend className="project-edit__label">Who can use it</legend>
        {teamsError ? <p role="alert">The list of teams could not load. You can still change the teams below.</p> : null}
        {teams.length > 6 ? (
          <Field label="Find a team">
            <input className="input" type="search" value={search} onChange={(event) => setSearch(event.target.value)} />
          </Field>
        ) : null}
        <div className="project-edit__teams">
          {shown.length === 0 ? <p>{teams.length ? 'No team matches that search.' : 'There are no teams yet.'}</p> : shown.map((team) => {
            const chosen = form.team_access.find((one) => one.team_id === team.id)?.environments || [];
            return (
              <div key={team.id} role="group" aria-label={team.name} className={`project-edit__team${chosen.length ? ' is-selected' : ''}`}>
                <strong>{team.name}</strong>
                <div className="project-edit__chips">
                  {project.environments.map((environment) => (
                    <label key={environment} className={`project-edit__chip${chosen.includes(environment) ? ' is-selected' : ''}`}>
                      <input type="checkbox" checked={chosen.includes(environment)} onChange={() => setTeam(team.id, flip(chosen, environment))} />
                      <span>{environment}</span>
                    </label>
                  ))}
                </div>
              </div>
            );
          })}
        </div>
      </fieldset>
      <fieldset>
        <legend className="project-edit__label">Who approves</legend>
        <div className="project-edit__rules">
          {form.approval_rules.map((rule) => (
            <div key={rule.environment} role="group" aria-label={rule.environment} className="project-edit__rule">
              <strong>{rule.environment}</strong>
              <label>
                <input type="checkbox" checked={rule.require_manager_approval} onChange={(event) => setRule(rule.environment, { require_manager_approval: event.target.checked })} />
                <span>Manager</span>
              </label>
              <label>
                <input type="checkbox" checked={rule.require_devops_approval} onChange={(event) => setRule(rule.environment, { require_devops_approval: event.target.checked })} />
                <span>DevOps</span>
              </label>
            </div>
          ))}
        </div>
      </fieldset>
      <p className="project-edit__muted">To change the environments or the code, or to delete the project, <Link href={`/projects/${project.id}/edit`}>open the full form</Link>.</p>
    </form>
  );
}

type ChoiceProps = { saved: ProjectService[]; chosen: ProjectService[]; setChosen: (services: ProjectService[]) => void; note: RefObject<HTMLParagraphElement | null> };

/** Tick to add, untick to remove. A saved service that is not in our lists can be ticked again too. */
function ServiceChoice({ saved, chosen, setChosen, note }: ChoiceProps) {
  const [search, setSearch] = useState('');
  const words = search.trim().toLowerCase();
  const of = (list: ProjectService[], cloud: string) => list.filter((one) => one.cloud === cloud).map((one) => one.service);
  const clouds = [...new Set([...Object.keys(CLOUD_SERVICES), ...saved.map((one) => one.cloud)])]
    .map((cloud) => ({
      cloud,
      inUse: of(saved, cloud).length > 0,
      count: of(chosen, cloud).length,
      areas: servicesByArea(cloud, [...servicesForCloud(cloud).map((one) => one.id), ...of(saved, cloud)])
        .map(({ area, services }) => ({ area, count: services.filter((one) => of(chosen, cloud).includes(one.id)).length, services: services.filter((one) => `${one.label} ${one.id}`.toLowerCase().includes(words)) }))
        .filter((group) => group.services.length > 0),
    }))
    .filter((one) => one.areas.length > 0)
    .sort((a, b) => Number(b.inUse) - Number(a.inUse));
  return (
    <fieldset>
      <legend className="project-edit__label">Services this project can use</legend>
      <p ref={note} tabIndex={-1} role="status" className="project-edit__muted">
        {chosen.length === 0 ? 'Choose at least one service. A project cannot be saved without one.' : `${plural(chosen.length, 'service')} chosen. Tick to add, untick to remove.`}
      </p>
      <Field label="Find a service to add or remove">
        <input className="input" type="search" value={search} placeholder="For example: storage" onChange={(event) => setSearch(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter') event.preventDefault(); }} />
      </Field>
      {clouds.length === 0 ? <p>No service matches that search.</p> : clouds.map(({ cloud, inUse, count, areas }) => (
        // A new key while searching opens every match, and closes them again afterwards.
        <details key={`${cloud}-${Boolean(words)}`} className="project-panel__cloud" open={inUse || Boolean(words)}>
          <summary>{cloudName(cloud)} · {count} chosen</summary>
          {areas.map(({ area, count: areaCount, services }) => (
            <details key={area} className="project-panel__area" open={Boolean(words)}>
              <summary>{area} · {areaCount} chosen</summary>
              <div role="group" aria-label={`${cloudName(cloud)}: ${area}`}>
                {services.map((one) => (
                  <label key={one.id}>
                    <input type="checkbox" checked={of(chosen, cloud).includes(one.id)} onChange={() => setChosen(flipService(chosen, { cloud, service: one.id }))} />
                    <span>{one.label}</span>
                  </label>
                ))}
              </div>
            </details>
          ))}
        </details>
      ))}
    </fieldset>
  );
}
