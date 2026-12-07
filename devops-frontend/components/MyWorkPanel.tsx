import Link from 'next/link';
import { useEffect, useRef, useState } from 'react';
import LinkedJiraWork from './LinkedJiraWork';
import { statTileValue } from '../lib/statDisplay';
import {
  DeskError,
  DeskStateChip,
  LoadState,
  PORTAL_LOAD_TIMEOUT_MS,
  WORK_KINDS,
  WORK_PAGE_SIZES,
  buildPortalApiUrl,
  errorWorkView,
  hiddenWorkView,
  parseAssignedQueueView,
  parseWorkView,
  portalFetch,
  unknownWorkView,
  useWorkspaceScope,
  workKind,
  workKindLabel,
  workPageSize,
  workRecordHref,
  workspaceFailure,
  workspaceFullyScoped,
  workspaceQuery,
  workspaceScopeChoice,
  workspaceServiceBlock,
  type LoadFailure,
  type WorkKind,
  type WorkPageSize,
  type WorkView,
} from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import { expireSession } from '../lib/sessionExpiry';

const TOKEN_KEY = 'devops_token';

type WaitingHandover = {
  id: number;
  team_name: string;
  shift_date: string;
  state: string;
  incoming_name: string;
  outgoing_name: string;
};

function HandoverWaitingPanel({ apiUrl }: { apiUrl: string }) {
  const [items, setItems] = useState<WaitingHandover[]>([]);
  const [message, setMessage] = useState('');
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    if (!apiUrl) return;
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) {
      setLoading(false);
      return;
    }
    let cancel = false;
    setLoading(true);
    fetch(`${apiUrl}/api/oncall/handovers?waiting=me`, { headers: { Authorization: `Bearer ${token}` } })
      .then(async (response) => {
        const data = await response.json().catch(() => ({}));
        if (cancel) return;
        if (!response.ok) {
          setMessage(typeof data.error === 'string' ? data.error : 'Handovers waiting for you could not be loaded.');
          setItems([]);
          return;
        }
        setMessage('');
        setItems(Array.isArray(data.handovers) ? data.handovers : []);
      })
      .catch(() => {
        if (!cancel) {
          setMessage('Handovers waiting for you could not be loaded.');
          setItems([]);
        }
      })
      .finally(() => {
        if (!cancel) setLoading(false);
      });
    return () => {
      cancel = true;
    };
  }, [apiUrl]);

  return (
    <section className="portal-surface" aria-label="On-call handovers for you" aria-busy={loading}>
      <div className="portal-surface__header">
        <div>
          <h2 className="portal-surface__title">Handovers for me</h2>
          <p className="portal-surface__subtitle">On-call handovers waiting for you to submit or acknowledge.</p>
        </div>
        <Link href="/on-call/handovers" className="btn btn-secondary btn-sm">All handovers</Link>
      </div>
      {message ? <p className="access-hint">{message}</p> : null}
      {loading ? (
        <p>Loading handovers…</p>
      ) : items.length ? (
        <ul className="handover-cards">
          {items.map((row) => (
            <li key={row.id}>
              <Link href={`/on-call/handovers/${row.id}`}>
                {row.state === 'submitted' ? 'Acknowledge' : 'Submit'} {row.team_name}
              </Link>
              {' · '}{row.shift_date} · {row.outgoing_name} to {row.incoming_name}
            </li>
          ))}
        </ul>
      ) : !message ? <p>No handover is waiting for you.</p> : null}
    </section>
  );
}

const PLAIN_KIND: Record<WorkKind, string> = {
  deployment: 'Releases',
  incident: 'Incidents',
  security: 'Security',
  resource: 'Resources',
  owner: 'Ownership',
};

type LoadResult = {
  view: WorkView;
  message: string;
  failure?: LoadFailure | null;
};

function toLoadFailure(label: string, err: unknown, url?: string): LoadFailure {
  const timedOut = err instanceof Error && err.name === 'AbortError';
  return {
    label,
    status: timedOut ? 'timed out' : undefined,
    url,
    message: timedOut ? 'timed out' : (err instanceof Error ? err.message : 'request failed'),
  };
}

async function loadScopedWorkspace(apiUrl: string, path: string, projectId: string, environment: string, extra: Record<string, string>): Promise<LoadResult> {
  const token = localStorage.getItem(TOKEN_KEY);
  if (!token) return { view: unknownWorkView(), message: 'workspace request failed', failure: { label: 'my work', message: 'workspace request failed' } };
  const url = buildPortalApiUrl(apiUrl, `${path}?${workspaceQuery(projectId, environment, extra)}`);
  try {
    const response = await portalFetch(url, { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS });
    const body = await response.json().catch(() => null);
    if (response.status === 401 || response.status === 403) {
      expireSession();
      return { view: unknownWorkView(), message: '' };
    }
    if (!response.ok) {
      const failure = workspaceFailure(response.status, body);
      return {
        view: failure.state === 'error' ? errorWorkView() : hiddenWorkView(),
        message: failure.message,
        failure: failure.state === 'error' ? { label: 'my work', status: response.status, url, message: failure.message } : null,
      };
    }
    return { view: parseWorkView(body, projectId, environment), message: '' };
  } catch (err) {
    const failure = toLoadFailure('my work', err, url);
    return { view: errorWorkView(), message: failure.message || 'workspace request failed', failure };
  }
}

async function loadAssignedQueue(apiUrl: string, projectId: string, environment: string, page: number, pageSize: WorkPageSize): Promise<LoadResult> {
  const token = localStorage.getItem(TOKEN_KEY);
  if (!token) return { view: unknownWorkView(), message: 'workspace request failed', failure: { label: 'my work', message: 'workspace request failed' } };
  const params = new URLSearchParams();
  if (/^[1-9]\d*$/.test(projectId)) params.set('project_id', projectId);
  if (environment.trim()) params.set('environment', environment.trim());
  const query = params.toString();
  const path = `/api/devops/workspace${query ? `?${query}` : ''}`;
  const url = buildPortalApiUrl(apiUrl, path);
  try {
    const response = await portalFetch(url, { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS });
    const body = await response.json().catch(() => null);
    if (response.status === 401 || response.status === 403) {
      expireSession();
      return { view: unknownWorkView(), message: '' };
    }
    if (!response.ok) {
      return { view: errorWorkView(), message: 'workspace request failed', failure: { label: 'my work', status: response.status, url, message: 'workspace request failed' } };
    }
    return { view: parseAssignedQueueView(body, page, pageSize), message: '' };
  } catch (err) {
    const failure = toLoadFailure('my work', err, url);
    return { view: errorWorkView(), message: failure.message || 'workspace request failed', failure };
  }
}

export function MyWorkSummary() {
  const apiUrl = useApiUrl();
  const { scope } = useWorkspaceScope();
  const [view, setView] = useState<WorkView>(hiddenWorkView());
  const [message, setMessage] = useState('');
  const scoped = workspaceFullyScoped(scope.projectId, scope.environment);

  useEffect(() => {
    if (!apiUrl) return;
    let cancel = false;
    setMessage('');
    const load = scoped
      ? loadScopedWorkspace(apiUrl, '/api/workspace', scope.projectId, scope.environment, { page_size: '10' })
      : loadAssignedQueue(apiUrl, scope.projectId, scope.environment, 1, 10);
    load
      .then((result) => {
        if (cancel) return;
        setView(result.view);
        setMessage(result.message);
      })
      .catch(() => {
        if (cancel) return;
        setView(errorWorkView());
        setMessage('workspace request failed');
      });
    return () => {
      cancel = true;
    };
  }, [apiUrl, scoped, scope.environment, scope.projectId]);

  const href = scoped ? `/my-work?${workspaceQuery(scope.projectId, scope.environment)}` : '/my-work';

  return (
    <section className="v3-panel" aria-label="My work and services">
      <div className="v3-panel__head">
        <h2>My work and services</h2>
        <DeskStateChip value={view.state} />
        <Link href={href} className="btn btn-secondary">Open</Link>
      </div>
      <DeskError message={message} />
      <ul className="my-work__sections">
        {view.sections.map((section) => (
          <li key={section.kind}>
            <Link href={workRecordHref(scope.projectId, scope.environment, section.kind, '')}>
              <span>{workKindLabel(section.kind)}</span>
              <DeskStateChip value={section.state} />
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}

export function MyWorkDesk({
  projectId,
  environment,
  kind,
  service,
  page,
  pageSize,
  sourceId,
  onKind,
  onService,
  onPage,
  onPageSize,
}: {
  projectId: string;
  environment: string;
  kind: string;
  service: string;
  page: number;
  pageSize: WorkPageSize;
  sourceId: string;
  onKind: (kind: WorkKind | '') => void;
  onService: (service: string) => void;
  onPage: (page: number) => void;
  onPageSize: (size: WorkPageSize) => void;
}) {
  const apiUrl = useApiUrl();
  const { scope, updateScope } = useWorkspaceScope();
  const chosen = workspaceScopeChoice(projectId, environment, scope.projectId, scope.environment);
  const scoped = workspaceFullyScoped(chosen.projectId, chosen.environment);
  const [environments, setEnvironments] = useState<string[]>([]);
  const [projects, setProjects] = useState<Array<{ id: number; name: string; code?: string }>>([]);
  const [pageView, setPageView] = useState<WorkView>(hiddenWorkView());
  const [workView, setWorkView] = useState<WorkView>(hiddenWorkView());
  const [serviceView, setServiceView] = useState<WorkView>(hiddenWorkView());
  const [message, setMessage] = useState('');
  const [serviceMessage, setServiceMessage] = useState('');
  const [loadFailure, setLoadFailure] = useState<LoadFailure | null>(null);
  const [draftService, setDraftService] = useState(service);
  const [loading, setLoading] = useState(true);
  const [reloadKey, setReloadKey] = useState(0);
  const selectedKind = workKind(kind);
  const scrolledHash = useRef('');

  useEffect(() => {
    setDraftService(service);
  }, [service]);

  useEffect(() => {
    if (!apiUrl) return;
    let cancel = false;
    setLoading(true);
    setMessage('');
    setLoadFailure(null);
    if (!scoped) {
      loadAssignedQueue(apiUrl, chosen.projectId, chosen.environment, page, pageSize)
        .then((result) => {
          if (cancel) return;
          let view = result.view;
          if (selectedKind) {
            const filtered = view.items.filter((item) => item.kind === selectedKind);
            view = {
              ...view,
              items: filtered,
              total: filtered.length,
              sections: view.sections.map((section) => (
                section.kind === selectedKind
                  ? section
                  : { ...section, count: 0, state: section.state === 'error' ? section.state : 'empty' }
              )),
            };
          }
          setPageView(result.view.state === 'error' ? errorWorkView() : result.view);
          setWorkView(result.view.state === 'error' ? errorWorkView() : view);
          setMessage(result.message);
          setLoadFailure(result.failure || null);
          setLoading(false);
        })
        .catch((err) => {
          if (cancel) return;
          setPageView(errorWorkView());
          setWorkView(errorWorkView());
          setMessage('workspace request failed');
          setLoadFailure(toLoadFailure('my work', err));
          setLoading(false);
        });
      return () => {
        cancel = true;
      };
    }
    const extra: Record<string, string> = { page: String(page), page_size: String(pageSize) };
    if (selectedKind) extra.kind = selectedKind;
    if (!workspaceServiceBlock(service)) extra.service = service.trim().toLowerCase();
    Promise.all([
      loadScopedWorkspace(apiUrl, '/api/workspace', chosen.projectId, chosen.environment, { page_size: String(pageSize) }),
      loadScopedWorkspace(apiUrl, '/api/workspace/work', chosen.projectId, chosen.environment, extra),
    ])
      .then(([pageResult, workResult]) => {
        if (cancel) return;
        const failed = pageResult.view.state === 'error' || workResult.view.state === 'error';
        setPageView(failed ? errorWorkView() : pageResult.view);
        setWorkView(failed ? errorWorkView() : workResult.view);
        setMessage(failed ? pageResult.message || workResult.message || 'workspace request failed' : '');
        setLoadFailure(failed ? (pageResult.failure || workResult.failure || { label: 'my work', message: 'workspace request failed' }) : null);
        setLoading(false);
      })
      .catch((err) => {
        if (cancel) return;
        setPageView(errorWorkView());
        setWorkView(errorWorkView());
        setMessage('workspace request failed');
        setLoadFailure(toLoadFailure('my work', err));
        setLoading(false);
      });
    return () => {
      cancel = true;
    };
  }, [apiUrl, chosen.environment, chosen.projectId, page, pageSize, scoped, selectedKind, service, reloadKey]);

  useEffect(() => {
    if (!apiUrl) return;
    if (!scoped) {
      setServiceView(hiddenWorkView());
      setServiceMessage('');
      return;
    }
    const serviceBlock = service ? workspaceServiceBlock(service) : 'One service is required.';
    if (serviceBlock) {
      setServiceView(hiddenWorkView());
      setServiceMessage(service && serviceBlock !== 'One service is required.' ? serviceBlock : '');
      return;
    }
    let cancel = false;
    loadScopedWorkspace(apiUrl, '/api/workspace/services', chosen.projectId, chosen.environment, {
      service: service.trim().toLowerCase(),
      page: String(page),
      page_size: String(pageSize),
    })
      .then((result) => {
        if (cancel) return;
        setServiceView(result.view);
        setServiceMessage(result.message);
      })
      .catch(() => {
        if (cancel) return;
        setServiceView(errorWorkView());
        setServiceMessage('workspace request failed');
      });
    return () => {
      cancel = true;
    };
  }, [apiUrl, chosen.environment, chosen.projectId, page, pageSize, scoped, service]);

  function applyService() {
    const next = draftService.trim().toLowerCase();
    const serviceBlock = workspaceServiceBlock(next);
    if (serviceBlock && next !== '') {
      setServiceMessage(serviceBlock);
      return;
    }
    onService(next);
  }

  useEffect(() => {
    if (!apiUrl) return;
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    let cancel = false;
    fetch(`${apiUrl}/api/devops/projects`, { headers: { Authorization: `Bearer ${token}` } })
      .then((response) => (response.ok ? response.json() : null))
      .then((body) => {
        if (cancel) return;
        const rows = Array.isArray(body?.projects) ? body.projects : [];
        setProjects(rows.map((row: { id?: number; name?: string; code?: string }) => ({
          id: Number(row.id) || 0,
          name: String(row.name || '').trim() || 'Project',
          code: String(row.code || '').trim(),
        })).filter((row: { id: number }) => row.id > 0));
      })
      .catch(() => {
        if (!cancel) setProjects([]);
      });
    return () => {
      cancel = true;
    };
  }, [apiUrl]);

  useEffect(() => {
    if (!apiUrl) return;
    if (!/^[1-9]\d*$/.test(chosen.projectId)) {
      setEnvironments([]);
      return;
    }
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token) return;
    let cancel = false;
    fetch(`${apiUrl}/api/devops/environment-catalog?project_id=${chosen.projectId}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then((response) => (response.ok ? response.json() : null))
      .then((body) => {
        if (cancel) return;
        const names = Array.isArray(body?.environments)
          ? body.environments.map((row: { name?: string }) => String(row?.name || '').trim()).filter(Boolean)
          : [];
        setEnvironments(names.length ? names : ['dev', 'uat', 'prod']);
      })
      .catch(() => {
        if (!cancel) setEnvironments(['dev', 'uat', 'prod']);
      });
    return () => {
      cancel = true;
    };
  }, [apiUrl, chosen.projectId]);

  const focused = sourceId && workView.items.some((item) => item.key.endsWith(`:${sourceId}`));
  const lastPage = Math.max(1, Math.ceil(workView.total / pageSize));
  const shownPage = pageView;
  const shownWork = workView;
  const shownMessage = shownPage.state === 'error' ? message : '';
  const allProjects = !/^[1-9]\d*$/.test(chosen.projectId);
  // Use the work request loading flag only — pageView can stay non-ready while the assigned list is already usable.
  const summaryBusy = loading;
  const decisionCount = shownWork.items.filter((item) => /review|approv/i.test(item.state) || /review|approv/i.test(item.label)).length;

  useEffect(() => {
    if (typeof window === 'undefined' || loading) return;
    const hash = window.location.hash.replace(/^#/, '');
    if (hash !== 'waiting-on-you') {
      scrolledHash.current = '';
      return;
    }
    if (scrolledHash.current === hash) return;
    scrolledHash.current = hash;
    const target = document.getElementById('waiting-on-you');
    if (!target) return;
    window.requestAnimationFrame(() => {
      target.scrollIntoView({ block: 'start', behavior: 'smooth' });
    });
  }, [loading, shownWork.total]);

  const meta = (item: { owner: string; service: string }) => [item.service, item.owner].map((value) => value.trim()).filter(Boolean).join(' · ');

  return (
    <div className="work-page">
      <header className="work-page__head">
        <div>
          <p className="ops-kicker">My work</p>
          <h1>Your personal work list</h1>
          <p>Work assigned to you. Use the top bar to filter by project or environment.</p>
        </div>
        <Link href="/service-desk" className="btn btn-secondary">Open service desk</Link>
      </header>
      <div id="waiting-on-you" className="work-waiting-on-you">
        {/* Tiles live inside the heading block so they cannot sink below Linked Jira (SHA-39). */}
        <header className="work-waiting-on-you__head">
          <div>
            <h2>Waiting on you</h2>
            <p>Tickets, changes, and incidents assigned to you in this scope.</p>
          </div>
          <section className="ops-minis work-waiting-on-you__tiles" aria-label="Waiting on you summary" aria-busy={summaryBusy}>
            <article className="ops-mini ops-mini--mint">
              <span>Assigned</span>
              <strong>{statTileValue(summaryBusy, shownWork.total)}</strong>
              <small>{loading ? 'Loading…' : shownWork.total ? (scoped ? 'In this environment' : 'In this scope') : 'Nothing assigned here'}</small>
            </article>
            <article className="ops-mini ops-mini--lilac">
              <span>Needs a decision</span>
              <strong>{statTileValue(summaryBusy, decisionCount)}</strong>
              <small>{loading ? 'Loading…' : 'Reviews and approvals'}</small>
            </article>
          </section>
        </header>
        {!scoped ? (
          <section className="ops-caught work-guide">
            <h3>{allProjects ? 'Showing work across all projects' : 'Showing every environment in this project'}</h3>
            <p>
              {allProjects
                ? 'Choose a project and environment in the top bar to narrow this list.'
                : 'Choose an environment in the top bar to narrow further, or leave it open for the whole project.'}
            </p>
            {allProjects && projects.length > 0 ? (
              <div className="work-kinds" role="group" aria-label="Optional project filter">
                {projects.map((project) => (
                  <button
                    key={project.id}
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => updateScope({ projectId: String(project.id) })}
                  >
                    Filter to {project.name}
                  </button>
                ))}
              </div>
            ) : null}
            {!allProjects && environments.length > 0 ? (
              <div className="work-kinds" role="group" aria-label="Optional environment filter">
                {environments.map((name) => (
                  <button key={name} type="button" className="btn btn-secondary" onClick={() => updateScope({ environment: name })}>
                    Focus {name}
                  </button>
                ))}
              </div>
            ) : null}
          </section>
        ) : null}
        {!loading && !loadFailure && shownWork.items.length === 0 ? (
          <section className="ops-caught">
            <h2>Nothing is waiting on you.</h2>
            <p>
              {scoped
                ? 'No items are assigned to you in this environment. Change the environment in the top bar, or open the service desk to see every ticket.'
                : 'No items are assigned to you in this scope. Open the service desk to see every ticket.'}
            </p>
            <Link href="/service-desk" className="btn btn-primary">Open service desk</Link>
          </section>
        ) : null}
        {loadFailure && !loading ? (
          <LoadState failure={loadFailure} onRetry={() => setReloadKey((value) => value + 1)} />
        ) : shownMessage ? (
          <DeskError message={shownMessage} />
        ) : null}
        {loading || (!loadFailure && shownWork.items.length > 0) ? <section className="work-board" aria-label="Waiting on you list">
          <div className="work-toolbar">
            <div className="work-kinds" role="group" aria-label="Filter by type">
              <button type="button" className={selectedKind === '' ? 'is-selected' : ''} onClick={() => onKind('')}>All types</button>
              {WORK_KINDS.map((item) => {
                const section = shownPage.sections.find((entry) => entry.kind === item);
                return (
                  <button key={item} type="button" className={selectedKind === item ? 'is-selected' : ''} onClick={() => onKind(item)}>
                    {PLAIN_KIND[item]}
                    {section && section.count > 0 ? <small>{section.count}</small> : null}
                  </button>
                );
              })}
            </div>
            <label className="work-size">
              Items per page
              <select className="input" value={pageSize} onChange={(event) => onPageSize(workPageSize(event.target.value))} aria-label="Rows per page">
                {WORK_PAGE_SIZES.map((size) => (
                  <option key={size} value={size}>{size}</option>
                ))}
              </select>
            </label>
          </div>
          {loading ? <p className="work-empty">Loading work…</p> : null}
          {!loading && !loadFailure && shownWork.items.length > 0 ? (
            <ul className="work-list">
              {shownWork.items.map((item) => (
                <li key={item.key}>
                  <Link href={item.href} aria-current={focused && item.key.endsWith(`:${sourceId}`) ? 'true' : undefined}>
                    <span className="work-kind">{PLAIN_KIND[item.kind]}</span>
                    <span>
                      <strong>{item.label}</strong>
                      {meta(item) ? <small>{meta(item)}</small> : null}
                    </span>
                    <DeskStateChip value={item.state} />
                  </Link>
                </li>
              ))}
            </ul>
          ) : null}
          {!loading && shownWork.items.length > 0 && lastPage > 1 ? (
            <div className="work-pager">
              <button type="button" className="btn btn-secondary" disabled={page <= 1} onClick={() => onPage(page - 1)}>Previous</button>
              <span>Page {page} of {lastPage}</span>
              <button type="button" className="btn btn-secondary" disabled={page >= lastPage} onClick={() => onPage(page + 1)}>Next</button>
            </div>
          ) : null}
        </section> : null}
      </div>
      <HandoverWaitingPanel apiUrl={apiUrl} />
      {scoped ? <section className="work-lookup" aria-label="Find one service">
        <h2>Find one service</h2>
        <p>Type a service name to see only the work for that service. Leave it blank and choose Show to return to your full list.</p>
        <form
          className="work-lookup__row"
          onSubmit={(event) => {
            event.preventDefault();
            applyService();
          }}
        >
          <input id="work-service" className="input" name="service" aria-label="Service name" value={draftService} autoComplete="off" placeholder="Example: payments-api" onChange={(event) => setDraftService(event.target.value)} />
          <button type="submit" className="btn btn-primary">Show this service</button>
        </form>
        <DeskError message={serviceMessage} />
        {serviceView.state === 'error' ? <p className="work-empty">This service could not be loaded.</p> : null}
        {!service || serviceMessage || serviceView.state === 'error' ? null : serviceView.items.length === 0 ? (
          <p className="work-empty">No work was found for this service.</p>
        ) : (
          <ul className="work-list">
            {serviceView.items.map((item) => (
              <li key={item.key}>
                <Link href={item.href}>
                  <span className="work-kind">{PLAIN_KIND[item.kind]}</span>
                  <span>
                    <strong>{item.label}</strong>
                    {meta(item) ? <small>{meta(item)}</small> : null}
                  </span>
                  <DeskStateChip value={item.state} />
                </Link>
              </li>
            ))}
          </ul>
        )}
      </section> : null}
      <LinkedJiraWork apiUrl={apiUrl} browseAll allowActions={false} />
    </div>
  );
}

export function readWorkPageSize(value: string): WorkPageSize {
  return workPageSize(value);
}
