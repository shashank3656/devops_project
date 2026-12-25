import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useEffect, useMemo, useState } from 'react';
import { CopyButton, DataTable, EmptyState, type DataTableColumn } from '@infragate/ui';
import DevOpsLayout from '../../components/DevOpsLayout';
import K8sFilterBar from '../../components/K8sFilterBar';
import K8sWorkspaceShell from '../../components/K8sWorkspaceShell';
import { useApiUrl } from '../../context/ApiUrlContext';
import {
  buildK8sHref,
  fetchK8sWorkloads,
  K8sWorkloadsData,
  readQueryString,
  workloadCommands,
} from '../../lib/k8sWorkspace';

type WorkloadRow = K8sWorkloadsData['items'][number];

function workloadRowKey(item: WorkloadRow) {
  return `${item.cluster_name}-${item.namespace}-${item.name}`;
}

function workloadTone(status: string) {
  const normalized = status.trim().toLowerCase();
  if (normalized === 'healthy') return 'low';
  if (normalized === 'failed' || normalized === 'critical' || normalized === 'unavailable') return 'danger';
  return 'medium';
}

export default function DevOpsK8sWorkloadsPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [overview, setOverview] = useState<K8sWorkloadsData | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [refreshKey, setRefreshKey] = useState(0);
  const [projectId, setProjectId] = useState('');
  const [clusterName, setClusterName] = useState('');
  const [namespace, setNamespace] = useState('');
  const [environment, setEnvironment] = useState('');
  const [search, setSearch] = useState('');
  const [commandKey, setCommandKey] = useState('');

  useEffect(() => {
    if (!router.isReady) return;
    setProjectId(readQueryString(router.query.project_id));
    setClusterName(readQueryString(router.query.cluster_name));
    setNamespace(readQueryString(router.query.namespace));
    setEnvironment(readQueryString(router.query.environment));
  }, [
    router.isReady,
    router.query.cluster_name,
    router.query.environment,
    router.query.namespace,
    router.query.project_id,
  ]);

  useEffect(() => {
    if (!router.isReady) return;
    let active = true;
    setLoading(true);
    setError('');

    fetchK8sWorkloads(apiUrl, {
      project_id: projectId || undefined,
      cluster_name: clusterName || undefined,
      namespace: namespace || undefined,
      environment: environment || undefined,
    })
      .then((data) => {
        if (!active) return;
        setOverview(data);
      })
      .catch((err) => {
        if (!active) return;
        setOverview(null);
        setError(err instanceof Error ? err.message : 'Failed to load workloads');
      })
      .finally(() => {
        if (active) setLoading(false);
      });

    return () => {
      active = false;
    };
  }, [apiUrl, clusterName, environment, namespace, projectId, refreshKey, router.isReady]);

  const visibleRows = useMemo(() => {
    const query = search.trim().toLowerCase();
    const rows = overview?.items || [];
    if (!query) return rows;
    return rows.filter((item) =>
      [item.name, item.namespace, item.cluster_name, item.image, item.status].join(' ').toLowerCase().includes(query),
    );
  }, [overview?.items, search]);

  const summary = useMemo(
    () => ({
      workloads: visibleRows.length,
      healthy: visibleRows.filter((item) => item.status.toLowerCase() === 'healthy').length,
      unknown: visibleRows.filter((item) => {
        const status = item.status.toLowerCase();
        return status === '' || status === 'unknown';
      }).length,
      degraded: visibleRows.filter((item) => {
        const status = item.status.toLowerCase();
        return status !== 'healthy' && status !== '' && status !== 'unknown';
      }).length,
      namespaces: new Set(visibleRows.map((item) => item.namespace)).size,
    }),
    [visibleRows],
  );

  const buildScopedHref = (path: string, item: K8sWorkloadsData['items'][number]) =>
    buildK8sHref(path, {
      project_id: projectId || String(projectIdByRowKey.get(`${item.cluster_name}-${item.namespace}-${item.name}`) || ''),
      cluster_name: item.cluster_name,
      namespace: item.namespace,
      environment: environment || undefined,
    });

  const projectIdByRowKey = useMemo(() => {
    const mapping = new Map<string, number>();
    const selectedProjectId = overview?.selected_project_id || 0;
    for (const item of overview?.items || []) {
      const rowKey = `${item.cluster_name}-${item.namespace}-${item.name}`;
      if (selectedProjectId > 0) {
        mapping.set(rowKey, selectedProjectId);
        continue;
      }
      const matchedConnection = (overview?.connections || []).find(
        (connection) =>
          connection.cluster_name === item.cluster_name &&
          (!environment || connection.environment === environment) &&
          (!namespace || connection.namespace === item.namespace || connection.namespace === ''),
      );
      if (matchedConnection?.project_id) {
        mapping.set(rowKey, matchedConnection.project_id);
      }
    }
    return mapping;
  }, [environment, namespace, overview]);

  const rolloutHref = (item: WorkloadRow) =>
    buildK8sHref(`/k8s/workloads/${encodeURIComponent(item.name)}/rollout`, {
      project_id: projectId || String(projectIdByRowKey.get(workloadRowKey(item)) || ''),
      cluster_name: item.cluster_name,
      namespace: item.namespace,
      environment: environment || undefined,
      workload_name: item.name,
    });

  const commandTarget = visibleRows.find((item) => workloadRowKey(item) === commandKey) || null;

  const columns: DataTableColumn<WorkloadRow>[] = [
    {
      id: 'workload',
      header: 'Workload',
      cell: (item) => (
        <Link className="ig-cell-stack ig-cell-link" href={rolloutHref(item)}>
          <span className="ig-cell-title">{item.name}</span>
          <span className="ig-cell-meta">{item.image || 'No image detail'} · Open rollout view</span>
        </Link>
      ),
    },
    { id: 'namespace', header: 'Namespace', cell: (item) => item.namespace },
    { id: 'cpu_util', header: 'CPU util.', align: 'right', className: 'ig-cell-num', cell: (item) => `${item.cpu_utilization_pct}%` },
    { id: 'cpu_hours', header: 'CPU hours', align: 'right', className: 'ig-cell-num', cell: (item) => item.cpu_hours },
    { id: 'memory_gb', header: 'Memory (GB)', align: 'right', className: 'ig-cell-num', cell: (item) => item.memory_utilization_gb },
    { id: 'memory_hours', header: 'Memory hours', align: 'right', className: 'ig-cell-num', cell: (item) => item.memory_hours },
    {
      id: 'ready',
      header: 'Ready',
      align: 'right',
      className: 'ig-cell-num',
      cell: (item) => `${item.ready_replicas}/${item.updated_replicas}`,
    },
    { id: 'cluster', header: 'Cluster', cell: (item) => item.cluster_name },
    {
      id: 'status',
      header: 'Status',
      cell: (item) => <span className={`ig-chip ig-chip--${workloadTone(item.status)}`}>{item.status}</span>,
    },
  ];

  columns.push({
      id: 'actions',
      header: 'Actions',
      className: 'k8s-action-cell',
      cell: (item) => (
        <div className="k8s-action-buttons">
          <Link className="btn btn-secondary btn-sm" href={buildScopedHref(`/k8s/workloads/${encodeURIComponent(item.name)}/rollout`, item)}>
            Rollout
          </Link>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => setCommandKey(workloadRowKey(item))}>
            Commands
          </button>
        </div>
      ),
    });

  return (
    <>
      <Head>
        <title>Workloads - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <K8sWorkspaceShell
          title="Workloads"
          subtitle="Review workloads the way teams usually do inside a cluster console: pick the cluster, narrow the namespace, then inspect workload status."
          queryState={{ project_id: projectId, cluster_name: clusterName, namespace, environment }}
          actions={
            <button type="button" className="btn btn-secondary" onClick={() => setRefreshKey((value) => value + 1)}>
              {loading ? 'Refreshing…' : 'Refresh'}
            </button>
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
                <span className="portal-surface__eyebrow">Cluster view</span>
                <h2 className="portal-surface__title">Deployment workloads</h2>
                <p className="portal-surface__subtitle">
                  Start from a cluster and namespace, then inspect deployment readiness without leaving the cluster workspace.
                </p>
              </div>
            </div>

            <div className="k8s-summary-strip">
              <div className="k8s-summary-card">
                <span className="k8s-summary-card__label">Visible workloads</span>
                <strong className="k8s-summary-card__value">{summary.workloads}</strong>
              </div>
              <div className="k8s-summary-card">
                <span className="k8s-summary-card__label">Healthy</span>
                <strong className="k8s-summary-card__value">{summary.healthy}</strong>
              </div>
              <div className="k8s-summary-card">
                <span className="k8s-summary-card__label">Unknown</span>
                <strong className="k8s-summary-card__value">{summary.unknown}</strong>
              </div>
              <div className="k8s-summary-card">
                <span className="k8s-summary-card__label">Needs attention</span>
                <strong className="k8s-summary-card__value">{summary.degraded}</strong>
              </div>
              <div className="k8s-summary-card">
                <span className="k8s-summary-card__label">Namespaces</span>
                <strong className="k8s-summary-card__value">{summary.namespaces}</strong>
              </div>
            </div>

            <K8sFilterBar
              noun="workload"
              placeholder="Search workload, image, or status"
              count={visibleRows.length}
              loading={loading}
              search={search}
              setSearch={setSearch}
              clusterName={clusterName}
              setClusterName={setClusterName}
              namespace={namespace}
              setNamespace={setNamespace}
              environment={environment}
              setEnvironment={setEnvironment}
              source={overview}
              clusterClearsNamespace
            />

            {commandTarget ? (
              <div className="ig-legacy-inline-action" role="region" aria-label={`Commands for ${commandTarget.name}`}>
                <div className="k8s-inline-action__copy">
                  <strong>Commands for {commandTarget.name}</strong>
                  <p>OpsTrellis reads this cluster and does not change it. Copy a command and run it yourself.</p>
                </div>
                {workloadCommands(commandTarget).map((item) => (
                  <div key={item.label} className="k8s-command-block">
                    <code>{item.command}</code>
                    <CopyButton value={item.command} label={`the ${item.label.toLowerCase()} command`} />
                  </div>
                ))}
                <div className="k8s-action-buttons">
                  <button type="button" className="btn btn-secondary btn-sm" onClick={() => setCommandKey('')}>
                    Close
                  </button>
                </div>
              </div>
            ) : null}

            <div className="ig-legacy-table">
              <DataTable<WorkloadRow>
                label="Deployment workloads"
                columns={columns}
                rows={visibleRows}
                rowKey={workloadRowKey}
                loading={loading}
                rowClassName={(item) => (workloadRowKey(item) === commandKey ? 'is-active' : undefined)}
                onRowOpen={(item) => void router.push(rolloutHref(item))}
                empty={<EmptyState title="No workloads found" body="No workloads match the current filters." />}
              />
            </div>
          </section>
        </K8sWorkspaceShell>
      </DevOpsLayout>
    </>
  );
}
