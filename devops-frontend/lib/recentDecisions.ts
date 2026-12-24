import type { TicketRow } from './requestReview';

const DECIDED = ['in_progress', 'completed', 'rejected'];

/** Requests past approval, newest first. Drafts and requests still waiting are left out. */
export function readRecentDecisions(raw: unknown, limit = 8): TicketRow[] | null {
  const rows = raw && typeof raw === 'object' ? (raw as { requests?: unknown }).requests : null;
  if (!Array.isArray(rows)) return null;
  return (rows as TicketRow[]).filter((row) => row && row.id > 0 && DECIDED.includes(row.status)).slice(0, limit);
}
