export type CleanupReviewState =
  | 'detected'
  | 'investigating'
  | 'owner_review'
  | 'kept'
  | 'retirement_proposed'
  | 'retired'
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
  cloud_account_id?: number;
  cleanup_run_id?: number;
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
  is_fixture?: boolean;
  provenance?: string;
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
  execution_mode?: string;
  recovery_limits?: string;
  created_by?: number;
  created_at: string;
  updated_at: string;
  candidates?: CleanupCandidate[];
  execution_attempts?: CleanupExecutionAttempt[];
}

export interface CleanupExecutionAttempt {
  id: number;
  plan_id: number;
  candidate_id: number;
  resource_id: string;
  resource_type: string;
  status: string;
  mode: string;
  provider_op_id: string;
  intent_json?: string;
  result_json?: string;
  error: string;
  recovery_note: string;
  verified_absent: boolean;
  actor_user_id?: number;
  started_at?: string;
  finished_at?: string;
  created_at: string;
}

export interface CleanupSummary {
  awaiting_review: number;
  blocked_evidence: number;
  approved_plans: number;
  plans_awaiting_approval?: number;
  verified_savings: number;
  potential_monthly: number;
  currency: string;
  inventory_coverage: string;
  inventory_note: string;
  accounts_available: number;
  accounts_healthy: number;
  runs_completed: number;
  demo_excluded?: number;
  demo_mode?: boolean;
  period_hours: number;
}

export interface CleanupAccountOption {
  id: number;
  provider: string;
  account_id: string;
  display_name: string;
  status: string;
  project_id?: number;
  environments: string[];
  regions: string[];
}

export interface CleanupRunAccountResult {
  id: number;
  run_id: number;
  cloud_account_id: number;
  account_label: string;
  provider: string;
  account_ref: string;
  region: string;
  complete: boolean;
  resource_count: number;
  candidates: number;
  error: string;
  scanned_at: string;
}

export interface CleanupRun {
  id: number;
  project_id: number;
  environment: string;
  status: string;
  evidence_window_days: number;
  cloud_account_ids: number[];
  regions: string[];
  rules: string[];
  coverage_json?: string;
  candidates_created: number;
  accounts_scanned: number;
  accounts_skipped: number;
  note: string;
  created_by?: number;
  started_at?: string;
  finished_at?: string;
  created_at: string;
  account_results?: CleanupRunAccountResult[];
}

export interface CleanupCharts {
  by_type: { name: string; count: number; value?: number }[];
  trend: { day: string; detected: number; kept: number; proposed: number }[];
  funnel: { name: string; count: number; value?: number }[];
}

export interface CleanupActivityItem {
  id: number;
  project_id: number;
  candidate_id?: number;
  plan_id?: number;
  actor_user_id?: number;
  action: string;
  summary: string;
  created_at: string;
}

export interface CleanupSchedule {
  id: number;
  project_id: number;
  environment: string;
  enabled: boolean;
  cloud_account_ids: number[];
  regions: string[];
  rules: string[];
  evidence_window_days: number;
  cron_note: string;
  timezone?: string;
  worker_enabled?: boolean;
  next_run_at?: string;
  last_run_at?: string;
  created_at: string;
  updated_at: string;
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

export function scopeHref(
  path: string,
  projectId?: string | number,
  environment?: string,
  extra?: Record<string, string | number | undefined | null>,
): string {
  const [basePath, existingQuery = ''] = String(path || '').split('?');
  const params = new URLSearchParams(existingQuery);
  if (projectId) params.set('project_id', String(projectId));
  if (isConcreteCleanupEnvironment(environment || '')) params.set('environment', String(environment));
  if (extra) {
    Object.entries(extra).forEach(([key, value]) => {
      if (value === undefined || value === null || value === '') return;
      params.set(key, String(value));
    });
  }
  const q = params.toString();
  return q ? `${basePath}?${q}` : basePath;
}

export function resourceTypeLabel(type: string): string {
  switch ((type || '').toLowerCase()) {
    case 'block_volume': return 'Block volume';
    case 'static_address': return 'Static IP address';
    default: return type || 'Resource';
  }
}

export function cleanupRuleLabel(rule: string): string {
  switch ((rule || '').toLowerCase()) {
    case 'unattached_volume': return 'Unattached block volume';
    case 'unassociated_static_address': return 'Unassociated static IP address';
    default: return rule || 'Rule';
  }
}

export function provenanceLabel(provenance?: string, isFixture?: boolean): string {
  if (isFixture || provenance === 'demo') return 'Sample';
  if (provenance === 'linked') return 'Linked';
  if (provenance === 'legacy_unlinked') return 'Unlinked / legacy';
  return '';
}

export function provenanceTone(provenance?: string, isFixture?: boolean): string {
  if (isFixture || provenance === 'demo') return 'warning';
  if (provenance === 'linked') return 'success';
  return 'neutral';
}

export function sourceLabel(source: string): string {
  switch ((source || '').toLowerCase()) {
    case 'cloud_inventory': return 'Cloud inventory';
    case 'activity_feed': return 'Activity feed';
    case 'iac_metadata': return 'IaC metadata';
    case 'ops_catalogue': return 'Ops catalogue';
    case 'catalogue': return 'Catalogue';
    case 'fixture': return 'Sample resource';
    default: return source || 'Unknown source';
  }
}

/** States that can appear as retirement draft targets on /cleanup/new. */
export function canProposeCleanupRetirement(reviewState?: string): boolean {
  return ['owner_review', 'investigating', 'retirement_proposed'].includes(String(reviewState || '').toLowerCase());
}

/** Match scorecard filters to the same predicates used for awaiting_review / blocked_evidence counts. */
export function matchesCleanupCandidateFilter(
  item: Pick<CleanupCandidate, 'review_state' | 'evidence_complete' | 'dependency_coverage'>,
  filter: 'all' | 'review' | 'blocked',
): boolean {
  const state = String(item.review_state || '').toLowerCase();
  if (filter === 'review') {
    return ['detected', 'investigating', 'owner_review'].includes(state);
  }
  if (filter === 'blocked') {
    if (['kept', 'ineligible', 'retired'].includes(state)) return false;
    return !item.evidence_complete || ['blocked', 'unknown'].includes(String(item.dependency_coverage || '').toLowerCase());
  }
  return true;
}

export function executionStatusLabel(disabled: boolean, mode?: string): string {
  if (disabled) return 'Execution disabled';
  if ((mode || '').toLowerCase() === 'live') return 'Live execution enabled';
  return 'Simulation only';
}

export function isCleanupFixture(c: Pick<CleanupCandidate, 'display_name' | 'snapshot_json' | 'resource_id'>): boolean {
  if ((c.display_name || '').includes('[FIXTURE]')) return true;
  if ((c.resource_id || '').includes('demo')) return true;
  try {
    const snap = JSON.parse(c.snapshot_json || '{}');
    return Boolean(snap?.fixture);
  } catch {
    return false;
  }
}

export function reviewStateLabel(state: string): string {
  switch ((state || '').toLowerCase()) {
    case 'detected': return 'Detected';
    case 'investigating': return 'Investigating';
    case 'owner_review': return 'Owner review';
    case 'kept': return 'Kept';
    case 'retirement_proposed': return 'Retirement proposed';
    case 'retired': return 'Retired';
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
    case 'retired': return 'success';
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
    case 'approved':
    case 'scheduled': return 'approved';
    case 'awaiting_approval':
    case 'rechecking':
    case 'executing': return 'info';
    case 'invalidated':
    case 'failed':
    case 'cancelled':
    case 'partial': return 'critical';
    case 'completed': return 'success';
    default: return 'neutral';
  }
}

export function planStatusLabel(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'awaiting_approval': return 'Awaiting approval';
    case 'approved': return 'Approved';
    case 'scheduled': return 'Scheduled';
    case 'rechecking': return 'Rechecking';
    case 'executing': return 'Executing';
    case 'completed': return 'Completed';
    case 'partial': return 'Partial';
    case 'failed': return 'Failed';
    case 'cancelled': return 'Cancelled';
    case 'invalidated': return 'Invalidated';
    default: return status || 'Unknown';
  }
}

export function runStatusLabel(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'queued': return 'Queued';
    case 'running': return 'Running';
    case 'completed': return 'Completed';
    case 'partial': return 'Partial';
    case 'failed': return 'Failed';
    case 'cancelled': return 'Cancelled';
    default: return status || 'Unknown';
  }
}

export function savingsStateLabel(state: string): string {
  switch ((state || '').toLowerCase()) {
    case 'estimated': return 'Estimated';
    case 'not_estimated': return 'Not estimated';
    case 'pending_evidence': return 'Pending evidence';
    case 'verified': return 'Verified';
    default: return state || 'Unknown';
  }
}

export function decisionLabel(decision: string): string {
  switch ((decision || '').toLowerCase()) {
    case 'keep': return 'Keep';
    case 'investigate': return 'Investigate';
    case 'assign': return 'Assign owner';
    case 'retire': return 'Propose retirement';
    default: return decision || 'Decision';
  }
}

export function activityActionLabel(action: string): string {
  switch ((action || '').toLowerCase()) {
    case 'fixture_import': return 'Sample resource imported';
    case 'candidate_created': return 'Candidate created';
    case 'rule_evaluated': return 'Rule evaluated';
    case 'dependency_evaluated': return 'Dependencies evaluated';
    case 'safety_confirmed': return 'Safety acknowledgements recorded';
    case 'state_transition': return 'State changed';
    case 'decision_keep': return 'Keep decision';
    case 'decision_investigate': return 'Investigate decision';
    case 'decision_assign': return 'Owner assigned';
    case 'decision_retire': return 'Retirement proposed';
    case 'plan_created': return 'Retirement draft created';
    case 'plan_approved': return 'Plan approved';
    case 'plan_cancelled': return 'Plan cancelled';
    case 'plan_invalidated': return 'Plan invalidated';
    case 'preflight': return 'Preflight run';
    case 'execution_recheck': return 'Execution recheck';
    case 'execution_succeeded': return 'Execution succeeded';
    case 'execution_failed': return 'Execution failed';
    case 'execution_blocked_fixture': return 'Sample resource blocked from execution';
    case 'execution_finished': return 'Execution finished';
    case 'execution_stopped': return 'Execution stopped';
    case 'execution_unverified': return 'Execution unverified';
    case 'savings_verified': return 'Savings verified';
    case 'seed_fixtures': return 'Sample resources loaded';
    case 'manual_run': return 'Manual scan started';
    case 'scan': return 'Scan completed';
    case 'schedule_upsert': return 'Schedule updated';
    default: return action || 'Activity';
  }
}

export function attemptStatusLabel(status: string): string {
  switch ((status || '').toLowerCase()) {
    case 'queued': return 'Queued';
    case 'running': return 'Running';
    case 'executing': return 'Executing';
    case 'rechecking': return 'Rechecking';
    case 'succeeded': return 'Succeeded';
    case 'simulation_completed': return 'Simulation completed';
    case 'failed': return 'Failed';
    case 'skipped': return 'Skipped';
    case 'unverified':
    case 'unknown': return 'Unknown';
    default: return status || 'Unknown';
  }
}

export interface CleanupReadinessRow {
  key: string;
  label: string;
  status: string;
  detail: string;
  action?: string;
  tab?: string;
}

export interface CleanupRetirementReadiness {
  rows: CleanupReadinessRow[];
  ready_count: number;
  total: number;
  execution_ready: boolean;
  summary: string;
}

export function executionModeLabel(mode: string): string {
  switch ((mode || '').toLowerCase()) {
    case 'live': return 'Live';
    case 'simulate': return 'Simulation';
    default: return mode || 'Unknown';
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

/** Dashboard potential savings: reserve zero for an actual calculation after candidates exist. */
export function formatCleanupPotentialSavings(
  amount: number | null | undefined,
  currency: string,
  opts?: { hasCandidates?: boolean; hasScans?: boolean },
): string {
  const hasBasis = Boolean(opts?.hasCandidates) || Boolean(opts?.hasScans);
  if (!hasBasis || amount === undefined || amount === null || Number.isNaN(Number(amount))) {
    return 'Not estimated — no scan yet.';
  }
  return formatCleanupCost(amount, currency);
}

/** Retirement draft form: zero only after an actual calculated sum for selected targets. */
export function formatCleanupSelectedCost(
  amount: number | null,
  currency = 'USD',
  selectedCount = 0,
): string {
  if (selectedCount <= 0) return 'Select a target to calculate cost.';
  if (amount === null || Number.isNaN(Number(amount))) {
    return 'Cost not estimated for the selected targets.';
  }
  return formatCleanupCost(amount, currency);
}

export function candidateHeadline(c: CleanupCandidate): string {
  if ((c.resource_type || '').includes('volume')) return 'Potentially unused volume';
  if ((c.resource_type || '').includes('address')) return 'Potentially unused static address';
  return 'Potentially unused resource';
}

export function candidateSubtitle(c: CleanupCandidate): string {
  if (isCleanupFixture(c) || c.is_fixture) {
    return 'Sample resource for review. Ownership and activity evidence are unresolved.';
  }
  if (!c.evidence_complete || !c.owner_name) {
    return 'Ownership and activity evidence are unresolved.';
  }
  return candidateHeadline(c);
}
