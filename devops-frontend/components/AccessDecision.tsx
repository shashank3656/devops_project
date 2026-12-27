import { Button, Card, Field, LoadState, Status } from '@infragate/ui';
import { useEffect, useState } from 'react';
import { When } from './appCheck';
import { adviceOf, type AccessAdvice, type AccessLine } from '../lib/helpers';
import { usePlatform } from '../lib/usePlatform';

interface Answer { advice: AccessAdvice; talk: AccessLine[]; note?: string }

/** The facts of one access request, a suggestion with its reasons, and a reply. A person decides. */
export default function AccessDecision({ id, title, reason, deciding, onDecide }: { id: string; title: string; reason: string; deciding: boolean; onDecide: (decision: 'approved' | 'rejected', reply: string) => void }) {
  const path = `/api/devops/iam/approvals/${id}`;
  const { data, failure, load, send, busy, error } = usePlatform<Answer>(`${path}/advice`, 'the facts');
  const [reply, setReply] = useState('');
  const [note, setNote] = useState('');
  useEffect(() => { if (data) setReply(data.advice.reply); }, [data]);
  const advice = data?.advice;
  const blocked = busy !== '' || deciding;

  const word = async () => {
    const got = (await send('word', `${path}/advice?ai=true`, undefined, 'GET')) as unknown as Answer | null;
    if (!got) return;
    setReply(got.advice.reply);
    setNote(got.note || '');
  };
  const ask = async () => {
    const got = await send('ask', `${path}/question`, { text: reply });
    if (!got) return;
    setNote(got.told === false ? 'The question is on their page, but they got no message.' : 'The question was sent.');
    void load();
  };

  return (
    <Card aria-labelledby="decide-title" loading={!data && !failure}>
      <h2 id="decide-title" className="portal-surface__title">{title}</h2>
      <LoadState failure={failure} onRetry={() => void load()} />
      <p>{reason || 'No reason was given.'}</p>
      {data?.talk.length ? <ul className="sre-monitor-list">{data.talk.map((line) => <li key={line.at + line.kind}><strong>{line.kind === 'question' ? 'We asked' : 'They answered'}</strong><span>{line.text} <When value={line.at} /></span></li>)}</ul> : null}
      {advice ? (
        <>
          <p><strong>Suggestion:</strong> <Status level={adviceOf(advice.kind).level}>{adviceOf(advice.kind).text}</Status></p>
          <ul>{advice.reasons.map((line) => <li key={line}>{line}</li>)}</ul>
          <dl className="sre-meta">{advice.facts.map((fact) => <div key={fact.label} className="sre-meta__item"><dt>{fact.label}</dt><dd>{fact.value}</dd></div>)}</dl>
        </>
      ) : null}
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      <Field label="Reply to the person" hint="It is sent with your decision, or as a question. Change it as you like."><textarea className="input" rows={3} maxLength={1000} value={reply} onChange={(event) => setReply(event.target.value)} /></Field>
      {note ? <p className="access-hint" role="status">{note}</p> : null}
      <div className="app-check__line">
        <Button look="primary" disabled={blocked} onClick={() => onDecide('approved', reply)}>Approve</Button>
        <Button disabled={blocked} onClick={() => onDecide('rejected', reply)}>Reject</Button>
        <Button busy={busy === 'ask'} disabled={blocked || !reply.trim()} onClick={() => void ask()}>Send as a question</Button>
        {advice?.reply ? <Button look="ghost" busy={busy === 'word'} disabled={blocked} onClick={() => void word()}>{busy === 'word' ? 'Writing…' : 'Let AI word it'}</Button> : null}
      </div>
    </Card>
  );
}
