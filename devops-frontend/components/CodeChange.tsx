import Link from 'next/link';
import { useState } from 'react';
import { Button, Field, LoadState, Status } from '@infragate/ui';
import { changeState, isWaiting, type CodeChanges, type CodePreview } from '../lib/helpers';
import { usePlatform } from '../lib/usePlatform';

interface Props {
  /** What the server needs to know to make the change. */
  ask: { source: string } & Record<string, unknown>;
  projectId: number;
  /** The name of this problem, so that one problem has one pull request. */
  record: string;
  /** Only this repository can hold the change. */
  only?: string;
}

/** Shows the exact lines first. Only then can a person open a pull request. Nothing is ever merged from here. */
export default function CodeChange({ ask, projectId, record, only }: Props) {
  const { data, failure, load, send, busy, error } = usePlatform<CodeChanges>(`/api/devops/code-changes?source=${ask.source}&source_id=${encodeURIComponent(record)}`, 'the pull requests');
  const [repo, setRepo] = useState(0);
  const [file, setFile] = useState('');
  const [preview, setPreview] = useState<CodePreview | null>(null);
  const [opened, setOpened] = useState('');
  const allowed = data?.repositories.filter((one) => one.project_id === projectId && one.on && (!only || one.name === only)) || [];
  const chosen = repo || allowed[0]?.id || 0;
  const waiting = data?.changes.some(isWaiting);

  const look = async (wanted: string) => {
    setPreview(null);
    const got = await send('preview', '/api/devops/code-changes/preview', { ...ask, repo_id: chosen, file: wanted });
    if (got) setPreview(got.preview as CodePreview);
  };
  const open = async () => {
    const got = await send('open', '/api/devops/code-changes/open', { ...ask, repo_id: chosen, file: preview?.files.length === 1 ? preview.files[0] : file, check: preview?.check });
    setPreview(null);
    if (!got) return;
    setOpened(String((got.change as { address?: string } | undefined)?.address || ''));
    void load();
  };

  return (
    <div className="app-check__form">
      <LoadState failure={failure} onRetry={() => void load()} />
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {opened ? <p className="alert alert-success" role="status">The pull request is open. A person must review and merge it.</p> : null}
      {data?.changes.length ? (
        <ul className="sre-monitor-list">
          {data.changes.map((one) => (
            <li key={one.id}>
              <strong><a href={one.address} target="_blank" rel="noreferrer">{one.title}</a></strong>
              <span><Status level={changeState(one.state).level}>{changeState(one.state).text}</Status> {one.file}</span>
            </li>
          ))}
        </ul>
      ) : null}
      {data && !waiting && !allowed.length ? <p className="access-hint">{only ? 'This repository does' : 'The repositories of this project do'} not allow pull requests from here yet. {data.manager ? <Link href="/security/check/setup#suggested">Turn it on</Link> : 'A DevOps manager can turn it on.'}</p> : null}
      {data && !waiting && allowed.length ? (
        <>
          {allowed.length > 1 ? <Field label="Repository"><select className="input" value={chosen} onChange={(event) => { setRepo(Number(event.target.value)); setPreview(null); setFile(''); }}>{allowed.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}</select></Field> : null}
          {preview && preview.files.length > 1 && !preview.check ? (
            <Field label="Which file?" hint="More than one file fits. Choose the one that is used."><select className="input" value={file} onChange={(event) => { setFile(event.target.value); if (event.target.value) void look(event.target.value); }}><option value="">Choose a file</option>{preview.files.map((one) => <option key={one}>{one}</option>)}</select></Field>
          ) : null}
          {preview?.check ? (
            <div role="status">
              <p>The pull request changes only this:</p>
              {preview.files.map((name) => (
                <pre key={name} className="app-check__code" tabIndex={0} aria-label={`Changed lines in ${name}`}>{[name, ...preview.lines.filter((line) => line.file === name).flatMap((line) => [`- ${line.line}: ${line.before.trim()}`, `+ ${line.line}: ${line.after.trim()}`])].join('\n')}</pre>
              ))}
            </div>
          ) : null}
          <div className="app-check__line">
            {preview?.check
              ? <Button busy={busy === 'open'} disabled={busy !== ''} onClick={() => void open()}>{busy === 'open' ? 'Opening…' : 'Open the pull request'}</Button>
              : <Button busy={busy === 'preview'} disabled={busy !== ''} onClick={() => void look(file)}>{busy === 'preview' ? 'Reading the code…' : 'Show the change'}</Button>}
            <span className="access-hint">Nothing is merged or released from here.</span>
          </div>
        </>
      ) : null}
    </div>
  );
}
