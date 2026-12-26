import Head from 'next/head';
import Link from 'next/link';
import type { ReactNode } from 'react';
import { DataTable, Status, TabLinks, type DataTableColumn } from '@infragate/ui';
import DevOpsLayout from './DevOpsLayout';
import { checkState, kindName, partName, proofName, resultWords, severityLevel, severityName, shortTime, whereIs, type AppCheck, type Problem } from '../lib/appCheck';

export function When({ value, empty }: { value?: string | null; empty?: string }) {
  const time = shortTime(value, empty);
  return <span title={time.title}>{time.text}</span>;
}

const TABS = [{ href: '/security/check', label: 'Problems and checks' }, { href: '/security/check/setup', label: 'Places and settings' }];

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

export const CheckTabs = ({ current }: { current: string }) => <TabLinks items={TABS} current={current} label="Check my app" />;

const problemColumns: DataTableColumn<Problem>[] = [
  { id: 'rank', header: 'Fix', cell: (row) => row.rank, width: '56px' },
  {
    id: 'title', header: 'Problem', cell: (row) => (
      <div className="app-check__cell">
        <Link href={`/security/check/problem?id=${row.id}`}>{row.title}</Link>
        <small>{whereIs(row)}</small>
      </div>
    ),
  },
  { id: 'severity', header: 'Severity', cell: (row) => <Status level={severityLevel(row.severity)}>{severityName(row.severity)}</Status> },
  { id: 'part', header: 'Part', cell: (row) => partName(row.part) },
  { id: 'proof', header: 'Proof', cell: (row) => proofName(row.state) },
  { id: 'owner', header: 'Owner', cell: (row) => row.owner || 'No owner' },
];

export function ProblemTable({ rows, loading }: { rows: Problem[]; loading?: boolean }) {
  return <DataTable label="Problems, the first to fix on top" columns={problemColumns} rows={rows} rowKey={(row) => row.id} loading={loading} />;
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

/** The three problems to fix first, each with the reasons for its place. */
export function FixFirst({ problems }: { problems: Problem[] }) {
  const first = problems.slice(0, 3);
  if (!first.length) return null;
  return (
    <section className="portal-surface" aria-labelledby="fix-first">
      <h2 className="portal-surface__title" id="fix-first">{first.length === 1 ? 'Fix this first' : `Fix these ${first.length} first`}</h2>
      <ol className="app-check__first">
        {first.map((problem) => (
          <li key={problem.id}>
            <div className="app-check__line">
              <Status level={severityLevel(problem.severity)}>{severityName(problem.severity)}</Status>
              <span>{partName(problem.part)}</span>
              <span>{proofName(problem.state)}</span>
            </div>
            <h3><Link href={`/security/check/problem?id=${problem.id}`}>{problem.title}</Link></h3>
            <p>{problem.ai?.impact || problem.why}</p>
            <code>{whereIs(problem)}</code>
            {problem.reasons?.length ? <p className="app-check__why">Why first: {problem.reasons.join('. ')}.</p> : null}
          </li>
        ))}
      </ol>
    </section>
  );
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
