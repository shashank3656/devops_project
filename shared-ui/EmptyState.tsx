import type { ReactNode } from 'react';
import Link from 'next/link';

/** Pages pass a plain character. It is drawn as an icon, except the two that mean something. */
function drawnIcon(icon: ReactNode) {
  if (typeof icon !== 'string' || icon === '!' || icon === 'i') return icon;
  return (
    <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
      <path d="M4 13 6.5 5h11L20 13v6H4z" />
      <path d="M4 13h5l1 2.5h4l1-2.5h5" />
    </svg>
  );
}

export default function EmptyState({
  title,
  body,
  action,
  icon,
  steps,
  learnMoreHref,
  learnMoreLabel = 'Learn more',
  blockedHint,
}: {
  title: string;
  body: string;
  action?: ReactNode;
  icon?: ReactNode;
  /** What to do first, in order. */
  steps?: string[];
  learnMoreHref?: string;
  learnMoreLabel?: string;
  blockedHint?: string;
}) {
  return (
    <div className="ig-empty">
      {icon ? <div className="ig-empty__icon" aria-hidden>{drawnIcon(icon)}</div> : null}
      <strong>{title}</strong>
      <p className="ig-muted">{body}</p>
      {blockedHint ? <p className="ig-empty__blocked" role="status">{blockedHint}</p> : null}
      {steps?.length ? (
        <ol className="ig-empty__steps">
          {steps.map((step) => <li key={step}>{step}</li>)}
        </ol>
      ) : null}
      {action ? <div className="ig-empty__action">{action}</div> : null}
      {learnMoreHref ? (
        <p className="ig-empty__learn">
          <Link href={learnMoreHref}>{learnMoreLabel}</Link>
        </p>
      ) : null}
    </div>
  );
}
