import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import {
  EmptyState,
  normalizeScopeProjects,
  useWorkspaceScope,
  type ScopeProject,
} from '@infragate/ui';
import {
  ConnectivityAgent,
  ConnectivityEndpoint,
  ConnectivitySourceType,
  canManageConnectivity,
  catalogProjectName,
  composeConnectivitySourceRef,
  connectivityRegistrationHint,
  isConcreteConnectivityEnvironment,
  parseCatalogEnvironments,
  regionHintsForCloud,
  scopeHref,
  sourceRefExamplesForCloud,
  validateConnectivityHostname,
  validateConnectivityPort,
  validateConnectivitySourceFields,
} from '../../lib/connectivity';

const TOKEN_KEY = 'devops_token';

function RequiredMark() {
  return <span className="cnet-req" aria-hidden>*</span>;
}

function FieldCaption({ children }: { children: ReactNode }) {
  return <span className="cnet-label-text">{children}</span>;
}

export default function ConnectivityAgentsPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope, updateScope } = useWorkspaceScope();
  const [agents, setAgents] = useState<ConnectivityAgent[]>([]);
  const [endpoints, setEndpoints] = useState<ConnectivityEndpoint[]>([]);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [canManage, setCanManage] = useState(false);
  const [name, setName] = useState('');
  const [environment, setEnvironment] = useState('');
  const [region, setRegion] = useState('');
  const [sourceType, setSourceType] = useState<ConnectivitySourceType>('combined');
  const [sourceAccount, setSourceAccount] = useState('');
  const [sourceCluster, setSourceCluster] = useState('');
  const [sourceNamespace, setSourceNamespace] = useState('');
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [allowErrors, setAllowErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [issuedToken, setIssuedToken] = useState('');
  const [installDoc, setInstallDoc] = useState('');
  const [registeredName, setRegisteredName] = useState('');
  const [allowHost, setAllowHost] = useState('');
  const [allowPort, setAllowPort] = useState('443');
  const [allowProtocol, setAllowProtocol] = useState('tls');
  const [allowBusy, setAllowBusy] = useState(false);
  const [envOptions, setEnvOptions] = useState<string[]>([]);
  const [projects, setProjects] = useState<ScopeProject[]>([]);
  const [projectName, setProjectName] = useState('');
  const [projectCloud, setProjectCloud] = useState('');
  const [showRegister, setShowRegister] = useState(false);

  const queryProjectId = typeof router.query.project_id === 'string' ? router.query.project_id : '';
  const queryEnvironment = typeof router.query.environment === 'string' ? router.query.environment : '';
  const projectId = scope.projectId || queryProjectId;
  const scopeEnvironment = isConcreteConnectivityEnvironment(scope.environment)
    ? scope.environment
    : isConcreteConnectivityEnvironment(queryEnvironment)
      ? queryEnvironment
      : '';

  useEffect(() => {
    setCanManage(canManageConnectivity());
  }, []);

  useEffect(() => {
    if (!router.isReady) return;
    const next: { projectId?: string; environment?: string } = {};
    if (queryProjectId && queryProjectId !== scope.projectId) next.projectId = queryProjectId;
    if (isConcreteConnectivityEnvironment(queryEnvironment) && queryEnvironment !== scope.environment) {
      next.environment = queryEnvironment;
    }
    if (Object.keys(next).length) updateScope(next);
  }, [queryEnvironment, queryProjectId, router.isReady, scope.environment, scope.projectId, updateScope]);

  useEffect(() => {
    if (scopeEnvironment) setEnvironment(scopeEnvironment);
  }, [scopeEnvironment]);

  useEffect(() => {
    if (!apiUrl) return;
    const headers = { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` };
    fetch(`${apiUrl}/api/devops/projects`, { headers })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => setProjects(normalizeScopeProjects(data?.projects)))
      .catch(() => setProjects([]));
  }, [apiUrl]);

  useEffect(() => {
    const match = projects.find((item) => String(item.id) === String(projectId));
    if (match) {
      setProjectName(match.name);
      setProjectCloud(match.cloud || '');
    }
  }, [projectId, projects]);

  const regionHints = useMemo(() => regionHintsForCloud(projectCloud), [projectCloud]);
  const sourceExamples = useMemo(
    () => sourceRefExamplesForCloud(projectCloud, environment || scopeEnvironment),
    [environment, projectCloud, scopeEnvironment],
  );
  const composedSourceRef = useMemo(
    () => composeConnectivitySourceRef({
      account: sourceAccount,
      cluster: sourceCluster,
      namespace: sourceNamespace,
    }),
    [sourceAccount, sourceCluster, sourceNamespace],
  );

  const registrationHint = useMemo(
    () => connectivityRegistrationHint({
      name,
      environment,
      region,
      sourceType,
      account: sourceAccount,
      cluster: sourceCluster,
      namespace: sourceNamespace,
    }),
    [environment, name, region, sourceAccount, sourceCluster, sourceNamespace, sourceType],
  );

  const registerReady = !registrationHint;
  const hostIssue = validateConnectivityHostname(allowHost);
  const portIssue = validateConnectivityPort(allowPort, allowProtocol);
  const allowReady = Boolean(
    projectId
    && isConcreteConnectivityEnvironment(environment)
    && allowHost.trim()
    && !hostIssue
    && !portIssue,
  );

  const setupStep = issuedToken ? (installDoc ? 2 : 1) : 0;
  const hasAgents = agents.length > 0;
  const firstTimeSetup = !loading && !hasAgents;

  useEffect(() => {
    if (firstTimeSetup) setShowRegister(true);
  }, [firstTimeSetup]);

  const load = useCallback(async () => {
    if (!apiUrl || !projectId) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError('');
    try {
      const headers = { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` };
      const envFilter = isConcreteConnectivityEnvironment(environment) ? environment : scopeEnvironment;
      const params = new URLSearchParams({ project_id: String(projectId) });
      if (envFilter) params.set('environment', envFilter);
      const [agentsRes, endpointsRes, envRes] = await Promise.all([
        fetch(`${apiUrl}/api/connectivity/agents?${params}`, { headers }),
        fetch(`${apiUrl}/api/connectivity/endpoints?${params}`, { headers }),
        fetch(`${apiUrl}/api/devops/environment-catalog?project_id=${projectId}`, { headers }),
      ]);
      const agentsData = await agentsRes.json().catch(() => ({}));
      const endpointsData = await endpointsRes.json().catch(() => ({}));
      const envData = await envRes.json().catch(() => ({}));
      if (!agentsRes.ok) throw new Error(agentsData.error || 'Agents could not be loaded.');
      setAgents(Array.isArray(agentsData.agents) ? agentsData.agents : []);
      setEndpoints(Array.isArray(endpointsData.endpoints) ? endpointsData.endpoints : []);
      setEnvOptions(parseCatalogEnvironments(envData));
      const named = catalogProjectName(envData, projectId);
      if (named) setProjectName(named);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Agents could not be loaded.');
    } finally {
      setLoading(false);
    }
  }, [apiUrl, environment, projectId, scopeEnvironment]);

  useEffect(() => {
    load();
  }, [load]);

  const buildRegisterFieldErrors = useCallback((): Record<string, string> => {
    const next: Record<string, string> = {};
    if (!name.trim()) next.name = 'Name is required.';
    if (!isConcreteConnectivityEnvironment(environment)) next.environment = 'Select a concrete environment.';
    if (!region.trim()) next.region = 'Region is required.';
    const sourceErrors = validateConnectivitySourceFields(sourceType, sourceAccount, sourceCluster, sourceNamespace);
    if (sourceErrors.account) next.account = sourceErrors.account;
    if (sourceErrors.cluster) next.cluster = sourceErrors.cluster;
    if (sourceErrors.namespace) next.namespace = sourceErrors.namespace;
    return next;
  }, [environment, name, region, sourceAccount, sourceCluster, sourceNamespace, sourceType]);

  const register = async () => {
    if (!apiUrl || !projectId) return;
    const next = buildRegisterFieldErrors();
    setFieldErrors(next);
    if (Object.keys(next).length) {
      setError(registrationHint || 'Fix the highlighted fields before registering.');
      return;
    }
    setBusy(true);
    setError('');
    setIssuedToken('');
    setInstallDoc('');
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/agents`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          name: name.trim(),
          region: region.trim(),
          source_kind: 'registered_agent',
          source_type: sourceType,
          source_ref: composedSourceRef,
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Agent registration failed.');
      setIssuedToken(data.agent_token || '');
      setRegisteredName(name.trim());
      setName('');
      setRegion('');
      setSourceAccount('');
      setSourceCluster('');
      setSourceNamespace('');
      setFieldErrors({});
      updateScope({ projectId: String(projectId), environment });
      await load();
      if (data.agent?.id) {
        const installRes = await fetch(
          `${apiUrl}/api/connectivity/agents/${data.agent.id}/install?api_url=${encodeURIComponent(apiUrl)}`,
          { headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` } },
        );
        const installData = await installRes.json().catch(() => ({}));
        setInstallDoc(installData.install || '');
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Agent registration failed.');
    } finally {
      setBusy(false);
    }
  };

  const allowlistHost = async () => {
    if (!apiUrl || !projectId || !isConcreteConnectivityEnvironment(environment)) return;
    const next: Record<string, string> = {};
    if (!allowHost.trim()) next.hostname = 'Enter a hostname or IP.';
    else if (hostIssue) next.hostname = hostIssue;
    if (portIssue) next.port = portIssue;
    setAllowErrors(next);
    if (Object.keys(next).length) {
      setError(Object.values(next)[0] || 'Fix the highlighted destination fields.');
      return;
    }
    setAllowBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/endpoints`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          hostname: allowHost.trim(),
          port: allowProtocol === 'dns' ? 53 : Number(allowPort),
          protocol: allowProtocol,
          allowlisted: true,
          label: allowHost.trim(),
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Allowlist failed.');
      setAllowHost('');
      setAllowErrors({});
      updateScope({ projectId: String(projectId), environment });
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Allowlist failed.');
    } finally {
      setAllowBusy(false);
    }
  };

  const removeAllowlist = async (endpointId: number) => {
    if (!apiUrl) return;
    setAllowBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/endpoints/${endpointId}`, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Allowlist entry could not be removed.');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Allowlist entry could not be removed.');
    } finally {
      setAllowBusy(false);
    }
  };

  const registerForm = canManage && (showRegister || firstTimeSetup) ? (
    <section className="cnet-form cnet-form--wide" id="register-agent">
      <div className="cnet-section-head">
        <h2>Register agent</h2>
        {hasAgents && (
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => setShowRegister(false)}>
            Hide form
          </button>
        )}
      </div>

      <ol className="cnet-setup-steps cnet-setup-steps--compact" aria-label="Setup stages">
        {[
          { label: 'Register', detail: 'Create the agent identity' },
          { label: 'Install', detail: 'Deploy with the one-time token' },
          { label: 'Heartbeat', detail: 'Wait until status is healthy' },
          { label: 'Ready', detail: 'Live diagnostics can run' },
        ].map((item, index) => (
          <li
            key={item.label}
            className={index < setupStep ? 'is-done' : index === setupStep ? 'is-active' : ''}
          >
            <strong>{index + 1}. {item.label}</strong>
            {index === setupStep && <span>{item.detail}</span>}
          </li>
        ))}
      </ol>
      <p className="cnet-helper">Registration alone does not mean the agent is ready. Live probes need a successful heartbeat.</p>

      <div className="cnet-form-row cnet-form-row--identity">
        <label>
          <FieldCaption>Name <RequiredMark /></FieldCaption>
          <input
            value={name}
            onChange={(e) => { setName(e.target.value); setFieldErrors((prev) => ({ ...prev, name: '' })); }}
            placeholder="payments-egress-agent"
            aria-invalid={Boolean(fieldErrors.name)}
          />
          {fieldErrors.name ? (
            <span className="cnet-field-error">{fieldErrors.name}</span>
          ) : (
            <span className="cnet-helper">Friendly name for this probe agent.</span>
          )}
        </label>
        <label>
          <FieldCaption>Environment <RequiredMark /></FieldCaption>
          <select
            value={environment}
            onChange={(e) => { setEnvironment(e.target.value); setFieldErrors((prev) => ({ ...prev, environment: '' })); }}
            disabled={!projectId}
            aria-invalid={Boolean(fieldErrors.environment)}
          >
            <option value="">Select environment</option>
            {envOptions.map((env) => <option key={env} value={env}>{env}</option>)}
            {environment && !envOptions.includes(environment) && <option value={environment}>{environment}</option>}
          </select>
          {fieldErrors.environment ? (
            <span className="cnet-field-error">{fieldErrors.environment}</span>
          ) : (
            <span className="cnet-helper">Must match the workspace environment scope.</span>
          )}
        </label>
        <label>
          <FieldCaption>Region <RequiredMark /></FieldCaption>
          {regionHints.options.length > 0 ? (
            <select
              value={region}
              onChange={(e) => { setRegion(e.target.value); setFieldErrors((prev) => ({ ...prev, region: '' })); }}
              aria-invalid={Boolean(fieldErrors.region)}
            >
              <option value="">Select region</option>
              {regionHints.options.map((item) => <option key={item} value={item}>{item}</option>)}
              {region && !regionHints.options.includes(region) && <option value={region}>{region}</option>}
            </select>
          ) : (
            <input
              value={region}
              onChange={(e) => { setRegion(e.target.value); setFieldErrors((prev) => ({ ...prev, region: '' })); }}
              placeholder={regionHints.placeholder}
              aria-invalid={Boolean(fieldErrors.region)}
            />
          )}
          {fieldErrors.region ? (
            <span className="cnet-field-error">{fieldErrors.region}</span>
          ) : (
            <span className="cnet-helper">{regionHints.note}</span>
          )}
        </label>
      </div>

      <fieldset className="cnet-fieldset">
        <legend><FieldCaption>Execution point <RequiredMark /></FieldCaption></legend>
        <label>
          <FieldCaption>Source type</FieldCaption>
          <select
            value={sourceType}
            onChange={(e) => {
              const value = e.target.value as ConnectivitySourceType;
              setSourceType(value);
              setFieldErrors((prev) => {
                const next = { ...prev };
                delete next.account;
                delete next.cluster;
                delete next.namespace;
                return next;
              });
              if (value === 'account') {
                setSourceCluster('');
                setSourceNamespace('');
              } else if (value === 'cluster') {
                setSourceNamespace('');
              }
            }}
          >
            <option value="combined">Combined (account + cluster + namespace)</option>
            <option value="account">Cloud account / project only</option>
            <option value="cluster">Cluster</option>
            <option value="namespace">Namespace in cluster</option>
          </select>
        </label>
        <div className="cnet-form-row cnet-form-row--source">
          <label>
            <FieldCaption>Account / project <RequiredMark /></FieldCaption>
            <input
              value={sourceAccount}
              onChange={(e) => { setSourceAccount(e.target.value); setFieldErrors((prev) => ({ ...prev, account: '' })); }}
              placeholder={sourceExamples.account}
              aria-invalid={Boolean(fieldErrors.account)}
            />
            {fieldErrors.account ? (
              <span className="cnet-field-error">{fieldErrors.account}</span>
            ) : (
              <span className="cnet-helper">Cloud account or project identifier.</span>
            )}
          </label>
          {(sourceType === 'combined' || sourceType === 'cluster' || sourceType === 'namespace') && (
            <label>
              <FieldCaption>Cluster <RequiredMark /></FieldCaption>
              <input
                value={sourceCluster}
                onChange={(e) => { setSourceCluster(e.target.value); setFieldErrors((prev) => ({ ...prev, cluster: '' })); }}
                placeholder={sourceExamples.cluster}
                aria-invalid={Boolean(fieldErrors.cluster)}
              />
              {fieldErrors.cluster ? (
                <span className="cnet-field-error">{fieldErrors.cluster}</span>
              ) : (
                <span className="cnet-helper">Cluster where the agent runs.</span>
              )}
            </label>
          )}
          {(sourceType === 'combined' || sourceType === 'namespace') && (
            <label>
              <FieldCaption>Namespace <RequiredMark /></FieldCaption>
              <input
                value={sourceNamespace}
                onChange={(e) => { setSourceNamespace(e.target.value); setFieldErrors((prev) => ({ ...prev, namespace: '' })); }}
                placeholder={sourceExamples.namespace}
                aria-invalid={Boolean(fieldErrors.namespace)}
              />
              {fieldErrors.namespace ? (
                <span className="cnet-field-error">{fieldErrors.namespace}</span>
              ) : (
                <span className="cnet-helper">Namespace for this probe agent.</span>
              )}
            </label>
          )}
        </div>
        <p className="cnet-helper">
          <strong>Unverified execution point:</strong>{' '}
          <span className="cnet-mono">{composedSourceRef || 'complete the required fields above'}</span>
          <br />
          Manual entry is accepted until registration and the first heartbeat confirm the agent location.
        </p>
      </fieldset>

      {!registerReady && (
        <p className="cnet-notice cnet-notice--info" role="status">{registrationHint}</p>
      )}

      <button
        type="button"
        className="btn btn-primary"
        disabled={busy || !projectId}
        onClick={register}
      >
        {busy ? 'Registering…' : 'Register agent'}
      </button>

      {issuedToken && (
        <div className="cnet-notice cnet-notice--warning">
          <p><strong>{registeredName || 'Agent'} registered — not ready yet.</strong></p>
          <p>Next: install the agent with this one-time token, then wait until status shows healthy.</p>
          <p><strong>Agent token (shown once):</strong></p>
          <p className="cnet-mono cnet-wrap">{issuedToken}</p>
          <p className="cnet-muted">Store as CONNECTIVITY_AGENT_TOKEN. It is not shown again.</p>
        </div>
      )}
      {installDoc && (
        <>
          <h3>Install instructions</h3>
          <pre className="cnet-install">{installDoc}</pre>
        </>
      )}
    </section>
  ) : null;

  return (
    <DevOpsLayout>
      <Head>
        <title>Probe agents — Connectivity</title>
      </Head>
      <div className="cnet-page">
        <header className="cnet-header">
          <div>
            <p className="cnet-eyebrow"><Link href={scopeHref('/connectivity', projectId, environment || scopeEnvironment)}>Connectivity</Link></p>
            <h1>Probe agents</h1>
            <p className="cnet-subtitle">Register an outbound agent, install it, wait for a heartbeat, then run diagnostics.</p>
          </div>
          <div className="cnet-header-actions">
            {canManage && hasAgents && !showRegister && (
              <button type="button" className="btn btn-primary" onClick={() => setShowRegister(true)}>
                Register agent
              </button>
            )}
            <Link className="btn btn-secondary" href={scopeHref('/connectivity', projectId, environment || scopeEnvironment)}>Back</Link>
          </div>
        </header>

        {!projectId && (
          <div className="cnet-notice cnet-notice--warning" role="status">
            Select a concrete project in the workspace header before registering agents or allowlists.
          </div>
        )}

        {projectId && (
          <div className="cnet-notice cnet-notice--info" role="status">
            Scope: <strong>{projectName || `Project ${projectId}`}</strong>
            {isConcreteConnectivityEnvironment(environment || scopeEnvironment)
              ? ` · ${environment || scopeEnvironment}`
              : ' · choose an environment below'}
            {projectCloud ? ` · ${projectCloud}` : ''}
          </div>
        )}

        {error && <div className="cnet-notice cnet-notice--critical" role="alert">{error}</div>}

        {!canManage && (
          <div className="cnet-notice cnet-notice--critical" role="status">
            Permission failure: agent registration and allowlist changes require operator access. Denied resource data is not shown.
          </div>
        )}

        {/* Populated accounts: agents first. First-time: guided form first. */}
        {hasAgents && (
          <section className="cnet-section">
            <div className="cnet-section-head">
              <h2>Registered agents</h2>
            </div>
            {loading ? (
              <p className="cnet-muted">Loading</p>
            ) : (
              <div className="cnet-table-wrap">
                <table className="cnet-table">
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Environment</th>
                      <th>Execution point</th>
                      <th>Status</th>
                      <th>Last seen</th>
                      <th>Token</th>
                    </tr>
                  </thead>
                  <tbody>
                    {agents.map((agent) => (
                      <tr key={agent.id}>
                        <td>
                          {agent.name}
                          {(agent.is_fixture || agent.source_kind === 'fixture') && (
                            <span className="cnet-badge cnet-badge--warning" style={{ marginLeft: 8 }}>Fixture</span>
                          )}
                        </td>
                        <td>{agent.environment}</td>
                        <td className="cnet-mono">{agent.source_ref || '—'}</td>
                        <td>
                          <span className={`cnet-badge cnet-badge--${agent.status === 'healthy' ? 'success' : agent.status === 'stale' ? 'warning' : 'neutral'}`}>
                            {agent.status}
                          </span>
                        </td>
                        <td className="cnet-muted">{agent.last_seen_at ? new Date(agent.last_seen_at).toLocaleString() : 'never'}</td>
                        <td className="cnet-mono">{agent.token_hint || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        )}

        {registerForm}

        {!hasAgents && !loading && !(canManage && showRegister) && (
          <section className="cnet-section">
            <h2>Registered agents</h2>
            <EmptyState
              title="No agents connected"
              body="An agent runs checks from inside your network. Static analysis can still be used when a provider adapter is enabled."
              blockedHint={canManage ? undefined : 'Ask someone with operator access to register the first agent.'}
              action={canManage ? <button type="button" className="btn btn-primary" onClick={() => setShowRegister(true)}>Register an agent</button> : undefined}
            />
          </section>
        )}

        {canManage && (
          <section className="cnet-form cnet-form--wide">
            <h2>Destination allowlist</h2>
            <p className="cnet-muted">
              Policy applies to <strong>{projectName || (projectId ? `project ${projectId}` : 'the selected project')}</strong>
              {isConcreteConnectivityEnvironment(environment) ? ` · environment ${environment}` : ' · select an environment'}
              {' '}· all agents in this scope. External and private destinations stay blocked until allowlisted here.
            </p>
            <div className={`cnet-form-row cnet-form-row--allowlist${allowProtocol === 'dns' ? ' cnet-form-row--allowlist-dns' : ''}`}>
              <label>
                <FieldCaption>Hostname <RequiredMark /></FieldCaption>
                <input
                  value={allowHost}
                  onChange={(e) => {
                    const next = e.target.value;
                    setAllowHost(next);
                    const issue = next.trim() ? validateConnectivityHostname(next) : null;
                    setAllowErrors((prev) => ({ ...prev, hostname: issue || '' }));
                  }}
                  placeholder="api.internal.example"
                  aria-invalid={Boolean(allowErrors.hostname)}
                />
                {allowErrors.hostname ? (
                  <span className="cnet-field-error">{allowErrors.hostname}</span>
                ) : (
                  <span className="cnet-helper">Enter a hostname or IP.</span>
                )}
              </label>
              <label>
                <FieldCaption>Protocol <RequiredMark /></FieldCaption>
                <select
                  value={allowProtocol}
                  onChange={(e) => {
                    setAllowProtocol(e.target.value);
                    setAllowErrors((prev) => ({ ...prev, port: '' }));
                  }}
                >
                  <option value="dns">DNS</option>
                  <option value="tcp">TCP</option>
                  <option value="tls">TLS</option>
                </select>
                <span className="cnet-helper cnet-helper--spacer" aria-hidden="true">&nbsp;</span>
              </label>
              {allowProtocol !== 'dns' && (
                <label>
                  <FieldCaption>Port <RequiredMark /></FieldCaption>
                  <input
                    value={allowPort}
                    onChange={(e) => {
                      const next = e.target.value;
                      setAllowPort(next);
                      const issue = validateConnectivityPort(next, allowProtocol);
                      setAllowErrors((prev) => ({ ...prev, port: issue || '' }));
                    }}
                    inputMode="numeric"
                    aria-invalid={Boolean(allowErrors.port)}
                  />
                  {allowErrors.port ? (
                    <span className="cnet-field-error">{allowErrors.port}</span>
                  ) : (
                    <span className="cnet-helper cnet-helper--spacer" aria-hidden="true">&nbsp;</span>
                  )}
                </label>
              )}
              <button
                type="button"
                className="btn btn-secondary"
                disabled={allowBusy || !projectId || !isConcreteConnectivityEnvironment(environment)}
                onClick={allowlistHost}
              >
                {allowBusy ? 'Saving…' : 'Allowlist'}
              </button>
            </div>
            {(!projectId || !isConcreteConnectivityEnvironment(environment)) ? (
              <p className="cnet-helper">
                {!projectId
                  ? 'Select a project in the workspace scope before allowlisting.'
                  : 'Select a concrete environment before allowlisting.'}
              </p>
            ) : !allowReady ? (
              <p className="cnet-helper">Enter a valid hostname (and port when required) to allowlist a destination.</p>
            ) : null}

            <h3>Current policy</h3>
            {endpoints.length === 0 ? (
              <p className="cnet-muted">No approved destinations configured for this scope.</p>
            ) : (
              <div className="cnet-table-wrap">
                <table className="cnet-table">
                  <thead>
                    <tr>
                      <th>Hostname</th>
                      <th>Protocol</th>
                      <th>Port</th>
                      <th>Environment</th>
                      <th>Status</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {endpoints.map((ep) => (
                      <tr key={ep.id}>
                        <td className="cnet-mono">{ep.hostname}</td>
                        <td>{(ep.protocol || '').toUpperCase()}</td>
                        <td>{ep.protocol === 'dns' ? '—' : ep.port}</td>
                        <td>{ep.environment || environment || '—'}</td>
                        <td>{ep.allowlisted ? 'Allowlisted' : 'Listed'}</td>
                        <td>
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            disabled={allowBusy}
                            onClick={() => removeAllowlist(ep.id)}
                          >
                            Remove
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        )}
      </div>
    </DevOpsLayout>
  );
}
