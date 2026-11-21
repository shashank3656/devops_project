export type CleanupReviewState =
  | 'detected'
  | 'investigating'
  | 'owner_review'
  | 'kept'
  | 'retirement_proposed'
  | 'ineligible';

export type CleanupDepStatus = 'passed' | 'blocked' | 'unknown';

export interface CleanupDependencyCheck {
  id: number;
  candidate_id: number;
  check_key: string;
  label: string;
  status: CleanupDepStatus | string;
  detail: string;
  source: string;
  checked_at: string;
}

export interface CleanupOwnershipDecision {
  id: number;
  candidate_id: number;
  decision: string;
  reason: string;
  review_until?: string;
  actor_user_id?: number;
  created_at: string;
}

export interface CleanupCandidate {
  id: number;
  project_id: number;
  environment: string;
  provider: string;
  account_id: string;
  region: string;
  resource_type: string;
  resource_id: string;
  display_name: string;
  rule_id: string;
  rule_version: string;
  reason: string;
  evidence_window_days: number;
  evidence_complete: boolean;
  evidence_summary: string;
  dependency_coverage: CleanupDepStatus | string;
  owner_name: string;
  owner_user_id?: number;
  estimated_cost_monthly?: number | null;
  cost_currency: string;
  cost_confidence: string;
  review_state: CleanupReviewState | string;
  keep_until?: string;
  inventory_resource_id?: number;
  snapshot_json?: string;
  created_at: string;
  updated_at: string;
  dependencies?: CleanupDependencyCheck[];
  decisions?: CleanupOwnershipDecision[];
}

export interface CleanupRetirementPlan {
  id: number;
  project_id: number;
  environment: string;
  title: string;
  rationale: string;
  status: string;
  plan_hash: string;
  candidate_ids: number[];
  targets_json: string;
  dependency_evidence: string;
  backup_refs: string;
  irreversibility_ack: boolean;
  execution_window_start?: string;
  execution_window_end?: string;
  owner_user_id?: number;
  approver_user_id?: number;
  approved_at?: string;
  expires_at?: string;
  change_id?: number;
  change_number: string;
  savings_state: string;
  estimated_monthly?: number | null;
  verified_monthly?: number | null;
  cost_currency: string;
  preflight_json?: string;
  execution_disabled: boolean;
  created_by?: number;
  created_at: string;
  updated_at: string;
  candidates?: CleanupCandidate[];
}

export interface CleanupSummary {
  awaiting_review: number;
  blocked_evidence: number;
  approved_plans: number;
  verified_savings: number;
  potential_monthly: number;
  currency: string;
  inventory_coverage: string;
  inventory_note: string;
  period_hours: number;
}

export function canManageCleanup(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    const raw = localStorage.getItem('devops_user');
    if (!raw) return true;
    const user = JSON.parse(raw);
    const role = String(user?.role || '').toLowerCase();
    return role === 'admin' || role === 'manager' || role === 'operator' || role === '';
  } catch {
    return true;
  }
}

export function isConcreteCleanupEnvironment(env: string): boolean {
  const e = String(env || '').trim().toLowerCase();
  return Boolean(e) && e !== 'all' && e !== '*' && e !== 'all environments';
}

export function scopeHref(path: string, projectId?: string | number, environment?: string): string {
  const params = new URLSearchParams();
  if (projectId) params.set('project_id', String(projectId));
  if (isConcreteCleanupEnvironment(environment || '')) params.set('environment', String(environment));
  const q = params.toString();
  return q ? `${path}?${q}` : path;
}

export function reviewStateLabel(state: string): string {
  switch ((state || '').toLowerCase()) {
    case 'detected': return 'Detected';
    case 'investigating': return 'Investigating';
    case 'owner_review': return 'Owner review';
    case 'kept': return 'Kept';
    case 'retirement_proposed': return 'Retirement proposed';
    case 'ineligible': return 'Ineligible';
    default: return state || 'Unknown';
  }
}

export function reviewStateTone(state: string): string {
  switch ((state || '').toLowerCase()) {
    case 'detected': return 'warning';
    case 'investigating':
    case 'owner_review': return 'info';
    case 'kept': return 'neutral';
    case 'retirement_proposed': return 'approved';
    case 'ineligible': return 'critical';
    default: return 'neutral';
  }
}

export function depTone(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'passed': return 'success';
    case 'blocked': return 'critical';
    default: return 'warning';
  }
}

export function depLabel(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'passed': return 'Passed';
    case 'blocked': return 'Blocked';
    default: return 'Unknown';
  }
}

export function planStatusTone(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'approved': return 'approved';
    case 'awaiting_approval': return 'info';
    case 'invalidated':
    case 'failed':
    case 'cancelled': return 'critical';
    case 'completed': return 'success';
    default: return 'neutral';
  }
}

export function formatCleanupCost(
  amount?: number | null,
  currency = 'USD',
  confidence = 'unknown',
): string {
  if (amount === undefined || amount === null || Number.isNaN(Number(amount))) {
    return 'Unknown';
  }
  const value = Number(amount).toFixed(2);
  const conf = confidence && confidence !== 'unknown' ? ` · ${confidence} confidence` : '';
  return `${currency} ${value}/mo${conf}`;
}

export function candidateHeadline(c: CleanupCandidate): string {
  if ((c.resource_type || '').includes('volume')) return 'Potentially unused volume';
  if ((c.resource_type || '').includes('address')) return 'Potentially unused static address';
  return 'Potentially unused resource';
}
