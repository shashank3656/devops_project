import Link from 'next/link';
import { useState } from 'react';
import { Button, DataTable, Field, LoadState, MoreDetails, Status, type DataTableColumn, type StatusLevel } from '@infragate/ui';
import { When } from './appCheck';
import { usePlatform } from '../lib/usePlatform';

interface Control { id: string; title: string; state: string; proof: string; link: string; soc2: string; iso: string }
interface Answer { question: string; state: string; answer: string; proof: string; link: string }
interface Facts { controls: Control[]; unused_accounts: { id: number; username: string; last_seen_at: string }[]; never_seen: number }

const STATES: Record<string, { level: StatusLevel; text: string }> = { proven: { level: 'healthy', text: 'Proof found' }, gap: { level: 'warning', text: 'Gap' } };
const stateOf = (state: string) => STATES[state] || { level: 'unknown' as StatusLevel, text: 'Unknown' };

/** Facts for an audit. Only a manager who sees every project gets them, so for others this part is not shown. */
export function AuditFacts() {
  const { data, failure, load, send, busy, error } = usePlatform<Facts>('/api/devops/evidence/controls', 'the audit facts');
  const [questions, setQuestions] = useState('');
  const [answers, setAnswers] = useState<Answer[] | null>(null);
  if (failure?.status === 403) return null;

  const columns: DataTableColumn<Control>[] = [
    { id: 'title', header: 'Control', cell: (row) => <div className="app-check__cell"><Link href={row.link}>{row.title}</Link><small>SOC 2 {row.soc2}, ISO 27001 {row.iso}</small></div> },
    { id: 'state', header: 'State', cell: (row) => <Status level={stateOf(row.state).level}>{stateOf(row.state).text}</Status> },
    { id: 'proof', header: 'What the records show', cell: (row) => row.proof },
  ];

  return (
    <>
      <section className="portal-surface" aria-labelledby="controls">
        <h2 className="portal-surface__title" id="controls">Facts for an audit</h2>
        <p>Counted from the records of all projects. They help you to prepare for SOC 2 or ISO 27001. They are no certificate, and an auditor decides whether they fit.</p>
        <LoadState failure={failure} onRetry={() => void load()} />
        {data ? <DataTable label="Facts for an audit" columns={columns} rows={data.controls} rowKey={(row) => row.id} /> : failure ? null : <p>Counting…</p>}
        {data ? (
          <MoreDetails title="Accounts that nobody uses" note={data.unused_accounts.length ? `${data.unused_accounts.length} without use for 90 days` : 'None known'}>
            {data.unused_accounts.length ? <><p>Ask whether the person left. Then close the account under Access.</p><ul>{data.unused_accounts.map((one) => <li key={one.id}>{one.username}, last used <When value={one.last_seen_at} /></li>)}</ul></> : null}
            {data.never_seen ? <p>{data.never_seen === 1 ? 'One account has' : `${data.never_seen} accounts have`} no known last use. We record this since December 2026.</p> : <p>Every account has a known last use.</p>}
          </MoreDetails>
        ) : null}
      </section>
      <section className="portal-surface" aria-labelledby="questions">
        <h2 className="portal-surface__title" id="questions">Answer a customer questionnaire</h2>
        <form className="app-check__form" onSubmit={(event) => { event.preventDefault(); void send('answer', '/api/devops/evidence/controls', { questions }).then((got) => setAnswers(got ? (got.answers as Answer[]) : null)); }}>
          <Field label="Questions, one on each line"><textarea className="input" rows={5} maxLength={90000} required value={questions} onChange={(event) => setQuestions(event.target.value)} placeholder="Do you use two-step sign-in?" /></Field>
          <div className="app-check__line"><Button type="submit" busy={busy === 'answer'} disabled={busy !== ''}>{busy === 'answer' ? 'Looking…' : 'Draft the answers'}</Button></div>
        </form>
        {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
        {answers ? (
          <div role="status">
            <p>{answers.length ? 'These are drafts. Read each one before you send it.' : 'We found no question in this text.'}</p>
            <ul className="ai-areas">
              {answers.map((one, index) => <li key={`${index} ${one.question}`}><div><h3>{one.question}</h3><p><Status level={stateOf(one.state).level}>{stateOf(one.state).text}</Status> {one.answer}</p>{one.state === 'proven' ? <p>Proof: {one.proof} <Link href={one.link}>Open the records</Link></p> : null}</div></li>)}
            </ul>
          </div>
        ) : null}
      </section>
    </>
  );
}
