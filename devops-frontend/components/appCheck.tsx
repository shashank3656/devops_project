import Head from 'next/head';
import Link from 'next/link';
import { useState, type ReactNode } from 'react';
import { Button, ButtonLink, DataTable, Status, type DataTableColumn } from '@infragate/ui';
import DevOpsLayout from './DevOpsLayout';
import { appState, checkState, incidentHref, isOpenCheck, kindName, partName, proofName, resultWords, severityLevel, severityName, shortTime, whereIs, type AppCheck, type CheckedApp, type Fix, type Problem } from '../lib/appCheck';
import { lifecycleLabel } from '../lib/securityVuln';

export function When({ value, empty }: { value?: string | null; empty?: string }) {
  const time = shortTime(value, empty);
  return <span title={time.title}>{time.text}</span>;
}

export function CheckPage({ title, children }: { title: string; children: ReactNode }) {
  return (
    <DevOpsLayout>
      <Head>
        <title>{`${title} - OpsTrellis`}</title>
      </Head>
      <div className="portal-page app-check">
        {children}
      </div>
    </DevOpsLayout>
  );
}

/** Which incident this belongs to. A problem is a weakness. It is an incident only when people must act together now. */
export function IncidentOf({ fix, back }: { fix: Fix; back: string }) {
  if (fix.incident?.open) return <><Status level="critical">Incident open</Status><Link href={`/incidents/${fix.incident.id}`}>{fix.incident.number}</Link></>;
  if (fix.suggested) return <><Status level="warning">Should be an incident</Status><ButtonLink small href={incidentHref(fix, back)}>Open an incident</ButtonLink></>;
  if (fix.incident) return <><span>Incident closed</span><Link href={`/incidents/${fix.incident.id}`}>{fix.incident.number}</Link></>;
  return <span className="app-check__quiet">No incident</span>;
}

const problemHref = (problem: Problem) => `/security/check/problem?id=${problem.id}`;

/** One row for each thing to do. Problems that one action solves are inside the row. */
export function FixList({ fixes, back, appName }: { fixes: Fix[]; back: string; appName?: (problem: Problem) => string }) {
  const [most, setMost] = useState(20);
  return (
    <>
      <ol className="app-check__fixes">
        {fixes.slice(0, most).map((fix) => {
          const [first] = fix.problems;
          const proof = fix.problems.some((one) => one.state === 'proven') ? '' : proofName(first.state);
          return (
            <li key={fix.key}>
              <Status level={severityLevel(fix.severity)}>{severityName(fix.severity)}</Status>
              <div className="app-check__cell">
                <h3>{fix.problems.length === 1 ? <Link href={problemHref(first)}>{fix.title}</Link> : fix.title}</h3>
                <p>{fix.detail}</p>
                <small>{[appName?.(first), partName(first.part), first.owner ? `Owner: ${first.owner}` : 'No owner', proof, fix.problems.every((one) => one.dev_only) ? 'Only for development or building' : '', fix.open ? '' : lifecycleLabel(first.status)].filter(Boolean).join(' · ')}</small>
                {fix.problems.length > 1 ? (
                  <details>
                    <summary>{`Show all ${fix.problems.length}`}<span className="ig-sr-only">{` of ${fix.title}`}</span></summary>
                    <ul>{fix.problems.map((one) => <li key={one.id}><Link href={problemHref(one)}>{one.package ? one.title.replace(/^[^:]*: /, '') : whereIs(one)}</Link> <small>{severityName(one.severity)}</small></li>)}</ul>
                  </details>
                ) : null}
              </div>
              <div className="app-check__incident"><IncidentOf fix={fix} back={back} /></div>
            </li>
          );
        })}
      </ol>
      {fixes.length > most ? <Button onClick={() => setMost(most + 20)}>{`Show ${Math.min(20, fixes.length - most)} more`}</Button> : null}
    </>
  );
}

/** One card for each app. A press shows only what is wrong in that app. */
export function AppCards({ apps, chosen, hrefOf }: { apps: CheckedApp[]; chosen: string; hrefOf: (key: string) => string }) {
  const [all, setAll] = useState(false);
  const shown = all ? apps : apps.filter((app, index) => index < 6 || app.key === chosen);
  return (
    <>
      <ul className="app-check__apps">
        {shown.map((app) => {
          const state = appState(app);
          const [newest] = app.last;
          const more = [app.now ? `${app.now} to fix now` : '', app.later ? `${app.later} to fix later` : '', app.incidents ? `${app.incidents} with an open incident` : ''].filter((text) => text && text !== state.text);
          return (
            <li key={app.key}>
              <Link href={hrefOf(app.key === chosen ? '' : app.key)} shallow scroll={false} aria-current={app.key === chosen ? 'true' : undefined}>
                <strong>{app.name}</strong>
                <Status level={state.level}>{state.text}</Status>
                {more.length ? <span>{more.join(' · ')}</span> : null}
                <small>{newest ? <>{isOpenCheck(newest) ? 'Started' : 'Checked'} <When value={isOpenCheck(newest) ? newest.created_at : newest.finished_at || newest.created_at} /></> : 'Only packages were scanned'}</small>
              </Link>
            </li>
          );
        })}
      </ul>
      {apps.length > shown.length ? <Button onClick={() => setAll(true)}>{`Show all ${apps.length} apps`}</Button> : null}
    </>
  );
}

const checkColumns: DataTableColumn<AppCheck>[] = [
  { id: 'place', header: 'Checked', cell: (row) => <div className="app-check__cell"><Link href={`/security/check/run?id=${row.id}`}>{row.place || 'Unknown'}</Link><small>{row.pr_number ? `Pull request ${row.pr_number}` : kindName(row.kind)}</small></div> },
  { id: 'state', header: 'State', cell: (row) => { const state = checkState(row); return <Status level={state.level}>{state.text}</Status>; } },
  { id: 'result', header: 'Result', cell: (row) => resultWords(row) },
  { id: 'when', header: 'When', cell: (row) => <When value={row.finished_at || row.created_at} /> },
];

export function CheckTable({ rows }: { rows: AppCheck[] }) {
  return <DataTable label="Last checks" columns={checkColumns} rows={rows} rowKey={(row) => row.id} />;
}

/** What was looked at and what was not. An empty second list is said in words. */
export function CheckedLists({ check }: { check: AppCheck }) {
  const missed = check.not_checked || [];
  return (
    <section className="portal-surface" aria-labelledby="what-was-checked">
      <h2 className="portal-surface__title" id="what-was-checked">What was checked</h2>
      <div className="app-check__two">
        <div>
          <h3>Checked</h3>
          {check.checked?.length ? <ul>{check.checked.map((item) => <li key={item}>{item}</li>)}</ul> : <p>Unknown</p>}
        </div>
        <div>
          <h3>Not checked</h3>
          {missed.length ? <ul>{missed.map((item) => <li key={item}>{item}</li>)}</ul> : <p>{check.state === 'done' ? 'Everything in this kind of check was looked at.' : 'Unknown until the check is done.'}</p>}
        </div>
      </div>
      <p className="alert-hint">A check looks for known kinds of weakness. An empty result does not prove that the app is safe.</p>
    </section>
  );
}
