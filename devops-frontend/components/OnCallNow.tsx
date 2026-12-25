import Link from 'next/link';
import { useState } from 'react';
import { initials } from '../lib/onCallRuns';

export interface NowTeam {
  key: string;
  team: string;
  /** Left out when one project is chosen in the top bar. */
  project?: string;
  personId: number;
  person: string;
  backup: string;
  /** This team answers for a mission-critical service, so it needs a backup. */
  needsBackup: boolean;
  /** What comes after today, such as "dev.two from 27 Dec". */
  next: string;
  assignHref: string;
  onOpen: () => void;
}

const SHOWN = 6;

/** A person gets the same colour on every page, always with the name beside it or in the day's details. */
export function PersonMark({ id, name, small }: { id: number; name: string; small?: boolean }) {
  return <span className={`duty-mark duty-mark--${id > 0 ? id % 4 : 'none'}${small ? ' duty-mark--small' : ''}`} aria-hidden="true" data-mark={id > 0 ? initials(name) : '!'} />;
}

/** Who answers today, one card for each team. Teams with nobody come first. */
export default function OnCallNow({ teams, day }: { teams: NowTeam[]; day: string }) {
  const [all, setAll] = useState(false);
  const ordered = [...teams].sort((left, right) => Number(left.personId > 0) - Number(right.personId > 0) || left.team.localeCompare(right.team));
  if (!ordered.length) return null;
  return (
    <section className="duty-now" aria-labelledby="duty-now-title">
      <h2 id="duty-now-title">On call today <span>{day}</span></h2>
      <ul className="duty-now__list">
        {(all ? ordered : ordered.slice(0, SHOWN)).map((item) => (
          <li key={item.key} className={`duty-card${item.personId > 0 ? '' : ' duty-card--open'}`}>
            <p className="duty-card__team"><strong>{item.team}</strong>{item.project ? <span>{item.project}</span> : null}</p>
            <div className="duty-card__person">
              <PersonMark id={item.personId} name={item.person} />
              <p>
                <strong>{item.personId > 0 ? item.person : 'Nobody on call'}</strong>
                <span>{item.backup ? `Backup ${item.backup}` : item.needsBackup ? 'No backup' : item.personId > 0 ? 'Backup not required' : 'No primary person is set'}</span>
              </p>
            </div>
            <div className="duty-card__foot">
              <span>{item.next}</span>
              {item.personId > 0
                ? <button type="button" className="duty-link" aria-label={`Details for ${item.team}`} onClick={item.onOpen}>Details</button>
                : <Link className="btn btn-secondary btn-sm" aria-label={`Assign coverage for ${item.team}`} href={item.assignHref}>Assign coverage</Link>}
            </div>
          </li>
        ))}
      </ul>
      {ordered.length > SHOWN ? <button type="button" className="duty-link" onClick={() => setAll(!all)}>{all ? 'Show fewer teams' : `Show all ${ordered.length} teams`}</button> : null}
    </section>
  );
}
