import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { FormEvent, useEffect, useMemo, useState } from 'react';
import DevOpsLayout from '../../components/DevOpsLayout';
import { useApiUrl } from '../../context/ApiUrlContext';
import { useWorkspaceScope } from '@infragate/ui';
import { canManageK8sFailures } from '../../lib/k8sFailures';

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

export default function ConnectK8sFailureCollectorPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const { scope } = useWorkspaceScope();
  const [canManage, setCanManage] = useState(false);
  const [clusterUid, setClusterUid] = useState('');
  const [clusterName, setClusterName] = useState('');
  const [namespaces, setNamespaces] = useState('');
  const [ownerTeam, setOwnerTeam] = useState('');
  const [retainDays, setRetainDays] = useState(30);
  const [captureLogs, setCaptureLogs] = useState(false);
  const [manifest, setManifest] = useState<Manifest | null>(null);
  const [testResult, setTestResult] = useState('');
  const [error, setError] = useState('');
  const [fieldErrors, setFieldErrors] = useState<string[]>([]);
  const [busy, setBusy] = useState('');
  const [issuedToken, setIssuedToken] = useState('');

  const projectId = scope.projectId || (typeof router.query.project_id === 'string' ? router.query.project_id : '');
  const environment = scope.environment || (typeof router.query.environment === 'string' ? router.query.environment : '');

  useEffect(() => {
    setCanManage(canManageK8sFailures());
  }, []);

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

  const namespaceList = useMemo(
    () => namespaces.split(/[,\n]/).map((item) => item.trim()).filter(Boolean),
    [namespaces],
  );

  function validate(): string[] {
    const issues: string[] = [];
    if (!projectId) issues.push('Select a workspace project before connecting a cluster.');
    if (!clusterUid.trim()) issues.push('Cluster UID is required.');
    if (!clusterName.trim()) issues.push('Cluster name is required.');
    if (!ownerTeam.trim()) issues.push('Owner team is required.');
    if (!namespaceList.length) issues.push('At least one namespace scope is required.');
    if (retainDays < 1 || retainDays > 90) issues.push('Retention must be between 1 and 90 days.');
    return issues;
  }

  async function testConnection() {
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
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          cluster_uid: clusterUid.trim(),
          cluster_name: clusterName.trim(),
          namespaces: namespaceList,
          owner_team: ownerTeam.trim(),
          capture_logs: captureLogs,
          retain_days: retainDays,
          test_only: true,
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Connection test failed.');
      setManifest(data.manifest || manifest);
      setTestResult(data.note || 'Connection test validates collection capability, not workload health.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Connection test failed.');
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
      const response = await fetch(`${apiUrl}/api/devops/k8s-failures/collectors`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY) || ''}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          project_id: Number(projectId),
          environment,
          cluster_uid: clusterUid.trim(),
          cluster_name: clusterName.trim(),
          namespaces: namespaceList,
          owner_team: ownerTeam.trim(),
          capture_logs: captureLogs,
          retain_days: retainDays,
        }),
      });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error || 'Collector could not be saved.');
      if (data.collector_token) {
        setIssuedToken(String(data.collector_token));
        setTestResult(data.note || 'Collector saved. Copy the token now; it is shown once.');
        return;
      }
      await router.push('/k8s-failures');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Collector could not be saved.');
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
            <p>Register an authorised cluster and collection policy. Do not paste kubeconfig in the browser.</p>
          </div>
          <Link className="btn btn-secondary" href="/k8s-failures">Cancel</Link>
        </header>

        {error ? <div className="kfr-banner kfr-banner--critical" role="alert">{error}</div> : null}
        {fieldErrors.length ? (
          <div className="kfr-banner kfr-banner--critical" role="alert" tabIndex={-1}>
            <strong>Fix the following:</strong>
            <ul>{fieldErrors.map((item) => <li key={item}>{item}</li>)}</ul>
          </div>
        ) : null}
        {testResult ? <div className="kfr-banner kfr-banner--info" role="status">{testResult}</div> : null}
        {issuedToken ? (
          <div className="kfr-banner kfr-banner--info" role="status">
            <p>Collector token (shown once):</p>
            <pre className="kfr-pre">{issuedToken}</pre>
            <div className="kfr-form__actions">
              <Link className="btn btn-primary" href="/k8s-failures">Continue to failures</Link>
            </div>
          </div>
        ) : null}

        <form className="kfr-form" onSubmit={onSubmit}>
          <label>
            Cluster UID
            <input value={clusterUid} onChange={(event) => setClusterUid(event.target.value)} required />
          </label>
          <label>
            Cluster name
            <input value={clusterName} onChange={(event) => setClusterName(event.target.value)} required />
          </label>
          <label>
            Namespace scope
            <textarea
              value={namespaces}
              onChange={(event) => setNamespaces(event.target.value)}
              placeholder="payments, checkout"
              rows={3}
              required
            />
            <small>Comma or newline separated. Service mapping follows these namespaces.</small>
          </label>
          <label>
            Owner team
            <input value={ownerTeam} onChange={(event) => setOwnerTeam(event.target.value)} required />
          </label>
          <label>
            Retention days
            <input
              type="number"
              min={1}
              max={90}
              value={retainDays}
              onChange={(event) => setRetainDays(Number(event.target.value) || 30)}
              required
            />
          </label>
          <label className="kfr-check">
            <input type="checkbox" checked={captureLogs} onChange={(event) => setCaptureLogs(event.target.checked)} />
            <span>Enable optional bounded previous-container log capture (separate pods/log permission)</span>
          </label>

          <section className="kfr-panel">
            <h2>Permission manifest</h2>
            <p>Test connection validates collection capability, not workload health.</p>
            {manifest ? (
              <dl className="kfr-dl">
                <div><dt>Verbs</dt><dd>{(manifest.verbs || []).join(', ')}</dd></div>
                <div><dt>Resources</dt><dd>{(manifest.resources || []).join(', ')}</dd></div>
                <div><dt>Optional</dt><dd>{(manifest.optional_resources || []).join(', ') || 'None'}</dd></div>
                <div><dt>Denied by default</dt><dd>{(manifest.denied_by_default || []).join(', ')}</dd></div>
                <div><dt>Outbound</dt><dd>TLS {manifest.ingestion_port || 443} only</dd></div>
                <div><dt>Log cap</dt><dd>{manifest.log_cap_kib || 256} KiB · timeout {manifest.log_timeout_seconds || 5}s · redacted at source</dd></div>
              </dl>
            ) : (
              <p>Loading manifest…</p>
            )}
          </section>

          <div className="kfr-form__actions">
            <button type="button" className="btn btn-secondary" onClick={() => void testConnection()} disabled={busy === 'test'}>
              Test connection
            </button>
            <button type="submit" className="btn btn-primary" disabled={busy === 'save'}>
              Save collector policy
            </button>
          </div>
        </form>
      </div>
    </DevOpsLayout>
  );
}
