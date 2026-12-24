import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useEffect, useRef, useState } from 'react';
import DescribeRequest, { type DescribedField } from '../../components/DescribeRequest';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { serviceLabel, servicesForCloud } from '../../lib/cloudServices';
import { sessionAuthHeaders } from '../../lib/portalAccess';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';
import { focusField } from '../../lib/focusField';
import { recordReference } from '../../lib/recordRef';
import { forgetAttempt, outcomeForFailedSubmit, rememberAttempt } from '../../lib/submitAttempt';
import { saveSubmissionResult } from '../../lib/submissionResult';
import BlockedAction from '../../components/BlockedAction';
import { readWorkspaceScope, WORKSPACE_SCOPE_EVENT, type WorkspaceScope } from '@infragate/ui';
import { catalogueNote, catalogueTemplate, CATALOGUE_TEMPLATES } from '../../lib/catalogueTemplates';

const REQUEST_DRAFT_KEY = 'opstrellis-request-draft';
const REQUEST_ATTEMPT_KEY = 'opstrellis-request-attempt';

type TeamChoice = { id: number; name: string; slug: string; default_env?: string };
type ProjectService = { cloud: string; service: string };
type ProjectChoice = { id: number; name: string; code?: string; environments?: string[]; clouds?: string[]; services?: ProjectService[] };

export default function NewRequestPage() {
  const apiUrl = useApiUrl();
  const [teams, setTeams] = useState<TeamChoice[]>([]);
  const [projects, setProjects] = useState<ProjectChoice[]>([]);
  const [serviceId, setServiceId] = useState('');
  const [team, setTeam] = useState('');
  const [projectId, setProjectId] = useState('');
  const [cloud, setCloud] = useState('');
  const [env, setEnv] = useState('');
  const [envNote, setEnvNote] = useState('');
  const [priority, setPriority] = useState('medium');
  const [dueDate, setDueDate] = useState('');
  const [comment, setComment] = useState('');
  const [catalogueKey, setCatalogueKey] = useState('');
  const [catalogueValues, setCatalogueValues] = useState<Record<string, string>>({});
  const [serviceQuery, setServiceQuery] = useState('');
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const submitLock = useRef(false);
  const restoredDraft = useRef(false);
  const envLocked = useRef(false);
  const leftOpen = useRef({ env: false, cloud: false }); // asked as a question, so no default is filled in

  useEffect(() => {
    const headers = sessionAuthHeaders();
    fetch(`${apiUrl}/api/me/teams`, { headers })
      .then((res) => (res.ok ? res.json() : null))
      .then((body) => {
        const list = Array.isArray(body?.teams) ? body.teams : [];
        setTeams(list);
        if (list[0]?.slug && !restoredDraft.current) {
          setTeam(list[0].slug);
        }
      })
      .catch(() => setTeams([]));
    Promise.all([
      fetch(`${apiUrl}/api/devops/projects`, { headers }).then((res) => (res.ok ? res.json() : { projects: [] })),
      fetch(`${apiUrl}/api/me/projects`, { headers }).then((res) => (res.ok ? res.json() : { projects: [] })),
    ]).then(([managedBody, mineBody]) => {
      const managed = Array.isArray(managedBody?.projects) ? managedBody.projects : [];
      const mine = Array.isArray(mineBody?.projects) ? mineBody.projects : [];
      setProjects(managed.length ? managed : mine);
    }).catch(() => setProjects([]));
  }, [apiUrl]);

  useEffect(() => {
    const raw = sessionStorage.getItem(REQUEST_DRAFT_KEY);
    if (!raw) return;
    restoredDraft.current = true;
    try {
      const saved = JSON.parse(raw) as { projectId?: string; cloud?: string; serviceId?: string; env?: string; priority?: string; dueDate?: string; comment?: string; team?: string };
      if (saved.team) setTeam(saved.team);
      const params = new URLSearchParams(window.location.search);
      if (!params.get('project_id') && !params.get('environment') && !params.get('service') && !params.get('service_id') && !params.get('cloud')) {
        if (saved.projectId) setProjectId(saved.projectId);
        if (saved.cloud) setCloud(saved.cloud);
        if (saved.serviceId) setServiceId(saved.serviceId);
        if (saved.env) {
          setEnv(saved.env);
          envLocked.current = true;
        }
      }
      if (saved.priority) setPriority(saved.priority);
      if (saved.dueDate) setDueDate(saved.dueDate);
      if (saved.comment) setComment(saved.comment);
    } catch {
      sessionStorage.removeItem(REQUEST_DRAFT_KEY);
    }
  }, []);

  useEffect(() => {
    if (!(projectId || cloud || serviceId || comment.trim() || dueDate)) {
      sessionStorage.removeItem(REQUEST_DRAFT_KEY);
      return;
    }
    sessionStorage.setItem(REQUEST_DRAFT_KEY, JSON.stringify({ team, projectId, cloud, serviceId, env, priority, dueDate, comment }));
  }, [team, projectId, cloud, serviceId, env, priority, dueDate, comment]);

  useEffect(() => {
    const onScope = (event: Event) => {
      const next = (event as CustomEvent<WorkspaceScope>).detail || readWorkspaceScope();
      if (!next) return;
      if (next.projectId && next.projectId !== projectId) {
        setProjectId(next.projectId);
        setCloud('');
        setServiceId('');
        envLocked.current = false;
      }
    };
    window.addEventListener(WORKSPACE_SCOPE_EVENT, onScope);
    return () => window.removeEventListener(WORKSPACE_SCOPE_EVENT, onScope);
  }, [projectId]);

  useEffect(() => {
    if (restoredDraft.current && envLocked.current) return;
    if (leftOpen.current.env && !env) return;
    if (!projectId) {
      setEnv('');
      setEnvNote('');
      return;
    }
    const project = projects.find((item) => String(item.id) === projectId);
    const allowed = (project?.environments || []).filter(Boolean);
    if (!allowed.length) {
      setEnv('');
      setEnvNote(project ? 'This project has no environment yet.' : '');
      return;
    }
    const preferred = readWorkspaceScope().environment;
    const teamDefault = teams.find((item) => item.slug === team)?.default_env || '';
    if (envLocked.current && allowed.includes(env)) return;
    if (preferred && allowed.includes(preferred)) {
      setEnv(preferred);
      setEnvNote('');
      return;
    }
    if (teamDefault && allowed.includes(teamDefault)) {
      setEnv(teamDefault);
      setEnvNote(preferred ? `${preferred} is not on this project, so the environment is ${teamDefault}.` : '');
      return;
    }
    setEnv(allowed[0]);
    setEnvNote(preferred ? `${preferred} is not on this project, so the environment is ${allowed[0]}.` : '');
  }, [env, projectId, projects, team]);

  const router = useRouter();
  useEffect(() => {
    if (!router.isReady) return;
    const projectQuery = router.query.project_id;
    const environmentQuery = router.query.environment;
    const nextProject = String(Array.isArray(projectQuery) ? projectQuery[0] : projectQuery || '');
    const nextEnvironment = String(Array.isArray(environmentQuery) ? environmentQuery[0] : environmentQuery || '');
    if (nextProject) setProjectId(nextProject);
    if (nextEnvironment) {
      setEnv(nextEnvironment);
      envLocked.current = true;
    }
    if (nextProject || nextEnvironment || restoredDraft.current) return;
    const scope = readWorkspaceScope();
    if (scope.projectId) setProjectId(scope.projectId);
    if (scope.environment) {
      setEnv(scope.environment);
      envLocked.current = true;
    }
  }, [router.isReady, router.query.project_id, router.query.environment]);
  useEffect(() => {
    if (!router.isReady) return;
    const raw = router.query.template;
    const key = Array.isArray(raw) ? raw[0] : raw;
    if (catalogueTemplate(key || '')) setCatalogueKey(key || '');
  }, [router.isReady, router.query.template]);
  useEffect(() => {
    const project = projects.find((item) => String(item.id) === projectId);
    if (!project || (leftOpen.current.cloud && !cloud)) return;
    const clouds = project.clouds?.length ? project.clouds : ['aws', 'azure', 'gcp'];
    if (!clouds.some((name) => name.toLowerCase() === cloud.toLowerCase())) {
      setCloud(clouds[0]);
      setServiceId('');
    }
  }, [projects, projectId, cloud]);
  const selectedCatalogue = catalogueTemplate(catalogueKey);
  const { allowLeave } = useUnsavedChanges(Boolean(projectId || cloud || serviceId || comment.trim() || dueDate));
  const selectedProject = projects.find((item) => String(item.id) === projectId);
  const cloudOptions = selectedProject?.clouds?.length ? selectedProject.clouds : ['aws', 'azure', 'gcp'];
  const environmentOptions = (selectedProject?.environments || []).filter(Boolean);
  const cloudKey = cloud.toLowerCase();
  const catalog = servicesForCloud(cloudKey);
  const catalogIds = new Set(catalog.map((item) => item.id));
  const projectServices = (selectedProject?.services || [])
    .filter((item) => String(item.cloud || '').toLowerCase() === cloudKey && catalogIds.has(item.service))
    .map((item) => ({ id: item.service, label: serviceLabel(cloudKey, item.service) }));
  const serviceOptions = projectServices.length ? projectServices : catalog;
  const visibleServices = serviceOptions.filter((item) => item.label.toLowerCase().includes(serviceQuery.trim().toLowerCase()));
  const chosenService = serviceOptions.find((item) => item.id === serviceId);

  function fillFromDescription(fields: DescribedField[]) {
    const given = Object.fromEntries(fields.map((field) => [field.id, field.value]));
    setCatalogueKey(given.template || '');
    setCatalogueValues(Object.fromEntries((catalogueTemplate(given.template || '')?.inputs || []).map((input) => [input.id, given[input.id] || ''])));
    // What the description leaves out stays empty, so no earlier choice looks like its answer.
    if (given.project) setProjectId(given.project);
    envLocked.current = true;
    leftOpen.current = { env: !given.env, cloud: !given.cloud };
    setEnv(given.env || '');
    setEnvNote('');
    setCloud(given.cloud || '');
    setServiceQuery('');
    setServiceId(given.service || '');
    if (given.priority) setPriority(given.priority);
    if (given.due) setDueDate(given.due);
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (!projectId) {
      focusField('request-project', 'Choose a project.');
      setError('Choose a project.');
      return;
    }
    if (!env) {
      focusField('request-env', 'Choose an environment from this project.');
      setError('Choose an environment from this project.');
      return;
    }
    if (!cloud) {
      focusField('request-cloud', 'Choose a cloud from this project.');
      setError('Choose a cloud from this project.');
      return;
    }
    if (!chosenService) {
      focusField('request-service', 'Choose a service from this project.');
      setError('Choose a service from this project.');
      return;
    }
    if (selectedCatalogue) {
      const missing = selectedCatalogue.inputs.find((input) => !(catalogueValues[input.id] || '').trim());
      if (missing) {
        focusField(`catalogue-${missing.id}`, `${missing.label} is required for ${selectedCatalogue.name}.`);
        setError(`${missing.label} is required for ${selectedCatalogue.name}.`);
        return;
      }
      const secretLike = Object.values(catalogueValues).some((value) => /password\s*[:=]|bearer\s+|eyJ|AKIA/i.test(value));
      if (secretLike) {
        setError('Leave secret values out of this request.');
        return;
      }
    }
    if (submitLock.current) return;
    submitLock.current = true;
    setSaving(true);
    setError('');
    setNotice('');
    const payload = {
      team,
      env,
      cloud,
      service: chosenService.id,
      project_id: projectId ? Number(projectId) : undefined,
      priority,
      due_date: dueDate || undefined,
      initial_comment: [selectedCatalogue ? catalogueNote(selectedCatalogue, catalogueValues) : '', comment.trim()].filter(Boolean).join('\n\n') || undefined,
      catalogue_template: selectedCatalogue?.key,
      catalogue_version: selectedCatalogue?.version,
    };
    const attemptKey = rememberAttempt(REQUEST_ATTEMPT_KEY, JSON.stringify(payload));
    try {
      const response = await fetch(`${apiUrl}/api/request`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          ...sessionAuthHeaders(),
          'Idempotency-Key': attemptKey,
        },
        body: JSON.stringify(payload),
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) {
        const outcome = outcomeForFailedSubmit(response.status, typeof body?.error === 'string' ? body.error : '');
        if (!outcome.keepAttempt) forgetAttempt(REQUEST_ATTEMPT_KEY);
        setError(outcome.message);
        return;
      }
      if (body?.id) {
        sessionStorage.removeItem(REQUEST_DRAFT_KEY);
        forgetAttempt(REQUEST_ATTEMPT_KEY);
        allowLeave();
        saveSubmissionResult({
          kind: 'Request',
          id: recordReference('REQ', Number(body.id)),
          status: 'waiting for review',
          next: 'It has not been applied. A reviewer approves it before any cloud change runs.',
          href: `/requests/${body.id}`,
        });
        await router.push(`/requests/${body.id}`);
        return;
      }
      setNotice('Request raised. It is waiting for review and has not been applied.');
      setServiceId('');
      setCloud('');
    } catch {
      setError('No response came back, so this attempt may or may not have been saved. Your entries are unchanged. Retry uses the same attempt and will not create a second request if the first one landed.');
    } finally {
      submitLock.current = false;
      setSaving(false);
    }
  }

  return (
    <>
      <Head>
        <title>New request - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <div className="work-page">
          <header className="work-page__head">
            <div>
              <p className="ops-kicker">Requests</p>
              <h1>New request</h1>
              <p>Choose the project, then the cloud, then a service saved on that project. Priority sends it to L1, L2, L3, or L4. Raising it does not create the cloud resource.</p>
            </div>
            <Link href="/my-requests" className="btn btn-secondary">Back to my requests</Link>
          </header>
          {notice ? <div className="alert alert-success" role="status">{notice}</div> : null}
          {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
          <DescribeRequest projectId={projectId} onFill={fillFromDescription} />
          <form id="request-form" className="portal-surface request-form" onSubmit={submit}>
            <p className="form-req-note"><span aria-hidden="true">*</span> Required</p>
            <fieldset className="form-section">
              <legend className="form-section__title">Approved catalogue</legend>
              <p className="form-section__copy">Start from a versioned template, or leave this unset and choose a service below. Raising the request still does not create the resource.</p>
              <div className="service-360__tabs" role="group" aria-label="Approved catalogue">
                <button type="button" className={catalogueKey === '' ? 'is-selected' : ''} aria-pressed={catalogueKey === ''} onClick={() => setCatalogueKey('')}>No template</button>
                {CATALOGUE_TEMPLATES.map((item) => (
                  <button key={item.key} type="button" className={catalogueKey === item.key ? 'is-selected' : ''} aria-pressed={catalogueKey === item.key} onClick={() => setCatalogueKey(item.key)}>
                    {item.name} v{item.version}
                  </button>
                ))}
              </div>
              {selectedCatalogue ? (
                <>
                  <p className="form-section__copy">Owner {selectedCatalogue.owner}. Version {selectedCatalogue.version}. {selectedCatalogue.approval}</p>
                  <div className="portal-form-grid">
                    {selectedCatalogue.inputs.map((input) => (
                      <label key={input.id} className="label" htmlFor={`catalogue-${input.id}`}>{input.label}<span className="form-req" aria-hidden="true"> *</span>
                        <input
                          id={`catalogue-${input.id}`}
                          className="input"
                          value={catalogueValues[input.id] || ''}
                          onChange={(event) => setCatalogueValues((current) => ({ ...current, [input.id]: event.target.value }))}
                        />
                      </label>
                    ))}
                  </div>
                </>
              ) : null}
            </fieldset>
            {teams.length === 0 ? (
              <p className="onboard-unavailable">
                You need a team before you can raise a request.{' '}
                <Link href="/portal-access/teams">Manage team membership</Link>
                {' '}or <Link href="/portal-access/users">contact an administrator</Link>.
              </p>
            ) : null}
            <fieldset className="form-section">
              <legend className="form-section__title">Scope</legend>
              <p className="form-section__copy">Project and environment come from the page address when they are present. Services are the same catalogue used on the access request.</p>
            <div className="portal-form-grid">
            <label className="label" htmlFor="request-team">Team<span className="form-req" aria-hidden="true"> *</span>
            <select
              id="request-team"
              className="input"
              value={team}
              onChange={(event) => {
                const slug = event.target.value;
                setTeam(slug);
                envLocked.current = false;
              }}
              required
            >
              <option value="">Choose a team</option>
              {teams.map((item) => (
                <option key={item.id} value={item.slug}>{item.name}</option>
              ))}
            </select>
            </label>
            <label className="label" htmlFor="request-project">Project<span className="form-req" aria-hidden="true"> *</span>
            <select
              id="request-project"
              className="input"
              value={projectId}
              onChange={(event) => {
                const nextId = event.target.value;
                setProjectId(nextId);
                setCloud('');
                setServiceId('');
                envLocked.current = false;
                leftOpen.current = { env: false, cloud: false };
              }}
              required
            >
              <option value="">Choose a project</option>
              {projects.map((item) => (
                <option key={item.id} value={item.id}>{item.code ? `${item.name} (${item.code})` : item.name}</option>
              ))}
            </select>
            </label>
            <label className="label" htmlFor="request-env">Environment<span className="form-req" aria-hidden="true"> *</span>
            <select
              id="request-env"
              className="input"
              value={projectId ? env : ''}
              onChange={(event) => {
                envLocked.current = true;
                setEnv(event.target.value);
                setEnvNote('');
              }}
              required={Boolean(projectId)}
              disabled={!projectId}
            >
              <option value="">{projectId ? 'Choose an environment' : 'Choose a project first'}</option>
              {environmentOptions.map((name) => <option key={name} value={name}>{name}</option>)}
            </select>
            </label>
            {!projectId ? <p className="access-hint portal-form-grid__span-2">Environment stays unset until a project is chosen. It then uses the selected scope when that environment belongs to the project.</p> : null}
            {envNote ? <p className="access-hint portal-form-grid__span-2">{envNote}</p> : null}
            <label className="label" htmlFor="request-cloud">Cloud<span className="form-req" aria-hidden="true"> *</span>
            <select
              id="request-cloud"
              className="input"
              value={cloud}
              onChange={(event) => { setCloud(event.target.value); setServiceId(''); setServiceQuery(''); }}
              required
              disabled={!projectId}
            >
              <option value="">{projectId ? 'Select a cloud' : 'Choose a project first'}</option>
              {cloudOptions.map((name) => <option key={name} value={name}>{name.toUpperCase()}</option>)}
            </select>
            </label>
            <label className="label" htmlFor="request-priority">Priority
            <select id="request-priority" className="input" value={priority} onChange={(event) => setPriority(event.target.value)}>
              <option value="low">Low</option>
              <option value="medium">Medium</option>
              <option value="high">High</option>
              <option value="critical">Critical</option>
            </select>
            </label>
            </div>
            <label className="label" htmlFor="request-service-search">Service<span className="form-req" aria-hidden="true"> *</span></label>
            <input id="request-service-search" className="input" type="search" value={serviceQuery} onChange={(event) => setServiceQuery(event.target.value)} placeholder="Search services" disabled={!cloud} />
            <div className="iam-choices" role="radiogroup" aria-label="Services">
              {!cloud ? <p className="access-hint">Choose a cloud to see its services.</p> : visibleServices.length === 0 ? <p className="access-hint">No services match that search.</p> : visibleServices.map((item) => (
                <label key={item.id} className={serviceId === item.id ? 'is-current' : undefined}>
                  <input type="radio" name="request-service" value={item.id} checked={serviceId === item.id} onChange={() => setServiceId(item.id)} />
                  <span>{item.label}</span>
                </label>
              ))}
            </div>
            </fieldset>
            <details className="onboard-advanced">
              <summary>Timing and note <span className="onboard-optional">Optional</span></summary>
            <label className="label" htmlFor="request-due">Needed by</label>
            <input id="request-due" className="input" type="date" value={dueDate} onChange={(event) => setDueDate(event.target.value)} />
            <label className="label" htmlFor="request-note">Note for the reviewer</label>
            <input id="request-note" className="input" value={comment} onChange={(event) => setComment(event.target.value)} placeholder="What should the reviewer know?" />
            </details>
            <section className="portal-surface portal-surface--tight" aria-label="Review before raising">
              <h2>Review before raising</h2>
              <p>{chosenService?.label || 'Choose a service'} · {selectedProject?.name || 'No project'} · {env || 'No environment'} · {priority}</p>
              <p className="access-hint">If something is wrong, change it in the section above. This raises the request for the selected project.</p>
            </section>
            <div className="portal-form-actions">
              <BlockedAction blocked={teams.length === 0} reason="You need a team before you can raise a request.">
              <button type="submit" className="btn btn-primary" disabled={saving || teams.length === 0} title={teams.length === 0 ? 'You need a team before you can raise a request.' : 'Raise request'}>
                {saving ? 'Raising…' : 'Raise request'}
              </button>
              </BlockedAction>
              <Link href="/my-requests" className="btn btn-secondary">Cancel</Link>
            </div>
          </form>
        </div>
      </DevOpsLayout>
    </>
  );
}
