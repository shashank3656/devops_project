import { exactTimeTitle, formatShortTime, type StatusLevel } from '@infragate/ui';

export interface AppCheck {
  id: number; project_id: number; target_id: number; repo_id: number; kind: string; level: string; place: string; state: string; percent: number; step: string; error: string;
  checked: string[] | null; not_checked: string[] | null; commit: string; package_scan_id: number; pr_number: number; stop_asked: boolean; trigger: string;
  created_at: string; started_at: string | null; finished_at: string | null; open_problems: number; serious_problems: number;
}

export interface ProblemAI { explanation: string; impact: string; fix: string; code_change: string; likely_false_alarm: boolean; false_alarm_reason: string }

export interface Problem {
  id: number; project_id: number; place: string; service: string; kind: string; part: string; rule: string; title: string; severity: string; state: string; status: string; file: string; line: number;
  proof: string; why: string; fix: string; cwe: string; tool: string; owner: string; due_at: string | null; first_seen_at: string; last_seen_at: string; source_url: string; used_in_attacks: boolean;
  internet: string; live: string; has_fix: string; overdue: boolean; rank: number; reasons: string[] | null; ai: ProblemAI | null; helpful: number; wrong: number; last_check_id: number; target_id: number;
}

export interface CheckTarget {
  id: number; project_id: number; service_id: number; environment: string; address: string; host: string; owner: string; token: string; proof: string; proof_repo_id: number; proof_at: string | null; proof_until: string | null;
  hosts: string[] | null; paths: string[] | null; blocked_paths: string[] | null; speed: number; window_from: number; window_to: number;
}

export interface CheckRepository {
  id: number; project_id: number; name: string; provider: string; owner_team: string; service_id: number; service: string; facts: { languages?: string[]; frameworks?: string[] } | null; pr_checks: boolean; pr_block: boolean; with_app: boolean;
  suggested_service_id: number; suggested_service: string; suggested_owner: string;
}

export interface CheckOptions {
  repositories: CheckRepository[]; targets: CheckTarget[]; projects: { id: number; name: string }[]; manager: boolean; github_app: boolean; ai_on: boolean; secrets_ready: boolean;
}

export const PARTS: Record<string, string> = { web: 'Frontend', api: 'API', code: 'Backend code', secret: 'Saved keys', config: 'Setup files', packages: 'Packages' };
export const KINDS: Record<string, string> = { web: 'Web address', code: 'Code', api: 'API', imported: 'Result from a build' };
const STATES: Record<string, string> = { queued: 'Waiting', running: 'Running', done: 'Finished', stopped: 'Stopped', failed: 'Failed' };
const PROBLEM_STATES: Record<string, string> = { proven: 'Proven', review: 'Needs a look', likely_false: 'May be a false alarm' };

export const partName = (part: string) => PARTS[part] || 'Other';
export const kindName = (kind: string) => KINDS[kind] || 'Check';
export const proofName = (state: string) => PROBLEM_STATES[state] || 'Needs a look';
export const isOpenCheck = (check?: Pick<AppCheck, 'state'> | null) => check?.state === 'queued' || check?.state === 'running';

/** A finished check that missed something is never shown as a clean result. */
export function checkState(check: Pick<AppCheck, 'state' | 'not_checked' | 'stop_asked'>): { level: StatusLevel; text: string } {
  if (isOpenCheck(check) && check.stop_asked) return { level: 'info', text: 'Stopping' };
  if (check.state === 'done') return check.not_checked?.length ? { level: 'warning', text: 'Finished, not everything was checked' } : { level: 'healthy', text: STATES.done };
  return { level: check.state === 'failed' ? 'critical' : check.state === 'stopped' ? 'unknown' : 'info', text: STATES[check.state] || 'Unknown' };
}

export function resultWords(check: Pick<AppCheck, 'state' | 'open_problems' | 'serious_problems' | 'not_checked'>): string {
  if (check.state === 'queued') return 'Not started yet';
  if (check.state === 'running') return 'Results appear when it is done';
  if (check.open_problems > 0) return `${check.open_problems} open, ${check.serious_problems} serious`;
  if (check.state === 'done') return check.not_checked?.length ? 'Nothing found in what was checked' : 'No open problems';
  return 'No result';
}

export function severityLevel(severity: string): StatusLevel {
  return severity === 'critical' || severity === 'high' ? 'critical' : severity === 'medium' ? 'warning' : severity === 'low' ? 'info' : 'unknown';
}

export const severityName = (severity: string) => ({ critical: 'Critical', high: 'High', medium: 'Medium', low: 'Low' })[severity] || 'Unknown';
export const openProblem = (problem: Pick<Problem, 'status'>) => ['open', 'acknowledged', 'in_remediation', 'pending_verification', ''].includes(problem.status);
export const whereIs = (problem: Pick<Problem, 'file' | 'line' | 'place'>) => (problem.file ? `${problem.file}${problem.line ? `:${problem.line}` : ''}` : problem.place || 'Unknown');

export interface ProblemFilters { words: string; severity: string; part: string; state: string; status: string }

export function problemMatches(problem: Problem, filters: ProblemFilters): boolean {
  const oneOf = (list: string, value: string) => !list || list.split(',').includes(value);
  const words = filters.words.trim().toLowerCase();
  return oneOf(filters.severity, problem.severity) && oneOf(filters.part, problem.part) && oneOf(filters.state, problem.state || 'review')
    && (filters.status === 'all' || (filters.status === 'closed') !== openProblem(problem))
    && (!words || [problem.title, problem.file, problem.place, problem.owner, problem.service, problem.rule].some((text) => (text || '').toLowerCase().includes(words)));
}

/** What a person must do before a check of this site may start, or an empty text. */
export function addressProblem(address: string): string {
  const text = address.trim();
  if (!text) return 'Enter the address of your site.';
  const full = /^https?:\/\//i.test(text) ? text : `https://${text}`;
  if (!URL.canParse(full) || !new URL(full).hostname.includes('.')) return 'Enter an address like https://shop.example.com.';
  return '';
}

export const lines = (value: string) => value.split('\n').map((line) => line.trim()).filter(Boolean);
export const shortTime = (value?: string | null, empty = 'Unknown') => (value ? { text: formatShortTime(value), title: exactTimeTitle(value) } : { text: empty, title: undefined });
export const answerError = (body: Record<string, unknown>, fallback: string) => (typeof body.error === 'string' && body.error ? body.error : fallback);
