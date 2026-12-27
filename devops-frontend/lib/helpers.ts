import type { StatusLevel } from '@infragate/ui';

/** The parts that draft, join and suggest. Fixed rules decide on the server, and a person confirms each step. */
export interface IncidentAlert { id: number; service: string; environment: string; severity: string; title: string; firing: boolean; why: string; started_at: string; last_at: string; times: number }
export interface IncidentAlerts { alerts: IncidentAlert[]; firing: number; start: { alert_id: number; why: string } | null; may_move: boolean; project_id: number; minutes?: number; may_set?: boolean; new_incident?: { id: number; number: string } }

export interface DraftSource { at: string; kind: string; title: string; text: string }
export interface DraftStep { text: string; source: number }
export interface RunbookAnswer { sources: DraftSource[]; existing: { id: number; title: string; content: string }[]; service: string; too_few?: boolean; draft?: { title: string; steps: DraftStep[] }; note?: string; ai?: boolean }

export interface AccessAdvice { kind: string; reasons: string[]; reply: string; facts: { label: string; value: string }[] }
export interface AccessLine { kind: string; text: string; at: string }

export interface CodeRepository { id: number; name: string; project_id: number; on: boolean }
export interface CodeChange { id: number; title: string; file: string; before: string; after: string; address: string; state: string; created_at: string }
export interface CodeChanges { repositories: CodeRepository[]; changes: CodeChange[]; manager: boolean }
export interface ChangedLine { file: string; line: number; before: string; after: string }
export interface CodePreview { files: string[]; lines: ChangedLine[]; check: string }

export interface CrashFix { advice: { kind: string; title: string; why: string[]; do: string; warn: string; text: string; can_edit: boolean }; place: string; project_id: number; after?: { again: number; words: string } }
export interface TerraformHelp { known_changes: { number: string; title: string; by: string; at: string; link: string }[]; project_id: number; record: string; import?: string; changes?: { key: string; from: string; to: string }[]; effect?: string; steps?: string[]; danger?: boolean }
export interface HelperCount { id: string; label: string; choices: { id: string; label: string; count: number }[] }

const ADVICE: Record<string, { level: StatusLevel; text: string }> = {
  approve: { level: 'healthy', text: 'Approve it' }, less: { level: 'warning', text: 'Ask for less' }, ask: { level: 'warning', text: 'Ask a question first' }, review: { level: 'critical', text: 'Needs a full review' },
};
export const adviceOf = (kind: string) => ADVICE[kind] || { level: 'unknown' as StatusLevel, text: 'Unknown' };

const CHANGES: Record<string, { level: StatusLevel; text: string }> = { opening: { level: 'info', text: 'Is being opened' }, open: { level: 'info', text: 'Open' }, merged: { level: 'healthy', text: 'Merged' }, closed: { level: 'unknown', text: 'Closed' } };
export const changeState = (state: string) => CHANGES[state] || { level: 'unknown' as StatusLevel, text: 'Unknown' };
export const isWaiting = (change: Pick<CodeChange, 'state'>) => change.state === 'open' || change.state === 'opening';

/** The steps as text that a person can edit. */
export const stepsText = (steps: Pick<DraftStep, 'text'>[]) => steps.map((step, index) => `${index + 1}. ${step.text}`).join('\n');

/** An existing runbook keeps its text. The new steps come after it. */
export const addedTo = (content: string, incident: string, steps: string) => `${content.trimEnd()}\n\nFrom ${incident}:\n${steps}`;

/** The two package files of an npm app are changed together, so they are named by the first one. */
export function packageRecord(file: string, name: string): string {
  return `${file.replace(/package-lock\.json$/, 'package.json')} ${name}`;
}

/** Whether we may be able to open a pull request that updates this package. The server decides. */
export const canUpdatePackage = (problem: { package?: string; fixed_version?: string; direct?: boolean; file: string }) => Boolean(problem.package && problem.fixed_version && problem.direct && /(^|\/)package-lock\.json$/.test(problem.file));
