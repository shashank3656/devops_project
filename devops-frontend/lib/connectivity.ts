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
    case 'not_checked': return 'Not checked';
    case 'unsupported': return 'Unsupported';
    default: return state || 'Unknown';
  }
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
