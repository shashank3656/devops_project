import {
  formatCalendarDate,
  formatOperationalTime,
  type DeliveryVisibility,
  type PlanReview,
  type PolicyCheckSummary,
  type RequestCostCheck,
  type RequestOperation,
} from '@infragate/ui';
import type { ApprovalEvidenceData } from './approvalEvidence';

export function getStatusBadgeClass(status: string): string {
  switch (status) {
    case 'completed': return 'ticket-status--success';
    case 'rejected': return 'ticket-status--danger';
    case 'in_progress': return 'ticket-status--info';
    case 'pending_approval':
    case 'pending_user_manager_approval':
    case 'pending_devops_approval':
      return 'ticket-status--warning';
    default: return 'ticket-status--default';
  }
}

export function formatStatus(status: string): string {
  const value = typeof status === 'string' ? status : '';
  const map: Record<string, string> = {
    pending_approval: 'Pending approval',
    pending_user_manager_approval: 'Pending user manager',
    pending_devops_approval: 'Pending DevOps approval',
    in_progress: 'In progress',
    completed: 'Completed',
    rejected: 'Rejected',
  };
  return map[value] || value || 'Unknown';
}

export function formatDateTime(value?: string | null): string {
  return value ? formatOperationalTime(value, 'Not available') : 'Not available';
}

export function formatDateOnly(value?: string | null): string {
  return value ? formatCalendarDate(value, 'Not set') : 'Not set';
}

export interface TicketRow {
  id: number;
  project_id?: number | null;
  project_name?: string;
  project_code?: string;
  team: string;
  env: string;
  cloud: string;
  service: string;
  status: string;
  priority: string;
  due_date: string | null;
  due_status: '' | 'overdue' | 'due_soon' | 'stale';
  pr_url: string;
  created_at: string;
  updated_at: string;
  created_by_username?: string;
  config?: string;
}

export interface BlockedByItem {
  id: number;
  status: string;
}

export interface CostRiskSignal {
  severity: 'low' | 'medium' | 'high';
  category: string;
  title: string;
  detail: string;
}

export interface CostRiskPreview {
  cost_link: string;
  estimated_band: string;
  estimated_monthly: string;
  estimate_basis: string;
  risk_level: 'low' | 'medium' | 'high';
  summary: string;
  signals: CostRiskSignal[];
}

export interface ApprovalContext {
  rule_source: string;
  rule_environment: string;
  requires_manager_approval: boolean;
  requires_devops_approval: boolean;
  manager_path_available: boolean;
  current_stage: string;
  next_stage?: string;
  summary: string;
}

export interface TicketDetail extends TicketRow {
  client_name?: string;
  application_id?: string;
  branch?: string;
  file_path?: string;
  config?: string;
  reject_reason?: string;
  terraform_plan_output?: string;
  jira_ticket_id?: string;
  depends_on?: number[];
  blocked_by?: number[];
  blocked_by_with_status?: BlockedByItem[];
  cost_risk_preview?: CostRiskPreview | null;
  approval_context?: ApprovalContext | null;
  plan_review?: PlanReview | null;
  policy_checks?: PolicyCheckSummary | null;
  cost_check?: RequestCostCheck | null;
  operation?: RequestOperation | null;
  last_merge?: {
    pr_number: number;
    title: string;
    risk_level: string;
    score: number;
    pr_url?: string;
    change_brief?: { headline?: string; risk_because?: string[]; changing?: { label: string; count: number }[] };
    similar_merges?: { pr_number: number; title?: string; headline?: string; later_revert?: { pr_number: number } }[];
  } | null;
  delivery?: DeliveryVisibility | null;
  evidence?: ApprovalEvidenceData | null;
  high_risk_merge?: {
    required?: boolean;
    acknowledged?: boolean;
    message?: string;
    change_brief?: { headline?: string; risk_because?: string[]; changing?: { label: string; count: number }[] };
    similar_merges?: { pr_number: number; title?: string; headline?: string; later_revert?: { pr_number: number } }[];
    ack?: { username?: string; reasons?: string[]; created_at?: string };
  } | null;
}

export interface RequestComment {
  id: number;
  request_id: number;
  user_id: number;
  username: string;
  body: string;
  created_at: string;
}

export interface RequestTimelineEvent {
  id: number;
  kind: string;
  action: string;
  username: string;
  details: string;
  body?: string;
  created_at: string;
}

export interface ServiceBundleEntry {
  cloud: string;
  service: string;
  normalized_service?: string;
  display_name?: string;
  env?: string;
  config?: Record<string, any>;
}

export function getPreviewRiskClass(level?: string): string {
  switch (level) {
    case 'high':
      return 'portal-preview-risk portal-preview-risk--high';
    case 'medium':
      return 'portal-preview-risk portal-preview-risk--medium';
    default:
      return 'portal-preview-risk portal-preview-risk--low';
  }
}

export function getPreviewSignalClass(severity?: string): string {
  switch (severity) {
    case 'high':
      return 'portal-preview-signal portal-preview-signal--high';
    case 'medium':
      return 'portal-preview-signal portal-preview-signal--medium';
    default:
      return 'portal-preview-signal portal-preview-signal--low';
  }
}

export function isAccessRequest(request: Pick<TicketRow, 'config'> | null | undefined): boolean {
  if (!request?.config) return false;
  try {
    const parsed = JSON.parse(request.config) as { request_type?: unknown };
    return typeof parsed.request_type === 'string' && parsed.request_type.trim().toLowerCase() === 'iam';
  } catch {
    return false;
  }
}

export function getRequestServiceBundle(request: (Pick<TicketRow, 'config'> & { service_bundle?: ServiceBundleEntry[] }) | null | undefined): ServiceBundleEntry[] {
  if (Array.isArray(request?.service_bundle) && request.service_bundle.length > 0) {
    return request.service_bundle.filter((entry) => entry && entry.cloud && entry.service);
  }
  if (!request?.config) return [];
  try {
    const parsed = JSON.parse(request.config) as { service_bundle?: unknown; config?: { service_bundle?: unknown } };
    const serviceBundle = parsed?.service_bundle ?? parsed?.config?.service_bundle;
    return Array.isArray(serviceBundle) ? (serviceBundle as ServiceBundleEntry[]) : [];
  } catch {
    return [];
  }
}

export function filterText(value: unknown): string {
  if (typeof value === 'string') return value;
  if (Array.isArray(value) && typeof value[0] === 'string') return value[0];
  return '';
}

export function normalizeBundlePathSegment(value: string | number | undefined | null, fallback: string): string {
  const normalized = String(value || '')
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return normalized || fallback;
}

export function normalizeBundleServicePathKey(cloud: string, service: string): string {
  const normalizedCloud = filterText(cloud).trim().toLowerCase();
  const normalizedService = filterText(service).trim().toLowerCase();
  if (normalizedCloud === 'gcp') {
    if (normalizedService === 'cloud-storage' || normalizedService === 'storage') return 'storage';
    if (normalizedService === 'cloud-sql' || normalizedService === 'cloudsql') return 'cloudsql';
  }
  return normalizedService || 'service';
}

export function formatBundleEnvironmentLabel(entry: ServiceBundleEntry, request: TicketDetail | null | undefined): string {
  const rawEnv = filterText(entry.env) || filterText(entry.config?.env) || filterText(request?.env) || 'env';
  return rawEnv.trim() ? rawEnv.trim().toUpperCase() : 'ENV';
}

export function buildBundleTargetPath(request: TicketDetail, entry: ServiceBundleEntry): string {
  const projectKey = normalizeBundlePathSegment(request.project_code || request.project_name, 'project');
  const teamKey = normalizeBundlePathSegment(request.team, 'team');
  const cloudKey = normalizeBundlePathSegment(entry.cloud || request.cloud, 'cloud');
  const envKey = normalizeBundlePathSegment(entry.env || entry.config?.env || request.env, 'env');
  const serviceKey = normalizeBundlePathSegment(
    normalizeBundleServicePathKey(entry.cloud || request.cloud, entry.normalized_service || entry.service),
    'service',
  );
  const applicationKey = normalizeBundlePathSegment(request.application_id, 'application-id');
  return `project/${projectKey}/${teamKey}/${cloudKey}/envs/${envKey}/${serviceKey}/${applicationKey}/request.json`;
}

export function groupServiceBundleByEnvironment(serviceBundle: ServiceBundleEntry[], request: TicketDetail | null | undefined) {
  const groups = new Map<string, ServiceBundleEntry[]>();
  for (const entry of serviceBundle) {
    const environment = formatBundleEnvironmentLabel(entry, request);
    const existing = groups.get(environment);
    if (existing) existing.push(entry);
    else groups.set(environment, [entry]);
  }
  return Array.from(groups.entries())
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([environment, entries]) => ({ environment, entries }));
}

export function getRequestBundleCount(request: Pick<TicketRow, 'config'> | null | undefined): number {
  return getRequestServiceBundle(request).length;
}
