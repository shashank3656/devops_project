import { useCallback, useEffect, useMemo, useState } from 'react';
import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import DevOpsLayout from '../components/DevOpsLayout';
import { useApiUrl } from '../context/ApiUrlContext';
import { EmptyState, StatusStepper, useWorkspaceScope } from '@infragate/ui';
import { buildPlatformSetupSteps, resolvePlatformSetupFlags, type PlatformSetupFlags } from '../lib/serviceSetup';

const DEVOPS_TOKEN_KEY = 'devops_token';
/** Remembers which step the user last viewed — completion itself comes from the API/scope. */
const PROGRESS_KEY = 'opstrellis-getting-started-step';

const EMPTY_FLAGS: PlatformSetupFlags = {
  hasProject: false,
  hasCloud: false,
  hasBilling: false,
  hasCluster: false,
  hasScans: false,
};

const UNLOCKS: Record<string, string> = {
  project: 'Unlocks services, changes, and scoped work queues.',
  cloud: 'Unlocks inventory, cloud workspace, and account landing pages.',
  billing: 'Unlocks Cost digest, optimization, and request estimates.',
  cluster: 'Unlocks Kubernetes workspace, logs, and day-2 actions.',
  scans: 'Unlocks Findings and scan coverage on Overview.',
};

function queryProjectId(query: Record<string, string | string[] | undefined>): string {
  const raw = query.project_id;
  if (Array.isArray(raw)) return typeof raw[0] === 'string' ? raw[0].trim() : '';
  return typeof raw === 'string' ? raw.trim() : '';
}

export default function GettingStartedPage() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const { scope } = useWorkspaceScope();
  const [loading, setLoading] = useState(true);
  const [flags, setFlags] = useState<PlatformSetupFlags>(EMPTY_FLAGS);
  const [activeKey, setActiveKey] = useState('project');
  const [loadNote, setLoadNote] = useState('');

  const scopedProjectId = useMemo(() => {
    const fromScope = scope.projectId.trim();
    if (fromScope) return fromScope;
    if (!router.isReady) return '';
    return queryProjectId(router.query);
  }, [router.isReady, router.query, scope.projectId]);

  const scoped = useCallback((href: string) => {
    const [path, existing] = href.split('?');
    const params = new URLSearchParams(existing || '');
    if (scopedProjectId) params.set('project_id', scopedProjectId);
    if (scope.environment) params.set('environment', scope.environment);
    const query = params.toString();
    return query ? `${path}?${query}` : path;
  }, [scope.environment, scopedProjectId]);

  const load = useCallback(() => {
    if (!router.isReady) return;
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      setLoading(false);
      void router.replace('/login');
      return;
    }
    setLoading(true);
    setLoadNote('');
    // Mark Project Done immediately when the workspace already has a project selected.
    if (scopedProjectId) {
      setFlags((prev) => (prev.hasProject ? prev : { ...prev, hasProject: true }));
    }
    const headers = { Authorization: `Bearer ${token}` };
    const optionalJson = (url: string) => fetch(url, { headers }).then(async (res) => (res.ok ? res.json() : null)).catch(() => null);
    Promise.all([
      optionalJson(`${apiUrl}/api/devops/projects`),
      optionalJson(`${apiUrl}/api/devops/cloud/accounts`),
      optionalJson(`${apiUrl}/api/devops/cost-digest`),
      optionalJson(`${apiUrl}/api/devops/k8s-connections`),
      optionalJson(`${apiUrl}/api/devops/services?view=summary`),
      optionalJson(`${apiUrl}/api/devops/monitor-findings?limit=1`),
    ])
      .then(([projectsBody, cloudBody, costBody, k8sBody, servicesBody, findingsBody]) => {
        const next = resolvePlatformSetupFlags({
          projectsBody,
          cloudBody,
          costBody,
          k8sBody,
          servicesBody,
          findingsBody,
          scopedProjectId,
        });
        setFlags(next);
        const anyPayload = [projectsBody, cloudBody, costBody, k8sBody, servicesBody, findingsBody].some(Boolean);
        if (!anyPayload && !scopedProjectId) {
          setLoadNote('Could not reach setup signals yet. Steps stay To do until the API responds.');
        } else if (!anyPayload && scopedProjectId) {
          setLoadNote('Project is marked Done from your current scope. Other steps update when cloud, billing, cluster, and scan APIs respond.');
        } else {
          setLoadNote('');
        }
        const steps = buildPlatformSetupSteps({ ...next, href: scoped });
        const firstOpen = steps.find((step) => !step.done)?.key || steps[steps.length - 1]?.key || 'project';
        const stored = window.localStorage.getItem(PROGRESS_KEY);
        setActiveKey(stored && steps.some((step) => step.key === stored) ? stored : firstOpen);
      })
      .catch(() => {
        const next = resolvePlatformSetupFlags({ scopedProjectId });
        setFlags(next);
        setLoadNote(scopedProjectId
          ? 'Project is marked Done from your current scope. Other steps update when APIs respond.'
          : 'Could not load setup progress. Try again in a moment.');
      })
      .finally(() => setLoading(false));
  }, [apiUrl, router, scoped, scopedProjectId]);

  useEffect(() => {
    load();
  }, [load]);

  const steps = buildPlatformSetupSteps({ ...flags, href: scoped });
  const done = steps.filter((step) => step.done).length;
  const current = steps.find((step) => step.key === activeKey) || steps.find((step) => !step.done) || steps[0];
  const currentIndex = Math.max(0, steps.findIndex((step) => step.key === current?.key));
  const blockedHint = (() => {
    if (!current || current.done) return '';
    if (current.key === 'cloud' && !flags.hasProject) return 'Connect a project first.';
    if (current.key === 'billing' && !flags.hasCloud) return 'Connect a cloud account first.';
    if (current.key === 'cluster' && !flags.hasProject) return 'Onboard a project first.';
    if (current.key === 'scans' && !flags.hasProject) return 'Onboard a project first.';
    return '';
  })();

  return (
    <>
      <Head>
        <title>Getting started - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <div className="ops-home">
          <header className="ops-home__head">
            <div>
              <p className="ops-home__eyebrow">First run</p>
              <h1>Getting started</h1>
              <p>Walk the five platform steps in order. Completed steps come from your live project, cloud, billing, cluster, and scan data — not from browser-only progress.</p>
            </div>
            <Link href="/dashboard" className="btn btn-secondary">Back to Overview</Link>
          </header>

          <StatusStepper
            steps={steps.map((step) => ({
              id: step.key,
              label: step.label,
              detail: loading ? 'Checking…' : step.done ? 'Done' : undefined,
            }))}
            current={current?.key || 'project'}
            nextHint={loading ? 'Checking setup…' : `${done} of ${steps.length} complete`}
            label="Platform setup"
          />
          {loadNote ? <p className="ig-muted" role="status">{loadNote}</p> : null}

          {current ? (
            <section className="ops-card" aria-label={`Step: ${current.label}`}>
              <div className="ops-card__head">
                <h2>
                  Step {currentIndex + 1}: {current.label}
                </h2>
                <span>{loading ? 'Checking…' : current.done ? 'Done' : 'To do'}</span>
              </div>
              <p>{current.detail}</p>
              <p className="ig-muted">{UNLOCKS[current.key]}</p>
              {blockedHint && !loading ? <p className="ig-empty__blocked" role="status">{blockedHint}</p> : null}
              <div className="ig-empty__action" style={{ display: 'flex', gap: '0.5rem', flexWrap: 'wrap' }}>
                <Link
                  href={current.href}
                  className="btn btn-primary"
                  onClick={() => window.localStorage.setItem(PROGRESS_KEY, current.key)}
                >
                  {loading ? `Open ${current.label}` : current.done ? `Open ${current.label}` : `Set up ${current.label}`}
                </Link>
                {currentIndex < steps.length - 1 ? (
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => {
                      const next = steps[currentIndex + 1];
                      if (!next) return;
                      setActiveKey(next.key);
                      window.localStorage.setItem(PROGRESS_KEY, next.key);
                    }}
                  >
                    Next step
                  </button>
                ) : (
                  <Link href="/dashboard" className="btn btn-secondary">Finish</Link>
                )}
              </div>
            </section>
          ) : (
            <EmptyState
              title="Setup complete"
              body="All platform steps are done. Overview will hide the setup pill."
              action={<Link href="/dashboard" className="btn btn-primary">Go to Overview</Link>}
              learnMoreHref="/dashboard"
            />
          )}

          <section className="ops-card" aria-label="All steps">
            <h2>All steps</h2>
            <ol className="ops-setup">
              {steps.map((step, index) => {
                const blocked =
                  (step.key === 'cloud' && !flags.hasProject) ||
                  (step.key === 'billing' && !flags.hasCloud) ||
                  ((step.key === 'cluster' || step.key === 'scans') && !flags.hasProject);
                return (
                  <li key={step.key} className={step.done ? 'is-done' : undefined}>
                    <button
                      type="button"
                      className="btn btn-ghost btn-sm"
                      onClick={() => {
                        setActiveKey(step.key);
                        window.localStorage.setItem(PROGRESS_KEY, step.key);
                      }}
                    >
                      {index + 1}. {step.label}
                    </button>
                    <small>
                      {loading ? 'Checking…' : step.done ? 'Done' : blocked ? 'Blocked' : UNLOCKS[step.key]}
                    </small>
                  </li>
                );
              })}
            </ol>
          </section>
        </div>
      </DevOpsLayout>
    </>
  );
}
