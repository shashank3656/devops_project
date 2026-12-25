import { IncidentSLA, normalizeSLA } from './itsm';

export type IncidentChild = { id: number; incident_number?: string; summary?: string; status?: string };
export type RollbackPlan = { allowed?: boolean; previous_sha?: string; block_reason?: string };

export interface IncidentRecord {
  id: number;
  incident_number: string;
  request_id: number;
  project_name: string;
  project_code: string;
  service: string;
  environment: string;
  team_id: number;
  team_name: string;
  severity: string;
  status: string;
  escalation_level: string;
  owner_user_id: number;
  owner_username: string;
  caller_user_id: number;
  caller_username: string;
  summary: string;
  notes: string;
  source: string;
  alert_source: string;
  fingerprint: string;
  dashboard_url: string;
  suspected_change_id: number;
  suspected_change_number: string;
  category: string;
  subcategory: string;
  major: boolean;
  status_note: string;
  silenced_until: string;
  external_provider: string;
  external_id: string;
  conference_url: string;
  conference_notes: string;
  problem_id: number;
  parent_incident_id: number;
  parent_incident_number: string;
  child_incidents: IncidentChild[];
  created_at: string;
  sla: IncidentSLA | null;
}

export function readIncident(raw: unknown): IncidentRecord {
  const item = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {};
  const text = (key: string, fallback = '') => (typeof item[key] === 'string' && item[key] ? (item[key] as string) : fallback);
  const id = (key: string) => (typeof item[key] === 'number' ? (item[key] as number) : 0);
  return {
    id: id('id'),
    incident_number: text('incident_number'),
    request_id: id('request_id'),
    project_name: text('project_name'),
    project_code: text('project_code'),
    service: text('service') || text('request_service'),
    environment: text('environment') || text('request_env'),
    team_id: id('team_id'),
    team_name: text('team_name'),
    severity: text('severity', 'medium'),
    status: text('status', 'open'),
    escalation_level: text('escalation_level', 'monitoring'),
    owner_user_id: id('owner_user_id'),
    owner_username: text('owner_username'),
    caller_user_id: id('caller_user_id'),
    caller_username: text('caller_username'),
    summary: text('summary'),
    notes: text('notes'),
    source: text('source', 'ticket'),
    alert_source: text('alert_source'),
    fingerprint: text('fingerprint'),
    dashboard_url: text('dashboard_url'),
    suspected_change_id: id('suspected_change_id'),
    suspected_change_number: text('suspected_change_number'),
    category: text('category'),
    subcategory: text('subcategory'),
    major: item.major === true,
    status_note: text('status_note'),
    silenced_until: text('silenced_until'),
    external_provider: text('external_provider'),
    external_id: text('external_id'),
    conference_url: text('conference_url'),
    conference_notes: text('conference_notes'),
    problem_id: id('problem_id'),
    parent_incident_id: id('parent_incident_id'),
    parent_incident_number: text('parent_incident_number'),
    child_incidents: Array.isArray(item.child_incidents) ? (item.child_incidents as IncidentChild[]) : [],
    created_at: text('created_at'),
    sla: normalizeSLA(item.sla),
  };
}

/** Only web links are opened. Anything else is shown as text. */
export function webLink(value: string): string {
  return /^https?:\/\//i.test(value.trim()) ? value.trim() : '';
}
