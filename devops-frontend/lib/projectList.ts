export type ProjectStatus = 'active' | 'inactive' | 'archived';
export type ProjectService = { cloud: string; service: string };
export type ApprovalRule = { environment: string; require_manager_approval: boolean; require_devops_approval: boolean };
export type TeamAccess = { team_id: number; team_name?: string; team_slug?: string; environments: string[] };
export type TeamOption = { id: number; name: string; slug: string; team_type?: string };

export type Project = {
  id: number;
  name: string;
  code: string;
  description: string;
  status: ProjectStatus;
  onboarding_stage?: string;
  ready_for_requests?: boolean;
  next_action?: string;
  owner_team_id?: number | null;
  owner_team?: string;
  environments: string[];
  clouds: string[];
  services: ProjectService[];
  team_access: TeamAccess[];
  approval_rules: ApprovalRule[];
};

/** The part of a project that the side panel changes. */
export type ProjectEdit = Pick<Project, 'name' | 'description' | 'status' | 'services' | 'team_access' | 'approval_rules'> & { owner_team_id: number | null };

/** An empty list can come as null. */
export function readProject(project: Project): Project {
  return { ...project, environments: project.environments || [], clouds: project.clouds || [], services: project.services || [], team_access: project.team_access || [], approval_rules: project.approval_rules || [] };
}

const CLOUD_NAMES: Record<string, string> = { aws: 'AWS', azure: 'Azure', gcp: 'Google Cloud' };
export const cloudName = (cloud: string) => CLOUD_NAMES[cloud.toLowerCase()] || cloud;
export const plural = (count: number, word: string) => `${count} ${word}${count === 1 ? '' : 's'}`;

/** "49 on Google Cloud, 2 on AWS" */
export function servicesText(services: ProjectService[]): string {
  const counts = new Map<string, number>();
  for (const { cloud } of services) counts.set(cloud, (counts.get(cloud) || 0) + 1);
  return [...counts].map(([cloud, count]) => `${count} on ${cloudName(cloud)}`).join(', ') || 'None yet';
}

/** "Manager for 2 of 3" */
export function approvalText(rules: ApprovalRule[]): string {
  if (rules.length === 0) return 'Unknown';
  const managed = rules.filter((rule) => rule.require_manager_approval).length;
  if (managed === 0) return 'No manager needed';
  return managed === rules.length ? 'Manager for all' : `Manager for ${managed} of ${rules.length}`;
}

export function approversOf(rule: ApprovalRule): string {
  if (rule.require_manager_approval) return rule.require_devops_approval ? 'Manager and DevOps' : 'Manager';
  return rule.require_devops_approval ? 'DevOps' : 'Final approval only';
}

const STAGES: Record<string, string> = { created: 'Created', configured: 'Configured', ready: 'Ready', inactive: 'Inactive', archived: 'Archived' };

export function stageOf(project: Pick<Project, 'onboarding_stage'>): { text: string; tone: 'low' | 'medium' | 'muted' } {
  const stage = project.onboarding_stage || '';
  return { text: STAGES[stage] || 'Unknown', tone: stage === 'ready' ? 'low' : isOnboarding(project) ? 'medium' : 'muted' };
}

/** A ready, inactive or archived project is not being set up any more. */
function isOnboarding({ onboarding_stage: stage }: Pick<Project, 'onboarding_stage'>): boolean {
  return stage === 'created' || stage === 'configured';
}

/** "1 project, 1 ready, 0 still onboarding" */
export function summaryText(projects: Pick<Project, 'onboarding_stage' | 'ready_for_requests'>[]): string {
  return `${plural(projects.length, 'project')}, ${projects.filter((one) => one.ready_for_requests).length} ready, ${projects.filter(isOnboarding).length} still onboarding`;
}

const sameService = (a: ProjectService, b: ProjectService) => a.cloud === b.cloud && a.service === b.service;
const without = (list: ProjectService[], others: ProjectService[]) => list.filter((one) => !others.some((other) => sameService(one, other)));
const sortServices = (list: ProjectService[]) => [...list].sort((a, b) => a.cloud.localeCompare(b.cloud) || a.service.localeCompare(b.service));

/** Adds the service, or takes it out when it is there. The order stays the same, so adding it back is no change. */
export function flipService(list: ProjectService[], one: ProjectService): ProjectService[] {
  const rest = without(list, [one]);
  return sortServices(rest.length === list.length ? [...list, one] : rest);
}

export function editOf(project: Project): ProjectEdit {
  return {
    name: project.name,
    description: project.description || '',
    status: project.status,
    owner_team_id: project.owner_team_id || null,
    services: sortServices(project.services),
    team_access: project.team_access.map(({ team_id, environments }) => ({ team_id, environments: [...environments] })),
    approval_rules: project.approval_rules.map((rule) => ({ ...rule })),
  };
}

export const sameEdit = (a: ProjectEdit, b: ProjectEdit) => JSON.stringify(a) === JSON.stringify(b);

/**
 * A save replaces the whole project. So everything that the person did not change here comes from
 * `latest`, the project as it is on the server now, and another person's work is not undone.
 */
export function saveBody(opened: ProjectEdit, edited: ProjectEdit, latest: Project) {
  const body: ProjectEdit = editOf(latest);
  const take = <K extends keyof ProjectEdit>(key: K) => {
    if (JSON.stringify(edited[key]) !== JSON.stringify(opened[key])) body[key] = edited[key];
  };
  (Object.keys(body) as (keyof ProjectEdit)[]).forEach(take);
  body.services = sortServices([...without(latest.services, without(opened.services, edited.services)), ...without(without(edited.services, opened.services), latest.services)]);
  const has = (list: ProjectService[], cloud: string) => list.some((one) => one.cloud === cloud);
  // A cloud joins with its first service, and leaves when this person takes out its last one.
  const clouds = latest.clouds.filter((cloud) => has(body.services, cloud) || !has(opened.services, cloud));
  const exists = (environment: string) => latest.environments.includes(environment);
  return {
    ...body,
    name: body.name.trim(),
    code: latest.code,
    environments: latest.environments,
    clouds: [...new Set([...clouds, ...body.services.map((one) => one.cloud)])],
    team_access: body.team_access.map((team) => ({ ...team, environments: team.environments.filter(exists) })).filter((team) => team.environments.length > 0),
    approval_rules: body.approval_rules.filter((rule) => exists(rule.environment)),
  };
}
