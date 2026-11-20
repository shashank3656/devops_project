import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import {
  normalizeScopeProjects,
  useWorkspaceScope,
  type ScopeProject,
} from '@infragate/ui';
import {
  ConnectivityAgent,
  ConnectivityEndpoint,
  canManageConnectivity,
  catalogProjectName,
  composeConnectivitySourceRef,
  isConcreteConnectivityEnvironment,
  parseCatalogEnvironments,
  regionHintsForCloud,
  scopeHref,
  sourceRefExamplesForCloud,
  validateConnectivityHostname,
  validateConnectivityPort,
} from '../../lib/connectivity';

const TOKEN_KEY = 'devops_token';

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
  const [sourceType, setSourceType] = useState<'combined' | 'account' | 'cluster' | 'namespace'>('combined');
  const [sourceAccount, setSourceAccount] = useState('');
  const [sourceCluster, setSourceCluster] = useState('');
  const [sourceNamespace, setSourceNamespace] = useState('');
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
  const sourceExamples = useMemo(() => sourceRefExamplesForCloud(projectCloud), [projectCloud]);
  const composedSourceRef = useMemo(
    () => composeConnectivitySourceRef({
      account: sourceAccount,
      cluster: sourceCluster,
      namespace: sourceNamespace,
    }),
    [sourceAccount, sourceCluster, sourceNamespace],
  );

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

  const register = async () => {
    if (!apiUrl || !projectId || !name.trim() || !isConcreteConnectivityEnvironment(environment)) return;
    if (!composedSourceRef.trim()) {
      setError('Add the execution point (account, cluster, and/or namespace) before registering.');
      return;
    }
    if (sourceType === 'account' && !sourceAccount.trim()) {
      setError('Account / project is required for this source type.');
      return;
    }
    if (sourceType === 'cluster' && !sourceCluster.trim()) {
      setError('Cluster is required for this source type.');
      return;
    }
    if (sourceType === 'namespace' && (!sourceCluster.trim() || !sourceNamespace.trim())) {
      setError('Cluster and namespace are required for this source type.');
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
          region,
          source_kind: 'registered_agent',
          source_ref: composedSourceRef,
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Agent registration failed.');
      setIssuedToken(data.agent_token || '');
      setRegisteredName(name.trim());
      setName('');
      setSourceAccount('');
      setSourceCluster('');
      setSourceNamespace('');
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
    if (!apiUrl || !projectId || !allowHost.trim() || !isConcreteConnectivityEnvironment(environment)) return;
    const hostIssue = validateConnectivityHostname(allowHost);
    if (hostIssue) {
      setError(hostIssue);
      return;
    }
    const portIssue = validateConnectivityPort(allowPort, allowProtocol);
    if (portIssue) {
      setError(portIssue);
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
          port: allowProtocol === 'dns' ? 53 : Number(allowPort) || 443,
          protocol: allowProtocol,
          allowlisted: true,
          label: allowHost.trim(),
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Allowlist failed.');
      setAllowHost('');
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
          <Link className="btn btn-secondary" href={scopeHref('/connectivity', projectId, environment || scopeEnvironment)}>Back</Link>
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

        {canManage && (
          <section className="cnet-form">
            <h2>Register agent</h2>
            <ol className="cnet-setup-steps">
              <li className={issuedToken ? 'is-done' : 'is-active'}><strong>Register</strong> — create the agent identity</li>
              <li className={installDoc ? 'is-done' : issuedToken ? 'is-active' : ''}><strong>Install</strong> — deploy with the one-time token</li>
              <li><strong>Await heartbeat</strong> — agent status becomes healthy</li>
              <li><strong>Ready</strong> — only then can live diagnostics run</li>
            </ol>
            <p className="cnet-helper">Registration alone does not mean the agent is ready. Live probes need a successful heartbeat.</p>

            <div className="cnet-form-row">
              <label>
                Name
                <input value={name} onChange={(e) => setName(e.target.value)} placeholder="payments-egress-agent" />
              </label>
              <label>
                Environment
                <select value={environment} onChange={(e) => setEnvironment(e.target.value)} disabled={!projectId}>
                  <option value="">Select environment</option>
                  {envOptions.map((env) => <option key={env} value={env}>{env}</option>)}
                  {environment && !envOptions.includes(environment) && <option value={environment}>{environment}</option>}
                </select>
              </label>
              <label>
                Region
                {regionHints.options.length > 0 ? (
                  <select value={region} onChange={(e) => setRegion(e.target.value)}>
                    <option value="">Select region</option>
                    {regionHints.options.map((item) => <option key={item} value={item}>{item}</option>)}
                    {region && !regionHints.options.includes(region) && <option value={region}>{region}</option>}
                  </select>
                ) : (
                  <input value={region} onChange={(e) => setRegion(e.target.value)} placeholder={regionHints.placeholder} />
                )}
              </label>
            </div>

            <fieldset className="cnet-fieldset">
              <legend>Execution point</legend>
              <label>
                Source type
                <select
                  value={sourceType}
                  onChange={(e) => {
                    const value = e.target.value as typeof sourceType;
                    setSourceType(value);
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
              <div className="cnet-form-row">
                {(sourceType === 'combined' || sourceType === 'account' || sourceType === 'cluster' || sourceType === 'namespace') && (
                  <label>
                    Account / project
                    <input
                      value={sourceAccount}
                      onChange={(e) => setSourceAccount(e.target.value)}
                      placeholder={sourceExamples.account}
                    />
                  </label>
                )}
                {(sourceType === 'combined' || sourceType === 'cluster' || sourceType === 'namespace') && (
                  <label>
                    Cluster
                    <input
                      value={sourceCluster}
                      onChange={(e) => setSourceCluster(e.target.value)}
                      placeholder={sourceExamples.cluster}
                    />
                  </label>
                )}
                {(sourceType === 'combined' || sourceType === 'namespace') && (
                  <label>
                    Namespace
                    <input
                      value={sourceNamespace}
                      onChange={(e) => setSourceNamespace(e.target.value)}
                      placeholder={sourceExamples.namespace}
                    />
                  </label>
                )}
              </div>
              <p className="cnet-helper">
                Execution-point summary:{' '}
                <span className="cnet-mono">{composedSourceRef || 'add account, cluster, and/or namespace'}</span>
              </p>
            </fieldset>

            <button
              type="button"
              className="btn btn-primary"
              disabled={busy || !projectId || !name.trim() || !isConcreteConnectivityEnvironment(environment) || !composedSourceRef.trim()}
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
        )}

        {canManage && (
          <section className="cnet-form">
            <h2>Destination allowlist</h2>
            <p className="cnet-muted">
              Policy applies to <strong>{projectName || (projectId ? `project ${projectId}` : 'the selected project')}</strong>
              {isConcreteConnectivityEnvironment(environment) ? ` · environment ${environment}` : ' · select an environment'}
              . External and private destinations stay blocked until allowlisted here.
            </p>
            <div className="cnet-form-row">
              <label>
                Hostname
                <input value={allowHost} onChange={(e) => setAllowHost(e.target.value)} placeholder="api.internal.example" />
              </label>
              <label>
                Protocol
                <select value={allowProtocol} onChange={(e) => setAllowProtocol(e.target.value)}>
                  <option value="dns">DNS</option>
                  <option value="tcp">TCP</option>
                  <option value="tls">TLS</option>
                </select>
              </label>
              {allowProtocol !== 'dns' && (
                <label>
                  Port
                  <input value={allowPort} onChange={(e) => setAllowPort(e.target.value)} inputMode="numeric" />
                </label>
              )}
            </div>
            <button
              type="button"
              className="btn btn-secondary"
              disabled={allowBusy || !projectId || !allowHost.trim() || !isConcreteConnectivityEnvironment(environment)}
              onClick={allowlistHost}
            >
              {allowBusy ? 'Saving…' : 'Allowlist'}
            </button>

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

        <section className="cnet-section">
          <h2>Registered agents</h2>
          {loading ? (
            <p className="cnet-muted">Loading</p>
          ) : agents.length === 0 ? (
            <div className="cnet-empty">
              <h3>No agents connected</h3>
              <p>Connect an agent to run checks from your network. Static analysis can still be used when a provider adapter is enabled.</p>
            </div>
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
      </div>
    </DevOpsLayout>
  );
}
