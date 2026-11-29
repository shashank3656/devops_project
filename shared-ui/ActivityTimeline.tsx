import RelativeTime from './RelativeTime';

export interface ActivityTimelineEntry {
  id?: string;
  at?: string;
  kind?: string;
  title?: string;
  detail?: string;
  actor?: string;
}

export default function ActivityTimeline({
  entries,
  empty = 'No activity yet.',
  label = 'Activity',
}: {
  entries: ActivityTimelineEntry[];
  empty?: string;
  label?: string;
}) {
  if (!entries.length) {
    return (
      <div className="ig-activity-timeline ig-activity-timeline--empty" aria-label={label}>
        <p className="ig-muted">{empty}</p>
      </div>
    );
  }

  return (
    <ol className="ig-activity-timeline" aria-label={label}>
      {entries.map((entry, index) => (
        <li key={entry.id || `${entry.at || 'e'}-${index}`} className="ig-activity-timeline__item">
          <span className="ig-activity-timeline__dot" aria-hidden />
          <div className="ig-activity-timeline__body">
            <div className="ig-activity-timeline__head">
              <strong>{entry.title || entry.kind || 'Update'}</strong>
              {entry.at ? (
                <span className="ig-muted">
                  <RelativeTime value={entry.at} />
                </span>
              ) : null}
            </div>
            {entry.detail ? <p>{entry.detail}</p> : null}
            {entry.actor ? <p className="ig-muted">{entry.actor}</p> : null}
          </div>
        </li>
      ))}
    </ol>
  );
}
