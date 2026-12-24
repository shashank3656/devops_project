import { Button, ButtonLink, Status, canActFromQueue, queueActionLabel, sortQueueByUrgency, type QueueItem, type StatusLevel } from '@infragate/ui';
import type { OverviewGap } from '../lib/overviewGaps';
import ScopedLink from './ScopedLink';

const LEVELS: Record<string, [StatusLevel, string]> = {
  freeze: ['critical', 'Freeze'],
  incident: ['critical', 'Incident'],
  blocked: ['critical', 'Blocked'],
  failed: ['critical', 'Failed'],
  approval: ['warning', 'Approval'],
  coverage: ['warning', 'Coverage'],
  handover: ['warning', 'Handover'],
  change: ['warning', 'Change'],
  pr_risk: ['warning', 'Pull request'],
  rejected: ['warning', 'Rejected'],
  draft: ['info', 'Draft'],
  waiting: ['info', 'In review'],
};

/** What to do next: why each thing is here, and one button. */
export function DoNext({ items, onAct }: { items: QueueItem[]; onAct: (item: QueueItem) => void }) {
  return (
    <ul className="do-next">
      {sortQueueByUrgency(items).map((item, index) => {
        const [level, kind] = LEVELS[item.kind || ''] || ['info', 'Update'];
        const look = index === 0 ? 'primary' : 'secondary';
        return (
          <li key={item.id}>
            <Status level={level}>{kind}</Status>
            <div className="do-next__text">
              <ScopedLink href={item.href}>{item.title}</ScopedLink>
              <p>{[item.reason, item.meta].filter(Boolean).join(' · ')}</p>
            </div>
            {item.ref ? <code>{item.ref}</code> : null}
            {canActFromQueue(item) ? (
              <Button look={look} aria-label={`Acknowledge ${item.title}`} onClick={() => onAct(item)}>Acknowledge</Button>
            ) : (
              <ButtonLink look={look} href={item.href} aria-label={`${queueActionLabel(item)} ${item.title}`}>{queueActionLabel(item)}</ButtonLink>
            )}
          </li>
        );
      })}
    </ul>
  );
}

export function GapsToClose({ gaps, loading, scoped }: { gaps: OverviewGap[]; loading: boolean; scoped: (href: string) => string }) {
  return (
    <ul className="gaps" aria-busy={loading}>
      {gaps.map((gap) => {
        const known = !loading && gap.count !== null;
        return (
          <li key={gap.key}>
            <ScopedLink href={scoped(gap.href)}>{gap.label}</ScopedLink>
            <span className="gaps__count">{loading ? 'Loading…' : gap.count === null ? 'Unknown' : gap.total ? `${gap.count} of ${gap.total}` : gap.count}</span>
            <span className={`gaps__bar${known ? '' : ' gaps__bar--unknown'}`} aria-hidden>
              {known && gap.total ? <i style={{ width: `${Math.min(100, ((gap.count || 0) / gap.total) * 100)}%` }} /> : null}
            </span>
            {known ? null : <small>{loading ? '' : gap.detail}</small>}
          </li>
        );
      })}
    </ul>
  );
}
