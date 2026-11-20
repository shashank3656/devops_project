export type ConnectivityAgent = {
  id: number;
  project_id: number;
  environment: string;
  name: string;
  source_kind: string;
  source_ref: string;
  region: string;
  owner_team_id?: number;
  owner_team: string;
  status: string;
  last_seen_at?: string;
  last_error: string;
  capabilities?: string[];
  token_hint?: string;
  is_fixture?: boolean;
};

export type ConnectivityPhase = {
  id?: number;
  run_id?: number;
  phase: string;
  mode: string;
  state: string;
  latency_ms?: number;
  detail: string;
  evidence?: string;
  error_category?: string;
  occurred_at: string;
};

export type ConnectivityRun = {
  id: number;
  project_id: number;
  environment: string;
  preview_id: number;
  plan_hash: string;
  source_agent_id: number;
  source_label: string;
  destination_host: string;
  destination_port: number;
  protocol: string;
  mode: string;
  provider: string;
  status: string;
  verdict: string;
  headline: string;
  explanation: string;
  limitations?: string[];
  provider_operation_id?: string;
  cancel_requested?: boolean;
  linked_incident_id?: number;
  // cancel_requested + status=running → "Cancel requested"; status=cancelled → "Cancelled"
  linked_incident_number?: string;
  phases?: ConnectivityPhase[];
  config_snapshots?: Array<{
    id?: number;
    provider: string;
    operation_id: string;
    summary: string;
    freshness_at: string;
    stale: boolean;
  }>;
  activity?: Array<{
    id?: number;
    action: string;
    summary: string;
    created_at: string;
  }>;
  created_at: string;
  updated_at?: string;
  started_at?: string;
  finished_at?: string;
};

export type ConnectivityPreview = {
  id: number;
  project_id: number;
  environment: string;
  source_agent_id: number;
  source_label: string;
  destination_host: string;
  destination_port: number;
  protocol: string;
  mode: string;
  provider: string;
  resolved_target: string;
  plan_hash: string;
  probe_count: number;
  connect_timeout_sec: number;
  overall_timeout_sec: number;
  estimated_charge: string;
  capability_gaps: string[];
  approval_required: boolean;
  expires_at: string;
};

export type ConnectivitySummary = {
  recent_failed_probes: number;
  inconclusive_analyses: number;
  active_runs: number;
  agents_unavailable: number;
  period_hours: number;
};

export type ConnectivityCapability = {
  provider: string;
  display_name: string;
  supports_static: boolean;
  supports_live: boolean;
  enabled: boolean;
  disabled_reason?: string;
  cost_basis: string;
  path_limits: string;
};

export type ConnectivitySavedPair = {
  id: number;
  label: string;
  source_agent_id: number;
  destination_host: string;
  destination_port: number;
  protocol: string;
  mode: string;
  environment: string;
};

export type ConnectivityEndpoint = {
  id: number;
  label: string;
  hostname: string;
  port: number;
  protocol: string;
  allowlisted: boolean;
  kind?: string;
  environment?: string;
};

export function canManageConnectivity(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    const raw = window.localStorage.getItem('devops_user') || window.localStorage.getItem('user');
    if (!raw) return false;
    const user = JSON.parse(raw);
    const role = String(user?.role || '').toLowerCase();
    return role === 'admin' || role === 'devops_manager' || role === 'manager' || role === 'devops';
  } catch {
    return false;
  }
}

export function phaseStateLabel(state: string): string {
  switch ((state || '').toLowerCase()) {
    case 'checked': return 'Checked';
    case 'failed': return 'Failed';
    case 'not_checked': return 'Not tested';
    case 'unsupported': return 'Unsupported';
    default: return state || 'Unknown';
  }
}

export function validateConnectivityHostname(host: string): string | null {
  const value = String(host || '').trim();
  if (!value) return 'Enter a hostname or IP.';
  if (value.includes('://') || value.includes('/') || value.includes(' ')) {
    return 'Use a bare hostname or IP — no scheme, path, or URL.';
  }
  if (value.includes(':') && !value.startsWith('[')) {
    const parts = value.split(':');
    if (parts.length === 2 && parts[0] && /^\d+$/.test(parts[1] || '')) {
      return 'Do not embed a port in the hostname; use the Port field.';
    }
  }
  if (value.startsWith('[') && value.includes(']:')) {
    return 'Do not embed a port in the hostname; use the Port field.';
  }
  return null;
}

export function validateConnectivityPort(port: string | number, protocol: string): string | null {
  if ((protocol || '').toLowerCase() === 'dns') return null;
  const num = Number(port);
  if (!Number.isInteger(num) || num < 1 || num > 65535) return 'Port must be an integer from 1 to 65535.';
  return null;
}

export function runStatusLabel(run: { status?: string; cancel_requested?: boolean }): string {
  if (run.cancel_requested && (run.status === 'running' || run.status === 'queued')) return 'Cancel requested';
  if (run.status === 'cancelled') return 'Cancelled';
  return run.status || 'unknown';
}

export function phaseTone(state: string): string {
  switch ((state || '').toLowerCase()) {
    case 'checked': return 'success';
    case 'failed': return 'critical';
    case 'unsupported': return 'warning';
    case 'not_checked': return 'neutral';
    default: return 'info';
  }
}

export function verdictTone(verdict: string, status: string): string {
  if (status === 'running' || status === 'queued') return 'info';
  switch ((verdict || '').toLowerCase()) {
    case 'reachable': return 'success';
    case 'blocked': return 'critical';
    default: return 'warning';
  }
}

export function modeBadge(mode: string): { label: string; tone: string } {
  if ((mode || '').toLowerCase() === 'static') return { label: 'Static', tone: 'static' };
  return { label: 'Live', tone: 'live' };
}

export function formatConnectivityDestination(host: string, port: number | string | undefined, protocol: string): string {
  const hostname = String(host || '').trim() || '—';
  if ((protocol || '').toLowerCase() === 'dns') return hostname;
  if (port === undefined || port === null || port === '') return hostname;
  return `${hostname}:${port}`;
}

export function isConcreteConnectivityEnvironment(env: string): boolean {
  const e = String(env || '').trim().toLowerCase();
  return Boolean(e) && e !== 'all' && e !== '*' && e !== 'all environments';
}

export function parseCatalogEnvironments(payload: unknown): string[] {
  const rows = (payload as { environments?: unknown })?.environments;
  if (!Array.isArray(rows)) return [];
  const names = rows
    .map((row) => {
      if (typeof row === 'string') return row.trim();
      if (!row || typeof row !== 'object') return '';
      const item = row as { name?: string; environment?: string };
      return String(item.name || item.environment || '').trim();
    })
    .filter(Boolean);
  return Array.from(new Set(names));
}

export function catalogProjectName(payload: unknown, projectId: string | number): string {
  const rows = (payload as { environments?: unknown })?.environments;
  if (!Array.isArray(rows)) return '';
  for (const row of rows) {
    if (!row || typeof row !== 'object') continue;
    const item = row as { project_id?: number | string; project_name?: string };
    if (String(item.project_id || '') === String(projectId) && item.project_name) {
      return String(item.project_name);
    }
  }
  return '';
}

export function regionHintsForCloud(cloud: string): { placeholder: string; options: string[] } {
  const value = String(cloud || '').toLowerCase();
  if (value.includes('gcp') || value.includes('google')) {
    return { placeholder: 'asia-south1', options: ['asia-south1', 'asia-southeast1', 'us-central1', 'europe-west1'] };
  }
  if (value.includes('azure')) {
    return { placeholder: 'centralindia', options: ['centralindia', 'southindia', 'eastus', 'westeurope'] };
  }
  if (value.includes('aws') || value.includes('amazon')) {
    return { placeholder: 'ap-south-1', options: ['ap-south-1', 'ap-southeast-1', 'us-east-1', 'eu-west-1'] };
  }
  return { placeholder: 'region', options: [] };
}

export function sourceRefExamplesForCloud(cloud: string): {
  account: string;
  cluster: string;
  namespace: string;
} {
  const value = String(cloud || '').toLowerCase();
  if (value.includes('gcp') || value.includes('google')) {
    return { account: 'projects/setuops-dev', cluster: 'payments-gke-dev', namespace: 'checkout' };
  }
  if (value.includes('azure')) {
    return { account: 'subscriptions/…/resourceGroups/…', cluster: 'payments-aks-dev', namespace: 'checkout' };
  }
  return { account: '123456789012', cluster: 'payments-eks-dev', namespace: 'checkout' };
}

export function composeConnectivitySourceRef(parts: {
  account?: string;
  cluster?: string;
  namespace?: string;
}): string {
  const chunks: string[] = [];
  if (parts.account?.trim()) chunks.push(`account/${parts.account.trim()}`);
  if (parts.cluster?.trim()) chunks.push(`cluster/${parts.cluster.trim()}`);
  if (parts.namespace?.trim()) chunks.push(`ns/${parts.namespace.trim()}`);
  return chunks.join(' · ');
}

export function scopeHref(path: string, projectId?: string, environment?: string): string {
  const params = new URLSearchParams();
  if (projectId) params.set('project_id', String(projectId));
  if (environment && isConcreteConnectivityEnvironment(environment)) params.set('environment', environment);
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}
