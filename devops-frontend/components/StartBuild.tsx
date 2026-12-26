import { useState } from 'react';
import { Button, CopyButton, Field, LoadState, MoreDetails } from '@infragate/ui';
import { buildTemplates } from '../lib/buildTemplates';
import { usePlatform } from '../lib/usePlatform';

interface Startable { builds: { id: number; name: string; release: boolean }[]; branch: string }

/** A manager starts a build of the main branch. One that may release needs an approved change. */
export function StartBuild({ id, onStarted }: { id: number; onStarted: () => Promise<void> }) {
  const [open, setOpen] = useState(false);
  const { data, failure, load, send, busy, error } = usePlatform<Startable>(open ? `/api/devops/builds/${id}/start` : '', 'the builds you can start');
  const [picked, setPicked] = useState(0);
  const [change, setChange] = useState('');
  const [started, setStarted] = useState(false);
  const one = data?.builds.find((build) => build.id === picked) || data?.builds[0];
  const start = async () => {
    setStarted(false);
    if (one && await send('start', `/api/devops/builds/${id}/start`, { workflow: one.id, change: one.release ? change : '' })) {
      setStarted(true);
      await onStarted();
    }
  };
  return (
    <section className="portal-surface" aria-labelledby="start">
      <h2 className="portal-surface__title" id="start">Start a build</h2>
      {!open ? <Button onClick={() => setOpen(true)}>Choose a build to start</Button> : null}
      <LoadState failure={failure} onRetry={() => void load()} />
      {open && !data && !failure ? <p>Looking for builds that a person can start…</p> : null}
      {data && !data.builds.length ? <p>No build here can be started by a person. Add <code>workflow_dispatch:</code> to the build file first.</p> : null}
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {data && one ? (
        <form className="app-check__line app-check__line--fields" onSubmit={(event) => { event.preventDefault(); void start(); }}>
          <Field label="Build"><select className="input" value={one.id} onChange={(event) => { setPicked(Number(event.target.value)); setStarted(false); }}>{data.builds.map((build) => <option key={build.id} value={build.id}>{build.name}</option>)}</select></Field>
          {one.release ? <Field label="Approved change, because this build may release"><input className="input" required maxLength={60} placeholder="CHG0000007" value={change} onChange={(event) => setChange(event.target.value)} /></Field> : null}
          <Button type="submit" busy={busy === 'start'} disabled={busy !== ''}>{busy === 'start' ? 'Starting…' : `Start on ${data.branch}`}</Button>
        </form>
      ) : null}
      {started ? <p role="status">Started. It shows up in the list when it is finished.</p> : null}
    </section>
  );
}

export function BuildTemplates({ provider }: { provider: string }) {
  const templates = buildTemplates(provider);
  const [picked, setPicked] = useState(templates[0].id);
  const one = templates.find((item) => item.id === picked) || templates[0];
  return (
    <MoreDetails title="Build file for a new project" note="Tests only, no release">
      <Field label="Language"><select className="input" value={picked} onChange={(event) => setPicked(event.target.value)}>{templates.map((item) => <option key={item.id} value={item.id}>{item.label}</option>)}</select></Field>
      <p>Save this as <code>{one.file}</code> <CopyButton value={one.text} label="the build file" /></p>
      <pre className="app-check__code" tabIndex={0} aria-label="Build file">{one.text}</pre>
    </MoreDetails>
  );
}
