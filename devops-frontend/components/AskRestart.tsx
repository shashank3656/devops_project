import Link from 'next/link';
import { Button, Card, Field, LoadState } from '@infragate/ui';
import { useState } from 'react';
import { restartClosed, type RestartPreview, type Restarts } from '../lib/repair';
import { usePlatform } from '../lib/usePlatform';

export function RestartPlan({ plan }: { plan: RestartPreview }) {
  return (
    <>
      <p>{plan.ready} of {plan.copies} copies work now{plan.images.length ? <>. Image: {plan.images.join(', ')}</> : null}.</p>
      {plan.will.map((line) => <p key={line}>{line}</p>)}
      {plan.warn.map((line) => <p key={line} className="alert alert-error">{line}</p>)}
      <p className="access-hint">{plan.undo}</p>
    </>
  );
}

/** Asks for a restart of one workload. Nothing is sent to the cluster before another person approves it. */
export default function AskRestart({ projectId, cluster, environment, namespace, workload }: { projectId: string; cluster: string; environment: string; namespace: string; workload: string }) {
  const { data, failure, load, send, busy, error } = usePlatform<Restarts>('/api/devops/k8s-restarts', 'restarts');
  const [plan, setPlan] = useState<RestartPreview | null>(null);
  const [reason, setReason] = useState('');
  const [asked, setAsked] = useState(false);
  const fits = data?.clusters.filter((one) => one.cluster === cluster && (!projectId || String(one.project_id) === projectId) && (!environment || one.environment === environment)) || [];
  const place = fits.length === 1 ? fits[0] : undefined;
  const closed = data ? (fits.length > 1 ? 'Choose a project and an environment first.' : restartClosed(data, place)) : '';
  const ask = (look: boolean) => send(look ? 'look' : 'ask', '/api/devops/k8s-restarts', { connection_id: place?.connection_id, namespace, workload, reason, look });
  return (
    <Card aria-labelledby="ask-restart" loading={!data && !failure}>
      <h2 id="ask-restart" className="portal-surface__title">Restart this workload</h2>
      <LoadState failure={failure} onRetry={() => void load()} />
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {closed ? <p>{closed} <Link href="/k8s/restarts">Open Restarts</Link></p> : null}
      {data && !closed && !plan && !asked ? (
        <>
          <p>You see what will change first. A second person must approve it.</p>
          <Button busy={busy === 'look'} onClick={() => void ask(true).then((got) => { if (got) setPlan(got.preview as RestartPreview); })}>{busy === 'look' ? 'Reading the cluster…' : 'Show what will change'}</Button>
        </>
      ) : null}
      {plan && !asked ? (
        <form className="app-check__form" onSubmit={(event) => { event.preventDefault(); void ask(false).then((got) => { if (got) setAsked(true); }); }}>
          <RestartPlan plan={plan} />
          <Field label="Why does it need a restart?" required><input className="input" required minLength={5} maxLength={500} value={reason} onChange={(event) => setReason(event.target.value)} /></Field>
          <div className="incident-field__actions">
            <Button type="submit" busy={busy === 'ask'}>Ask for approval</Button>
            <Button look="ghost" onClick={() => setPlan(null)}>Cancel</Button>
          </div>
        </form>
      ) : null}
      {asked ? <p role="status">Your request waits for a second person. Nothing was sent to the cluster yet. <Link href="/k8s/restarts">Open Restarts</Link></p> : null}
    </Card>
  );
}
