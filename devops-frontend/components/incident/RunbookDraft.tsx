import Link from 'next/link';
import { Button, Card, Field, MoreDetails } from '@infragate/ui';
import { useState } from 'react';
import { When } from '../appCheck';
import { addedTo, stepsText, type RunbookAnswer } from '../../lib/helpers';
import { usePlatform } from '../../lib/usePlatform';

/** Turns what was written down into a runbook. Nothing is saved until a person presses Save. */
export default function RunbookDraft({ incidentId, number }: { incidentId: number; number: string }) {
  const path = `/api/devops/incidents/${incidentId}/runbook-draft`;
  const { send, busy, error } = usePlatform<null>('', '');
  const [answer, setAnswer] = useState<RunbookAnswer | null>(null);
  const [book, setBook] = useState(0);
  const [title, setTitle] = useState('');
  const [content, setContent] = useState('');
  const [changed, setChanged] = useState(false);
  const [notice, setNotice] = useState('');
  const draft = answer?.draft;

  const choose = (from: RunbookAnswer, id: number) => {
    const old = from.existing.find((one) => one.id === id);
    const steps = stepsText(from.draft?.steps || []);
    setBook(id);
    setTitle(old?.title || from.draft?.title || '');
    setContent(old ? addedTo(old.content, number, steps) : steps);
    setChanged(false);
  };
  const make = async () => {
    setNotice('');
    const got = (await send('draft', path, undefined, 'GET')) as unknown as RunbookAnswer | null;
    setAnswer(got);
    if (got?.draft) choose(got, got.existing[0]?.id || 0);
  };
  const finish = async (name: string, body: Record<string, unknown>, words: string) => {
    if (!(await send(name, path, body))) return;
    setAnswer(null);
    setNotice(words);
  };

  return (
    <Card className="incident-section" aria-labelledby="runbook-title">
      <h2 id="runbook-title" className="portal-surface__title">Write a runbook from this</h2>
      <p>The steps that were written down here become a draft. Names, email addresses and passwords are taken out.</p>
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {notice ? <p className="alert alert-success" role="status">{notice} <Link href="/runbooks">Open the runbooks</Link></p> : null}
      {answer?.too_few ? <p role="status">Too little was written down to make a runbook. Add notes about what helped to the timeline, then try again.</p> : null}
      {draft ? (
        <form onSubmit={(event) => { event.preventDefault(); void finish('save', { title, content, runbook_id: book, changed }, 'The runbook is saved.'); }}>
          {answer?.note ? <p className="access-hint" role="status">{answer.note}</p> : null}
          {answer?.existing.length ? (
            <Field label="Save as" hint="There is already a runbook for this service. The new steps are added to its end."><select className="input" value={book} onChange={(event) => choose(answer, Number(event.target.value))}>{answer.existing.map((one) => <option key={one.id} value={one.id}>Update: {one.title}</option>)}<option value={0}>A new runbook</option></select></Field>
          ) : null}
          <Field label="Title" required><input className="input" required maxLength={200} value={title} onChange={(event) => { setTitle(event.target.value); setChanged(true); }} /></Field>
          <Field label="Steps" required hint="Read every step. Take out what did not help."><textarea className="input" required rows={10} value={content} onChange={(event) => { setContent(event.target.value); setChanged(true); }} /></Field>
          <MoreDetails title="Where each step comes from" note={`${draft.steps.length}`}>
            <ol className="platform-causes">{draft.steps.map((step, index) => { const from = answer?.sources[step.source]; return <li key={`${step.source}-${index}`}><p>{step.text}</p>{from ? <p className="access-hint"><a href="#timeline">{from.title}</a>, <When value={from.at} /></p> : null}</li>; })}</ol>
          </MoreDetails>
          <div className="incident-field__actions">
            <Button type="submit" busy={busy === 'save'} disabled={busy !== ''}>Save the runbook</Button>
            <Button look="ghost" disabled={busy !== ''} onClick={() => void finish('throw', { throw_away: true }, 'The draft is gone.')}>Throw it away</Button>
          </div>
        </form>
      ) : <div className="incident-field__actions"><Button busy={busy === 'draft'} disabled={busy !== ''} onClick={() => void make()}>{busy === 'draft' ? 'Writing…' : 'Make a draft'}</Button></div>}
    </Card>
  );
}
