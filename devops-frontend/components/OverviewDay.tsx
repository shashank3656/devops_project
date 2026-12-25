import { useState } from 'react';
import { Button, levelOf } from '@infragate/ui';
import ScopedLink from './ScopedLink';
import { DAY_ROWS, NOW_AT, dayPosition, dayRows, dayTicks, type DayIncident, type OverviewDay as Day } from '../lib/overviewDay';

const clock = (time: string) => new Date(time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });

function whenOpen(incident: DayIncident, since: string) {
  const from = Date.parse(incident.started_at) < Date.parse(since) ? 'since before this day' : `since ${clock(incident.started_at)}`;
  if (incident.open) return `open ${from}`;
  return incident.ended_at ? `open ${from}, until ${clock(incident.ended_at)}` : `${from}, finished at an unknown time`;
}

/** Releases as lines and incidents as bars, one row for each service. On a phone the same records are a list. */
export default function OverviewDay({ day, loading, onRetry }: { day: Day | null; loading: boolean; onRetry: () => void }) {
  const [all, setAll] = useState(false);
  const rows = day ? dayRows(day) : [];
  const shown = all ? rows : rows.slice(0, DAY_ROWS);
  const quiet = day && rows.length === 0 && day.unavailable.length === 0;
  return (
    <section className="day" aria-labelledby="day-title" aria-busy={loading}>
      <div className="day__head">
        <h2 id="day-title">Last 24 hours</h2>
        {rows.length ? (
          <p className="day__legend" aria-hidden>
            <span><i className="day__key day__key--release" />Release</span>
            <span><i className="day__key day__key--incident" />Incident</span>
            <span><i className="day__key day__key--critical" />High or critical incident</span>
          </p>
        ) : null}
      </div>
      {loading && !day ? <div className="day__wait"><span className="ig-skeleton ig-skeleton--line" /><span className="ig-skeleton ig-skeleton--line" /></div> : null}
      {!loading && !day ? (
        <p className="day__note">Unknown. This could not be loaded. <Button small onClick={onRetry}>Try again</Button></p>
      ) : null}
      {day?.unavailable.length ? <p className="day__note">Unknown: {day.unavailable.join(' and ')} could not be loaded.</p> : null}
      {quiet ? <p className="day__note">No incident was open and no release went out.</p> : null}
      {day && rows.length ? (
        <>
          <ul className="day__rows">
            {shown.map((row) => (
              <li key={row.service} className="day__row">
                <strong className="day__service" title={row.service}>{row.service}</strong>
                <ul className="day__track">
                  {row.incidents.map((incident) => {
                    const from = dayPosition(day, incident.started_at);
                    const to = incident.open ? NOW_AT : incident.ended_at ? dayPosition(day, incident.ended_at) : from;
                    const critical = levelOf('severity', incident.severity) === 'critical';
                    return (
                      <li key={`i${incident.id}`} className={`day__bar${critical ? ' day__bar--critical' : ''}`} style={{ left: `${from}%`, width: `${Math.max(to - from, 0.6)}%` }}>
                        <ScopedLink href={`/incidents/${incident.id}`} title={`${incident.number} ${incident.title}`}>
                          <span className="day__name">{incident.title || incident.number}</span>
                          <span className="day__when">, {incident.severity || 'priority unknown'}, {whenOpen(incident, day.since)}</span>
                        </ScopedLink>
                      </li>
                    );
                  })}
                  {row.releases.map((release) => {
                    const at = dayPosition(day, release.at);
                    return (
                      <li key={`c${release.id}`} className={`day__release${at < 14 ? ' day__release--early' : ''}`} style={{ left: `${at}%` }}>
                        <ScopedLink href={`/changes/${release.id}`} title={`${release.number} ${release.title}`}>
                          <span className="day__name">{release.number}</span>
                          <span className="day__when"> went out at {clock(release.at)}{release.environment ? ` to ${release.environment}` : ''}</span>
                        </ScopedLink>
                      </li>
                    );
                  })}
                </ul>
              </li>
            ))}
          </ul>
          <div className="day__times" aria-hidden>
            {dayTicks(day).map((tick) => <span key={tick.at} style={{ left: `${tick.at}%` }}>{tick.label}</span>)}
            <span className="day__now" style={{ left: `${NOW_AT}%` }}>Now</span>
          </div>
          {rows.length > DAY_ROWS ? <Button small onClick={() => setAll(!all)}>{all ? 'Show fewer services' : `Show all ${rows.length} services`}</Button> : null}
          {day.partial ? <p className="day__note">Only the newest 200 records are shown.</p> : null}
        </>
      ) : null}
    </section>
  );
}

