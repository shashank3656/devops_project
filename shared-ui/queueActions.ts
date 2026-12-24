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
