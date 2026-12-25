import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { StepFooter, Stepper, useWorkspaceScope } from '@infragate/ui';
import {
  canManageK8sFailures,
  clusterUidFromConnection,
  coverageTone,
  isConcreteEnvironment,
  lifecycleLabel,
  type K8sFailureNamespaceMapping,
} from '../../lib/k8sFailures';
import { fetchK8sConnections, type K8sConnection } from '../../lib/k8sWorkspace';

const TOKEN_KEY = 'devops_token';

type Manifest = {
  api_groups?: string[];
  resources?: string[];
  verbs?: string[];
  optional_resources?: string[];
  denied_by_default?: string[];
  outbound_only?: boolean;
  ingestion_port?: number;
  redaction_at_source?: boolean;
  log_cap_kib?: number;
  log_timeout_seconds?: number;
};

type TeamOption = { id: number; name: string; slug?: string };
type ServiceRow = { id?: number; service?: string; environment?: string; team?: string };
type SavedCollector = {
  id: number;
  cluster_name: string;
  environment?: string;
  coverage_state: string;
  lifecycle_status?: string;
  connection_tested?: boolean;
  namespaces?: string[];
  owner_team_id?: number | null;
  owner_team?: string;
  namespace_mappings?: K8sFailureNamespaceMapping[];
};

function RequiredMark() {
  return <span className="kfr-req" aria-hidden>*</span>;
}

const STEPS = [
  { id: 'scope', label: 'Cluster and scope' },
  { id: 'install', label: 'Install the collector' },
  { id: 'verify', label: 'Check it is connected' },
];

export default function ConnectK8sFailureCollectorPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope, updateScope } = useWorkspaceScope();
  const [canManage, setCanManage] = useState(false);
  const [clusterMode, setClusterMode] = useState<'existing' | 'manual'>('existing');
  const [connections, setConnections] = useState<K8sConnection[]>([]);
  const [connectionsLoading, setConnectionsLoading] = useState(false);
  const [connectionsError, setConnectionsError] = useState('');
  const [selectedConnectionId, setSelectedConnectionId] = useState('');
  const [clusterUid, setClusterUid] = useState('');
  const [clusterName, setClusterName] = useState('');
  const [connectionId, setConnectionId] = useState<number | null>(null);
  const [formEnvironment, setFormEnvironment] = useState('');
  const [envOptions, setEnvOptions] = useState<string[]>([]);
  const [namespaces, setNamespaces] = useState('');
  const [ownerTeamId, setOwnerTeamId] = useState('');
  const [teams, setTeams] = useState<TeamOption[]>([]);
  const [services, setServices] = useState<ServiceRow[]>([]);
  const [serviceByNamespace, setServiceByNamespace] = useState<Record<string, string>>({});
  const [mappingHints, setMappingHints] = useState<K8sFailureNamespaceMapping[]>([]);
  const [retainDays, setRetainDays] = useState(30);
  const [captureLogs, setCaptureLogs] = useState(false);
  const [manifest, setManifest] = useState<Manifest | null>(null);
  const [testResult, setTestResult] = useState('');
  const [error, setError] = useState('');
  const [fieldErrors, setFieldErrors] = useState<string[]>([]);
  const [busy, setBusy] = useState('');
  const [issuedToken, setIssuedToken] = useState('');
  const [savedCollector, setSavedCollector] = useState<SavedCollector | null>(null);
  const [verifyNote, setVerifyNote] = useState('');

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const scopeEnvironment = scope.environment || (typeof router.query.environment === 'string' ? router.query.environment : '');

  useEffect(() => {
    setCanManage(canManageK8sFailures());
  }, []);

  useEffect(() => {
    if (isConcreteEnvironment(scopeEnvironment)) {
      setFormEnvironment(scopeEnvironment);
    } else {
      setFormEnvironment('');
    }
  }, [scopeEnvironment]);

  useEffect(() => {
    if (!apiUrl) return;
    const params = new URLSearchParams();
    if (captureLogs) params.set('capture_logs', 'true');
    fetch(`${apiUrl}/api/devops/k8s-failures/manifest?${params.toString()}`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    })
      .then(async (response) => {
        const data = await response.json().catch(() => ({}));
        if (response.ok) setManifest(data.manifest || null);
      })
      .catch(() => undefined);
  }, [apiUrl, captureLogs]);

  useEffect(() => {
    if (!apiUrl || !projectId) {
      setEnvOptions([]);
      return;
    }
    const token = localStorage.getItem(TOKEN_KEY) || '';
    const headers = { Authorization: `Bearer ${token}` };
    const params = new URLSearchParams({ project_id: projectId });
    fetch(`${apiUrl}/api/devops/environment-catalog?${params}`, { headers })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => {
        const names = Array.isArray(data?.environments)
          ? data.environments.map((row: { name?: string }) => String(row?.name || '').trim()).filter(Boolean)
          : [];
        setEnvOptions(names);
      })
      .catch(() => setEnvOptions([]));
  }, [apiUrl, projectId]);

  useEffect(() => {
    if (!apiUrl || !projectId) {
      setConnections([]);
      setConnectionsError('');
      setConnectionsLoading(false);
      return;
    }
    let active = true;
    setConnectionsLoading(true);
    setConnectionsError('');
    fetchK8sConnections(apiUrl)
      .then((data) => {
        if (!active) return;
        const rows = (data.connections || []).filter((item) => String(item.project_id) === String(projectId));
        setConnections(rows);
        // Keep whatever mode the operator chose; only default to manual when nothing is available.
        if (!rows.length) setClusterMode((current) => (current === 'existing' ? 'existing' : 'manual'));
      })
      .catch((err) => {
        if (!active) return;
        setConnections([]);
        setConnectionsError(err instanceof Error ? err.message : 'Kubernetes connections could not be loaded.');
      })
      .finally(() => {
        if (active) setConnectionsLoading(false);
      });
    return () => {
      active = false;
    };
  }, [apiUrl, projectId]);

  useEffect(() => {
    if (!apiUrl) return;
    const token = localStorage.getItem(TOKEN_KEY) || '';
    const headers = { Authorization: `Bearer ${token}` };
    type TeamsPayload = { teams?: TeamOption[]; owner_teams?: TeamOption[] };
    const emptyTeams: TeamsPayload = {};
    Promise.all([
      fetch(`${apiUrl}/api/devops/my-teams`, { headers })
        .then((res) => (res.ok ? res.json() as Promise<TeamsPayload> : emptyTeams))
        .catch(() => emptyTeams),
      fetch(`${apiUrl}/api/devops/project-options`, { headers })
        .then((res) => (res.ok ? res.json() as Promise<TeamsPayload> : emptyTeams))
        .catch(() => emptyTeams),
    ]).then(([mine, options]) => {
      const map = new Map<number, TeamOption>();
      const push = (list: unknown) => {
        if (!Array.isArray(list)) return;
        list.forEach((row: { id?: number; name?: string; slug?: string }) => {
          if (!row?.id || !row?.name) return;
          map.set(row.id, { id: row.id, name: row.name, slug: row.slug });
        });
      };
      push(mine.teams);
      push(options.owner_teams);
      push(options.teams);
      setTeams(Array.from(map.values()).sort((a, b) => a.name.localeCompare(b.name)));
    });
  }, [apiUrl]);

  const namespaceList = useMemo(
    () => namespaces.split(/[,\n]/).map((item) => item.trim()).filter(Boolean),
    [namespaces],
  );

  useEffect(() => {
    if (!apiUrl || !projectId || !isConcreteEnvironment(formEnvironment) || !namespaceList.length) {
      setServices([]);
      setMappingHints([]);
      return;
    }
    const params = new URLSearchParams({
      project_id: projectId,
      environment: formEnvironment,
      namespaces: namespaceList.join(','),
    });
    fetch(`${apiUrl}/api/devops/k8s-failures/mapping-preview?${params}`, {
      headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
    })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => {
        const rows = Array.isArray(data?.services) ? data.services : [];
        setServices(rows);
        const hints = Array.isArray(data?.mappings) ? (data.mappings as K8sFailureNamespaceMapping[]) : [];
        setMappingHints(hints);
        setServiceByNamespace((current) => {
          const next = { ...current };
          hints.forEach((hint) => {
            if (!hint.namespace) return;
            if (next[hint.namespace]) return;
            if (hint.service_id) next[hint.namespace] = String(hint.service_id);
          });
          // Drop mappings for namespaces that were removed.
          Object.keys(next).forEach((ns) => {
            if (!namespaceList.includes(ns)) delete next[ns];
          });
          return next;
        });
      })
      .catch(() => {
        setServices([]);
        setMappingHints([]);
      });
  }, [apiUrl, formEnvironment, namespaceList, projectId]);

  const selectedTeam = useMemo(
    () => teams.find((team) => String(team.id) === ownerTeamId) || null,
    [ownerTeamId, teams],
  );

  const namespaceMappings = useMemo((): K8sFailureNamespaceMapping[] => {
    return namespaceList.map((ns) => {
      const serviceIdRaw = serviceByNamespace[ns] || '';
      const service = services.find((row) => String(row.id || '') === serviceIdRaw);
      const hint = mappingHints.find((row) => row.namespace === ns);
      if (service?.id) {
        return {
          namespace: ns,
          service_id: service.id,
          service_name: service.service || '',
          environment: formEnvironment || service.environment || '',
          mapped: true,
          suggested: Boolean(hint?.suggested && String(hint.service_id || '') === String(service.id)),
        };
      }
      return {
        namespace: ns,
        environment: formEnvironment,
        mapped: false,
        suggested: false,
      };
    });
  }, [formEnvironment, mappingHints, namespaceList, serviceByNamespace, services]);

  const projectConnections = useMemo(() => {
    if (!formEnvironment) return connections;
    const matched = connections.filter((item) => !item.environment || item.environment.toLowerCase() === formEnvironment.toLowerCase());
    // If the selected env has no matches, still show all project connections so the picker is usable.
    return matched.length ? matched : connections;
  }, [connections, formEnvironment]);

  function applyConnection(connection: K8sConnection) {
    setClusterMode('existing');
    setSelectedConnectionId(String(connection.id));
    setConnectionId(connection.id);
    setClusterName(connection.cluster_name || '');
    setClusterUid(clusterUidFromConnection(connection));
    if (connection.environment && isConcreteEnvironment(connection.environment)) {
      setFormEnvironment(connection.environment);
    }
  }

  function validate(): string[] {
    const issues: string[] = [];
    if (!projectId) issues.push('Select a workspace project before connecting a cluster.');
    if (!isConcreteEnvironment(formEnvironment)) {
      issues.push('Select a concrete environment. All environments is not a valid collector scope.');
    }
    if (clusterMode === 'existing' && !selectedConnectionId) {
      issues.push('Choose an existing Kubernetes connection, or switch to manual registration.');
    }
    if (!clusterUid.trim()) issues.push('Cluster UID is required.');
    if (!clusterName.trim()) issues.push('Cluster name is required.');
    if (!selectedTeam) issues.push('Choose an owner team from the authorised team list.');
    if (!namespaceList.length) issues.push('At least one namespace scope is required.');
    if (retainDays < 1 || retainDays > 90) issues.push('Retention must be between 1 and 90 days.');
    return issues;
  }

  const payload = useCallback(() => ({
    project_id: Number(projectId),
    environment: formEnvironment.trim().toLowerCase(),
    cluster_uid: clusterUid.trim(),
    cluster_name: clusterName.trim(),
    connection_id: connectionId || undefined,
    namespaces: namespaceList,
    namespace_mappings: namespaceMappings,
    owner_team_id: selectedTeam ? selectedTeam.id : undefined,
    owner_team: selectedTeam?.name || '',
    capture_logs: captureLogs,
    retain_days: retainDays,
  }), [captureLogs, clusterName, clusterUid, connectionId, formEnvironment, namespaceList, namespaceMappings, projectId, retainDays, selectedTeam]);

  async function validatePolicy() {
    const issues = validate();
    setFieldErrors(issues);
    if (issues.length || !apiUrl) return;
    setBusy('test');
    setError('');
    setTestResult('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/collectors`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ ...payload(), test_only: true }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Policy validation failed.');
      setManifest(data.manifest || manifest);
      setTestResult(data.note || 'Policy looks valid. Saving does not mean Connected — install the collector and wait for a heartbeat.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Policy validation failed.');
    } finally {
      setBusy('');
    }
  }

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    const issues = validate();
    setFieldErrors(issues);
    if (issues.length || !apiUrl) return;
    setBusy('save');
    setError('');
    try {
      if (isConcreteEnvironment(formEnvironment) && formEnvironment !== scopeEnvironment) {
        updateScope({ environment: formEnvironment });
      }
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/collectors`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify(payload()),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Collector could not be saved.');
      const collector = data.collector as SavedCollector | undefined;
      if (collector?.id) setSavedCollector(collector);
      if (data.collector_token) {
        setIssuedToken(String(data.collector_token));
        setVerifyNote('Policy saved as not connected. Install the collector, then verify the heartbeat.');
        setTestResult(data.note || 'Collector policy saved. Copy the token now; it is shown once.');
        return;
      }
      await router.push('/k8s-failures');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Collector could not be saved.');
    } finally {
      setBusy('');
    }
  }

  async function downloadInstall() {
    if (!apiUrl || !savedCollector?.id) return;
    setBusy('install');
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/collectors/${savedCollector.id}/install?api_url=${encodeURIComponent(apiUrl)}`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Install manifest could not be loaded.');
      const blob = new Blob([String(data.yaml || '')], { type: 'text/yaml' });
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = `opstrellis-kfr-collector-${savedCollector.id}.yaml`;
      anchor.click();
      URL.revokeObjectURL(url);
      setVerifyNote(data.note || 'Apply the YAML in-cluster. Replace REPLACE_WITH_COLLECTOR_TOKEN with the issued token.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Install manifest could not be loaded.');
    } finally {
      setBusy('');
    }
  }

  async function checkConnectionStatus() {
    if (!apiUrl || !savedCollector?.id) return;
    setBusy('verify');
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/collectors/${savedCollector.id}`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Connection status could not be checked.');
      const collector = data.collector as SavedCollector;
      setSavedCollector(collector);
      if (collector.lifecycle_status === 'connected' || collector.coverage_state === 'current') {
        setVerifyNote('Connected. Heartbeat received — evidence collection can begin.');
      } else {
        setVerifyNote(`Still ${lifecycleLabel(collector.lifecycle_status, collector.coverage_state)}. Install the agent and wait for the first heartbeat. Policy save is not a successful connection.`);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Connection status could not be checked.');
    } finally {
      setBusy('');
    }
  }

  if (!canManage) {
    return (
      <DevOpsLayout>
        <Head><title>Connect cluster | OpsTrellis</title></Head>
        <div className="kfr-page">
          <div className="kfr-banner kfr-banner--critical" role="alert">
            Sign in as an Admin or DevOps user to connect a Kubernetes failure collector.
          </div>
          <Link className="btn btn-secondary" href="/k8s-failures">Back</Link>
        </div>
      </DevOpsLayout>
    );
  }

  const verified = Boolean(
    savedCollector
    && (savedCollector.lifecycle_status === 'connected' || savedCollector.coverage_state === 'current'),
  );

  const step = verified ? 'verify' : savedCollector ? 'install' : 'scope';

  return (
    <DevOpsLayout>
      <Head>
        <title>Connect cluster | OpsTrellis</title>
      </Head>
      <div className="kfr-page">
        <header className="kfr-header">
          <div>
            <p className="kfr-eyebrow"><Link href="/k8s-failures">Kubernetes failures</Link></p>
            <h1>Connect cluster</h1>
            <p>Register collection policy, install the outbound collector, then verify a heartbeat. Do not paste kubeconfig here.</p>
          </div>
          <Link className="btn btn-secondary" href="/k8s-failures">{savedCollector ? 'Close' : 'Cancel'}</Link>
        </header>

        <section className="portal-surface onboard-wizard">
        <Stepper steps={STEPS} current={step} finished={verified} />

        {error ? <div className="kfr-banner kfr-banner--critical" role="alert">{error}</div> : null}
        {fieldErrors.length ? (
          <div className="kfr-banner kfr-banner--critical" role="alert" tabIndex={-1}>
            <strong>Fix the following:</strong>
            <ul>{fieldErrors.map((item) => <li key={item}>{item}</li>)}</ul>
          </div>
        ) : null}
        {testResult ? <div className="kfr-banner kfr-banner--info" role="status">{testResult}</div> : null}

        {savedCollector ? (
          <section className="kfr-panel" aria-label="Installation and verification">
            <div className="kfr-panel__head">
              <h2>Installation and verification</h2>
              <span className={`kfr-badge kfr-badge--${verified ? 'ok' : coverageTone(savedCollector.coverage_state)}`}>
                {lifecycleLabel(savedCollector.lifecycle_status, savedCollector.coverage_state)}
              </span>
            </div>
            <p className="kfr-note">Lifecycle: Policy saved → Awaiting collector → Connected → Stale/Failed. Saving configuration never reports Connected.</p>
            {verifyNote ? <p className="kfr-note">{verifyNote}</p> : null}
            {issuedToken ? (
              <div className="kfr-banner kfr-banner--info" role="status">
                <p>Collector token (shown once). Put this in the in-cluster secret:</p>
                <pre className="kfr-pre">{issuedToken}</pre>
              </div>
            ) : null}
            <ol className="kfr-install-list">
              <li>Download the install YAML for this collector.</li>
              <li>Replace <code>REPLACE_WITH_COLLECTOR_TOKEN</code> with the token above.</li>
              <li>Apply with <code>kubectl apply -f opstrellis-kfr-collector-{savedCollector.id}.yaml</code>.</li>
              <li>Confirm outbound TLS to the OpsTrellis API, then check connection status.</li>
            </ol>
            <StepFooter steps={STEPS} current={step}>
              <button type="button" className="btn btn-secondary" onClick={() => void checkConnectionStatus()} disabled={busy === 'verify'}>
                {busy === 'verify' ? 'Checking…' : 'Check connection status'}
              </button>
              {verified ? (
                <Link className="btn btn-primary" href="/k8s-failures">Open Kubernetes failures</Link>
              ) : (
                <button type="button" className="btn btn-primary" onClick={() => void downloadInstall()} disabled={busy === 'install'}>
                  {busy === 'install' ? 'Preparing…' : 'Download install YAML'}
                </button>
              )}
            </StepFooter>
          </section>
        ) : null}

        {!savedCollector ? (
          <form className="kfr-form" onSubmit={onSubmit}>
            <section className="kfr-form-section">
              <h2>Cluster identity</h2>
              <div className="kfr-mode-toggle" role="group" aria-label="Cluster source">
                <button
                  type="button"
                  className="btn btn-sm btn-secondary"
                  aria-pressed={clusterMode === 'existing'}
                  onClick={() => setClusterMode('existing')}
                >
                  Existing connection
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-secondary"
                  aria-pressed={clusterMode === 'manual'}
                  onClick={() => {
                    setClusterMode('manual');
                    setSelectedConnectionId('');
                    setConnectionId(null);
                    setClusterUid('');
                    setClusterName('');
                  }}
                >
                  Manual registration
                </button>
              </div>

              {clusterMode === 'existing' ? (
                <>
                  {connectionsLoading ? <p className="kfr-note">Loading onboarded Kubernetes connections…</p> : null}
                  {connectionsError ? <div className="kfr-banner kfr-banner--critical" role="alert">{connectionsError}</div> : null}
                  {!connectionsLoading && !connectionsError && !connections.length ? (
                    <div className="kfr-scope-confirm" role="status">
                      <h3>No onboarded cluster for this project</h3>
                      <p className="kfr-note">
                        Existing connection needs a Kubernetes connection under this project first.
                        Onboard one in the Kubernetes workspace, or use Manual registration.
                      </p>
                      <div className="kfr-form__actions">
                        <Link className="btn btn-secondary" href="/k8s/onboard">
                          Open Kubernetes onboard
                        </Link>
                        <button type="button" className="btn btn-secondary" onClick={() => setClusterMode('manual')}>
                          Use manual registration
                        </button>
                      </div>
                    </div>
                  ) : null}
                  {connections.length ? (
                    <label>
                      <span className="kfr-label">Kubernetes connection <RequiredMark /></span>
                      <select
                        value={selectedConnectionId}
                        onChange={(event) => {
                          const next = connections.find((item) => String(item.id) === event.target.value);
                          if (next) applyConnection(next);
                          else {
                            setSelectedConnectionId('');
                            setConnectionId(null);
                            setClusterUid('');
                            setClusterName('');
                          }
                        }}
                        required
                      >
                        <option value="">Select a connected cluster</option>
                        {projectConnections.map((item) => (
                          <option key={item.id} value={item.id}>
                            {item.cluster_name} · {item.environment || 'env unknown'} · {item.cloud || 'cloud'}
                          </option>
                        ))}
                      </select>
                      <small>
                        Uses the project’s onboarded Kubernetes connections. Cluster UID is derived as <code>conn:&lt;id&gt;</code>.
                        {formEnvironment && projectConnections.length !== connections.length
                          ? ' Showing connections for the selected environment when available.'
                          : ''}
                      </small>
                    </label>
                  ) : null}
                  {selectedConnectionId ? (
                    <dl className="kfr-dl">
                      <div><dt>Cluster name</dt><dd>{clusterName || '—'}</dd></div>
                      <div><dt>Cluster UID</dt><dd><code>{clusterUid || '—'}</code></dd></div>
                    </dl>
                  ) : null}
                </>
              ) : (
                <>
                  <label>
                    <span className="kfr-label">Cluster UID <RequiredMark /></span>
                    <input value={clusterUid} onChange={(event) => setClusterUid(event.target.value)} required placeholder="kube-system namespace UID" />
                    <small>
                      Stable cluster identity. Discover with{' '}
                      <code>{"kubectl get ns kube-system -o jsonpath='{.metadata.uid}'"}</code>.
                      Do not paste kubeconfig.
                    </small>
                  </label>
                  <label>
                    <span className="kfr-label">Cluster name <RequiredMark /></span>
                    <input value={clusterName} onChange={(event) => setClusterName(event.target.value)} required placeholder="setuops-prod-gke" />
                  </label>
                </>
              )}
            </section>

            <section className="kfr-form-section">
              <h2>Scope and ownership</h2>
              <label>
                <span className="kfr-label">Environment <RequiredMark /></span>
                <select
                  value={formEnvironment}
                  onChange={(event) => setFormEnvironment(event.target.value)}
                  required
                >
                  <option value="">Select environment</option>
                  {envOptions.map((name) => (
                    <option key={name} value={name}>{name}</option>
                  ))}
                  {formEnvironment && !envOptions.includes(formEnvironment) ? (
                    <option value={formEnvironment}>{formEnvironment}</option>
                  ) : null}
                </select>
                <small>
                  A concrete environment is required. Workspace “All environments” cannot register a collector.
                  {scopeEnvironment && !isConcreteEnvironment(scopeEnvironment)
                    ? ' Pick one below to continue.'
                    : null}
                </small>
              </label>

              <label>
                <span className="kfr-label">Namespace scope <RequiredMark /></span>
                <textarea
                  value={namespaces}
                  onChange={(event) => setNamespaces(event.target.value)}
                  placeholder="payments&#10;checkout"
                  rows={3}
                  required
                />
                <small>Comma or newline separated. Namespaces are the allowlist for ingest. Service inventory mapping is separate and may be incomplete.</small>
              </label>

              {namespaceList.length ? (
                <div className="kfr-mapping">
                  <h3>Namespace → service mapping</h3>
                  <p className="kfr-note">
                    Assign each namespace to a Service inventory entry for this environment. Suggestions are optional.
                    Unmapped namespaces still collect evidence; they just will not resolve service context.
                  </p>
                  <table className="kfr-table">
                    <thead>
                      <tr>
                        <th>Namespace</th>
                        <th>Environment</th>
                        <th>Service</th>
                        <th>Status</th>
                      </tr>
                    </thead>
                    <tbody>
                      {namespaceMappings.map((row) => (
                        <tr key={row.namespace}>
                          <td>{row.namespace}</td>
                          <td>{formEnvironment || '—'}</td>
                          <td>
                            <select
                              value={serviceByNamespace[row.namespace] || ''}
                              onChange={(event) => {
                                const value = event.target.value;
                                setServiceByNamespace((current) => {
                                  const next = { ...current };
                                  if (value) next[row.namespace] = value;
                                  else delete next[row.namespace];
                                  return next;
                                });
                              }}
                              aria-label={`Service for namespace ${row.namespace}`}
                            >
                              <option value="">Not mapped</option>
                              {services.map((service) => (
                                <option key={`${service.id}-${service.service}`} value={String(service.id || '')}>
                                  {service.service || `Service ${service.id}`}
                                  {service.environment ? ` · ${service.environment}` : ''}
                                </option>
                              ))}
                            </select>
                          </td>
                          <td>
                            {row.mapped
                              ? (row.suggested ? 'Suggested — confirm or change' : 'Mapped')
                              : 'Unmapped'}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : null}

              <label>
                <span className="kfr-label">Owner team <RequiredMark /></span>
                <select value={ownerTeamId} onChange={(event) => setOwnerTeamId(event.target.value)} required>
                  <option value="">Select authorised team</option>
                  {teams.map((team) => (
                    <option key={team.id} value={team.id}>{team.name}</option>
                  ))}
                </select>
                <small>Stores the stable team ID and current name on the collector policy.</small>
              </label>

              {isConcreteEnvironment(formEnvironment) && clusterName && namespaceList.length && selectedTeam ? (
                <div className="kfr-scope-confirm" role="status">
                  <h3>Final scope before save</h3>
                  <dl className="kfr-dl">
                    <div><dt>Project</dt><dd>{projectId}</dd></div>
                    <div><dt>Environment</dt><dd>{formEnvironment}</dd></div>
                    <div><dt>Cluster</dt><dd>{clusterName}</dd></div>
                    <div><dt>Namespaces</dt><dd>{namespaceList.join(', ')}</dd></div>
                    <div><dt>Owner team</dt><dd>{selectedTeam.name} (id {selectedTeam.id})</dd></div>
                    <div>
                      <dt>Service mappings</dt>
                      <dd>
                        {namespaceMappings.filter((row) => row.mapped).length}/{namespaceMappings.length} mapped
                      </dd>
                    </div>
                  </dl>
                </div>
              ) : null}
            </section>

            <section className="kfr-form-section">
              <h2>Capture policy</h2>
              <label>
                <span className="kfr-label">Retention days <RequiredMark /></span>
                <input
                  type="number"
                  min={1}
                  max={90}
                  value={retainDays}
                  onChange={(event) => setRetainDays(Number(event.target.value) || 30)}
                  required
                />
                <small>
                  Applies to failure metadata, events, and optional log snippets together (allowed range 1–90 days).
                  Log capture is still bounded per event ({manifest?.log_cap_kib || 256} KiB, {manifest?.log_timeout_seconds || 5}s) when enabled.
                </small>
              </label>
              <label className="kfr-check">
                <input type="checkbox" checked={captureLogs} onChange={(event) => setCaptureLogs(event.target.checked)} />
                <span>Enable optional bounded previous-container log capture (adds <code>pods/log</code> permission)</span>
              </label>

              <div className="kfr-panel kfr-panel--nested">
                <h3>Permission policy summary</h3>
                <p className="kfr-note">This is the RBAC the collector will request. Installation instructions appear after you save.</p>
                {manifest ? (
                  <dl className="kfr-dl">
                    <div><dt>Verbs</dt><dd>{(manifest.verbs || []).join(', ')}</dd></div>
                    <div><dt>Resources</dt><dd>{(manifest.resources || []).join(', ')}</dd></div>
                    <div><dt>Optional</dt><dd>{(manifest.optional_resources || []).join(', ') || 'None'}</dd></div>
                    <div><dt>Denied by default</dt><dd>{(manifest.denied_by_default || []).join(', ')}</dd></div>
                    <div><dt>Outbound</dt><dd>TLS {manifest.ingestion_port || 443} only · no inbound ports</dd></div>
                    <div><dt>Log cap</dt><dd>{manifest.log_cap_kib || 256} KiB · timeout {manifest.log_timeout_seconds || 5}s · redacted at source</dd></div>
                  </dl>
                ) : (
                  <p>Loading policy summary…</p>
                )}
              </div>
            </section>

            <StepFooter steps={STEPS} current={step}>
              <button type="button" className="btn btn-secondary" onClick={() => void validatePolicy()} disabled={busy === 'test'}>
                {busy === 'test' ? 'Validating…' : 'Validate policy'}
              </button>
              <button type="submit" className="btn btn-primary" disabled={busy === 'save'}>
                {busy === 'save' ? 'Saving…' : 'Save policy and continue to install'}
              </button>
            </StepFooter>
          </form>
        ) : null}
        </section>
      </div>
    </DevOpsLayout>
  );
}
