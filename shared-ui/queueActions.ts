import type { QueueItem } from './types';

/** Acknowledging an incident is the only action safe to take straight from a list. */
export function canActFromQueue(item: QueueItem): boolean {
  const kind = String(item.kind || '').toLowerCase();
  return kind === 'incident' || /\back/i.test(item.action || '');
}

/** Approvals always say Review: the decision belongs beside the evidence, not in a list. */
export function queueActionLabel(item: QueueItem): string {
  if (canActFromQueue(item)) return 'Ack';
  const kind = String(item.kind || '').toLowerCase();
  const action = item.action || '';
  if (kind === 'approval' || /approve|review/i.test(action)) return 'Review';
  return action || 'Open';
}

/** Highest risk, then nearest deadline, then oldest: the same order as the Approvals page. */
export function compareRankedItems(a: QueueItem, b: QueueItem): number {
  const time = (value?: string) => (value ? Date.parse(value) || Infinity : Infinity);
  const steps = [
    [a.rank || 5, b.rank || 5],
    [time(a.due_at), time(b.due_at)],
    [time(a.at), time(b.at)],
  ];
  const step = steps.find(([left, right]) => left !== right);
  return step ? (step[0] < step[1] ? -1 : 1) : 0;
}
