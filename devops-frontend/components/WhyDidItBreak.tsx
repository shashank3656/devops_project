import Link from 'next/link';
import { Button, Card, Field, LoadState, MoreDetails, Status } from '@infragate/ui';
import { useState } from 'react';
import { beforeText, fitWords, type CauseAnswer } from '../lib/platform';
import { usePlatform } from '../lib/usePlatform';

/** Up to three things that happened just before an incident, each with its proof. A person decides which one it was. */
export default function WhyDidItBreak({ incidentId, canRunbook }: { incidentId: number; canRunbook: boolean }) {
  const path = `/api/devops/incidents/${incidentId}/why`;
  const { data, failure, load, send, busy, error } = usePlatform<CauseAnswer>(path, 'possible causes');
  const [words, setWords] = useState<CauseAnswer | null>(null);
  const [address, setAddress] = useState('');
  const ask = async () => {
    const got = await send('ai', `${path}?ai=true`, undefined, 'GET');
    if (got) setWords(got as unknown as CauseAnswer);
  };
  return (
    <Card className="incident-section" aria-labelledby="why-title">
      <h2 id="why-title" className="portal-surface__title">Why did it break?</h2>
      <LoadState failure={failure} onRetry={() => void load()} />
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {!data && !failure ? <p>Looking at what happened before…</p> : null}
      {data && !data.causes.length ? <p>Nothing we know of happened shortly before this incident.</p> : null}
      {data?.causes.length ? (
        <>
          <p className="access-hint">These are possible causes. Nothing is proven until a person confirms it.</p>
          <ol className="platform-causes">
            {data.causes.map((cause) => (
              <li key={cause.link + cause.title}>
                <p><Link href={cause.link}>{cause.title}</Link></p>
                <p><Status level={cause.fit === 'strong' ? 'warning' : 'unknown'}>{fitWords(cause.fit)}</Status> {beforeText(cause.minutes_before)}. {cause.why}</p>
                <p className="access-hint">Check: {cause.check}</p>
              </li>
            ))}
          </ol>
        </>
      ) : null}
      {data?.not_checked?.length ? <p className="access-hint">Not checked: {data.not_checked.join(', ')}.</p> : null}
      {words?.ai ? <p role="status">{words.ai.summary} First check: {words.ai.first_check}</p> : null}
      {words?.ai_note ? <p className="access-hint" role="status">{words.ai_note}</p> : null}
      <div className="incident-field__actions">
        {data?.causes.length && !words?.ai ? <Button small busy={busy === 'ai'} disabled={busy !== ''} onClick={() => void ask()}>{busy === 'ai' ? 'Asking…' : 'Ask the AI what to check first'}</Button> : null}
        {canRunbook ? <Link href={`/workflows?incident=${incidentId}`}>Run a runbook</Link> : null}
        {data?.logs ? <a href={data.logs} target="_blank" rel="noreferrer">Open the logs of that time</a> : null}
      </div>
      {data?.may_set_logs && !data.logs ? (
        <MoreDetails title="Link the logs" note="Not set for this project">
          <form onSubmit={(event) => { event.preventDefault(); void send('logs', '/api/devops/log-address', { project_id: data.project_id, address }).then((ok) => { if (ok) void load(); }); }}>
            <Field label="Search address of your log tool" hint="Copy it from the tool. Then put {service}, {from} and {to} in the place of the service and the two times."><input className="input" type="url" pattern="https://.+" title="It must start with https://" required maxLength={2000} value={address} onChange={(event) => setAddress(event.target.value)} /></Field>
            <Button type="submit" small busy={busy === 'logs'} disabled={busy !== ''}>Save</Button>
          </form>
        </MoreDetails>
      ) : null}
    </Card>
  );
}
