import type { PromotionItem } from './promotions';

export type ReleaseChange = {
  id: number;
  change_number?: string;
  title?: string;
  service?: string;
  environment?: string;
  project_name?: string;
  status?: string;
  risk_level?: string;
  linked_incidents?: number;
  watch_started_at?: string;
  updated_at?: string;
};

export type MergedPullRequest = { repository: string; number: number; title: string; author: string; mergedAt: string; risk: string; url: string; requestId: number };

/** The states of a change that has started to go out. Planned and cancelled changes are not releases. */
const RELEASED: Record<string, { label: string; tone: string }> = {
  implementing: { label: 'Going out', tone: 'info' },
  implemented: { label: 'Being watched', tone: 'info' },
  monitoring: { label: 'Being watched', tone: 'info' },
  resolved: { label: 'Finished', tone: 'low' },
  closed: { label: 'Finished', tone: 'low' },
  failed: { label: 'Failed', tone: 'danger' },
};

export function releaseState(status?: string): { label: string; tone: string } | null {
  return RELEASED[(status || '').trim().toLowerCase()] || null;
}

export function releaseTime(change: ReleaseChange): string {
  return change.watch_started_at || change.updated_at || '';
}

/** Changes that went out, newest first. */
export function releasedChanges<T extends ReleaseChange>(changes: T[]): T[] {
  return changes.filter((change) => releaseState(change.status)).sort((left, right) => (Date.parse(releaseTime(right)) || 0) - (Date.parse(releaseTime(left)) || 0));
}

/** What a request needs before it can move to its next environment. A move that nothing checked is not called Ready. */
export function promotionStep(item: PromotionItem): { label: string; tone: string; kind: 'ready' | 'unchecked' | 'approval' | 'blocked' | 'last' | 'unknown' } {
  if (!item.next_environment) return { label: 'Last environment', tone: 'neutral', kind: 'last' };
  if (!item.gate) return { label: 'Checks Unknown', tone: 'neutral', kind: 'unknown' };
  if (item.gate.status === 'blocked') return { label: 'Blocked', tone: 'danger', kind: 'blocked' };
  if (item.gate.requires_acknowledgement) return { label: 'Needs approval', tone: 'medium', kind: 'approval' };
  if (!item.gate.can_promote) return { label: 'Blocked', tone: 'danger', kind: 'blocked' };
  if (!item.gate.approved && !item.gate.checks.length) return { label: 'No checks set', tone: 'neutral', kind: 'unchecked' };
  return { label: item.gate.approved ? 'Approved' : 'Ready', tone: 'low', kind: 'ready' };
}

/** What somebody can act on comes first. */
export function promotionOrder(left: PromotionItem, right: PromotionItem): number {
  const order = ['ready', 'approval', 'unchecked', 'unknown', 'blocked', 'last'];
  return order.indexOf(promotionStep(left).kind) - order.indexOf(promotionStep(right).kind) || right.request_id - left.request_id;
}

/** The repositories to ask for merges: the ones that have any, latest first. */
export function repositoriesWithMerges(repos: unknown, most = 5): { owner: string; name: string }[] {
  if (!Array.isArray(repos)) return [];
  return repos
    .filter((repo) => repo?.owner && repo?.name && repo.merge_count > 0)
    .sort((left, right) => (Date.parse(right.last_merged_at) || 0) - (Date.parse(left.last_merged_at) || 0))
    .slice(0, most)
    .map((repo) => ({ owner: String(repo.owner), name: String(repo.name) }));
}

export function mergedPullRequests(events: unknown): MergedPullRequest[] {
  if (!Array.isArray(events)) return [];
  return events.map((event) => ({
    repository: `${event.repo_owner || ''}/${event.repo_name || ''}`,
    number: Number(event.pr_number) || 0,
    title: String(event.title || ''),
    author: String(event.author || ''),
    mergedAt: String(event.merged_at || ''),
    risk: String(event.risk_level || '').toLowerCase(),
    url: /^https:\/\//.test(event.pr_url || '') ? String(event.pr_url) : '',
    requestId: Number(event.request_id) || 0,
  }));
}
