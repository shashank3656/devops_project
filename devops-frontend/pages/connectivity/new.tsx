import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import {
  ConnectivityAgent,
  ConnectivityCapability,
  ConnectivityEndpoint,
  ConnectivityPreview,
  canManageConnectivity,
} from '../../lib/connectivity';

const TOKEN_KEY = 'devops_token';

const STEPS = ['Scope', 'Source / destination', 'Method and limits', 'Review'] as const;

export default function NewConnectivityDiagnosticPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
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

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const scopeEnvironment = scope.environment || (typeof router.query.environment === 'string' ? router.query.environment : '');

  const [environment, setEnvironment] = useState('');
  const [agentId, setAgentId] = useState('');
  const [host, setHost] = useState('');
  const [port, setPort] = useState('443');
  const [protocol, setProtocol] = useState('tls');
  const [mode, setMode] = useState('live');
  const [provider, setProvider] = useState('agent');
  const [envOptions, setEnvOptions] = useState<string[]>([]);

  useEffect(() => {
    setCanManage(canManageConnectivity());
  }, []);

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
    const envs = Array.isArray(envData.environments)
      ? envData.environments.map((e: { environment?: string } | string) => (typeof e === 'string' ? e : e.environment || '')).filter(Boolean)
      : [];
    setEnvOptions(envs);
  }, [apiUrl, environment, projectId]);

  useEffect(() => {
    loadCatalog().catch(() => undefined);
  }, [loadCatalog]);

  useEffect(() => {
    if (mode === 'static' && provider === 'agent') setProvider('aws');
    if (mode === 'live') setProvider('agent');
  }, [mode, provider]);

  const selectedCap = useMemo(
    () => capabilities.find((c) => c.provider === provider),
    [capabilities, provider],
  );

  const validateThrough = (targetStep: number): string[] => {
    const issues: string[] = [];
    if (!projectId) issues.push('Select a project in workspace scope.');
    if (targetStep >= 0 && !environment) issues.push('Choose a concrete environment.');
    if (targetStep >= 1) {
      if (mode === 'live' && !agentId) issues.push('Select a registered probe agent.');
      if (!host.trim()) issues.push('Enter an allowlisted hostname or choose a catalogue destination.');
      const portNum = Number(port);
      if (protocol !== 'dns' && (Number.isNaN(portNum) || portNum < 1 || portNum > 65535)) {
        issues.push('Port must be 1–65535.');
      }
    }
    if (targetStep >= 2) {
      if (!protocol) issues.push('Select a protocol.');
      if (!mode) issues.push('Select live or static mode.');
      if (selectedCap && !selectedCap.enabled) issues.push(selectedCap.disabled_reason || 'Provider capability is disabled.');
    }
    return issues;
  };

  const goNext = () => {
    const issues = validateThrough(step);
    setFieldErrors(issues);
    if (issues.length) return;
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
          source_agent_id: Number(agentId) || 0,
          destination_host: host.trim(),
          port: Number(port) || 443,
          protocol,
          mode,
          provider,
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
    if (!apiUrl || !preview) return;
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
      await router.push(`/connectivity/${runId}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Run could not be started.');
    } finally {
      setBusy(false);
    }
  };

  if (!canManage) {
    return (
      <DevOpsLayout>
        <div className="cnet-page">
          <p className="cnet-notice cnet-notice--critical">Permission failure: probe creation requires operator access. Denied resource data is not shown.</p>
          <Link className="btn btn-secondary" href="/connectivity">Back</Link>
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
            <p className="cnet-eyebrow"><Link href="/connectivity">Connectivity</Link></p>
            <h1>New diagnostic</h1>
            <p className="cnet-subtitle">Scope → Source/destination → Method and limits → Review</p>
          </div>
          <Link className="btn btn-secondary" href="/connectivity">Cancel</Link>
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
          <section className="cnet-form">
            <h2>Scope</h2>
            <p className="cnet-muted">Source and destination cannot be silently switched on scope change — re-confirm after changing environment.</p>
            <label>
              Environment
              <select value={environment} onChange={(e) => { setEnvironment(e.target.value); setPreview(null); }}>
                <option value="">Select environment</option>
                {envOptions.map((env) => <option key={env} value={env}>{env}</option>)}
                {environment && !envOptions.includes(environment) && <option value={environment}>{environment}</option>}
              </select>
            </label>
            <p className="cnet-helper">Project: {projectId || 'not selected'}</p>
          </section>
        )}

        {step === 1 && (
          <section className="cnet-form">
            <h2>Source and destination</h2>
            <label>
              Registered probe agent
              <select value={agentId} onChange={(e) => setAgentId(e.target.value)}>
                <option value="">Select agent</option>
                {[...agents]
                  .sort((a, b) => {
                    const rank = (s: string) => (s === 'healthy' ? 0 : s === 'stale' ? 1 : 2);
                    return rank(a.status) - rank(b.status) || a.name.localeCompare(b.name);
                  })
                  .map((agent) => (
                    <option key={agent.id} value={agent.id} disabled={mode === 'live' && agent.status === 'unavailable'}>
                      {agent.name} — {agent.status}
                      {agent.region ? ` · ${agent.region}` : ''}
                      {agent.source_ref ? ` · ${agent.source_ref}` : ''}
                    </option>
                  ))}
              </select>
            </label>
            <p className="cnet-helper">Live checks require a reachable registered agent (healthy preferred). Unavailable agents are disabled for live mode.</p>
            {agents.length === 0 && (
              <p className="cnet-notice cnet-notice--warning">
                No agents available. <Link href="/connectivity/agents">Connect agent</Link> or choose a supported static source later.
              </p>
            )}
            {mode === 'live' && agentId && agents.find((a) => String(a.id) === agentId)?.status === 'unavailable' && (
              <p className="cnet-notice cnet-notice--warning">
                Selected agent is unavailable. Connect or wait for a heartbeat before starting a live probe — disconnect yields Inconclusive, not Blocked.
              </p>
            )}
            <label>
              Destination catalogue
              <select
                value=""
                onChange={(e) => {
                  const item = endpoints.find((ep) => String(ep.id) === e.target.value);
                  if (!item) return;
                  setHost(item.hostname);
                  setPort(String(item.port));
                  setProtocol(item.protocol || protocol);
                }}
              >
                <option value="">Choose catalogue entry…</option>
                {endpoints.map((ep) => (
                  <option key={ep.id} value={ep.id}>
                    {ep.label} — {ep.hostname}:{ep.port}{ep.allowlisted ? ' (allowlisted)' : ''}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Destination hostname
              <input value={host} onChange={(e) => setHost(e.target.value)} placeholder="api.internal.example" />
            </label>
            <div className="cnet-form-row">
              <label>
                Port
                <input value={port} onChange={(e) => setPort(e.target.value)} inputMode="numeric" />
              </label>
              <label>
                Protocol
                <select value={protocol} onChange={(e) => setProtocol(e.target.value)}>
                  <option value="dns">DNS</option>
                  <option value="tcp">TCP</option>
                  <option value="tls">TLS</option>
                </select>
              </label>
            </div>
          </section>
        )}

        {step === 2 && (
          <section className="cnet-form">
            <h2>Method and limits</h2>
            <label>
              Evidence mode
              <select value={mode} onChange={(e) => setMode(e.target.value)}>
                <option value="live">Live probe (registered agent)</option>
                <option value="static">Static configuration analysis</option>
              </select>
            </label>
            <label>
              Provider adapter
              <select value={provider} onChange={(e) => setProvider(e.target.value)}>
                {capabilities.map((cap) => (
                  <option key={cap.provider} value={cap.provider} disabled={!cap.enabled && cap.provider !== 'agent'}>
                    {cap.display_name}{cap.enabled ? '' : ' (disabled)'}
                  </option>
                ))}
              </select>
            </label>
            {selectedCap && (
              <div className="cnet-notice cnet-notice--info">
                <p><strong>Path limits:</strong> {selectedCap.path_limits}</p>
                <p><strong>Cost:</strong> {selectedCap.cost_basis}</p>
                {!selectedCap.enabled && selectedCap.disabled_reason && <p>{selectedCap.disabled_reason}</p>}
              </div>
            )}
            <p className="cnet-helper">MVP limits: max 3 probes/run, 5s connect timeout, 60s overall agent job. No arbitrary port scanning.</p>
          </section>
        )}

        {step === 3 && preview && (
          <section className="cnet-form">
            <h2>Review</h2>
            <dl className="cnet-review">
              <div><dt>Source</dt><dd>{preview.source_label || '—'}</dd></div>
              <div><dt>Resolved target</dt><dd className="cnet-mono">{preview.resolved_target}:{preview.destination_port}</dd></div>
              <div><dt>Protocol / mode</dt><dd>{preview.protocol.toUpperCase()} · {preview.mode}</dd></div>
              <div><dt>Provider</dt><dd>{preview.provider}</dd></div>
              <div><dt>Probe count</dt><dd>{preview.probe_count}</dd></div>
              <div><dt>Timeouts</dt><dd>{preview.connect_timeout_sec}s connect · {preview.overall_timeout_sec}s overall</dd></div>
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
            <button type="button" className="btn btn-primary" onClick={goNext}>Continue</button>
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
