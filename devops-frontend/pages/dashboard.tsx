import { useCallback, useEffect, useRef, useState } from 'react';
import { useRouter } from 'next/router';
import Head from 'next/head';
import Link from 'next/link';
import DevOpsLayout from '../components/DevOpsLayout';
import { useApiUrl } from '../context/ApiUrlContext';
import {
  FreshnessIndicator,
  useWorkspaceScope,
  WORKSPACE_SCOPE_EVENT,
  WorkQueue,
  readWorkspaceScope,
  type QueueItem,
  type WorkspacePayload,
} from '@infragate/ui';
import { environmentMatches } from '../lib/operationalViews';
import { loadTicketAudience } from '../lib/ticketAudience';
import { readRecentServices, type RecentService } from '../lib/recentServices';
import { expireIfUnauthorized, expireSession } from '../lib/sessionExpiry';
import ServiceSetupChecklist from '../components/ServiceSetupChecklist';
import {
  buildPlatformSetupSteps,
  buildServiceSetupOptional,
  buildServiceSetupSteps,
  resolvePlatformSetupFlags,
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
  const [workspace, setWorkspace] = useState<WorkspacePayload>(emptyWorkspace);
  const [loading, setLoading] = useState(true);
  const [queueLoading, setQueueLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [serviceCount, setServiceCount] = useState<number | null>(null);
  const [waitingReviewCount, setWaitingReviewCount] = useState<number | null>(null);
  const [setupService, setSetupService] = useState<SetupService | null>(null);
  const [onCallReady, setOnCallReady] = useState(false);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [recentServices, setRecentServices] = useState<RecentService[]>([]);
  const [toast, setToast] = useState('');
  const knownActionIds = useRef<Set<string>>(new Set());
  const [platformFlags, setPlatformFlags] = useState({
    hasProject: false,
    hasCloud: false,
    hasBilling: false,
    hasCluster: false,
    hasScans: false,
  });
  const { scope } = useWorkspaceScope();

  const loadWorkspace = useCallback((opts?: { silent?: boolean }) => {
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
    }
    setError(null);
    const current = readWorkspaceScope();
    const headers = { Authorization: `Bearer ${token}` };
    const workspaceParams = new URLSearchParams();
    if (current.projectId.trim()) workspaceParams.set('project_id', current.projectId);
    if (current.environment.trim()) workspaceParams.set('environment', current.environment);
    const workspaceQuery = workspaceParams.toString();
    const workspaceUrl = workspaceQuery
      ? `${apiUrl}/api/devops/workspace?${workspaceQuery}`
      : `${apiUrl}/api/devops/workspace`;
    const serviceUrl = current.projectId.trim()
      ? `${apiUrl}/api/devops/services?view=summary&project_id=${encodeURIComponent(current.projectId)}`
      : `${apiUrl}/api/devops/services?view=summary`;
    const reviewParams = new URLSearchParams();
    reviewParams.set('status', 'pending_devops_approval');
    reviewParams.set('limit', '1');
    reviewParams.set('offset', '0');
    if (current.projectId.trim()) reviewParams.set('project_id', current.projectId);
    if (current.environment.trim()) reviewParams.set('environment', current.environment);
    const reviewUrl = `${apiUrl}/api/devops/requests?${reviewParams.toString()}`;
    const optionalJson = (url: string) => fetch(url, { headers }).then(async (res) => {
      if (expireIfUnauthorized(res.status)) return null;
      return res.ok ? res.json() : null;
    }).catch(() => null);
    const withTimeout = <T,>(promise: Promise<T>, ms: number, label: string): Promise<T> => (
      new Promise<T>((resolve, reject) => {
        const timer = window.setTimeout(() => reject(new Error(`${label} timed out after ${ms / 1000}s`)), ms);
        promise.then(
          (value) => {
            window.clearTimeout(timer);
            resolve(value);
          },
          (err: unknown) => {
            window.clearTimeout(timer);
            reject(err);
          },
        );
      })
    );

    // Platform setup / scorecards load independently so Overview is usable while /workspace catches up.
    const platformLoad = Promise.all([
      optionalJson(`${apiUrl}/api/devops/projects`),
      optionalJson(`${apiUrl}/api/devops/cloud/accounts`),
      optionalJson(`${apiUrl}/api/devops/cost-digest`),
      optionalJson(`${apiUrl}/api/devops/k8s-connections`),
      fetch(serviceUrl, { headers }).then(async (res) => {
        if (expireIfUnauthorized(res.status)) return null;
        return res.ok ? res.json() : null;
      }).catch(() => null),
      optionalJson(`${apiUrl}/api/devops/monitor-findings?limit=1`),
      fetch(reviewUrl, { headers }).then(async (res) => {
        if (expireIfUnauthorized(res.status)) return null;
        if (!res.ok) return null;
        return res.json();
      }).catch(() => null),
    ]).then(([projectsBody, cloudBody, costBody, k8sBody, servicesBody, findingsBody, reviewBody]) => {
      const incomplete = servicesBody?.setup && typeof servicesBody.setup === 'object' ? servicesBody.setup as ServiceSetupFields : null;
      setServiceCount(typeof servicesBody?.total === 'number' ? servicesBody.total : null);
      setWaitingReviewCount(typeof reviewBody?.total_count === 'number' ? reviewBody.total_count : null);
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

    const queueLoad = withTimeout(
      fetch(workspaceUrl, { headers }).then(async (res) => {
        if (expireIfUnauthorized(res.status)) return null;
        if (!res.ok) throw new Error(`Home could not load (${res.status}).`);
        return res.json();
      }),
      12_000,
      'Action queue',
    ).then((data) => {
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
        setWorkspace(nextWorkspace);
        setError(null);
      });
    }).catch((err: Error) => {
      setWorkspace(emptyWorkspace);
      setOnCallReady(false);
      setPlatformFlags((prev) => (
        prev.hasProject || !current.projectId.trim()
          ? prev
          : resolvePlatformSetupFlags({ scopedProjectId: current.projectId })
      ));
      setError(err?.message || 'Home could not load.');
    }).finally(() => setQueueLoading(false));

    void Promise.all([platformLoad, queueLoad]);
  }, [apiUrl]);

  useEffect(() => {
    loadWorkspace();
    setRecentServices(readRecentServices());
  }, [apiUrl, loadWorkspace]);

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
  const countText = (value: number) => (error ? 'Unknown' : String(value));
  const scoped = (href: string) => {
    const [path, existing] = href.split('?');
    const params = new URLSearchParams(existing || '');
    if (scope.projectId) params.set('project_id', scope.projectId);
    if (scope.environment) params.set('environment', scope.environment);
    const query = params.toString();
    return query ? `${path}?${query}` : path;
  };
  const actionItems: QueueItem[] = [
    ...(workspace.needs_you || []),
    ...(workspace.failed || []),
  ]
    .filter((item) => environmentMatches(item.environment, scope.environment))
    .map((item) => ({ ...item, href: scoped(item.href) }));
  const incidentCount = actionItems.filter((item) => String(item.kind || '').toLowerCase().includes('incident')).length;
  const waitingCount = waitingReviewCount;
  const setupSteps = setupService ? buildServiceSetupSteps(setupService, onCallReady) : [];
  const platformSteps = buildPlatformSetupSteps({ ...platformFlags, href: scoped });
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
        if (!res.ok) throw new Error('Could not acknowledge');
        setToast('Incident acknowledged');
        loadWorkspace({ silent: true });
        return;
      }
      if (kind === 'approval' && id > 0) {
        const res = await fetch(`${apiUrl}/api/devops/requests/${id}/approve`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${token}` },
        });
        if (!res.ok) throw new Error('Could not approve');
        setToast('Request approved');
        loadWorkspace({ silent: true });
        return;
      }
      if (kind === 'change' && id > 0) {
        const res = await fetch(`${apiUrl}/api/devops/changes/${id}/cab-approve`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
          body: '{}',
        });
        if (!res.ok) {
          await router.push(item.href);
          return;
        }
        setToast('Change approved');
        loadWorkspace({ silent: true });
        return;
      }
      await router.push(item.href);
    } catch {
      await router.push(item.href);
    } finally {
      window.setTimeout(() => setToast(''), 4000);
    }
  };

  return (
    <>
      <Head>
        <title>Overview - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <div className="ops-home desk-landing">
          <header className="ops-home__head">
            <div className="ops-home__intro">
              <p className="ops-home__eyebrow">Your control room</p>
              <h1>Overview</h1>
              <p>{allProjects ? 'Across every project you can access.' : `Work that needs you in this project · ${envLabel}.`}</p>
            </div>
            <div className="ops-home__head-actions">
              {loading ? (
                <span className="ig-setup-pill" aria-busy="true" title="Checking platform setup">
                  Setup …
                </span>
              ) : !setupComplete ? (
                <Link href="/getting-started" className="ig-setup-pill" title="Continue platform setup">
                  Setup {platformDone}/{platformSteps.length}
                </Link>
              ) : null}
              <Link href={scoped('/my-work')} className="ops-home__primary">Open my work</Link>
            </div>
          </header>

          <section className="ops-card" aria-label="Needs my action">
            <div className="ops-card__head">
              <h2>Needs my action</h2>
              <div className="ops-card__head-meta">
                <FreshnessIndicator
                  updatedAt={updatedAt}
                  live={!error}
                  loading={queueLoading}
                  onRefresh={() => loadWorkspace()}
                  label="Action list"
                />
                <span className="ops-card__head-status" aria-live="polite">
                  {queueLoading ? 'Loading…' : error ? 'Could not load' : actionItems.length === 0 ? 'Nothing waiting' : `${actionItems.length} in ${allProjects ? 'all projects' : envLabel}`}
                </span>
              </div>
            </div>
            <WorkQueue
              items={actionItems}
              loading={queueLoading}
              emptyPresentation="success"
              error={error || ''}
              onRetry={() => loadWorkspace()}
              onPrimaryAction={onPrimaryAction}
              emptyTitle="You're all caught up"
              emptyBody="Approvals, assigned incidents, handovers, failed requests, and coverage gaps show up here."
            />
          </section>

          {error ? (
            <div className="alert alert-error ops-home__error" role="alert">
              <span>{error}</span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => loadWorkspace()}>
                Try again
              </button>
            </div>
          ) : null}

          <div className="ops-scores__meta">
            <span>Current state · {envLabel}</span>
            <FreshnessIndicator updatedAt={updatedAt} live={!error} loading={loading} />
          </div>
          <section className="ops-scores" aria-label="Operational scorecards" aria-busy={loading}>
            <Link href={scoped('/incidents?mine=1')} className="ops-score ops-score--mint">
              <span>My open incidents</span>
              <strong>{loading ? '—' : countText(incidentCount)}</strong>
              <small>{loading ? 'Loading…' : error ? 'Could not load' : 'Assigned to you'}</small>
            </Link>
            <Link href={scoped('/tickets?status=pending_devops_approval')} className="ops-score ops-score--lilac">
              <span>Awaiting your review</span>
              <strong>{loading ? '—' : waitingCount === null ? 'Unknown' : countText(waitingCount)}</strong>
              <small>
                {loading
                  ? 'Loading…'
                  : waitingCount === null || error
                    ? 'Could not load'
                    : 'Pending DevOps approval'}
              </small>
            </Link>
            <Link href={scoped('/services')} className="ops-score ops-score--blue">
              <span>Registered services</span>
              <strong>{loading ? '—' : serviceCount === null ? 'Unknown' : serviceCount}</strong>
              <small>
                {loading
                  ? 'Loading…'
                  : serviceCount === null
                    ? 'Could not load'
                    : 'Catalog total'}
              </small>
            </Link>
            <Link
              href={scoped('/security/findings')}
              className={`ops-score ops-score--peach${loading || platformFlags.hasScans ? '' : ' ops-score--disconnected'}`}
            >
              <span>Scan coverage</span>
              <strong>{loading ? '—' : platformFlags.hasScans ? 'Connected' : 'Not connected'}</strong>
              <small>
                {loading
                  ? 'Loading…'
                  : platformFlags.hasScans
                    ? 'Scanner reporting'
                    : 'Connect a scanner to begin'}
              </small>
            </Link>
          </section>

          {loading || !setupComplete ? (
            <details className="ops-card ops-card--setup-compact" aria-label="Platform setup">
              <summary>
                Setup {loading ? '…' : `${platformDone}/${platformSteps.length}`}
                <Link href="/getting-started" className="btn btn-secondary btn-sm" onClick={(event) => event.stopPropagation()}>
                  Continue
                </Link>
              </summary>
              <ol className="ops-setup">
                {platformSteps.map((step) => (
                  <li key={step.key} className={loading ? undefined : step.done ? 'is-done' : undefined}>
                    <Link href={step.href}>{step.label}</Link>
                    <small>{loading ? 'Checking…' : step.done ? 'Done' : step.detail}</small>
                  </li>
                ))}
              </ol>
            </details>
          ) : null}

          <section className="ops-actions" aria-label="Quick actions">
            <Link href={scoped('/incidents/new')} className="ops-action ops-action--mint">
              <span>Raise an incident</span>
              <small>Describe the impact</small>
            </Link>
            <Link href={scoped('/changes/new')} className="ops-action ops-action--blue">
              <span>Create a change</span>
              <small>From a PR or planned window</small>
            </Link>
            <Link href={scoped('/changes?mine=1&awaiting=1')} className="ops-action ops-action--lilac">
              <span>Review a change</span>
              <small>Awaiting your approval</small>
            </Link>
          </section>

          {serviceCount === 0 && !loading && !error ? (
            <section className="ops-card">
              <h2>Onboard a project</h2>
              <p>No production catalogue yet. Create a project, then connect cloud, billing, and clusters from the same workspace.</p>
              <Link href="/projects/new" className="btn btn-primary">Onboard a project</Link>
            </section>
          ) : null}

          {recentServices.length ? (
            <section className="ops-card" aria-label="Recently visited services">
              <h2>Recently visited services</h2>
              <ul className="recent-services">
                {recentServices.map((item) => (
                  <li key={item.id}>
                    <Link href={`/services/${item.id}`}>{item.name}</Link>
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
              Delivery counts appear after a repository is connected. <Link href={scoped('/deploy-intelligence')}>Connect delivery data</Link>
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
