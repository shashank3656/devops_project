/** The menu grouped by the work people do (SHA-77). Related pages are tabs of one entry. */
export type MenuTab = { href: string; label: string };
export type MenuEntry = { label: string; tabs: MenuTab[]; /** Pages without a tab that belong here. */ also?: string[]; managersOnly?: boolean };
export type MenuGroup = { title: string; entries: MenuEntry[] };

const tab = (href: string, label: string): MenuTab => ({ href, label });

export const WORK_MENU: MenuGroup[] = [
  {
    title: '',
    entries: [
      { label: 'Overview', tabs: [tab('/dashboard', 'Overview'), tab('/team-overview', 'Team overview'), tab('/getting-started', 'Getting started'), tab('/activity', 'Operator activity')] },
      { label: 'My work', tabs: [tab('/my-work', 'My work')] },
    ],
  },
  {
    title: 'Work',
    entries: [
      {
        label: 'Approvals',
        managersOnly: true,
        tabs: [tab('/approval-center', 'Approvals'), tab('/gate-approvals', 'Promotion history'), tab('/gate-policies', 'Promotion rules'), tab('/approval-sla', 'Approval timing')],
      },
      { label: 'Incidents', tabs: [tab('/incidents', 'Incidents'), tab('/incident-workspace', 'Incident reviews'), tab('/service-desk', 'Service desk')] },
      { label: 'Changes', tabs: [tab('/changes', 'Changes'), tab('/change-calendar', 'Change calendar'), tab('/operations/freezes', 'Deployment freezes')] },
      {
        label: 'Requests',
        tabs: [tab('/tickets', 'Requests'), tab('/my-requests', 'My requests'), tab('/requests/new', 'New request'), tab('/templates', 'Request templates')],
        also: ['/requests'],
      },
      { label: 'Problems', tabs: [tab('/problems', 'Problems')] },
    ],
  },
  {
    title: 'Run',
    entries: [
      { label: 'On-call', tabs: [tab('/on-call', 'On-call'), tab('/on-call/handovers', 'Handovers'), tab('/on-call/projects', 'Schedules')] },
      {
        label: 'Services',
        tabs: [
          tab('/services', 'Service inventory'), tab('/service-map', 'Service map'), tab('/slos', 'SLOs'), tab('/alert-suggestions', 'Alert suggestions'), tab('/external-status', 'External Status'), tab('/certificates', 'Certificates & domains'),
          tab('/connectivity', 'Connectivity'), tab('/connectivity/agents', 'Probe agents'),
        ],
      },
      { label: 'Kubernetes', tabs: [tab('/k8s', 'Kubernetes'), tab('/k8s-failures', 'Kubernetes failures'), tab('/cost/kubernetes', 'Kubernetes cost')] },
      { label: 'Workflows', tabs: [tab('/workflows', 'Workflows')] },
      { label: 'Maintenance', tabs: [tab('/maintenance', 'Maintenance')] },
    ],
  },
  {
    title: 'Deliver',
    entries: [
      { label: 'Projects', tabs: [tab('/projects', 'Projects'), tab('/environments', 'Environments'), tab('/project-operations', 'Project Work'), tab('/my-projects', 'My projects'), tab('/my-teams', 'My teams')] },
      {
        label: 'Releases',
        tabs: [
          tab('/promotions', 'Releases'), tab('/deploy-intelligence', 'Repositories'), tab('/pull-requests', 'Pull requests'), tab('/pipelines', 'Pipelines'), tab('/builds', 'Builds'),
          tab('/gitops-projects', 'GitOps'), tab('/gitops-control', 'GitOps control'), tab('/previews', 'Preview environments'), tab('/release-notes', 'Release notes'),
        ],
      },
      { label: 'Cloud', tabs: [tab('/cloud-accounts', 'Cloud accounts'), tab('/cloud-resources', 'Cloud inventory'), tab('/iam', 'IAM'), tab('/cleanup', 'Cleanup')] },
    ],
  },
  {
    title: 'Improve',
    entries: [
      {
        label: 'Cost',
        tabs: [tab('/cost', 'Cost overview'), tab('/cost/cut', 'Cut my cloud cost'), tab('/cost/explorer', 'Explorer'), tab('/cost/optimization', 'Optimization'), tab('/cost/budgets', 'Budgets & alerts'), tab('/cost/savings', 'Savings'), tab('/cost/configuration', 'Data sources')],
      },
      {
        label: 'Security',
        tabs: [
          tab('/security/check', 'Check my app'), tab('/security/findings', 'Findings'), tab('/security/vulnerabilities', 'Vulnerabilities'), tab('/security/cloud-scan', 'Cloud scan'), tab('/credential-audit', 'Secrets'),
          tab('/evidence', 'Evidence'), tab('/scorecards', 'Scorecards'),
        ],
        also: ['/security/connect-github'],
      },
      { label: 'Knowledge', tabs: [tab('/knowledge', 'Knowledge'), tab('/runbooks', 'Runbooks')] },
    ],
  },
  {
    title: 'Manage',
    entries: [
      {
        label: 'Settings and access',
        tabs: [
          tab('/portal-access', 'Portal Access'), tab('/portal-access/users', 'People'), tab('/portal-access/teams', 'Groups'), tab('/portal-access/sso', 'Sign-in'),
          tab('/integrations', 'Integration health'), tab('/integrations/jira', 'Jira'), tab('/operations/webhooks', 'Webhooks'), tab('/reports-automation', 'Reports and automation'),
          tab('/notification-settings', 'Alert settings'), tab('/approval-notification-analytics', 'Alert analytics'), tab('/retry-center', 'Delivery retries'), tab('/assistant-settings', 'Assistant'),
        ],
      },
    ],
  },
];

const under = (path: string, href: string) => path === href || path.startsWith(`${href}/`);

/** How well a page fits an entry: the length of the longest address that holds it. */
function fit(entry: MenuEntry, path: string): number {
  return Math.max(0, ...[...entry.tabs.map((item) => item.href), ...(entry.also || [])].filter((href) => under(path, href)).map((href) => href.length));
}

/** The tab a page belongs to, or an empty text. */
export function tabFor(tabs: MenuTab[], path: string): string {
  return tabs.filter((item) => under(path, item.href)).sort((a, b) => b.href.length - a.href.length)[0]?.href || '';
}

export type ShownEntry = MenuEntry & { href: string; active: boolean };

/** Only the entries this person may open. An entry opens its first allowed tab, and an empty group is left out. */
export function shownMenu(allowed: (href: string) => boolean, manager: boolean, path: string): { title: string; entries: ShownEntry[] }[] {
  const groups = WORK_MENU.map((group) => ({
    title: group.title,
    entries: group.entries
      .filter((entry) => manager || !entry.managersOnly)
      .map((entry) => ({ ...entry, tabs: entry.tabs.filter((item) => allowed(item.href)) }))
      .filter((entry) => entry.tabs.length > 0)
      .map((entry) => ({ ...entry, href: entry.tabs[0].href, active: false })),
  })).filter((group) => group.entries.length > 0);
  const best = groups.flatMap((group) => group.entries).sort((a, b) => fit(b, path) - fit(a, path))[0];
  if (best && fit(best, path) > 0) best.active = true;
  return groups;
}
