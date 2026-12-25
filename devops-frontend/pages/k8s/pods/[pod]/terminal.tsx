import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useEffect, useState } from 'react';
import { CopyButton, EmptyState } from '@infragate/ui';
import DevOpsLayout from '../../../../components/DevOpsLayout';
import K8sWorkspaceShell from '../../../../components/K8sWorkspaceShell';
import { useApiUrl } from '../../../../context/ApiUrlContext';
import { buildK8sHref, fetchK8sPodExecProfile, K8sPodExecProfileData, readQueryString } from '../../../../lib/k8sWorkspace';

export default function DevOpsK8sPodTerminalPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [detail, setDetail] = useState<K8sPodExecProfileData | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [container, setContainer] = useState('');
  const [shell, setShell] = useState('');

  const projectId = readQueryString(router.query.project_id);
  const clusterName = readQueryString(router.query.cluster_name);
  const namespace = readQueryString(router.query.namespace);
  const environment = readQueryString(router.query.environment);
  const podName = readQueryString(router.query.pod_name) || readQueryString(router.query.pod);

  useEffect(() => {
    if (!router.isReady || !podName) return;
    let active = true;
    setLoading(true);
    setError('');
    fetchK8sPodExecProfile(apiUrl, {
      project_id: projectId || undefined,
      cluster_name: clusterName || undefined,
      namespace: namespace || undefined,
      environment: environment || undefined,
      pod_name: podName,
    })
      .then((data) => {
        if (!active) return;
        setDetail(data);
        setContainer(data.available_containers[0] || '');
        setShell(data.default_shell || data.allowed_shells[0] || 'sh');
      })
      .catch((err) => {
        if (!active) return;
        setDetail(null);
        setError(err instanceof Error ? err.message : 'This pod could not be loaded');
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [apiUrl, clusterName, environment, namespace, podName, projectId, router.isReady]);

  const pod = detail?.pod;
  const scope = {
    project_id: projectId || undefined,
    cluster_name: clusterName || pod?.cluster_name || undefined,
    namespace: namespace || pod?.namespace || undefined,
    environment: environment || undefined,
    pod_name: podName,
  };
  const command = pod
    ? `kubectl exec -it ${pod.name} -n ${pod.namespace}${container ? ` -c ${container}` : ''} -- ${shell || 'sh'}`
    : '';

  return (
    <>
      <Head>
        <title>Terminal command - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <K8sWorkspaceShell
          title="Terminal command"
          subtitle="OpsTrellis reads this cluster and does not open a shell in it. Copy the command and run it yourself."
          queryState={{ project_id: projectId, cluster_name: clusterName, namespace, environment }}
          actions={
            <Link className="btn btn-secondary" href={buildK8sHref(`/k8s/pods/${encodeURIComponent(podName)}`, scope)}>
              Back to pod
            </Link>
          }
        >
          {error ? (
            <div className="alert alert-error" role="alert">
              {error}
            </div>
          ) : null}
          <section className="portal-surface">
            <div className="portal-surface__header">
              <div>
                <span className="portal-surface__eyebrow">{pod?.namespace || namespace || 'Pod'}</span>
                <h2 className="portal-surface__title">{pod?.name || podName || 'Pod'}</h2>
              </div>
            </div>
            {pod ? (
              <>
                <div className="k8s-filterbar k8s-filterbar--resources">
                  {detail.available_containers.length > 0 ? (
                    <label className="k8s-filterbar__field">
                      <span className="k8s-filterbar__label">Container</span>
                      <select className="input k8s-filterbar__input" value={container} onChange={(event) => setContainer(event.target.value)}>
                        {detail.available_containers.map((item) => (
                          <option key={item} value={item}>
                            {item}
                          </option>
                        ))}
                      </select>
                    </label>
                  ) : null}
                  {detail.allowed_shells.length > 0 ? (
                    <label className="k8s-filterbar__field">
                      <span className="k8s-filterbar__label">Shell</span>
                      <select className="input k8s-filterbar__input" value={shell} onChange={(event) => setShell(event.target.value)}>
                        {detail.allowed_shells.map((item) => (
                          <option key={item} value={item}>
                            {item}
                          </option>
                        ))}
                      </select>
                    </label>
                  ) : null}
                </div>
                <div className="k8s-command-block">
                  <code>{command}</code>
                  <CopyButton value={command} label="command" />
                </div>
                <div className="k8s-action-buttons">
                  <Link className="btn btn-secondary btn-sm" href={buildK8sHref('/k8s/logs', scope)}>
                    Open logs
                  </Link>
                </div>
              </>
            ) : loading ? (
              <p role="status">Loading this pod…</p>
            ) : (
              <EmptyState title="Pod not found" body="It may have been replaced. Go back to the pod list and choose another." />
            )}
          </section>
        </K8sWorkspaceShell>
      </DevOpsLayout>
    </>
  );
}
