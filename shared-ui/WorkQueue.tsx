import Link from 'next/link';
import RelativeTime from './RelativeTime';
import type { QueueItem, Tone } from './types';

const KIND_LABELS: Record<string, string> = {
  approval: 'Approval',
  incident: 'Incident',
  pr_risk: 'PR risk',
  freeze: 'Freeze',
  coverage: 'Coverage',
  rejected: 'Rejected',
  draft: 'Draft',
  waiting: 'In review',
  change: 'Change',
  failed: 'Failed',
  blocked: 'Blocked',
  handover: 'Handover',
};

const KIND_TONES: Record<string, Tone> = {
  approval: 'medium',
  incident: 'high',
  freeze: 'danger',
  coverage: 'medium',
  rejected: 'danger',
  draft: 'medium',
  waiting: 'info',
  change: 'medium',
  failed: 'danger',
  blocked: 'danger',
  handover: 'medium',
};

const URGENCY_RANK: Record<string, number> = {
  freeze: 0,
  incident: 1,
  blocked: 2,
  failed: 3,
  approval: 4,
  waiting: 5,
  handover: 6,
  change: 7,
  pr_risk: 8,
  coverage: 9,
  rejected: 10,
  draft: 11,
};

function badgeTone(item: QueueItem): Tone {
  if (item.kind === 'pr_risk') return item.tone || 'medium';
  return (item.kind && KIND_TONES[item.kind]) || item.tone || 'info';
}

function sevRank(item: QueueItem): number {
  const blob = `${item.title} ${item.meta} ${item.ref || ''}`.toLowerCase();
  if (/\bsev\s*1\b|\bp1\b|critical/.test(blob)) return 0;
  if (/\bsev\s*2\b|\bp2\b/.test(blob)) return 1;
  if (/\bsev\s*3\b|\bp3\b/.test(blob)) return 2;
  if (/\bsla\b|breach/.test(blob)) return 1;
  return 5;
}

export function sortQueueByUrgency(items: QueueItem[]): QueueItem[] {
  return [...items].sort((a, b) => {
    const kindA = URGENCY_RANK[String(a.kind || '').toLowerCase()] ?? 50;
    const kindB = URGENCY_RANK[String(b.kind || '').toLowerCase()] ?? 50;
    if (kindA !== kindB) return kindA - kindB;
    const sev = sevRank(a) - sevRank(b);
    if (sev !== 0) return sev;
    const atA = a.at ? Date.parse(a.at) : 0;
    const atB = b.at ? Date.parse(b.at) : 0;
    return atA - atB;
  });
}

function primaryActionLabel(item: QueueItem): string {
  const kind = String(item.kind || '').toLowerCase();
  const action = (item.action || '').toLowerCase();
  if (kind === 'incident' || action.includes('ack')) return 'Ack';
  if (kind === 'approval' || action.includes('approve') || action.includes('review')) return 'Approve';
  return item.action || 'Open';
}

export default function WorkQueue({
  items,
  loading = false,
  emptyTitle = "You're all caught up",
  emptyBody = 'New approvals, incidents, and risky merges will show up here.',
  emptyPresentation = 'success',
  error = '',
  onRetry,
  onPrimaryAction,
  sortByUrgency = true,
}: {
  items: QueueItem[];
  loading?: boolean;
  emptyTitle?: string;
  emptyBody?: string;
  emptyPresentation?: 'success' | 'scope' | 'empty';
  error?: string;
  onRetry?: () => void;
  onPrimaryAction?: (item: QueueItem) => void | Promise<void>;
  sortByUrgency?: boolean;
}) {
  if (loading) {
    return (
      <div className="ig-home-panel ig-home-queue" aria-busy="true">
        {[0, 1, 2].map((key) => (
          <div key={key} className="ig-home-queue__row ig-home-queue__row--skeleton">
            <span className="ig-skeleton ig-skeleton--badge" />
            <span className="ig-skeleton ig-skeleton--line" />
            <span className="ig-skeleton ig-skeleton--button" />
          </div>
        ))}
      </div>
    );
  }

  if (error) {
    return (
      <div className="ig-home-panel ig-home-empty ig-home-empty--plain" role="alert">
        <div>
          <strong>Work could not be loaded</strong>
          <p>{error}</p>
          {onRetry ? (
            <button type="button" className="btn btn-secondary btn-sm" onClick={onRetry}>
              Retry
            </button>
          ) : null}
        </div>
      </div>
    );
  }

  if (items.length === 0) {
    return (
      <div className={`ig-home-panel ig-home-empty${emptyPresentation === 'success' ? '' : ' ig-home-empty--plain'}`}>
        {emptyPresentation === 'success' ? (
          <span className="ig-home-empty__icon" aria-hidden>
            <svg viewBox="0 0 24 24">
              <path d="M20 6 9 17l-5-5" />
            </svg>
          </span>
        ) : null}
        <div>
          <strong>{emptyTitle}</strong>
          <p>{emptyBody}</p>
        </div>
      </div>
    );
  }

  const ordered = sortByUrgency ? sortQueueByUrgency(items) : items;

  return (
    <ul className="ig-home-panel ig-home-queue ig-home-queue--cards-mobile">
      {ordered.map((item) => {
        const tone = badgeTone(item);
        const primary = primaryActionLabel(item);
        const canMutate = Boolean(onPrimaryAction) && (primary === 'Ack' || primary === 'Approve');
        return (
          <li key={item.id} className="ig-home-queue__item">
            <div className="ig-home-queue__row">
              <span className={`ig-badge ig-badge--${tone}`}>{(item.kind && KIND_LABELS[item.kind]) || 'Update'}</span>
              <Link href={item.href} className="ig-home-queue__body">
                <span className="ig-home-queue__title">{item.title}</span>
                <span className="ig-home-queue__meta">{item.meta}</span>
              </Link>
              <span className="ig-home-queue__ref">
                {item.ref ? <code>{item.ref}</code> : null}
                {item.at ? (
                  <span>
                    <RelativeTime value={item.at} />
                  </span>
                ) : null}
              </span>
              <span className="ig-home-queue__actions">
                {canMutate ? (
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    onClick={() => void onPrimaryAction?.(item)}
                  >
                    {primary}
                  </button>
                ) : null}
                <Link href={item.href} className="ig-home-queue__action">
                  {canMutate ? 'Open' : primary}
                </Link>
              </span>
            </div>
          </li>
        );
      })}
    </ul>
  );
}
