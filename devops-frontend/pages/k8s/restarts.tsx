import Head from 'next/head';
import { Button, ButtonLink, Card, EmptyState, Field, LoadState, MoreDetails, Status, useConfirm } from '@infragate/ui';
import { useEffect, useState } from 'react';
import { When } from '../../components/appCheck';
import { RestartPlan } from '../../components/AskRestart';
import DevOpsLayout from '../../components/DevOpsLayout';
import K8sWorkspaceShell from '../../components/K8sWorkspaceShell';
import { restartState, type RestartCluster, type RestartRun, type Restarts } from '../../lib/repair';
import { usePlatform } from '../../lib/usePlatform';

type Send = ReturnType<typeof usePlatform<Restarts>>['send'];

function ClusterRow({ cluster, send, busy, onSaved }: { cluster: RestartCluster; send: Send; busy: string; onSaved: () => void }) {
  const [key, setKey] = useState(cluster.key_name || '');
  const [most, setMost] = useState(String(cluster.most_per_hour || 2));
  const name = `cluster-${cluster.connection_id}`;
  const save = (on: boolean) => send(name, '/api/devops/k8s-restarts/clusters', { connection_id: cluster.connection_id, on, key_name: key.trim(), most_per_hour: Number(most) }, 'PUT').then((got) => { if (got) onSaved(); });
  return (
    <MoreDetails title={`${cluster.cluster} (${cluster.environment || 'no environment'})`} note={cluster.moved ? 'Address changed' : cluster.on ? (cluster.key_ready ? 'Allowed' : 'Key is missing') : 'Not allowed'} filled={cluster.on}>
      <form className="app-check__form" onSubmit={(event) => { event.preventDefault(); void save(true); }}>
        <p>Project: {cluster.project}</p>
        <Field label="Name of the server setting with the key" hint="The name only, never the key. The key should be allowed to read and change deployments, and nothing else."><input className="input" required pattern="RESTART_KEY_[A-Z0-9_]+" title="It must start with RESTART_KEY_" placeholder="RESTART_KEY_STAGING" value={key} onChange={(event) => setKey(event.target.value)} /></Field>
        <Field label="Most restarts in one hour"><input className="input" type="number" required min={1} max={20} value={most} onChange={(event) => setMost(event.target.value)} /></Field>
        <div className="incident-field__actions">
          <Button type="submit" small busy={busy === name}>{cluster.on && !cluster.moved ? 'Save' : 'Allow restarts here'}</Button>
          {cluster.on ? <Button small look="ghost" disabled={busy !== ''} onClick={() => void save(false)}>Stop allowing it</Button> : null}
        </div>
      </form>
    </MoreDetails>
  );
}

function Run({ run, busy, onDecide }: { run: RestartRun; busy: string; onDecide: (run: RestartRun, answer: 'approve' | 'refuse') => void }) {
  const state = restartState(run.state);
  const title = `${run.namespace}/${run.workload}`;
  return (
    <Card as="article" aria-label={`Restart of ${title}`}>
      <h3>{title}</h3>
      <p><Status level={state.level}>{state.text}</Status> {run.cluster}{run.environment ? `, ${run.environment}` : ''}</p>
      {run.result ? <p>{run.result}</p> : null}
      <p>{run.reason}</p>
      <p className="access-hint">{run.asked_by} asked <When value={run.asked_at} />.{run.decided_by ? ` ${run.decided_by} ${run.state === 'refused' ? 'stopped' : 'approved'} it.` : ''}</p>
      {run.state === 'waiting' ? (
        <>
          <RestartPlan plan={run.preview} />
          {run.mine ? <p>Another person must approve your request.</p> : null}
          <div className="incident-field__actions">
            {run.may_decide ? <Button small busy={busy === `approve-${run.id}`} disabled={busy !== ''} aria-label={`Approve and restart ${title}`} onClick={() => onDecide(run, 'approve')}>Approve and restart</Button> : null}
            {run.may_decide || run.mine ? <Button small look="ghost" disabled={busy !== ''} aria-label={`${run.mine ? 'Take it back' : 'Refuse'}: ${title}`} onClick={() => onDecide(run, 'refuse')}>{run.mine ? 'Take it back' : 'Refuse'}</Button> : null}
          </div>
        </>
      ) : null}
    </Card>
  );
}

/** Restarts that a second person approves: what waits, what ran, and the limits. */
export default function RestartsPage() {
  const { data, failure, load, send, busy, error } = usePlatform<Restarts>('/api/devops/k8s-restarts', 'restarts');
  const confirm = useConfirm();
  const running = data?.runs.some((one) => one.state === 'running');
  useEffect(() => {
    if (!running) return;
    const turn = setInterval(() => void load(), 5000);
    return () => clearInterval(turn);
  }, [load, running]);
  const decide = async (run: RestartRun, answer: 'approve' | 'refuse') => {
    if (answer === 'approve' && !(await confirm({ title: `Restart ${run.workload}?`, message: `This is sent to ${run.cluster} now.`, detailLines: [...run.preview.warn, run.preview.undo], confirmLabel: 'Restart it', destructive: true }))) return;
    await send(`${answer}-${run.id}`, `/api/devops/k8s-restarts/${run.id}/${answer}`);
    void load();
  };
  const turn = async (on: boolean) => {
    if (on && !(await confirm({ title: 'Turn restarts on?', message: 'People with write access can then ask for a restart on the clusters you allow. A second person must approve each one.', confirmLabel: 'Turn on' }))) return;
    if (await send('switch', '/api/devops/k8s-restarts/switch', { on }, 'PUT')) void load();
  };
  return (
    <>
      <Head><title>Restarts - OpsTrellis</title></Head>
      <DevOpsLayout>
        <K8sWorkspaceShell title="Restarts" subtitle="One person asks for a restart, a second person approves it. Only then it is sent to the cluster.">
          <LoadState failure={failure} onRetry={() => void load()} />
          {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
          {data ? (
            <>
              <Card aria-labelledby="restart-switch">
                <h2 id="restart-switch" className="portal-surface__title">{data.on ? 'Restarts are on' : 'Restarts are off'}</h2>
                <p>{data.on ? 'Every request still needs a second person.' : 'Nothing can be sent to a cluster.'}</p>
                {data.on && data.may_stop ? <Button look="danger" busy={busy === 'switch'} onClick={() => void turn(false)}>Turn all restarts off</Button> : null}
                {!data.on && data.admin ? <Button busy={busy === 'switch'} onClick={() => void turn(true)}>Turn restarts on</Button> : null}
                {!data.on && !data.admin ? <p className="access-hint">An administrator can turn them on.</p> : null}
              </Card>
              <section aria-labelledby="restart-runs" className="app-check__form">
                <h2 id="restart-runs" className="portal-surface__title">Requests and results</h2>
                {data.runs.length ? data.runs.map((run) => <Run key={run.id} run={run} busy={busy} onDecide={(one, answer) => void decide(one, answer)} />) : (
                  <EmptyState title="No restarts yet" body="Open a workload in a cluster to ask for one." action={<ButtonLink href="/k8s">Open the clusters</ButtonLink>} />
                )}
              </section>
              {data.admin ? (
                <Card aria-labelledby="restart-clusters">
                  <h2 id="restart-clusters" className="portal-surface__title">Where a restart is allowed</h2>
                  {data.clusters.length ? data.clusters.map((one) => <ClusterRow key={`${one.connection_id}-${one.on}-${one.moved}`} cluster={one} send={send} busy={busy} onSaved={() => void load()} />) : <p>No cluster is connected yet.</p>}
                </Card>
              ) : null}
            </>
          ) : null}
        </K8sWorkspaceShell>
      </DevOpsLayout>
    </>
  );
}
