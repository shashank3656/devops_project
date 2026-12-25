/** Suggested alert rule changes (SHA-85). The server counts and decides; this file only puts it into words. */

export interface PastAlert {
  started_at: string;
  minutes: number | null;
  outcome: 'acted' | 'alone' | 'open' | 'unknown';
  quiet: boolean;
  incident_id?: number;
  incident_number?: string;
}

export interface AlertSuggestion {
  id: number;
  title: string;
  service: string;
  service_id: number;
  environment: string;
  change: 'wait' | 'notice';
  wait_minutes?: number;
  text: string;
  fired: number;
  days: number;
  recovered_alone: number;
  incidents: number;
  acted: number;
  unknown: number;
  quieted: number;
  missed: number;
  past: PastAlert[];
  can_decide: boolean;
  rejected?: { reason: string; by: string; at: string };
}

export interface AlertSuggestions {
  suggestions: AlertSuggestion[];
  rejected: AlertSuggestion[];
  alerts: number;
  too_little: number;
  kept_as_is: number;
  period_days: number;
}

const list = (value: unknown): AlertSuggestion[] => (Array.isArray(value) ? value : []);
const count = (value: unknown): number => (typeof value === 'number' ? value : 0);

export function readSuggestions(raw: Partial<AlertSuggestions>): AlertSuggestions {
  return {
    suggestions: list(raw.suggestions),
    rejected: list(raw.rejected),
    alerts: count(raw.alerts),
    too_little: count(raw.too_little),
    kept_as_is: count(raw.kept_as_is),
    period_days: count(raw.period_days) || 90,
  };
}

const alerts = (n: number) => `${n} ${n === 1 ? 'alert' : 'alerts'}`;

/** What to do, short enough for a title. */
export const changeTitle = (item: Pick<AlertSuggestion, 'change' | 'wait_minutes'>) =>
  item.change === 'wait' ? `Wait ${item.wait_minutes} more minutes before alerting` : 'Keep it as a notice, without an incident';

export const outcomeWords = (past: Pick<PastAlert, 'outcome'>) =>
  ({ acted: 'Somebody acted', alone: 'Recovered with nobody acting', open: 'Still open', unknown: 'Unknown' })[past.outcome] || 'Unknown';

export const lengthWords = (minutes: number | null) => (minutes === null ? 'Unknown' : minutes < 1 ? 'Under 1 min' : minutes < 120 ? `${minutes} min` : `${Math.round(minutes / 60)} h`);

export const underNewRule = (item: Pick<AlertSuggestion, 'change'>, past: Pick<PastAlert, 'quiet'>) =>
  past.quiet ? (item.change === 'wait' ? 'Would not have fired' : 'No incident') : item.change === 'wait' ? 'Would still fire' : 'No change';

export const evidenceRows = (item: AlertSuggestion): [string, string][] => [
  ['Fired', `${item.fired} times in ${item.days} days`],
  ['Recovered with nobody acting', `${item.recovered_alone} of ${item.fired} (${Math.round((item.recovered_alone / item.fired) * 100)}%)`],
  ['Incidents it opened', `${item.incidents}, and somebody acted on ${item.acted}`],
  [item.change === 'wait' ? 'Would not have fired' : 'Would not have opened an incident', `${item.quieted} of ${item.fired}`],
  ['Real incidents missed', String(item.missed)],
  ...(item.unknown ? ([['Length not recorded', `${alerts(item.unknown)}, counted as still firing`]] as [string, string][]) : []),
];

/** The change as text for the person who edits the rule in the monitoring tool. */
export function exportText(item: AlertSuggestion): string {
  const how =
    item.change === 'wait'
      ? [`Add ${item.wait_minutes} minutes to the time the problem must last before the alert fires.`, `Prometheus: add ${item.wait_minutes}m to the rule's "for".`, `Grafana: add ${item.wait_minutes}m to the rule's pending period.`]
      : ['Send this alert to a channel people read when they have time, and stop sending it to the portal as an incident.'];
  return [
    `Alert: ${item.title}`,
    `Service: ${item.service}${item.environment ? ` (${item.environment})` : ''}`,
    '',
    `Change: ${changeTitle(item)}`,
    ...how,
    '',
    'Evidence:',
    ...evidenceRows(item).map(([name, value]) => `- ${name}: ${value}`),
    ...(item.change === 'wait' ? [`- Cost: a real problem would be reported ${item.wait_minutes} minutes later`] : []),
  ].join('\n');
}

export function pageHeading(data: AlertSuggestions | null): string {
  const n = data?.suggestions.length || 0;
  return n ? `${alerts(n)} could be quieter` : 'Alert suggestions';
}

/** Says what was looked at, so an empty page is not taken for a healthy one. */
export function checkedWords(data: AlertSuggestions): string {
  if (!data.alerts) return `No alert reached the portal in the last ${data.period_days} days.`;
  const parts = [`${alerts(data.alerts)} fired in the last ${data.period_days} days.`];
  if (data.too_little) parts.push(`${data.too_little} ${data.too_little === 1 ? 'has' : 'have'} too little history: at least 5 times over a week is needed.`);
  if (data.kept_as_is) parts.push(`${data.kept_as_is} ${data.kept_as_is === 1 ? 'has' : 'have'} no safe change, or already ${data.kept_as_is === 1 ? 'works' : 'work'} well.`);
  return parts.join(' ');
}
