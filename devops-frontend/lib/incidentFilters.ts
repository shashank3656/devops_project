import { incidentStateValue, severityToPriority } from './itsm.ts';
import { environmentMatches } from './operationalViews.ts';

type Filterable = {
  id: number;
  incident_number?: string;
  request_id: number;
  severity: string;
  status: string;
  summary: string;
  request_env?: string;
  request_team?: string;
  team_name?: string;
  request_service?: string;
  owner_user_id?: number | null;
  owner_username?: string;
  created_at?: string;
};

export type IncidentFilters = {
  requestId: number | null;
  /** One value or a comma list, such as "p1,p2". */
  severity: string;
  status: string;
  environment: string;
  /** "mine" or the name of a team. */
  team: string;
  mine: boolean;
  unassigned: boolean;
  words: string;
};

const oneOf = (list: string, value: string, read: (item: string) => string) => !list || list.split(',').some((item) => read(item.trim()) === value);

/** The one rule for which incidents a set of filters shows. Links, saved views and counts all use it. */
export function incidentMatches(incident: Filterable, filters: IncidentFilters, myTeams: Set<string>, me: string): boolean {
  if (filters.requestId && incident.request_id !== filters.requestId) return false;
  if (!oneOf(filters.severity, severityToPriority(incident.severity), (item) => item)) return false;
  if (!oneOf(filters.status, incidentStateValue(incident.status), incidentStateValue)) return false;
  if (!environmentMatches(incident.request_env, filters.environment)) return false;
  const team = (incident.team_name || incident.request_team || '').trim();
  if (filters.team === 'mine') {
    if (!team || !myTeams.has(team)) return false;
  } else if (filters.team && team.toLowerCase() !== filters.team.toLowerCase()) return false;
  if (filters.mine) {
    const owner = (incident.owner_username || '').trim().toLowerCase();
    if (!owner || owner !== me.toLowerCase()) return false;
  }
  if (filters.unassigned && (incident.owner_user_id || incident.owner_username)) return false;
  const words = filters.words.trim().toLowerCase();
  if (!words) return true;
  const text = [incident.incident_number, `INC${String(incident.id).padStart(7, '0')}`, incident.summary, incident.request_service, team, incident.owner_username].join(' ').toLowerCase();
  return words.split(/\s+/).every((word) => text.includes(word));
}

export function sortIncidents<T extends Filterable>(incidents: T[], sort: string): T[] {
  if (sort === 'priority') return [...incidents].sort((a, b) => severityToPriority(a.severity).localeCompare(severityToPriority(b.severity)));
  if (sort === 'oldest') return [...incidents].sort((a, b) => (Date.parse(a.created_at || '') || Infinity) - (Date.parse(b.created_at || '') || Infinity));
  return incidents;
}
