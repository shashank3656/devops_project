import type { ReactNode } from 'react';

export default function RecordActionHeader({
  idLabel,
  title,
  badges,
  meta,
  actions,
  sticky = true,
}: {
  idLabel?: ReactNode;
  title: ReactNode;
  badges?: ReactNode;
  meta?: ReactNode;
  actions?: ReactNode;
  sticky?: boolean;
}) {
  return (
    <header className={`ig-record-header${sticky ? ' ig-record-header--sticky' : ''}`}>
      <div className="ig-record-header__main">
        {idLabel ? <p className="ig-record-header__id">{idLabel}</p> : null}
        <div className="ig-record-header__title-row">
          <h1 className="ig-record-header__title">{title}</h1>
          {badges ? <div className="ig-record-header__badges">{badges}</div> : null}
        </div>
        {meta ? <div className="ig-record-header__meta">{meta}</div> : null}
      </div>
      {actions ? <div className="ig-record-header__actions">{actions}</div> : null}
    </header>
  );
}
