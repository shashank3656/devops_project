import type { StatusLevel } from '@infragate/ui';

export interface Named { id: number; name: string }
export interface BuildHealth { workflow: string; runs: number; failed: number; minutes: number | null; was_minutes: number | null; slower: boolean; unreliable: number; signs: string[]; last_failed_id: number | null }
export interface BuildRun { id: number; workflow: string; branch: string; commit: string; title: string; result: string; minutes: number; started_at: string; url: string }
export interface BuildList { repository: string; workflows: BuildHealth[]; failed: BuildRun[]; runs: number; manager: boolean; provider: string }
export interface BuildWhy { job: string; step: string; url: string; found: { cause: string; advice: string; lines: string[]; retry: boolean; known: boolean }; ai?: { cause: string; line: string; suggestion: string; change: string }; ai_note?: string }
export interface ReleaseAnswer { title: string; number: number; answer: { risk: string; words: string; reasons: { text: string; level: string }[]; touches: string[]; after: string[] } }

export interface FlowAction { id: string; label: string; risk: string; undo: string; kinds: string[] | null }
export interface Flow { id: number; project_id: number; name: string; kind: string; service: string; environment: string; actions: string[]; mode: string; mode_note: string; clean_runs: number; can_run_alone: boolean }
export interface FlowStep { id: number; action: string; label: string; risk: string; undo: string; can_undo: boolean; preview: string; state: string; result: string; done_at: string | null }
export interface FlowRun { id: number; title: string; state: string; automatic: boolean; runbook: boolean; incident_id: number; asked_by: string; decided_by: string; created_at: string; finished_at: string | null; link: string; steps: FlowStep[]; can_decide: boolean }
export interface FlowPage { flows: Flow[]; runs: FlowRun[]; events: { id: string; label: string }[]; actions: FlowAction[]; ready: Flow[]; projects: Named[]; manager: boolean; clean_runs_needed: number }
export interface FlowTest { looked_at: number; matches: { event: { id: number; title: string; at: string }; would: string[] }[] }

export interface Cause { kind: string; title: string; why: string; link: string; minutes_before: number | null; fit: string; check: string }
export interface CauseAnswer { causes: Cause[]; not_checked: string[] | null; ai?: { summary: string; first_check: string }; ai_note?: string; logs?: string; may_set_logs?: boolean; project_id?: number }

export interface MapResource { id: number; name: string; kind: string; region: string; state: string; environment: string; owner: string; service: string; confirmed: boolean; network: string; reach: { open: boolean; ports: string[] } | null; restored: { on: string; worked: boolean; minutes: number } | null }
export interface SpaceForecast { name: string; used_gb: number; size_gb: number; days: number | null; state: string; words: string }
export interface MapService { project_id: number; project: string; service: string; team: string; environments: string[]; repo: string; needs: string[]; release: { id: number; number: string; state: string; at: string } | null; open_incidents: number; open_problems: number; resources: MapResource[]; runbook: boolean; goal: boolean; risks: string[] }
export interface ServiceMapData { services: MapService[]; loose: MapResource[]; space: SpaceForecast[]; manager: boolean }

export interface RoleNumber { label: string; value: number | null; before: number | null; link: string; bad: boolean; money: boolean; unit: string }
export interface RoleView { id: string; label: string; numbers: RoleNumber[]; next: { text: string; link: string }[] }

const RISKS: Record<string, { level: StatusLevel; text: string }> = {
  high: { level: 'critical', text: 'High risk' }, medium: { level: 'warning', text: 'Medium risk' }, low: { level: 'healthy', text: 'Low risk' },
};
export const riskOf = (risk: string) => RISKS[risk] || { level: 'unknown' as StatusLevel, text: 'Unknown' };
export const spaceLevel = (state: string): StatusLevel => ({ soon: 'critical', later: 'warning', steady: 'healthy' } as Record<string, StatusLevel>)[state] || 'unknown';
export const spaceWord = (state: string) => ({ soon: 'Full soon', later: 'Fills up', steady: 'Enough space' } as Record<string, string>)[state] || 'Unknown';
export const reachText = (item: Pick<MapResource, 'kind' | 'reach'>) => (item.reach?.ports.length ? `Port ${item.reach.ports.join(', ')}`.replace('Port all ports', 'All ports') : 'Yes');
export const reasonLevel = (level: string): StatusLevel => ({ stop: 'critical', careful: 'warning', good: 'healthy' } as Record<string, StatusLevel>)[level] || 'unknown';
export const reasonWord = (level: string) => ({ stop: 'Stop', careful: 'Careful', good: 'Good' } as Record<string, string>)[level] || 'Unknown';

const RUNS: Record<string, { level: StatusLevel; text: string }> = {
  waiting: { level: 'warning', text: 'Waits for approval' }, approved: { level: 'info', text: 'Approved' }, done: { level: 'healthy', text: 'Finished' }, failed: { level: 'critical', text: 'Failed' }, refused: { level: 'unknown', text: 'Refused' },
  running: { level: 'info', text: 'Running' }, undone: { level: 'unknown', text: 'Taken back' },
};
export const runState = (state: string) => RUNS[state] || { level: 'unknown' as StatusLevel, text: 'Unknown' };
/** The state of one step. A step that waits is not an approval, so it has its own words. */
export const stepState = (state: string) => (state === 'waiting' ? { level: 'unknown' as StatusLevel, text: 'Not started' } : state === 'done' ? { level: 'healthy' as StatusLevel, text: 'Done' } : runState(state));

export const modeWords = (mode: string) => ({ off: 'Off', ask: 'On, asks first', auto: 'On, runs alone' } as Record<string, string>)[mode] || 'Unknown';
export const fitWords = (fit: string) => ({ strong: 'Fits well', some: 'May fit' } as Record<string, string>)[fit] || 'Weak sign';

/** The actions that fit one kind of event. */
export const actionsFor = (actions: FlowAction[], kind: string) => actions.filter((action) => !action.kinds?.length || action.kinds.includes(kind));

/** Why a workflow may not run alone yet, or an empty text. */
export function aloneBlocked(flow: Pick<Flow, 'actions' | 'clean_runs' | 'can_run_alone'>, actions: FlowAction[], needed: number): string {
  if (flow.can_run_alone) return '';
  if (flow.actions.some((id) => actions.find((action) => action.id === id)?.risk !== 'low')) return 'It has an action that always needs a person.';
  return `${flow.clean_runs} of ${needed} clean approved runs so far.`;
}

export function minutesText(value: number | null | undefined): string {
  if (value === null || value === undefined) return 'Unknown';
  return value < 1 ? 'Under a minute' : `${value.toFixed(value < 10 ? 1 : 0)} min`;
}

export function beforeText(minutes: number | null): string {
  if (minutes === null) return 'Time unknown';
  if (minutes < 60) return `${minutes} min before`;
  return minutes < 2880 ? `${Math.round(minutes / 60)} h before` : `${Math.round(minutes / 1440)} days before`;
}

/** This week next to the week before, in words. */
export function changeText(row: Pick<RoleNumber, 'value' | 'before'>): string {
  if (row.value === null || row.before === null) return '';
  if (row.value === row.before) return 'Same as the week before';
  return `${Math.abs(row.value - row.before)} ${row.value > row.before ? 'more' : 'fewer'} than the week before`;
}

export function numberText(row: Pick<RoleNumber, 'value' | 'money' | 'unit'>): string {
  if (row.value === null) return 'Unknown';
  return row.money ? new Intl.NumberFormat('en-US', { style: 'currency', currency: row.unit || 'USD', maximumFractionDigits: 0 }).format(row.value) : new Intl.NumberFormat('en-US').format(row.value);
}
