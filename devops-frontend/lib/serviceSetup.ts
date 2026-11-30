export type ServiceSetupStepKey = 'owner' | 'repository' | 'monitoring' | 'oncall' | 'deployment';

export type ServiceSetupFields = {
  id?: number;
  service?: string;
  team?: string;
  repo?: string;
  environment?: string;
  project_id?: number;
  grafana_uid?: string;
  dashboard_url?: string;
  metrics_url?: string;
  promql?: string;
  runbook_url?: string;
  support_team?: string;
  escalation_route?: string;
};

export type ServiceSetupStep = {
  key: ServiceSetupStepKey;
  label: string;
  detail: string;
  done: boolean;
  mandatory: boolean;
  href: string;
  actionLabel: string;
};

export type ServiceSetupOptional = {
  key: string;
  label: string;
  done: boolean;
  href: string;
};

export type PlatformSetupStep = {
  key: string;
  label: string;
  href: string;
  done: boolean;
  detail: string;
};

function assigned(value?: string): string {
  return (value || '').trim();
}

export function serviceHasOwner(item: ServiceSetupFields): boolean {
  const team = assigned(item.team);
  return Boolean(team) && team.toLowerCase() !== 'unknown';
}

export function serviceHasRepo(item: ServiceSetupFields): boolean {
  return Boolean(assigned(item.repo));
}

export function serviceHasEnvironment(item: ServiceSetupFields): boolean {
  const value = assigned(item.environment).toLowerCase();
  return Boolean(value) && value !== 'unspecified' && value !== 'unknown';
}

export function serviceHasMonitoring(item: ServiceSetupFields): boolean {
  return Boolean(assigned(item.grafana_uid) || assigned(item.dashboard_url) || assigned(item.metrics_url) || assigned(item.promql));
}

export function serviceHasDeployment(item: ServiceSetupFields): boolean {
  return serviceHasRepo(item) && serviceHasEnvironment(item);
}

/** On-call coverage only counts once an owner team is assigned. */
export function serviceHasOnCall(item: ServiceSetupFields, onCallReady: boolean): boolean {
  return serviceHasOwner(item) && onCallReady;
}

export function serviceConfigHref(item: ServiceSetupFields, focus = ''): string {
  const id = item.id || 0;
  if (!id) return '/services/new';
  const params = new URLSearchParams({ tab: 'configuration' });
  if (focus) params.set('focus', focus);
  return `/services/${id}?${params.toString()}`;
}

export function deploymentSetupHref(item: ServiceSetupFields): string {
  const id = item.id || 0;
  // Keep deployment setup on the service record (same pattern as repository), not a bare onboard form.
  if (id > 0) {
    if (!serviceHasEnvironment(item)) return serviceConfigHref(item, 'environment');
    if (!serviceHasRepo(item)) return serviceConfigHref(item, 'repo');
    return serviceConfigHref(item, 'deployment');
  }
  const params = new URLSearchParams();
  if (item.project_id) params.set('project_id', String(item.project_id));
  const repo = assigned(item.repo);
  if (repo) params.set('repo', repo);
  const query = params.toString();
  return query ? `/deploy-intelligence/onboard?${query}` : '/deploy-intelligence/onboard';
}

export function certificateSetupHref(item: ServiceSetupFields): string {
  const id = item.id || 0;
  const params = new URLSearchParams();
  if (id > 0) params.set('service_id', String(id));
  if (item.project_id) params.set('project_id', String(item.project_id));
  const environment = assigned(item.environment);
  if (environment && environment.toLowerCase() !== 'unspecified') {
    params.set('environment', environment);
  }
  const query = params.toString();
  return query ? `/certificates/new?${query}` : '/certificates/new';
}

export function serviceNeedsSetup(item: ServiceSetupFields, onCallReady = true): boolean {
  return (
    !serviceHasOwner(item) ||
    !serviceHasRepo(item) ||
    !serviceHasMonitoring(item) ||
    !serviceHasOnCall(item, onCallReady) ||
    !serviceHasDeployment(item)
  );
}

export function buildServiceSetupSteps(item: ServiceSetupFields, onCallReady = false): ServiceSetupStep[] {
  const id = item.id || 0;
  const projectId = item.project_id || 0;
  const hasOwner = serviceHasOwner(item);
  const hasOnCall = serviceHasOnCall(item, onCallReady);
  return [
    {
      key: 'owner',
      label: 'Owner',
      detail: hasOwner ? assigned(item.team) : 'Assign the service owner team',
      done: hasOwner,
      mandatory: true,
      href: serviceConfigHref(item, 'owner'),
      actionLabel: 'Assign owner',
    },
    {
      key: 'repository',
      label: 'Repository',
      detail: serviceHasRepo(item) ? assigned(item.repo) : 'Connect the source repository',
      done: serviceHasRepo(item),
      mandatory: true,
      href: serviceConfigHref(item, 'repo'),
      actionLabel: 'Connect repository',
    },
    {
      key: 'monitoring',
      label: 'Monitoring',
      detail: serviceHasMonitoring(item) ? 'Dashboard or metrics linked' : 'Link a dashboard or metrics endpoint',
      done: serviceHasMonitoring(item),
      mandatory: true,
      href: serviceConfigHref(item, 'monitoring'),
      actionLabel: 'Link monitoring',
    },
    {
      key: 'oncall',
      label: 'On-call',
      detail: !hasOwner
        ? 'Assign an owner team before on-call'
        : hasOnCall
          ? 'Project teams are on the roster'
          : 'Assign on-call coverage for this project',
      done: hasOnCall,
      mandatory: true,
      href: !hasOwner
        ? serviceConfigHref(item, 'owner')
        : projectId
          ? `/on-call/onboard?project_id=${projectId}`
          : '/on-call/onboard',
      actionLabel: !hasOwner ? 'Assign owner' : 'Assign on-call',
    },
    {
      key: 'deployment',
      label: 'Deployment configuration',
      detail: serviceHasDeployment(item)
        ? 'Repository and environment are recorded for delivery'
        : !serviceHasEnvironment(item)
          ? 'Record the monitored environment'
          : 'Connect delivery configuration',
      done: serviceHasDeployment(item),
      mandatory: true,
      href: deploymentSetupHref(item),
      actionLabel: !serviceHasEnvironment(item) ? 'Set environment' : 'Configure deployment',
    },
  ];
}

export function buildServiceSetupOptional(item: ServiceSetupFields): ServiceSetupOptional[] {
  const id = item.id || 0;
  return [
    {
      key: 'runbook',
      label: 'Runbook',
      done: Boolean(assigned(item.runbook_url)),
      href: id ? serviceConfigHref(item, 'runbook') : '/runbooks/new',
    },
    {
      key: 'support',
      label: 'Support and escalation',
      done: Boolean(assigned(item.support_team) || assigned(item.escalation_route)),
      href: id ? serviceConfigHref(item, 'support') : '/services/new',
    },
    {
      key: 'jira',
      label: 'Jira project mapping',
      done: false,
      href: '/integrations/jira',
    },
    {
      key: 'certificates',
      label: 'Certificates and domains',
      done: false,
      href: certificateSetupHref(item),
    },
  ];
}

export type PlatformSetupFlags = {
  hasProject: boolean;
  hasCloud: boolean;
  hasBilling: boolean;
  hasCluster: boolean;
  hasScans: boolean;
};

/**
 * Derive platform setup completion from live API payloads (and optional workspace scope).
 * Completion is server-driven — not browser-local progress.
 */
export function resolvePlatformSetupFlags(input: {
  projectsBody?: unknown;
  cloudBody?: unknown;
  costBody?: unknown;
  k8sBody?: unknown;
  servicesBody?: unknown;
  findingsBody?: unknown;
  /** Workspace scope project id, when the user already selected a project. */
  scopedProjectId?: string | number | null;
  /** Incomplete service setup row may already carry a project_id. */
  setupProjectId?: string | number | null;
}): PlatformSetupFlags {
  const projectsBody = asRecord(input.projectsBody);
  const cloudBody = asRecord(input.cloudBody);
  const costBody = asRecord(input.costBody);
  const k8sBody = asRecord(input.k8sBody);
  const servicesBody = asRecord(input.servicesBody);
  const findingsBody = asRecord(input.findingsBody);

  const projects = Array.isArray(projectsBody.projects) ? projectsBody.projects : [];
  const cloudAccounts = Array.isArray(cloudBody.accounts)
    ? cloudBody.accounts
    : Array.isArray(cloudBody.cloud_accounts)
      ? cloudBody.cloud_accounts
      : [];
  const connections = Array.isArray(k8sBody.connections)
    ? k8sBody.connections
    : Array.isArray(k8sBody.items)
      ? k8sBody.items
      : [];
  const summaryTotal = typeof servicesBody.total === 'number' ? servicesBody.total : null;
  const scopedProjectId = String(input.scopedProjectId ?? '').trim();
  const setupProjectId = Number(input.setupProjectId) || 0;
  const hasBilling = Boolean(
    costBody && (
      (typeof costBody.total === 'number' && costBody.total > 0) ||
      (typeof costBody.month_total === 'number' && costBody.month_total > 0) ||
      (Array.isArray(costBody.projects) && costBody.projects.length > 0) ||
      (Array.isArray(costBody.accounts) && costBody.accounts.length > 0) ||
      Boolean(costBody.has_import || costBody.imported)
    ),
  );
  const findings = Array.isArray(findingsBody.findings)
    ? findingsBody.findings
    : Array.isArray(findingsBody.items)
      ? findingsBody.items
      : [];
  const findingsTotal =
    typeof findingsBody.total === 'number'
      ? findingsBody.total
      : typeof findingsBody.total_count === 'number'
        ? findingsBody.total_count
        : findings.length;
  const hasScans = Boolean(
    findingsTotal > 0 ||
    findingsBody.connected === true ||
    findingsBody.has_scans === true ||
    findingsBody.scanner_connected === true,
  );

  return {
    hasProject:
      projects.length > 0 ||
      scopedProjectId !== '' ||
      setupProjectId > 0 ||
      (summaryTotal !== null && summaryTotal > 0),
    hasCloud: cloudAccounts.length > 0,
    hasBilling,
    hasCluster: connections.length > 0,
    hasScans,
  };
}

export function buildPlatformSetupSteps(flags: PlatformSetupFlags & {
  href: (path: string) => string;
}): PlatformSetupStep[] {
  return [
    {
      key: 'project',
      label: 'Project',
      href: flags.hasProject ? flags.href('/projects') : '/projects/new',
      done: flags.hasProject,
      detail: flags.hasProject ? 'Project is onboarded' : 'Team and environments',
    },
    {
      key: 'cloud',
      label: 'Cloud account',
      href: flags.href('/cloud-accounts'),
      done: flags.hasCloud,
      detail: flags.hasCloud ? 'Cloud account connected' : 'Connect AWS to see your resources.',
    },
    {
      key: 'billing',
      label: 'Billing import',
      href: flags.href('/cost'),
      done: flags.hasBilling,
      detail: flags.hasBilling ? 'Billing data imported' : 'Upload an AWS Cost and Usage Report (CUR 2.0) to see spend.',
    },
    {
      key: 'cluster',
      label: 'Cluster',
      href: flags.href('/k8s'),
      done: flags.hasCluster,
      detail: flags.hasCluster ? 'Cluster connected' : 'Connect a Kubernetes cluster',
    },
    {
      key: 'scans',
      label: 'Scans',
      href: flags.href('/security/findings'),
      done: flags.hasScans,
      detail: flags.hasScans ? 'Scanner reporting' : 'Connect a scanner to see security findings.',
    },
  ];
}

function asRecord(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : {};
}
