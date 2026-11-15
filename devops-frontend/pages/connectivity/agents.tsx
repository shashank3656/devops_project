import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import { ConnectivityAgent, canManageConnectivity } from '../../lib/connectivity';

const TOKEN_KEY = 'devops_token';

export default function ConnectivityAgentsPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [agents, setAgents] = useState<ConnectivityAgent[]>([]);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [canManage, setCanManage] = useState(false);
  const [name, setName] = useState('');
  const [environment, setEnvironment] = useState('');
  const [region, setRegion] = useState('');
  const [sourceRef, setSourceRef] = useState('');
  const [busy, setBusy] = useState(false);
  const [issuedToken, setIssuedToken] = useState('');
  const [installDoc, setInstallDoc] = useState('');
  const [allowHost, setAllowHost] = useState('');
  const [allowBusy, setAllowBusy] = useState(false);

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const scopeEnvironment = scope.environment || (typeof router.query.environment === 'string' ? router.query.environment : '');

  useEffect(() => {
    setCanManage(canManageConnectivity());
    if (scopeEnvironment) setEnvironment(scopeEnvironment);
  }, [scopeEnvironment]);

  const load = useCallback(async () => {
    if (!apiUrl || !projectId) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError('');
    try {
      const params = new URLSearchParams({ project_id: String(projectId) });
      if (scopeEnvironment) params.set('environment', scopeEnvironment);
      const response = await fetch(`${apiUrl}/api/connectivity/agents?${params}`, {
        headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}` },
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Agents could not be loaded.');
      setAgents(Array.isArray(data.agents) ? data.agents : []);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Agents could not be loaded.');
    } finally {
      setLoading(false);
    }
  }, [apiUrl, projectId, scopeEnvironment]);

  useEffect(() => {
    load();
  }, [load]);

  const register = async () => {
    if (!apiUrl || !projectId || !name.trim() || !environment) return;
    setBusy(true);
    setError('');
    setIssuedToken('');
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
          source_ref: sourceRef.trim(),
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Agent registration failed.');
      setIssuedToken(data.agent_token || '');
      setName('');
      setSourceRef('');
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
    if (!apiUrl || !projectId || !allowHost.trim() || !environment) return;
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
          port: 443,
          protocol: 'tls',
          allowlisted: true,
          label: allowHost.trim(),
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Allowlist failed.');
      setAllowHost('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Allowlist failed.');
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
            <p className="cnet-eyebrow"><Link href="/connectivity">Connectivity</Link></p>
            <h1>Probe agents</h1>
            <p className="cnet-subtitle">Outbound agents fetch expiring signed jobs over TLS 443. No inbound listener.</p>
          </div>
          <Link className="btn btn-secondary" href="/connectivity">Back</Link>
        </header>

        {error && <div className="cnet-notice cnet-notice--critical" role="alert">{error}</div>}

        {canManage && (
          <section className="cnet-form">
            <h2>Register agent</h2>
            <div className="cnet-form-row">
              <label>
                Name
                <input value={name} onChange={(e) => setName(e.target.value)} placeholder="payments-egress-agent" />
              </label>
              <label>
                Environment
                <input value={environment} onChange={(e) => setEnvironment(e.target.value)} placeholder="dev" />
              </label>
              <label>
                Region
                <input value={region} onChange={(e) => setRegion(e.target.value)} placeholder="ap-south-1" />
              </label>
            </div>
            <label>
              Source account / cluster / namespace
              <input
                value={sourceRef}
                onChange={(e) => setSourceRef(e.target.value)}
                placeholder="account/123456789012 · cluster/payments-dev · ns/checkout"
              />
            </label>
            <p className="cnet-helper">NET1: record the actual execution point identity. This is shown in the diagnostic wizard and reports.</p>
            <button type="button" className="btn btn-primary" disabled={busy || !projectId} onClick={register}>
              {busy ? 'Registering…' : 'Register agent'}
            </button>
            {issuedToken && (
              <div className="cnet-notice cnet-notice--warning">
                <p><strong>Agent token (shown once):</strong></p>
                <p className="cnet-mono cnet-wrap">{issuedToken}</p>
                <p className="cnet-muted">Store as CONNECTIVITY_AGENT_TOKEN. It is not shown again.</p>
              </div>
            )}
            {installDoc && (
              <pre className="cnet-install">{installDoc}</pre>
            )}
          </section>
        )}

        {canManage && (
          <section className="cnet-form">
            <h2>Allowlist destination</h2>
            <p className="cnet-muted">External targets are disabled by default until allowlisted. Private destinations also require explicit policy.</p>
            <div className="cnet-form-row">
              <label>
                Hostname
                <input value={allowHost} onChange={(e) => setAllowHost(e.target.value)} placeholder="api.internal.example" />
              </label>
              <button type="button" className="btn btn-secondary" disabled={allowBusy} onClick={allowlistHost}>
                {allowBusy ? 'Saving…' : 'Allowlist'}
              </button>
            </div>
          </section>
        )}

        <section className="cnet-section">
          <h2>Registered agents</h2>
          {loading ? (
            <p className="cnet-muted">Loading</p>
          ) : agents.length === 0 ? (
            <div className="cnet-empty">
              <h3>No agents connected</h3>
              <p>Connect an agent or choose a supported static source for configuration analysis.</p>
            </div>
          ) : (
            <div className="cnet-table-wrap">
              <table className="cnet-table">
                <thead>
                  <tr>
                    <th>Name</th>
                    <th>Environment</th>
                    <th>Status</th>
                    <th>Last seen</th>
                    <th>Token</th>
                  </tr>
                </thead>
                <tbody>
                  {agents.map((agent) => (
                    <tr key={agent.id}>
                      <td>{agent.name}</td>
                      <td>{agent.environment}</td>
                      <td><span className={`cnet-badge cnet-badge--${agent.status === 'healthy' ? 'success' : agent.status === 'stale' ? 'warning' : 'neutral'}`}>{agent.status}</span></td>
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
