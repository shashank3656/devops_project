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
  ConnectivityCapability,
  ConnectivityEndpoint,
  ConnectivityPreview,
  canManageConnectivity,
  catalogProjectName,
  isConcreteConnectivityEnvironment,
  parseCatalogEnvironments,
  scopeHref,
  validateConnectivityHostname,
  validateConnectivityPort,
} from '../../lib/connectivity';

const TOKEN_KEY = 'devops_token';

const STEPS = ['Scope', 'Method', 'Source and destination', 'Review'] as const;
const STEP_HINTS = [
  'Choose the project and concrete environment this diagnostic applies to.',
  'Pick live probe evidence or a supported static analysis path before selecting endpoints.',
  'Confirm where the check runs from and what destination it targets.',
  'Review the execution point, destination, limits, and any charges before starting.',
];

export default function NewConnectivityDiagnosticPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope, updateScope } = useWorkspaceScope();
  const [step, setStep] = useState(0);
  const [canManage, setCanManage] = useState(false);
  const [error, setError] = useState('');
  const [fieldErrors, setFieldErrors] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [agents, setAgents] = useState<ConnectivityAgent[]>([]);
  const [endpoints, setEndpoints] = useState<ConnectivityEndpoint[]>([]);
  const [capabilities, setCapabilities] = useState<ConnectivityCapability[]>([]);
  const [preview, setPreview] = useState<ConnectivityPreview | null>(null);
  const [approvePaid, setApprovePaid] = useState(false);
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

  const [environment, setEnvironment] = useState('');
  const [agentId, setAgentId] = useState('');
  const [host, setHost] = useState('');
  const [port, setPort] = useState('443');
  const [protocol, setProtocol] = useState('tls');
  const [mode, setMode] = useState('live');
  const [provider, setProvider] = useState('agent');
  const [staticSourceRef, setStaticSourceRef] = useState('');
  const [envOptions, setEnvOptions] = useState<string[]>([]);
  const [destMode, setDestMode] = useState<'approved' | 'hostname'>('hostname');

  useEffect(() => {
    setCanManage(canManageConnectivity());
  }, []);

  // Keep header, route query, and form on one authoritative scope.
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
    if (!router.isReady) return;
    if (typeof router.query.agent_id === 'string') setAgentId(router.query.agent_id);
    if (typeof router.query.host === 'string') setHost(router.query.host);
    if (typeof router.query.port === 'string') setPort(router.query.port);
    if (typeof router.query.protocol === 'string') setProtocol(router.query.protocol);
    if (typeof router.query.mode === 'string') setMode(router.query.mode);
  }, [router.isReady, router.query]);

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

  const loadCatalog = useCallback(async () => {
    if (!apiUrl || !projectId) return;
    const headers = { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` };
    const params = new URLSearchParams({ project_id: String(projectId) });
    if (environment) params.set('environment', environment);
    const [agentsRes, endpointsRes, capsRes, envRes] = await Promise.all([
      fetch(`${apiUrl}/api/connectivity/agents?${params}`, { headers }),
      fetch(`${apiUrl}/api/connectivity/endpoints?${params}`, { headers }),
      fetch(`${apiUrl}/api/connectivity/capabilities`, { headers }),
      fetch(`${apiUrl}/api/devops/environment-catalog?project_id=${projectId}`, { headers }),
    ]);
    const agentsData = await agentsRes.json().catch(() => ({}));
    const endpointsData = await endpointsRes.json().catch(() => ({}));
    const capsData = await capsRes.json().catch(() => ({}));
    const envData = await envRes.json().catch(() => ({}));
    setAgents(Array.isArray(agentsData.agents) ? agentsData.agents : []);
    setEndpoints(Array.isArray(endpointsData.endpoints) ? endpointsData.endpoints : []);
    setCapabilities(Array.isArray(capsData.capabilities) ? capsData.capabilities : []);
    setEnvOptions(parseCatalogEnvironments(envData));
    const named = catalogProjectName(envData, projectId);
    if (named) setProjectName(named);
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    loadCatalog().catch(() => undefined);
  }, [loadCatalog]);

  useEffect(() => {
    if (mode === 'static' && provider === 'agent') {
      const firstStatic = capabilities.find((c) => c.supports_static && c.enabled && c.provider !== 'agent');
      setProvider(firstStatic?.provider || 'aws');
    }
    if (mode === 'live') setProvider('agent');
  }, [capabilities, mode, provider]);

  useEffect(() => {
    if (protocol === 'dns') {
      setPort('53');
    } else if (protocol === 'tls' || protocol === 'tcp') {
      setPort((current) => (current === '53' || current === '' ? '443' : current));
    }
  }, [protocol]);

  // Any plan-affecting change invalidates a prior preview.
  useEffect(() => {
    if (!preview) return;
    setPreview(null);
    setApprovePaid(false);
    if (step === 3) setStep(2);
  }, [agentId, host, port, protocol, mode, provider, staticSourceRef, environment, projectId]);

  const selectedCap = useMemo(
    () => capabilities.find((c) => c.provider === provider),
    [capabilities, provider],
  );

  const staticProviders = useMemo(
    () => capabilities.filter((c) => c.supports_static && c.provider !== 'agent'),
    [capabilities],
  );
  const enabledStatic = staticProviders.filter((c) => c.enabled);
  const selectedAgent = agents.find((a) => String(a.id) === agentId);

  const validateThrough = (targetStep: number): string[] => {
    const issues: string[] = [];
    if (!projectId) issues.push('Select a concrete project in the workspace scope.');
    if (targetStep >= 0 && !isConcreteConnectivityEnvironment(environment)) {
      issues.push('Choose a concrete environment. “All environments” is not valid for diagnostics.');
    }
    if (targetStep >= 1) {
      if (!mode) issues.push('Select live probe or static analysis.');
      if (mode === 'static') {
        if (!provider || provider === 'agent') issues.push('Select a supported static analysis provider.');
        if (selectedCap && !selectedCap.enabled) issues.push(selectedCap.disabled_reason || 'Static provider is disabled.');
        if (enabledStatic.length === 0) {
          issues.push('No static analysis provider is enabled for this workspace. Connect a live probe agent instead.');
        }
      }
    }
    if (targetStep >= 2) {
      if (mode === 'live') {
        if (!agentId) issues.push('Select a registered probe agent for live checks.');
        const agent = agents.find((a) => String(a.id) === agentId);
        if (agent?.is_fixture || agent?.source_kind === 'fixture') {
          issues.push('Fixture agents cannot run live diagnostics. Register a real probe agent.');
        }
      }
      if (mode === 'static' && !staticSourceRef.trim()) {
        issues.push('Enter the cloud resource used as the static analysis source (for example ENI, instance, or VPC path).');
      }
      if (!String(host || '').trim()) {
        issues.push('Enter a hostname or IP.');
      } else {
        const hostIssue = validateConnectivityHostname(host);
        if (hostIssue) issues.push(hostIssue);
      }
      const portIssue = validateConnectivityPort(port, protocol);
      if (portIssue) issues.push(portIssue);
      if (!protocol) issues.push('Select a protocol.');
    }
    return issues;
  };

  const goNext = () => {
    const issues = validateThrough(step);
    setFieldErrors(issues);
    if (issues.length) return;
    if (step === 0) {
      updateScope({ projectId: String(projectId), environment });
      void router.replace(
        { pathname: '/connectivity/new', query: { project_id: String(projectId), environment } },
        undefined,
        { shallow: true },
      );
    }
    setStep((s) => Math.min(s + 1, STEPS.length - 1));
  };

  const createPreview = async () => {
    const issues = validateThrough(2);
    setFieldErrors(issues);
    if (issues.length || !apiUrl) return;
    setBusy(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/connectivity/previews`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          source_agent_id: mode === 'live' ? Number(agentId) || 0 : 0,
          source_ref: mode === 'static'
            ? (staticSourceRef.trim() || selectedCap?.display_name || provider)
            : undefined,
          destination_host: host.trim(),
          port: protocol === 'dns' ? Number(port) || 53 : Number(port) || 443,
          protocol,
          mode,
          provider: mode === 'live' ? 'agent' : provider,
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Preview failed.');
      setPreview(data.preview);
      setStep(3);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Preview failed.');
    } finally {
      setBusy(false);
    }
  };

  const startRun = async () => {
    if (!apiUrl || !preview || busy) return;
    if (preview.capability_gaps?.length) {
      setError(preview.capability_gaps.join('; '));
      return;
    }
    if (preview.approval_required && !approvePaid) {
      setError('Confirm the provider charge warning before starting a paid analysis.');
      return;
    }
    setBusy(true);
    setError('');
    try {
      const headers: Record<string, string> = {
        Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
        'Content-Type': 'application/json',
        'Idempotency-Key': `cnet-${preview.id}-${preview.plan_hash}`,
      };
      if (approvePaid) headers['X-Connectivity-Approve'] = '1';
      const response = await fetch(`${apiUrl}/api/connectivity/runs`, {
        method: 'POST',
        headers,
        body: JSON.stringify({ preview_id: preview.id, plan_hash: preview.plan_hash }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Run could not be started.');
      const runId = data.run?.id || data.job_id;
      await router.push(scopeHref(`/connectivity/${runId}`, String(projectId), environment));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Run could not be started.');
      setBusy(false);
    }
  };

  if (!canManage) {
    return (
      <DevOpsLayout>
        <div className="cnet-page">
          <p className="cnet-notice cnet-notice--critical">Permission failure: probe creation requires operator access. Denied resource data is not shown.</p>
          <Link className="btn btn-secondary" href={scopeHref('/connectivity', projectId, environment)}>Back</Link>
        </div>
      </DevOpsLayout>
    );
  }

  return (
    <DevOpsLayout>
      <Head>
        <title>New diagnostic — Connectivity</title>
      </Head>
      <div className="cnet-page">
        <header className="cnet-header">
          <div>
            <p className="cnet-eyebrow"><Link href={scopeHref('/connectivity', projectId, environment)}>Connectivity</Link></p>
            <h1>New diagnostic</h1>
            <p className="cnet-subtitle">{STEP_HINTS[step]}</p>
          </div>
          <Link className="btn btn-secondary" href={scopeHref('/connectivity', projectId, environment)}>Cancel</Link>
        </header>

        <ol className="cnet-wizard-steps" aria-label="Wizard steps">
          {STEPS.map((label, index) => (
            <li key={label} className={index === step ? 'is-active' : index < step ? 'is-done' : ''}>
              <span>{index + 1}</span>
              {label}
            </li>
          ))}
        </ol>

        {error && <div className="cnet-notice cnet-notice--critical" role="alert">{error}</div>}
        {fieldErrors.length > 0 && (
          <div className="cnet-notice cnet-notice--critical" role="alert" tabIndex={-1}>
            <strong>Fix the following:</strong>
            <ul>{fieldErrors.map((item) => <li key={item}>{item}</li>)}</ul>
          </div>
        )}

        {step === 0 && (
          <section className="cnet-form cnet-form--wide">
            <h2>Scope</h2>
            {!projectId ? (
              <div className="cnet-notice cnet-notice--warning" role="status">
                Select a concrete project in the workspace header before creating a diagnostic.
              </div>
            ) : (
              <dl className="cnet-review">
                <div>
                  <dt>Project</dt>
                  <dd>{projectName || `Project ${projectId}`}</dd>
                </div>
                {projectCloud ? (
                  <div>
                    <dt>Cloud</dt>
                    <dd>{projectCloud}</dd>
                  </div>
                ) : null}
              </dl>
            )}
            <label>
              <span className="cnet-label-text">Environment</span>
              <select
                value={environment}
                onChange={(e) => {
                  setEnvironment(e.target.value);
                  setPreview(null);
                }}
                disabled={!projectId}
              >
                <option value="">Select environment</option>
                {envOptions.map((env) => <option key={env} value={env}>{env}</option>)}
                {environment && !envOptions.includes(environment) && (
                  <option value={environment}>{environment}</option>
                )}
              </select>
              <span className="cnet-helper">
                Source and destination are confirmed after scope. Changing environment later requires re-confirming the plan.
              </span>
            </label>
          </section>
        )}

        {step === 1 && (
          <section className="cnet-form cnet-form--wide">
            <h2>Method</h2>
            <fieldset className="cnet-fieldset">
              <legend>Evidence mode</legend>
              <label className="cnet-check">
                <input
                  type="radio"
                  name="cnet-mode"
                  checked={mode === 'live'}
                  onChange={() => { setMode('live'); setProvider('agent'); setPreview(null); }}
                />
                Live probe — run DNS/TCP/TLS from a registered outbound agent
              </label>
              <label className="cnet-check">
                <input
                  type="radio"
                  name="cnet-mode"
                  checked={mode === 'static'}
                  onChange={() => { setMode('static'); setPreview(null); }}
                  disabled={enabledStatic.length === 0}
                />
                Static configuration analysis — provider path evidence only (no live socket)
              </label>
            </fieldset>
            {enabledStatic.length === 0 && (
              <p className="cnet-notice cnet-notice--info">
                No static analysis provider is enabled in this workspace. Use a live probe agent, or ask an admin to enable a supported adapter (for example AWS Reachability Analyzer).
              </p>
            )}
            {mode === 'static' && (
              <label>
                Static provider
                <select value={provider} onChange={(e) => setProvider(e.target.value)}>
                  {staticProviders.map((cap) => (
                    <option key={cap.provider} value={cap.provider} disabled={!cap.enabled}>
                      {cap.display_name}{cap.enabled ? '' : ' (unavailable)'}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {selectedCap && mode === 'static' && (
              <div className="cnet-notice cnet-notice--info">
                <p><strong>Path limits:</strong> {selectedCap.path_limits}</p>
                <p><strong>Cost:</strong> {selectedCap.cost_basis}</p>
                {!selectedCap.enabled && selectedCap.disabled_reason && <p>{selectedCap.disabled_reason}</p>}
              </div>
            )}
            <p className="cnet-helper">Limits: max 3 probes per run, 5s connect timeout, 60s overall agent job. No port scanning.</p>
          </section>
        )}

        {step === 2 && (
          <section className="cnet-form cnet-form--wide">
            <h2>Source and destination</h2>

            {mode === 'live' ? (
              <>
                <label>
                  <span className="cnet-label-text">Probe agent</span>
                  <select
                    value={agentId}
                    onChange={(e) => { setAgentId(e.target.value); setPreview(null); }}
                  >
                    <option value="">Select reachable agent</option>
                {[...agents]
                  .filter((a) => !a.is_fixture && a.source_kind !== 'fixture')
                  .sort((a, b) => {
                    const rank = (s: string) => (s === 'healthy' ? 0 : s === 'stale' ? 1 : 2);
                    return rank(a.status) - rank(b.status) || a.name.localeCompare(b.name);
                  })
                  .map((agent) => (
                    <option key={agent.id} value={agent.id} disabled={agent.status === 'unavailable'}>
                      {agent.name} — {agent.status}
                      {agent.region ? ` · ${agent.region}` : ''}
                      {agent.source_ref ? ` · ${agent.source_ref}` : ''}
                    </option>
                  ))}
                  </select>
                </label>
                {selectedAgent && (
                  <div className="cnet-notice cnet-notice--info">
                    <strong>Execution point:</strong>{' '}
                    {selectedAgent.name}
                    {selectedAgent.source_ref ? ` · ${selectedAgent.source_ref}` : ''}
                    {selectedAgent.region ? ` · ${selectedAgent.region}` : ''}
                    {' · '}
                    {selectedAgent.status}
                  </div>
                )}
                {agents.length === 0 && (
                  <p className="cnet-notice cnet-notice--warning">
                    No agents registered for this scope.{' '}
                    <Link href={scopeHref('/connectivity/agents', projectId, environment)}>Connect an agent</Link>
                    {' '}to run checks from your network, or go back and choose static analysis if a provider is enabled.
                  </p>
                )}
                {agentId && selectedAgent?.status === 'unavailable' && (
                  <p className="cnet-notice cnet-notice--warning">
                    Selected agent is unavailable. Wait for a heartbeat before starting — disconnect yields Inconclusive, not Blocked.
                  </p>
                )}
              </>
            ) : (
              <label>
                <span className="cnet-label-text">Static source resource</span>
                <input
                  value={staticSourceRef}
                  onChange={(e) => { setStaticSourceRef(e.target.value); setPreview(null); }}
                  placeholder={projectCloud.toLowerCase().includes('gcp') ? 'projects/…/networks/…' : 'vpc-… / subnet-…'}
                />
                <span className="cnet-helper">Cloud resource used as the static analysis source.</span>
              </label>
            )}

            <fieldset className="cnet-fieldset">
              <legend>Destination</legend>
              <label className="cnet-check">
                <input
                  type="radio"
                  name="cnet-dest"
                  checked={destMode === 'approved'}
                  onChange={() => setDestMode('approved')}
                />
                Choose approved destination
              </label>
              <label className="cnet-check">
                <input
                  type="radio"
                  name="cnet-dest"
                  checked={destMode === 'hostname'}
                  onChange={() => setDestMode('hostname')}
                />
                Enter hostname
              </label>
            </fieldset>

            {destMode === 'approved' ? (
              endpoints.length === 0 ? (
                <div className="cnet-notice cnet-notice--warning">
                  No approved destinations configured for {projectName || 'this project'}
                  {environment ? ` / ${environment}` : ''}.{' '}
                  <Link href={scopeHref('/connectivity/agents', projectId, environment)}>Allowlist a destination</Link>
                  {' '}before probing external hosts. Private and public targets both require explicit policy.
                </div>
              ) : (
                <label>
                  <span className="cnet-label-text">Approved destination</span>
                  <select
                    value={endpoints.find((ep) => ep.hostname === host)?.id || ''}
                    onChange={(e) => {
                      const item = endpoints.find((ep) => String(ep.id) === e.target.value);
                      if (!item) return;
                      setHost(item.hostname);
                      if (item.protocol) setProtocol(item.protocol);
                      if (item.protocol !== 'dns') setPort(String(item.port || 443));
                      setPreview(null);
                    }}
                  >
                    <option value="">Select approved destination…</option>
                    {endpoints.map((ep) => (
                      <option key={ep.id} value={ep.id}>
                        {ep.label} — {ep.hostname}
                        {ep.protocol !== 'dns' ? `:${ep.port}` : ''}
                        {ep.allowlisted ? ' (allowlisted)' : ''}
                      </option>
                    ))}
                  </select>
                </label>
              )
            ) : null}

            <div
              className={
                destMode === 'hostname'
                  ? `cnet-form-row cnet-form-row--dest${protocol === 'dns' ? ' cnet-form-row--dest-dns' : ''}`
                  : 'cnet-form-row cnet-form-row--source'
              }
            >
              {destMode === 'hostname' && (
                <label>
                  <span className="cnet-label-text">Destination hostname</span>
                  <input
                    value={host}
                    onChange={(e) => { setHost(e.target.value); setPreview(null); }}
                    placeholder="api.internal.example"
                  />
                  <span className="cnet-helper">
                    External destinations are blocked until allowlisted for this project and environment.
                  </span>
                </label>
              )}
              <label>
                <span className="cnet-label-text">Protocol</span>
                <select
                  value={protocol}
                  onChange={(e) => { setProtocol(e.target.value); setPreview(null); }}
                >
                  <option value="dns">DNS</option>
                  <option value="tcp">TCP</option>
                  <option value="tls">TLS</option>
                </select>
                {protocol === 'dns' ? (
                  <span className="cnet-helper">DNS lookup uses the system resolver; no destination service port.</span>
                ) : (
                  <span className="cnet-helper cnet-helper--spacer" aria-hidden="true">&nbsp;</span>
                )}
              </label>
              {protocol !== 'dns' && (
                <label>
                  <span className="cnet-label-text">Destination port</span>
                  <input
                    value={port}
                    onChange={(e) => { setPort(e.target.value); setPreview(null); }}
                    inputMode="numeric"
                  />
                  <span className="cnet-helper cnet-helper--spacer" aria-hidden="true">&nbsp;</span>
                </label>
              )}
            </div>
          </section>
        )}

        {step === 3 && preview && (
          <section className="cnet-form cnet-form--wide">
            <h2>Review</h2>
            <dl className="cnet-review">
              <div><dt>Project</dt><dd>{projectName || projectId} · {preview.environment}</dd></div>
              <div><dt>Execution point</dt><dd>{preview.source_label || '—'}</dd></div>
              <div>
                <dt>Resolved target</dt>
                <dd className="cnet-mono">
                  {preview.resolved_target}
                  {preview.protocol === 'dns' ? '' : `:${preview.destination_port}`}
                </dd>
              </div>
              <div><dt>Protocol / mode</dt><dd>{preview.protocol.toUpperCase()} · {preview.mode}</dd></div>
              <div><dt>Provider</dt><dd>{preview.provider}</dd></div>
              <div><dt>Probe count</dt><dd>{preview.probe_count}</dd></div>
              <div>
                <dt>Timeouts</dt>
                <dd>
                  {preview.protocol === 'dns'
                    ? `${preview.overall_timeout_sec}s overall (no connect timeout for DNS lookup)`
                    : `${preview.connect_timeout_sec}s connect · ${preview.overall_timeout_sec}s overall`}
                </dd>
              </div>
              <div><dt>Estimated charge</dt><dd>{preview.estimated_charge || 'none'}</dd></div>
              <div><dt>Plan hash</dt><dd className="cnet-mono">{preview.plan_hash}</dd></div>
              <div><dt>Expires</dt><dd>{new Date(preview.expires_at).toLocaleString()}</dd></div>
            </dl>
            {preview.capability_gaps?.length > 0 && (
              <div className="cnet-notice cnet-notice--warning">
                Capability gaps block this run:
                <ul>{preview.capability_gaps.map((gap) => <li key={gap}>{gap}</li>)}</ul>
              </div>
            )}
            {preview.approval_required && (
              <label className="cnet-check">
                <input type="checkbox" checked={approvePaid} onChange={(e) => setApprovePaid(e.target.checked)} />
                I reviewed the provider charge warning and approve this paid analysis.
              </label>
            )}
          </section>
        )}

        <footer className="cnet-wizard-footer">
          {step > 0 && (
            <button type="button" className="btn btn-secondary" onClick={() => setStep((s) => s - 1)} disabled={busy}>
              Back
            </button>
          )}
          {step < 2 && (
            <button type="button" className="btn btn-primary" onClick={goNext} disabled={step === 0 && !projectId}>
              Continue
            </button>
          )}
          {step === 2 && (
            <button type="button" className="btn btn-primary" onClick={createPreview} disabled={busy}>
              {busy ? 'Checking…' : 'Preview'}
            </button>
          )}
          {step === 3 && (
            <button
              type="button"
              className="btn btn-primary"
              onClick={startRun}
              disabled={busy || Boolean(preview?.capability_gaps?.length)}
            >
              {busy ? 'Starting…' : 'Start diagnostic'}
            </button>
          )}
        </footer>
      </div>
    </DevOpsLayout>
  );
}
