export type { SupportAction, SupportArticle } from '@infragate/ui';
import type { SupportArticle } from '@infragate/ui';

import { COST_COPILOT_CHIPS } from './cost';

export const supportQuickPrompts = [
  'How do promotions and gate approvals work?',
  'Where should I look for Kubernetes issues?',
  'How do incidents and runbooks fit together?',
  'How should I use command center and project views?',
  'What do team, owner, assignee, and service mean?',
];

const recordPrompts = {
  incident: ['Why did this start?', 'What changed before it started?', 'Have we seen this before?', 'Is there a runbook for this?'],
  change: ['What does this change do?', 'Who approved it?', 'How do we roll it back?', 'Did it cause an incident?'],
  request: ['What should I check before approving?', 'Does the plan delete anything?', 'What evidence is missing?', 'Were similar releases reverted?'],
};

export function supportQuickPromptsFor(path: string, record?: keyof typeof recordPrompts) {
  if (record) return recordPrompts[record];
  if (path === '/cost' || path.startsWith('/cost/')) {
    return COST_COPILOT_CHIPS;
  }
  if (path === '/dashboard' || path === '/' || path === '/my-work') {
    return [
      'What do team, owner, assignee, and service mean?',
      'Where do my open incidents and awaiting review come from?',
      ...supportQuickPrompts.filter((prompt) => !prompt.startsWith('What do team')),
    ];
  }
  return supportQuickPrompts;
}

export const supportArticles: SupportArticle[] = [
  {
    id: 'ops-glossary',
    category: 'Overview',
    title: 'How these words are used',
    summary: 'Team, person, owner, assignee, service, and resource — short definitions used across Overview and queues.',
    content:
      'A team is the group that owns the work. A person is someone with a portal account. The owner is accountable for the record; the assignee is the person doing the current step. A service is the catalog entry; a resource is one cloud object that belongs to it. Service setup records ownership and delivery links; it is not release approval. Saving a change request is not a deployment, and approval is not execution. Findings exceptions document risk acceptance; they are not cloud access. Kubernetes cost is a breakdown of the cloud bill, never an extra line. Missing data is never shown as a healthy result: incomplete cost shows as Unknown (never $0), and missing scan coverage shows as Unknown (never Secure).',
    keywords: ['glossary', 'team', 'owner', 'assignee', 'service', 'resource', 'disclaimer', 'overview', 'unknown', 'secure', 'coverage'],
    routePrefixes: ['/dashboard', '/my-work', '/services', '/changes', '/security/findings', '/k8s'],
    actions: [
      { label: 'Open Overview', href: '/dashboard' },
    ],
  },
  {
    id: 'promotions-gates',
    category: 'Deployments',
    title: 'Promotions and deployment gates',
    summary: 'Promotion Center manages release movement between environments, and gate approvals control when attention items can proceed.',
    content:
      'Use Promotion Center to move change candidates across environments. If a gate is blocked, promotion cannot continue. If a gate needs attention, approve it first, then promote. Gate Audit and Gate Policies help explain why a promotion is waiting.',
    keywords: ['promotion', 'gate', 'approve gate', 'deployment', 'release'],
    routePrefixes: ['/promotions', '/gate-approvals', '/gate-policies'],
    actions: [
      { label: 'Open promotions', href: '/promotions' },
      { label: 'Open gate audit', href: '/gate-approvals' },
    ],
  },
  {
    id: 'k8s-command-center',
    category: 'Operations',
    title: 'Kubernetes health and command center',
    summary: 'K8s is the page for spotting unhealthy workloads, namespaces, and stuck retries.',
    content:
      'Use K8s for workload, namespace, and cluster summaries. If a retry is stuck, open the retry center from Alerts.',
    keywords: ['k8s', 'kubernetes', 'workload', 'cluster', 'namespace'],
    routePrefixes: ['/k8s', '/workload', '/retry-center'],
    actions: [
      { label: 'Open K8s', href: '/k8s' },
    ],
  },
  {
    id: 'incidents-runbooks',
    category: 'Incidents',
    title: 'Incidents, workspace, and runbooks',
    summary: 'Incidents track active operational events, and Runbooks provide the recovery or response playbooks.',
    content:
      'Use Incidents to create or triage response tickets and Incident Workspace to review timelines and postmortem details. Runbooks are the operational playbooks that support recovery. Start with incidents for active issues and jump to runbooks when you need the execution guidance.',
    keywords: ['incident', 'runbook', 'workspace', 'postmortem', 'response'],
    routePrefixes: ['/incidents', '/incident-workspace', '/runbooks'],
    actions: [
      { label: 'Open incidents', href: '/incidents' },
      { label: 'Open runbooks', href: '/runbooks' },
    ],
  },
  {
    id: 'operating-cost',
    category: 'Cost',
    title: 'Operating cost versus request estimates',
    summary: 'Cost is its own sidebar section. It shows billed AWS spend. Ticket Infracost figures stay on a separate card.',
    content:
      'Open Cost in the sidebar to see the operating bill for onboarded AWS accounts. Enable Cost on an existing account, then ingest billed data or a labelled CUR export. A month with missing data shows Unknown, not zero. Actual and amortized are different columns. Explorer, budgets, anomalies, and CSV use the same window. Missing metrics block rightsizing. Overlapping savings are not summed. Budgets never stop workloads. Request estimates from tickets are not the invoice. Bind an existing Kubernetes cluster under Cost → Kubernetes. Inventory, metrics, allocation, and billing reconciled stay independent. This product does not install OpenCost. Cluster spend is a breakdown of the cloud bill, never an extra line. Ask AI on the overview, Explain this increase on the spend trend or in Explorer, and Explain this recommendation on Optimization open the Cost analysis assistant. It answers from stored CALC-COST calculations and cites those IDs. Cloud account IDs, role details, credentials, emails, and resource identifiers are removed before the request reaches the model. On Cost pages, the suggested questions are Why is spend Unknown? and Why is coverage incomplete?',
    keywords: ['cost', 'bill', 'cur', 'infracost', 'operating spend'],
    routePrefixes: ['/cost'],
    actions: [
      { label: 'Open Cost overview', href: '/cost' },
      { label: 'Open explorer', href: '/cost/explorer' },
      { label: 'Open optimization', href: '/cost/optimization' },
      { label: 'Open budgets and alerts', href: '/cost/budgets' },
      { label: 'Open savings tracking', href: '/cost/savings' },
      { label: 'Open Kubernetes cost', href: '/cost/kubernetes' },
      { label: 'Open data sources', href: '/cost/configuration' },
    ],
  },
  {
    id: 'rollback-credentials',
    category: 'Recovery',
    title: 'Credential audit',
    summary: 'Credential Audit helps catch expiring secrets and certificates before they cause incidents.',
    content:
      'Use Credential Audit to review expiring secrets, certificates, and ownership actions.',
    keywords: ['credentials', 'secret expiry', 'certificate', 'recovery'],
    routePrefixes: ['/credential-audit'],
    actions: [
      { label: 'Open credential audit', href: '/credential-audit' },
    ],
  },
];
