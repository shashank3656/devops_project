import { useCallback, useEffect, useRef, useState } from 'react';
import { useRouter } from 'next/router';
import Head from 'next/head';
import Link from 'next/link';
import OverviewDay from '../components/OverviewDay';
import { DoNext, GapsToClose } from '../components/OverviewWork';
import AwaySummary from '../components/AwaySummary';
import DevOpsLayout from '../components/DevOpsLayout';
import ScopedLink from '../components/ScopedLink';
import { useApiUrl } from '../context/ApiUrlContext';
import {
  FreshnessIndicator,
  LoadState,
  PORTAL_LOAD_TIMEOUT_MS,
  buildPortalApiUrl,
  portalFetch,
  useNewLook,
  useWorkspaceScope,
  WORKSPACE_SCOPE_EVENT,
  WorkQueue,
  readWorkspaceScope,
  type LoadFailure,
  type QueueItem,
  type WorkspacePayload,
} from '@infragate/ui';
import { environmentMatches } from '../lib/operationalViews';
import { readOverviewGaps, type OverviewGap } from '../lib/overviewGaps';
import { daySentence, overviewHeading, readOverviewDay, type OverviewDay as Day } from '../lib/overviewDay';
import { loadTicketAudience } from '../lib/ticketAudience';
import { readRecentServices, type RecentService } from '../lib/recentServices';
import { expireIfUnauthorized, expireSession } from '../lib/sessionExpiry';
import FreezeBanner from '../components/FreezeBanner';
import ServiceSetupChecklist from '../components/ServiceSetupChecklist';
import {
  buildPlatformSetupSteps,
  buildServiceSetupOptional,
  buildServiceSetupSteps,
  resolvePlatformSetupFlags,
  type PlatformSetupFlags,
  type ServiceSetupFields,
} from '../lib/serviceSetup';

const DEVOPS_TOKEN_KEY = 'devops_token';
const emptyWorkspace: WorkspacePayload = {
  title: 'Operations queue',
  subtitle: 'Promotions, incidents, and production-impacting PRs.',
  needs_you: [],
  failed: [],
  pipeline: { stages: [] },
  activity: [],
};
interface SetupService extends ServiceSetupFields {
  name: string;
}

function queueNumericId(item: QueueItem): number {
  const fromRef = String(item.ref || '').match(/(\d+)/);
  if (fromRef) return Number(fromRef[1]) || 0;
  const fromId = String(item.id || '').match(/(\d+)/);
  return fromId ? Number(fromId[1]) || 0 : 0;
}

export default function DevOpsDashboard() {
  const router = useRouter();
  const routerRef = useRef(router);
  routerRef.current = router;
  const apiUrl = useApiUrl();
  const newLook = useNewLook();
  const [day, setDay] = useState<Day | null>(null);
  const [dayLoading, setDayLoading] = useState(true);
  const [workspace, setWorkspace] = useState<WorkspacePayload>(emptyWorkspace);
  const [loading, setLoading] = useState(true);
  const [queueLoading, setQueueLoading] = useState(true);
  const [loadFailure, setLoadFailure] = useState<LoadFailure | null>(null);
  const [refreshFailed, setRefreshFailed] = useState(false);
  const [serviceCount, setServiceCount] = useState<number | null>(null);
  const [gaps, setGaps] = useState<OverviewGap[]>(() => readOverviewGaps(null));
  const [setupService, setSetupService] = useState<SetupService | null>(null);
  const [onCallReady, setOnCallReady] = useState(false);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const hasQueueData = useRef(false);
  const [recentServices, setRecentServices] = useState<RecentService[]>([]);
  const [toast, setToast] = useState('');
  const knownActionIds = useRef<Set<string>>(new Set());
  const [platformFlags, setPlatformFlags] = useState<PlatformSetupFlags>({
    hasProject: false,
    hasCloud: false,
    hasBilling: false,
    hasCluster: false,
    hasScans: false,
  });
  const { scope } = useWorkspaceScope();

  // Mark Project Done as soon as workspace scope already has a project (SHA-56).
  useEffect(() => {
    const scopedId = Number(scope.projectId) || 0;
    if (scopedId <= 0) return;
    setPlatformFlags((prev) => (
      prev.hasProject && prev.projectId === scopedId
        ? prev
        : { ...prev, hasProject: true, projectId: scopedId }
    ));
  }, [scope.projectId]);

  const loadWorkspace = useCallback((opts?: { silent?: boolean }) => {
    if (!apiUrl) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      setLoading(false);
      setQueueLoading(false);
      expireSession();
      return;
    }
    if (!opts?.silent) {
      setLoading(true);
      setQueueLoading(true);
      setLoadFailure(null);
    }
    const current = readWorkspaceScope();
    const workspaceParams = new URLSearchParams();
    if (current.projectId.trim()) workspaceParams.set('project_id', current.projectId);
    if (current.environment.trim()) workspaceParams.set('environment', current.environment);
    const workspaceQuery = workspaceParams.toString();
    const workspacePath = workspaceQuery
      ? `/api/devops/workspace?${workspaceQuery}`
      : '/api/devops/workspace';
    const workspaceUrl = buildPortalApiUrl(apiUrl, workspacePath);
    const servicePath = `/api/devops/services?view=summary${workspaceQuery ? `&${workspaceQuery}` : ''}`;
    const optionalJson = (path: string) => portalFetch(buildPortalApiUrl(apiUrl, path), {
      token,
      timeoutMs: PORTAL_LOAD_TIMEOUT_MS,
    }).then(async (res) => {
      if (expireIfUnauthorized(res.status)) return null;
      return res.ok ? res.json() : null;
    }).catch(() => null);

    // Platform setup / scorecards load independently so Overview is usable while /workspace catches up.
    const platformLoad = Promise.all([
      optionalJson('/api/devops/projects'),
      optionalJson('/api/devops/cloud/accounts'),
      optionalJson('/api/devops/cost-digest'),
      optionalJson('/api/devops/k8s-connections'),
      portalFetch(buildPortalApiUrl(apiUrl, servicePath), { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS }).then(async (res) => {
        if (expireIfUnauthorized(res.status)) return null;
        return res.ok ? res.json() : null;
      }).catch(() => null),
      optionalJson('/api/devops/monitor-findings?limit=1'),
    ]).then(([projectsBody, cloudBody, costBody, k8sBody, servicesBody, findingsBody]) => {
      const incomplete = servicesBody?.setup && typeof servicesBody.setup === 'object' ? servicesBody.setup as ServiceSetupFields : null;
      setGaps(readOverviewGaps(servicesBody));
      setServiceCount(typeof servicesBody?.total === 'number' ? servicesBody.total : null);
      setSetupService(incomplete && (Number(incomplete.id) || 0) > 0 ? {
        ...incomplete,
        id: Number(incomplete.id) || 0,
        name: String(incomplete.service || 'Service'),
      } : null);
      setPlatformFlags(resolvePlatformSetupFlags({
        projectsBody,
        cloudBody,
        costBody,
        k8sBody,
        servicesBody,
        findingsBody,
        scopedProjectId: current.projectId,
        setupProjectId: incomplete?.project_id,
      }));
    }).catch(() => {
      setPlatformFlags(resolvePlatformSetupFlags({ scopedProjectId: current.projectId }));
    }).finally(() => {
      // Scorecards can render without waiting on the slower action queue.
      if (!opts?.silent) setLoading(false);
    });

    const queueLoad = portalFetch(workspaceUrl, { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS })
      .then(async (res) => {
        if (expireIfUnauthorized(res.status)) return null;
        if (!res.ok) {
          const err = new Error(`Home could not load (${res.status}).`) as Error & { status?: number };
          err.status = res.status;
          throw err;
        }
        return res.json();
      })
      .then((data) => {
        if (!data?.workspace) throw new Error('Home response was empty.');
        return loadTicketAudience(apiUrl).then((audience) => {
          setUpdatedAt(new Date());
          const nextWorkspace = audience.scope === 'all' ? data.workspace : { ...data.workspace, activity: [] };
          const nextIds = [
            ...(nextWorkspace.needs_you || []),
            ...(nextWorkspace.failed || []),
          ].map((item: QueueItem) => item.id);
          if (knownActionIds.current.size > 0) {
            const fresh = nextIds.filter((id: string) => !knownActionIds.current.has(id));
            if (fresh.length) {
              setToast(fresh.length === 1 ? 'New item in Needs my action' : `${fresh.length} new items in Needs my action`);
              window.setTimeout(() => setToast(''), 5000);
            }
          }
          knownActionIds.current = new Set(nextIds);
          hasQueueData.current = true;
          setWorkspace(nextWorkspace);
          setLoadFailure(null);
          setRefreshFailed(false);
        });
      })
      .catch((err: Error) => {
        const timedOut = err?.name === 'AbortError';
        const failure: LoadFailure = {
          label: 'action queue',
          status: timedOut ? 'timed out' : (typeof (err as Error & { status?: number }).status === 'number' ? (err as Error & { status: number }).status : undefined),
          url: workspaceUrl,
          message: timedOut ? 'timed out' : (err?.message || 'Home could not load.'),
        };
        if (opts?.silent && hasQueueData.current) {
          setRefreshFailed(true);
          return;
        }
        setWorkspace(emptyWorkspace);
        hasQueueData.current = false;
        setOnCallReady(false);
        setPlatformFlags((prev) => (
          prev.hasProject || !current.projectId.trim()
            ? prev
            : resolvePlatformSetupFlags({ scopedProjectId: current.projectId })
        ));
        setLoadFailure(failure);
      })
      .finally(() => setQueueLoading(false));

    void Promise.all([platformLoad, queueLoad]);
  }, [apiUrl]);

  useEffect(() => {
    loadWorkspace();
    setRecentServices(readRecentServices());
  }, [apiUrl, loadWorkspace]);

  // Only the new look has the chart. It loads on its own, so the list of work never waits for it.
  const loadDay = useCallback(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!apiUrl || !token) return () => undefined;
    let current = true;
    const params = new URLSearchParams();
    if (scope.projectId) params.set('project_id', scope.projectId);
    if (scope.environment) params.set('environment', scope.environment);
    portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/workspace/day?${params}`), { token, timeoutMs: PORTAL_LOAD_TIMEOUT_MS })
      .then((res) => (res.ok ? res.json() : null))
      .catch(() => null)
      .then((body) => {
        if (!current) return;
        setDay(readOverviewDay(body));
        setDayLoading(false);
      });
    return () => {
      current = false;
    };
  }, [apiUrl, scope.environment, scope.projectId]);

  useEffect(() => {
    if (!newLook) return;
    setDay(null);
    setDayLoading(true);
    let stop = loadDay();
    const id = window.setInterval(() => {
      stop();
      stop = loadDay();
    }, 45_000);
    return () => {
      window.clearInterval(id);
      stop();
    };
  }, [loadDay, newLook]);

  useEffect(() => {
    const onScope = () => loadWorkspace();
    window.addEventListener(WORKSPACE_SCOPE_EVENT, onScope);
    return () => window.removeEventListener(WORKSPACE_SCOPE_EVENT, onScope);
  }, [loadWorkspace]);

  useEffect(() => {
    const id = window.setInterval(() => loadWorkspace({ silent: true }), 45_000);
    return () => window.clearInterval(id);
  }, [loadWorkspace]);

  useEffect(() => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    const projectId = setupService?.project_id;
    if (!token || !projectId) {
      setOnCallReady(false);
      return;
    }
    fetch(`${apiUrl}/api/oncall/project-teams?project_id=${projectId}`, { headers: { Authorization: `Bearer ${token}` } })
      .then((res) => (res.ok ? res.json() : {}))
      .then((data: { teams?: unknown[] }) => setOnCallReady(Array.isArray(data?.teams) && data.teams.length > 0))
      .catch(() => setOnCallReady(false));
  }, [apiUrl, setupService?.project_id]);

  const allProjects = scope.projectId.trim() === '';
  const envLabel = scope.environment || 'all environments';
  const scoped = (href: string) => {
    const [path, existing] = href.split('?');
    const params = new URLSearchParams(existing || '');
    if (scope.projectId) params.set('project_id', scope.projectId);
    if (scope.environment) params.set('environment', scope.environment);
    const query = params.toString();
    return query ? `${path}?${query}` : path;
  };
  const unavailable = (workspace.unavailable || []).join(', ');
  const actionItems: QueueItem[] = [
    ...(workspace.needs_you || []),
    ...(workspace.failed || []),
  ].filter((item) => environmentMatches(item.environment, scope.environment)).map((item) => ({ ...item, href: scoped(item.href) }));
  const setupSteps = setupService ? buildServiceSetupSteps(setupService, onCallReady) : [];
  const scopedProjectId = Number(scope.projectId) || 0;
  const platformSteps = buildPlatformSetupSteps({
    ...platformFlags,
    hasProject: platformFlags.hasProject || scopedProjectId > 0,
    projectId: platformFlags.projectId || (scopedProjectId > 0 ? scopedProjectId : undefined),
    href: scoped,
  });
  const platformDone = platformSteps.filter((step) => step.done).length;
  const setupComplete = platformDone >= platformSteps.length && platformSteps.length > 0;

  const onPrimaryAction = async (item: QueueItem) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      expireSession();
      return;
    }
    const id = queueNumericId(item);
    const kind = String(item.kind || '').toLowerCase();
    try {
      if (kind === 'incident' && id > 0) {
        const res = await fetch(`${apiUrl}/api/devops/incidents/${id}/acknowledge`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
          body: '{}',
        });
        if (res.status === 401) {
          expireSession();
          return;
        }
        if (!res.ok) {
          const body = await res.json().catch(() => ({}));
          setToast(typeof body?.error === 'string' && body.error ? body.error : 'The incident could not be acknowledged. Try again.');
          return;
        }
        setToast('Incident acknowledged');
        loadWorkspace({ silent: true });
        return;
      }
      await router.push(item.href);
    } catch {
      setToast('The incident could not be acknowledged. Check your connection and try again.');
    } finally {
      window.setTimeout(() => setToast(''), 4000);
    }
  };

  const today = (
    <>
      <header className="today__head">
        <div>
          <h1>{overviewHeading(queueLoading || loadFailure || unavailable ? null : actionItems.length)}</h1>
          <p>{dayLoading ? 'Loading the last 24 hours…' : daySentence(day)}</p>
        </div>
        <ScopedLink href="/my-work" className="btn btn-secondary">Open my work</ScopedLink>
      </header>
      <OverviewDay day={day} loading={dayLoading} onRetry={() => { setDayLoading(true); loadDay(); }} />
      <div className="today__columns">
        <section aria-labelledby="next-title">
          <h2 id="next-title">Do next</h2>
          {unavailable && !queueLoading && !loadFailure ? <p className="alert alert-error" role="alert">This list may be incomplete. These could not be loaded: {unavailable}.</p> : null}
          {loadFailure && !queueLoading ? <LoadState failure={loadFailure} onRetry={() => loadWorkspace()} /> : null}
          {queueLoading ? <WorkQueue items={[]} loading /> : null}
          {!queueLoading && !loadFailure && actionItems.length ? <DoNext items={actionItems} onAct={(item) => void onPrimaryAction(item)} /> : null}
          {!queueLoading && !loadFailure && !actionItems.length ? <p className="today__none">{unavailable ? 'Nothing else was found.' : 'Approvals, your incidents, handovers and failed requests show up here.'}</p> : null}
          <FreshnessIndicator updatedAt={updatedAt} live={!loadFailure && !refreshFailed} loading={queueLoading} refreshFailed={refreshFailed} onRefresh={() => loadWorkspace()} label="Action list" />
        </section>
        <section aria-labelledby="gaps-title">
          <h2 id="gaps-title">Gaps to close</h2>
          <GapsToClose gaps={gaps} loading={loading} scoped={scoped} />
        </section>
      </div>
      <AwaySummary projectId={Number(scope.projectId) || 0} />
    </>
  );

  return (
    <>
      <Head>
        <title>Overview - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <div className="ops-home desk-landing">
          <FreezeBanner />
          {newLook ? today : null}
          {newLook ? null : <>
          <header className="ops-home__head">
            <div className="ops-home__intro">
              <p className="ops-home__eyebrow">Your control room</p>
              <h1>Overview</h1>
              <p>{allProjects ? 'Across every project you can access.' : `Work that needs you in this project · ${envLabel}.`}</p>
            </div>
            <div className="ops-home__head-actions">
              <Link href={scoped('/my-work')} className="ops-home__primary">Open my work</Link>
            </div>
          </header>

          <AwaySummary projectId={Number(scope.projectId) || 0} />

          <section className="ops-card" aria-label="Needs my action">
            <div className="ops-card__head">
              <h2>Needs my action</h2>
              <div className="ops-card__head-meta">
                <FreshnessIndicator
                  updatedAt={updatedAt}
                  live={!loadFailure && !refreshFailed}
                  loading={queueLoading}
                  refreshFailed={refreshFailed}
                  onRefresh={() => loadWorkspace()}
                  label="Action list"
                />
                <span className="ops-card__head-status" aria-live="polite">
                  {queueLoading ? 'Loading…' : loadFailure ? 'Could not load' : actionItems.length === 0 ? 'Nothing waiting' : `${actionItems.length} in ${allProjects ? 'all projects' : envLabel}`}
                </span>
              </div>
            </div>
            {unavailable && !queueLoading && !loadFailure ? (
              <div className="alert alert-error" role="alert">
                This list may be incomplete. These could not be loaded: {unavailable}.
              </div>
            ) : null}
            {actionItems.length > 1 && !queueLoading ? (
              <p className="ops-card__sort">Highest risk first, then the nearest deadline, then the oldest.</p>
            ) : null}
            {loadFailure && !queueLoading ? (
              <LoadState failure={loadFailure} onRetry={() => loadWorkspace()} />
            ) : (
              <WorkQueue
                items={actionItems}
                loading={queueLoading}
                emptyPresentation={unavailable ? 'empty' : 'success'}
                error=""
                onRetry={() => loadWorkspace()}
                onPrimaryAction={onPrimaryAction}
                emptyTitle={unavailable ? 'Nothing else was found' : "You're all caught up"}
                emptyBody="Approvals, assigned incidents, handovers, failed requests, and coverage gaps show up here."
              />
            )}
          </section>

          <div className="ops-scores__meta">
            <h2 className="ops-scores__title">Gaps to fix</h2>
            <span>{allProjects ? 'All projects' : 'This project'} · {envLabel}</span>
          </div>
          <section className="ops-scores" aria-label="Gaps to fix" aria-busy={loading}>
            {gaps.map((gap) => (
              <Link
                key={gap.key}
                href={scoped(gap.href)}
                className={`ops-score${!loading && gap.count === null ? ' ops-score--disconnected' : ''}${!loading && gap.count ? ' ops-score--peach' : ''}`}
              >
                <span>{gap.label}</span>
                <strong>{loading ? '—' : gap.count === null ? 'Unknown' : gap.count}</strong>
                <small>{loading ? 'Loading…' : gap.detail}</small>
              </Link>
            ))}
          </section>
          </>}

          {loading || !setupComplete ? (
            <div className="ops-card ops-card--setup-compact">
              <details aria-label="Platform setup">
                <summary>
                  Platform setup {loading ? '…' : `· ${platformDone} of ${platformSteps.length} done`}
                </summary>
                <ol className="ops-setup">
                  {platformSteps.map((step) => (
                    <li key={step.key} className={loading ? undefined : step.done ? 'is-done' : undefined}>
                      <ScopedLink href={step.href}>{step.label}</ScopedLink>
                      <small>{loading ? 'Checking…' : step.done ? 'Done' : step.detail}</small>
                    </li>
                  ))}
                </ol>
              </details>
              <ScopedLink href="/getting-started" className="btn btn-secondary btn-sm">
                Open setup guide
              </ScopedLink>
            </div>
          ) : null}

          {serviceCount === 0 && !loading && !loadFailure ? (
            <section className="ops-card">
              <h2>Onboard a project</h2>
              <p>No production catalogue yet. Create a project, then connect cloud, billing, and clusters from the same workspace.</p>
              <ScopedLink href="/projects/new" className="btn btn-primary">Onboard a project</ScopedLink>
            </section>
          ) : null}

          {recentServices.length ? (
            <section className="ops-card" aria-label="Recently visited services">
              <h2>Recently visited services</h2>
              <ul className="recent-services">
                {recentServices.map((item) => (
                  <li key={item.id}>
                    <ScopedLink href={item.environment ? `/services/${item.id}?environment=${encodeURIComponent(item.environment)}` : `/services/${item.id}`}>{item.name}</ScopedLink>
                    <span>{[item.project, item.environment].filter(Boolean).join(' · ') || 'Project unknown'}</span>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}

          {setupService ? (
            <ServiceSetupChecklist
              serviceName={setupService.name}
              steps={setupSteps}
              optional={buildServiceSetupOptional(setupService)}
            />
          ) : (
            <p className="ops-scores__meta">
              Delivery counts appear after a repository is connected. <ScopedLink href="/deploy-intelligence">Connect delivery data</ScopedLink>
            </p>
          )}
        </div>
        {toast ? (
          <div className="ig-toast-host" role="status" aria-live="polite">
            <div className="ig-toast">{toast}</div>
          </div>
        ) : null}
      </DevOpsLayout>
    </>
  );
}
