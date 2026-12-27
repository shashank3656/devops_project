import type { StatusLevel } from '@infragate/ui';

/** A restart that a second person approves, and the logs around one time. The server decides every rule. */
export interface RestartPreview { copies: number; ready: number; images: string[]; will: string[]; warn: string[]; undo: string }
export interface RestartRun {
  id: number; project_id: number; cluster: string; environment: string; namespace: string; workload: string; reason: string; preview: RestartPreview;
  state: string; result: string; asked_by: string; asked_at: string; decided_by: string; finished_at: string | null; may_decide: boolean; mine: boolean;
}
export interface RestartCluster { connection_id: number; project_id: number; project: string; cluster: string; environment: string; on: boolean; key_name?: string; key_ready: boolean; moved: boolean; most_per_hour: number }
export interface Restarts { on: boolean; clusters: RestartCluster[]; may_ask: number[]; runs: RestartRun[]; waiting: number; admin: boolean; may_stop: boolean }

export interface LogLine { at: string; text: string; level: string }
export interface FailedRequest { at: string; name: string; service: string; ms: number; id: string }
export interface AppLogs {
  lines: LogLine[]; requests: FailedRequest[]; why: string; at: string; link: string; has_logs: boolean; has_requests: boolean; project_id: number; admin: boolean;
  ai?: { summary: string; first_check: string }; ai_note?: string;
}
export interface LogSource { project_id: number; logs_address: string; logs_key: string; logs_query: string; traces_address: string; traces_key: string }

const STATES: Record<string, { level: StatusLevel; text: string }> = {
  waiting: { level: 'warning', text: 'Waits for a second person' }, running: { level: 'info', text: 'Running' }, done: { level: 'healthy', text: 'Worked' }, failed: { level: 'critical', text: 'Failed' },
  refused: { level: 'unknown', text: 'Not approved' }, late: { level: 'unknown', text: 'Nobody answered in time' },
};
export const restartState = (state: string) => STATES[state] || { level: 'unknown' as StatusLevel, text: 'Unknown' };

/** Why a restart can't be asked for on this cluster. An empty text means that it can. */
export function restartClosed(data: Pick<Restarts, 'on' | 'may_ask'>, cluster?: RestartCluster): string {
  if (!data.on) return 'Restarts from OpsTrellis are turned off.';
  if (!cluster?.on) return 'Restarts from OpsTrellis are not allowed for this cluster.';
  if (cluster.moved) return 'The address of this cluster changed. An administrator must allow restarts again.';
  if (!cluster.key_ready) return 'The key for restarts is not set on the server yet.';
  return data.may_ask.includes(cluster.connection_id) ? '' : 'You need write access to this cluster to ask for a restart.';
}

/** The lines as text, with a mark at the time the problem started. */
export function logText(lines: LogLine[], at: string, onlyErrors: boolean): string {
  const start = Date.parse(at);
  let marked = false;
  const out: string[] = [];
  for (const line of lines.filter((one) => !onlyErrors || one.level === 'error')) {
    if (!marked && Date.parse(line.at) >= start) {
      out.push('──── It started here ────');
      marked = true;
    }
    out.push(`${line.at.slice(11, 19)}  ${line.text}`);
  }
  return out.join('\n');
}
