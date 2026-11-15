export type K8sFailureNamespaceMapping = {
  namespace: string;
  service_id?: number | null;
  service_name?: string;
  environment?: string;
  mapped?: boolean;
  suggested?: boolean;
};

export type K8sFailureCollector = {
  id: number;
  project_id: number;
  environment?: string;
  cluster_uid: string;
  cluster_name: string;
  connection_id?: number | null;
  namespaces: string[];
  namespace_mappings?: K8sFailureNamespaceMapping[];
  owner_team_id?: number | null;
  owner_team: string;
  policy_version?: string;
  capture_logs?: boolean;
  retain_days?: number;
  heartbeat_at?: string | null;
  coverage_state: string;
  lifecycle_status?: string;
  connection_tested?: boolean;
  last_error?: string;
  attention?: boolean;
  permission_note?: string;
  token_hint?: string;
  checkpoint_rv?: string;
  spool_drops?: number;
  last_retention_at?: string | null;
  retention_health?: string;
};

export type K8sFailureEvidence = {
  id: number;
  failure_id: number;
  kind: string;
  object_ref?: string;
  checksum?: string;
  redaction_version?: string;
  availability: string;
  availability_reason?: string;
  snippet?: string;
};

export type K8sFailureCorrelation = {
  id: number;
  failure_id: number;
  source_kind: string;
  source_ref: string;
  title?: string;
  time_delta_seconds?: number;
  confidence_basis?: string;
  occurred_at?: string;
};

export type K8sFailureTimelineItem = {
  kind: string;
  label: string;
  occurred_at: string;
  tone: string;
  detail?: string;
};

export type K8sFailureActivity = {
  id: number;
  failure_id: number;
  actor_user_id?: number | null;
  action: string;
  summary: string;
  created_at: string;
};

export type K8sFailureRecord = {
  id: number;
  project_id: number;
  environment?: string;
  collector_id?: number | null;
  cluster_uid: string;
  cluster_name?: string;
  namespace: string;
  pod_uid: string;
  pod_name?: string;
  container_name: string;
  execution_key: string;
  workload: string;
  owner_ref?: string;
  exit_reason: string;
  exit_code?: number | null;
  signal?: number | null;
  restart_count?: number;
  failure_kind: string;
  completeness: string;
  investigation_status: string;
  resources_json?: string;
  status_json?: string;
  occurred_at: string;
  ingested_at?: string;
  started_at?: string;
  finished_at?: string;
  clock_skew?: boolean;
  revision?: string;
  image_digest?: string;
  linked_incident_id?: number | null;
  linked_incident_number?: string;
  evidence?: K8sFailureEvidence[];
  correlations?: K8sFailureCorrelation[];
  timeline?: K8sFailureTimelineItem[];
  activity?: K8sFailureActivity[];
  what_we_know?: string[];
  what_is_unavailable?: string[];
  evidence_summary?: {
    headline: string;
    bullets: string[];
    source_links: { kind: string; label: string; url?: string; available: boolean; reason?: string }[];
    limitations: string[];
    generated_at: string;
    note: string;
  };
};

export type K8sFailureSummary = {
  failures_in_period: number;
  affected_workloads: number;
  partial_captures: number;
  collectors_needing_attention: number;
};

export function canManageK8sFailures(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    // DevOps portal persists the session as devops_user (not "user").
    const raw = localStorage.getItem('devops_user') || localStorage.getItem('user');
    const user = raw
      ? (JSON.parse(raw) as {
          role?: string;
          user_type?: string;
          devops_profile?: { is_manager?: boolean } | null;
          grants?: { manager?: boolean; operations?: boolean } | null;
        })
      : null;
    if (!user) return false;
    if (String(user.role || '').toLowerCase() === 'admin') return true;
    if (user.user_type === 'devops_user') return true; // managers and regular operators
    if (Boolean(user.devops_profile?.is_manager)) return true;
    if (Boolean(user.grants?.manager) || Boolean(user.grants?.operations)) return true;
    return false;
  } catch {
    return false;
  }
}

/** Concrete environment required for collector registration (not "All environments"). */
export function isConcreteEnvironment(value?: string | null): boolean {
  const env = String(value || '').trim().toLowerCase();
  return Boolean(env) && env !== 'all' && env !== '*' && env !== 'all environments';
}

export function isProductionEnvironment(value?: string | null): boolean {
  const env = String(value || '').trim().toLowerCase();
  if (!env) return false;
  return env === 'prod' || env === 'production' || env.startsWith('prod-') || env.startsWith('production-') || env.startsWith('prod_');
}

/** Acceptance fixtures stay off production landing pages and production scopes. */
export function canSeedK8sFailureFixtures(environment?: string | null): boolean {
  if (!isConcreteEnvironment(environment)) return false;
  return !isProductionEnvironment(environment);
}

export function clusterUidFromConnection(connection: {
  id: number;
  project_id: number;
  environment?: string;
  cluster_name?: string;
}): string {
  return `conn:${connection.id}`;
}

export function ago(value?: string | null): string {
  if (!value) return 'Unknown';
  const when = new Date(value);
  if (Number.isNaN(when.getTime())) return 'Unknown';
  const seconds = Math.round((Date.now() - when.getTime()) / 1000);
  if (seconds < 60) return 'Just now';
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
  return `${Math.floor(seconds / 86400)}d ago`;
}

export function exactTimestamp(value?: string | null): string {
  if (!value) return 'Unknown';
  const when = new Date(value);
  if (Number.isNaN(when.getTime())) return value;
  return when.toLocaleString();
}

export function failureKindLabel(kind?: string): string {
  switch ((kind || '').toLowerCase()) {
    case 'container_restart':
      return 'Container restart';
    case 'pod_replacement':
      return 'Pod replacement';
    case 'eviction':
      return 'Eviction';
    case 'node_unavailable':
      return 'Node unavailability';
    case 'rollout':
      return 'Rollout';
    default:
      return kind || 'Unknown';
  }
}

export function completenessLabel(value?: string): string {
  switch ((value || '').toLowerCase()) {
    case 'complete':
      return 'Capture complete';
    case 'partial':
      return 'Partial capture';
    case 'enriching':
      return 'Enriching';
    case 'observed':
      return 'Observed';
    default:
      return value || 'Unknown';
  }
}

export function completenessTone(value?: string): string {
  switch ((value || '').toLowerCase()) {
    case 'complete':
      return 'ok';
    case 'partial':
    case 'observed':
      return 'warn';
    case 'enriching':
      return 'info';
    default:
      return 'neutral';
  }
}

export function coverageLabel(value?: string): string {
  switch ((value || '').toLowerCase()) {
    case 'current':
    case 'connected':
      return 'Connected';
    case 'gap':
    case 'failed':
      return 'Failed';
    case 'stale':
      return 'Stale';
    case 'not_connected':
    case 'awaiting_collector':
      return 'Awaiting collector';
    case 'policy_saved':
      return 'Policy saved';
    default:
      return 'Unknown';
  }
}

export function lifecycleLabel(value?: string, coverage?: string): string {
  const key = String(value || coverage || '').toLowerCase();
  switch (key) {
    case 'policy_saved':
      return 'Policy saved';
    case 'awaiting_collector':
    case 'not_connected':
      return 'Awaiting collector';
    case 'connected':
    case 'current':
      return 'Connected';
    case 'stale':
      return 'Stale';
    case 'failed':
    case 'gap':
      return 'Failed';
    default:
      return coverageLabel(coverage || value);
  }
}

export function coverageTone(value?: string, attention?: boolean): string {
  if (attention) return 'warn';
  switch ((value || '').toLowerCase()) {
    case 'current':
      return 'ok';
    case 'gap':
    case 'stale':
    case 'not_connected':
      return 'warn';
    default:
      return 'neutral';
  }
}

export function reasonTone(reason?: string): string {
  const key = (reason || '').toLowerCase();
  if (key.includes('oom') || key.includes('error') || key.includes('crash') || key.includes('kill')) return 'critical';
  return 'neutral';
}

export function investigationLabel(value?: string): string {
  switch ((value || '').toLowerCase()) {
    case 'open':
      return 'Open';
    case 'reviewed':
      return 'Reviewed';
    case 'linked':
      return 'Linked';
    case 'closed':
      return 'Closed';
    default:
      return value || 'Open';
  }
}

export function workloadLabel(item: K8sFailureRecord): string {
  return `${item.workload}/${item.container_name}`;
}
