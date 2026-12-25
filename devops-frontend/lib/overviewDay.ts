/** The last 24 hours on the Overview: releases as moments, incidents as the time they were open (SHA-94). */

export type DayIncident = { id: number; number: string; title: string; service: string; environment: string; severity: string; open: boolean; started_at: string; ended_at: string | null };
export type DayRelease = { id: number; number: string; title: string; service: string; environment: string; at: string };
export type OverviewDay = { since: string; now: string; incidents: DayIncident[]; releases: DayRelease[]; unavailable: string[]; partial: boolean };
export type DayRow = { service: string; incidents: DayIncident[]; releases: DayRelease[] };

/** Rows shown before "Show all". */
export const DAY_ROWS = 6;
/** The line for now is not at the edge, so a record that just started can still be seen. */
export const NOW_AT = 95;

const RANK: Record<string, number> = { critical: 0, sev1: 0, p1: 0, high: 1, sev2: 1, p2: 1, medium: 2, sev3: 2, p3: 2 };
export const severityRank = (severity: string) => RANK[severity.trim().toLowerCase()] ?? 3;

export function readOverviewDay(body: unknown): OverviewDay | null {
  const day = body as Partial<OverviewDay> | null;
  if (!day || typeof day !== 'object' || !Date.parse(day.since || '') || !Date.parse(day.now || '')) return null;
  return {
    since: day.since || '',
    now: day.now || '',
    incidents: Array.isArray(day.incidents) ? day.incidents : [],
    releases: Array.isArray(day.releases) ? day.releases : [],
    unavailable: Array.isArray(day.unavailable) ? day.unavailable : [],
    partial: day.partial === true,
  };
}

/** One row for each service, with the most serious first. */
export function dayRows(day: OverviewDay): DayRow[] {
  const rows = new Map<string, DayRow>();
  const row = (service: string) => {
    const name = service.trim() || 'Service unknown';
    const key = name.toLowerCase();
    if (!rows.has(key)) rows.set(key, { service: name, incidents: [], releases: [] });
    return rows.get(key) as DayRow;
  };
  for (const incident of day.incidents) row(incident.service).incidents.push(incident);
  for (const release of day.releases) row(release.service).releases.push(release);
  const weight = (item: DayRow) => Math.min(...item.incidents.map((one) => severityRank(one.severity) + (one.open ? 0 : 4)), 9);
  return [...rows.values()].sort((a, b) => weight(a) - weight(b) || b.releases.length - a.releases.length || a.service.localeCompare(b.service));
}

/** Where a time sits on the chart, from 0 to 100. */
export function dayPosition(day: OverviewDay, time: string): number {
  const from = Date.parse(day.since);
  const share = (Date.parse(time) - from) / (Date.parse(day.now) - from);
  return Math.round(Math.max(0, Math.min(1, share)) * NOW_AT * 100) / 100;
}

/** Whole hours to label under the chart, every four hours, in the reader's own time. */
export function dayTicks(day: OverviewDay): { at: number; label: string }[] {
  const ticks = [];
  const hour = new Date(day.since);
  hour.setMinutes(0, 0, 0);
  for (; hour.getTime() <= Date.parse(day.now); hour.setHours(hour.getHours() + 1)) {
    if (hour.getTime() < Date.parse(day.since) || hour.getHours() % 4) continue;
    const at = dayPosition(day, hour.toISOString());
    if (at < NOW_AT - 5) ticks.push({ at, label: `${String(hour.getHours()).padStart(2, '0')}:00` });
  }
  return ticks;
}

export function minutesWords(minutes: number): string {
  if (minutes < 60) return `${Math.max(1, minutes)} ${minutes <= 1 ? 'minute' : 'minutes'}`;
  const hours = Math.round(minutes / 60);
  if (hours >= 48) return `${Math.round(hours / 24)} days`;
  return `${hours} ${hours === 1 ? 'hour' : 'hours'}`;
}

/**
 * The sentence under the heading. It only says what came first: a release before an incident is not a cause.
 */
export function daySentence(day: OverviewDay | null): string {
  if (!day) return 'What happened in the last 24 hours is unknown. It could not be loaded.';
  if (day.unavailable.includes('incidents')) return 'Whether an incident is open is unknown. Incidents could not be loaded.';
  const open = day.incidents.filter((incident) => incident.open).sort((a, b) => severityRank(a.severity) - severityRank(b.severity) || Date.parse(b.started_at) - Date.parse(a.started_at));
  const first = open[0];
  if (!first) return day.unavailable.length ? 'No incident is open. Releases could not be loaded.' : 'No incident is open.';
  const started = Date.parse(first.started_at);
  const age = minutesWords(Math.floor((Date.parse(day.now) - started) / 60_000));
  const text = `${first.title.trim() || first.number}: open for ${age}.`;
  if (!first.service) return text;
  const before = day.releases
    .filter((release) => release.service.toLowerCase() === first.service.toLowerCase() && (!release.environment || !first.environment || release.environment.toLowerCase() === first.environment.toLowerCase()) && Date.parse(release.at) <= started)
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at))[0];
  return before ? `${text} ${before.number} went out ${minutesWords(Math.floor((started - Date.parse(before.at)) / 60_000))} before it started.` : text;
}

const WORDS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine'];

/** The heading counts the work, and says so when the count is not known. */
export function overviewHeading(count: number | null): string {
  if (count === null) return 'Overview';
  if (count === 0) return 'Nothing needs you now';
  return `${WORDS[count] || count} ${count === 1 ? 'thing needs' : 'things need'} you`;
}
