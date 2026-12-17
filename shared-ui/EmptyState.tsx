import type { ReactNode } from 'react';
import Link from 'next/link';

export default function EmptyState({
  title,
  body,
  action,
  icon,
  learnMoreHref,
  learnMoreLabel = 'Learn more',
  blockedHint,
}: {
  title: string;
  body: string;
  action?: ReactNode;
  icon?: ReactNode;
  learnMoreHref?: string;
  learnMoreLabel?: string;
  blockedHint?: string;
}) {
  return (
    <div className="ig-empty">
      {icon ? <div className="ig-empty__icon" aria-hidden>{icon}</div> : null}
      <strong>{title}</strong>
      <p className="ig-muted">{body}</p>
      {blockedHint ? <p className="ig-empty__blocked" role="status">{blockedHint}</p> : null}
      {action ? <div className="ig-empty__action">{action}</div> : null}
      {learnMoreHref ? (
        <p className="ig-empty__learn">
          <Link href={learnMoreHref}>{learnMoreLabel}</Link>
        </p>
      ) : null}
    </div>
  );
}
