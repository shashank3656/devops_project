import Link from 'next/link';
import { useRouter } from 'next/router';
import { useEffect, useState } from 'react';
import { Button, Card, Field, LoadState, MoreDetails, PageHead, Status, useConfirm } from '@infragate/ui';
import { CheckPage, When } from '../components/appCheck';
import { actionsFor, aloneBlocked, modeWords, riskOf, runState, stepState, type Flow, type FlowPage, type FlowRun, type FlowTest } from '../lib/platform';
import { usePlatform } from '../lib/usePlatform';

type Send = ReturnType<typeof usePlatform>['send'];
const BASE = '/api/devops/flows';

export default function WorkflowsPage() {
  const router = useRouter();
  const incident = Number(router.query.incident) || 0;
  const { data, failure, load, send, busy, error } = usePlatform<FlowPage>(BASE, 'the workflows');
  const [draft, setDraft] = useState<Flow | null>(null);
  const [done, setDone] = useState('');
  const confirm = useConfirm();

  const change = async (name: string, path: string, body?: unknown, method: 'POST' | 'DELETE' = 'POST', words = '') => {
    setDone('');
    const got = await send(name, `${BASE}${path}`, body, method);
    if (!got) return false;
    setDone(words);
    await load();
    return true;
  };
  const remove = async (flow: Flow) => {
    if (await confirm({ title: `Delete "${flow.name}"?`, message: 'Its past runs stay in the list.', confirmLabel: 'Delete workflow', destructive: true })) await change('delete', `/${flow.id}`, {}, 'DELETE', 'The workflow was deleted.');
  };
  const fresh = (): Flow => ({ id: 0, project_id: data?.projects[0]?.id || 0, name: '', kind: data?.events[0]?.id || '', service: '', environment: '', actions: [], mode: 'ask', mode_note: '', clean_runs: 0, can_run_alone: false });
  const waiting = data?.runs.filter((run) => run.state === 'waiting' || (run.runbook && run.state === 'approved')) || [];
  const past = data?.runs.filter((run) => !waiting.includes(run)) || [];

  return (
    <CheckPage title="Workflows">
      <PageHead
        eyebrow="Run"
        title="Workflows"
        subtitle="When something happens, do the same good steps each time. A person approves first."
        actions={data?.manager && data.projects.length && !draft ? <Button look="primary" onClick={() => setDraft(fresh())}>New workflow</Button> : null}
      />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!data && !failure ? <Card aria-label="Workflows" loading /> : null}
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {done ? <p className="alert alert-success" role="status">{done}</p> : null}
      {data && draft ? <Builder key={`${draft.id}-${draft.name}`} page={data} start={draft} send={send} busy={busy} onClose={() => setDraft(null)} onSave={async (flow) => { if (await change('save', '', flow, 'POST', 'The workflow was saved.')) setDraft(null); }} /> : null}
      {data ? (
        <>
          <section className="portal-surface" aria-labelledby="waiting">
            <h2 className="portal-surface__title" id="waiting">Waits for a person</h2>
            {waiting.length ? <ul className="ai-areas">{waiting.map((run) => <Run key={run.id} run={run} busy={busy} onChange={change} />)}</ul> : <p>Nothing waits right now.</p>}
          </section>
          <section className="portal-surface" aria-labelledby="flows">
            <h2 className="portal-surface__title" id="flows">Your workflows</h2>
            {data.flows.length ? (
              <ul className="ai-areas">
                {data.flows.map((flow) => (
                  <li key={flow.id}>
                    <div>
                      <h3>{flow.name}</h3>
                      <p><Status level={flow.mode === 'off' ? 'unknown' : 'healthy'}>{modeWords(flow.mode)}</Status> {data.projects.find((project) => project.id === flow.project_id)?.name || 'Unknown project'}{flow.service ? `, ${flow.service}` : ''}{flow.environment ? `, ${flow.environment}` : ''}</p>
                      <p>{flow.actions.map((id) => data.actions.find((action) => action.id === id)?.label || 'Unknown').join(', then ')}</p>
                      {flow.mode_note ? <p className="alert alert-warning">{flow.mode_note}</p> : null}
                      {flow.mode !== 'auto' ? <small>To run alone: {aloneBlocked(flow, data.actions, data.clean_runs_needed) || 'It may run alone now. Turn it on under Change.'}</small> : null}
                    </div>
                    {data.manager ? <div className="app-check__line"><Button small disabled={busy !== ''} onClick={() => setDraft(flow)}>Change</Button><Button small disabled={busy !== ''} onClick={() => void remove(flow)}>Delete</Button></div> : null}
                  </li>
                ))}
              </ul>
            ) : <p>You have no workflow yet. Start with a ready one.</p>}
            {data.manager && data.projects.length ? (
              <MoreDetails title="Ready workflows" note={`${data.ready.length} to choose from`} filled={!data.flows.length}>
                <ul className="ai-areas">
                  {data.ready.map((flow) => (
                    <li key={flow.kind}>
                      <div><h3>{flow.name}</h3><p>{flow.actions.map((id) => data.actions.find((action) => action.id === id)?.label || 'Unknown').join(', then ')}</p></div>
                      <Button small aria-label={`Use: ${flow.name}`} onClick={() => setDraft({ ...fresh(), name: flow.name, kind: flow.kind, actions: flow.actions })}>Use this</Button>
                    </li>
                  ))}
                </ul>
              </MoreDetails>
            ) : null}
          </section>
          <Runbooks incident={incident} busy={busy} onStart={(id) => change('runbook', '/runbook', { runbook_id: id, incident_id: incident }, 'POST', 'Another manager must approve the run. Then you can mark each step.')} />
          <section className="portal-surface" aria-labelledby="past">
            <h2 className="portal-surface__title" id="past">Past runs</h2>
            {past.length ? <ul className="ai-areas">{past.map((run) => <Run key={run.id} run={run} busy={busy} onChange={change} manager={data.manager} />)}</ul> : <p>No run has finished yet.</p>}
          </section>
        </>
      ) : null}
    </CheckPage>
  );
}

function Run({ run, busy, onChange, manager }: { run: FlowRun; busy: string; onChange: (name: string, path: string, body?: unknown, method?: 'POST' | 'DELETE', words?: string) => Promise<boolean>; manager?: boolean }) {
  const [note, setNote] = useState('');
  const state = runState(run.state);
  const next = run.runbook && run.state === 'approved' ? run.steps.find((step) => step.state === 'waiting') : undefined;
  const mark = (worked: boolean) => void onChange('step', `/runs/${run.id}/step`, { step_id: next?.id, worked, note }).then((ok) => ok && setNote(''));
  return (
    <li>
      <div className="platform-run">
        <h3>{run.title}</h3>
        <p>
          <Status level={state.level}>{state.text}</Status> <When value={run.created_at} />
          {run.asked_by ? `, asked by ${run.asked_by}` : ''}{run.decided_by ? `, decided by ${run.decided_by}` : run.automatic ? ', ran alone' : ''}
          {run.link ? <>. <Link href={run.link}>Open what happened</Link></> : null}{run.incident_id ? <>. <Link href={`/incidents/${run.incident_id}`}>Open the incident</Link></> : null}
        </p>
        <ol className="app-check__plan">
          {run.steps.map((step) => {
            const words = stepState(step.state);
            return (
              <li key={step.id}>
                <p>{step.preview} <Status level={words.level}>{words.text}</Status>{step.risk ? <> <Status level={riskOf(step.risk).level}>{riskOf(step.risk).text}</Status></> : null}</p>
                {step.result ? <p>{step.result}</p> : null}
                {step.undo && run.state === 'waiting' ? <small>Way back: {step.undo}</small> : null}
                {step.can_undo && manager ? <Button small disabled={busy !== ''} onClick={() => void onChange('undo', `/runs/${run.id}/undo`, { step_id: step.id }, 'POST', 'The step was taken back.')}>Take this step back</Button> : null}
              </li>
            );
          })}
        </ol>
        {next ? (
          <div className="app-check__form">
            <Field label="Note for this step"><input className="input" maxLength={1000} value={note} onChange={(event) => setNote(event.target.value)} /></Field>
            <div className="app-check__line"><Button disabled={busy !== ''} onClick={() => mark(true)}>This step is done</Button><Button disabled={busy !== ''} onClick={() => mark(false)}>It did not work, stop here</Button></div>
          </div>
        ) : null}
        {run.state === 'waiting' ? (run.can_decide ? (
          <div className="app-check__line">
            <Button busy={busy === `approve-${run.id}`} disabled={busy !== ''} onClick={() => void onChange(`approve-${run.id}`, `/runs/${run.id}/approve`, {}, 'POST', 'Approved.')}>Approve</Button>
            <Button disabled={busy !== ''} onClick={() => void onChange('refuse', `/runs/${run.id}/refuse`, {}, 'POST', 'Refused. Nothing was done.')}>Refuse</Button>
          </div>
        ) : <p className="alert-hint">A manager who did not ask for this run must approve it.</p>) : null}
      </div>
    </li>
  );
}

function Builder({ page, start, send, busy, onClose, onSave }: { page: FlowPage; start: Flow; send: Send; busy: string; onClose: () => void; onSave: (flow: Flow) => Promise<void> }) {
  const [flow, setFlow] = useState(start);
  const [test, setTest] = useState<FlowTest | null>(null);
  const set = (more: Partial<Flow>) => { setFlow({ ...flow, ...more }); setTest(null); };
  const fitting = actionsFor(page.actions, flow.kind);
  const blocked = aloneBlocked(flow, page.actions, page.clean_runs_needed);
  const changed = flow.kind !== start.kind || flow.service !== start.service || flow.environment !== start.environment || flow.actions.join() !== start.actions.join();
  const toggle = (id: string, on: boolean) => set({ actions: on ? [...flow.actions, id] : flow.actions.filter((action) => action !== id) });
  return (
    <section className="portal-surface" aria-labelledby="builder">
      <h2 className="portal-surface__title" id="builder">{start.id ? 'Change this workflow' : 'New workflow'}</h2>
      <form className="app-check__form" onSubmit={(event) => { event.preventDefault(); void onSave(flow); }}>
        <Field label="Name" required><input className="input" required maxLength={120} value={flow.name} onChange={(event) => set({ name: event.target.value })} /></Field>
        <div className="app-check__two">
          <Field label="When"><select className="input" value={flow.kind} onChange={(event) => set({ kind: event.target.value, actions: flow.actions.filter((id) => actionsFor(page.actions, event.target.value).some((action) => action.id === id)) })}>{page.events.map((kind) => <option key={kind.id} value={kind.id}>{kind.label}</option>)}</select></Field>
          <Field label="In project"><select className="input" disabled={start.id > 0} value={flow.project_id} onChange={(event) => set({ project_id: Number(event.target.value) })}>{page.projects.map((project) => <option key={project.id} value={project.id}>{project.name}</option>)}</select></Field>
          <Field label="Only this service" hint="Empty means every service."><input className="input" value={flow.service} onChange={(event) => set({ service: event.target.value })} /></Field>
          <Field label="Only this environment" hint="Empty means every environment."><input className="input" value={flow.environment} onChange={(event) => set({ environment: event.target.value })} /></Field>
        </div>
        <fieldset className="app-check__kinds">
          <legend>Then do this, in the order you choose</legend>
          {fitting.map((action) => (
            <label key={action.id} className={flow.actions.includes(action.id) ? 'is-on' : ''}>
              <input type="checkbox" checked={flow.actions.includes(action.id)} onChange={(event) => toggle(action.id, event.target.checked)} />
              <span><strong>{flow.actions.includes(action.id) ? `${flow.actions.indexOf(action.id) + 1}. ` : ''}{action.label}</strong><small>{riskOf(action.risk).text}. {action.undo}</small></span>
            </label>
          ))}
        </fieldset>
        <Field label="How it runs" hint={blocked || changed ? `To run alone: ${blocked || 'Save the change first. A changed workflow needs clean runs again.'}` : undefined}>
          <select className="input" value={flow.mode} onChange={(event) => set({ mode: event.target.value })}>
            <option value="off">Off</option><option value="ask">On, ask a person first</option><option value="auto" disabled={Boolean(blocked) || changed}>On, run alone</option>
          </select>
        </Field>
        <div className="app-check__line">
          <Button type="submit" look="primary" busy={busy === 'save'} disabled={busy !== '' || !flow.actions.length}>Save workflow</Button>
          <Button busy={busy === 'test'} disabled={busy !== '' || !flow.actions.length || !flow.name.trim()} onClick={() => void send('test', `${BASE}/test`, flow).then((got) => got && setTest(got as unknown as FlowTest))}>Test on past events</Button>
          <Button onClick={onClose}>Cancel</Button>
        </div>
      </form>
      {test ? (
        <div role="status">
          <h3>What would have happened</h3>
          <p>{test.matches.length ? `It would have started ${test.matches.length === 20 ? 'at least 20' : test.matches.length} times. The test did nothing.` : `No past event fits. ${test.looked_at} events of this kind are known.`}</p>
          <ul>{test.matches.slice(0, 5).map((match) => <li key={match.event.id}>{match.event.title} (<When value={match.event.at} />)<ul>{match.would.map((item) => <li key={item}>{item}</li>)}</ul></li>)}</ul>
        </div>
      ) : null}
    </section>
  );
}

function Runbooks({ incident, busy, onStart }: { incident: number; busy: string; onStart: (id: number) => Promise<boolean> }) {
  const { data } = usePlatform<{ runbooks: { id: number; title: string; service: string }[] | null }>('/api/devops/runbooks', 'the runbooks');
  const books = data?.runbooks || [];
  const [chosen, setChosen] = useState(0);
  useEffect(() => { if (!chosen && books[0]) setChosen(books[0].id); }, [books, chosen]);
  if (!books.length) return null;
  return (
    <section className="portal-surface" aria-labelledby="runbooks">
      <h2 className="portal-surface__title" id="runbooks">Run a runbook step by step</h2>
      <p>{incident ? 'The run is linked to the incident you came from. ' : ''}Another manager approves it. Then you mark each step, and every step is recorded.</p>
      <form className="app-check__line" onSubmit={(event) => { event.preventDefault(); void onStart(chosen); }}>
        <Field label="Runbook"><select className="input" value={chosen} onChange={(event) => setChosen(Number(event.target.value))}>{books.map((book) => <option key={book.id} value={book.id}>{book.title}{book.service ? ` (${book.service})` : ''}</option>)}</select></Field>
        <Button type="submit" busy={busy === 'runbook'} disabled={busy !== ''}>Ask for approval</Button>
      </form>
    </section>
  );
}
