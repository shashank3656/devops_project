import { useState } from 'react';
import { Button, ButtonLink, Card, DataTable, EmptyState, Field, LoadState, PageHead, Status, type DataTableColumn } from '@infragate/ui';
import { CheckPage, When } from '../components/appCheck';
import { BuildTemplates, StartBuild } from '../components/StartBuild';
import { minutesText, reasonLevel, reasonWord, riskOf, type BuildHealth, type BuildList, type BuildRun, type BuildWhy, type Named, type ReleaseAnswer } from '../lib/platform';
import { usePlatform } from '../lib/usePlatform';

export default function BuildsPage() {
  const list = usePlatform<{ repositories: Named[] }>('/api/devops/builds', 'your repositories');
  const repositories = list.data?.repositories || [];
  const [chosen, setChosen] = useState(0);
  const current = chosen || repositories[0]?.id || 0;
  return (
    <CheckPage title="Builds">
      <PageHead
        eyebrow="Releases"
        title="Builds"
        subtitle="See slow and unreliable builds, why one failed, and whether a release is safe."
        actions={repositories.length ? <Field label="Repository"><select className="input" value={current} onChange={(event) => setChosen(Number(event.target.value))}>{repositories.map((repo) => <option key={repo.id} value={repo.id}>{repo.name}</option>)}</select></Field> : null}
      />
      <LoadState failure={list.failure} onRetry={() => void list.load()} />
      {!list.data && !list.failure ? <Card aria-label="Repositories" loading /> : null}
      {list.data && !repositories.length ? <EmptyState title="No repository yet" body="Connect a GitHub or GitLab repository first." action={<ButtonLink look="primary" href="/security/check/setup">Connect a repository</ButtonLink>} /> : null}
      {current ? <Repository key={current} id={current} /> : null}
    </CheckPage>
  );
}

function Repository({ id }: { id: number }) {
  const { data, failure, load, send, busy, error } = usePlatform<BuildList>(`/api/devops/builds/${id}`, 'the builds');
  const [why, setWhy] = useState<{ run: BuildRun; answer: BuildWhy } | null>(null);
  const [sure, setSure] = useState(false);
  const [started, setStarted] = useState(false);
  const [number, setNumber] = useState('');
  const [release, setRelease] = useState<ReleaseAnswer | null>(null);

  const explain = async (run: BuildRun, ai = false) => {
    const got = await send(ai ? 'ai' : `run-${run.id}`, `/api/devops/builds/${id}/runs/${run.id}${ai ? '?ai=true' : ''}`, undefined, 'GET');
    if (!got) return;
    if (!ai) {
      setSure(false);
      setStarted(false);
    }
    setWhy({ run, answer: got as unknown as BuildWhy });
  };
  const again = async (run: BuildRun) => {
    if (await send('again', `/api/devops/builds/${id}/runs/${run.id}`, {})) {
      setSure(false);
      setStarted(true);
      await load();
    }
  };
  const judge = async () => {
    setRelease(null);
    const got = await send('release', `/api/devops/builds/${id}/release/${Number(number)}`, undefined, 'GET');
    if (got) setRelease(got as unknown as ReleaseAnswer);
  };

  const health: DataTableColumn<BuildHealth>[] = [
    { id: 'workflow', header: 'Build', cell: (row) => row.workflow },
    { id: 'state', header: 'State', cell: (row) => <Status level={row.signs.length ? 'warning' : row.runs ? 'healthy' : 'unknown'}>{row.signs.length ? 'Needs a look' : row.runs ? 'Fine' : 'Unknown'}</Status> },
    { id: 'minutes', header: 'Usual time', cell: (row) => minutesText(row.minutes) },
    { id: 'failed', header: 'Failed', cell: (row) => `${row.failed} of ${row.runs}` },
    { id: 'signs', header: 'What we see', cell: (row) => (row.signs.length ? <div className="app-check__cell">{row.signs.map((sign) => <span key={sign}>{sign}</span>)}</div> : row.runs ? 'Nothing unusual' : 'No finished build yet') },
  ];
  const failed: DataTableColumn<BuildRun>[] = [
    { id: 'title', header: 'Build', cell: (row) => <div className="app-check__cell"><a href={row.url} target="_blank" rel="noreferrer">{row.title || row.workflow}</a><small>{row.workflow}, {row.branch}</small></div> },
    { id: 'when', header: 'When', cell: (row) => <When value={row.started_at} /> },
    { id: 'why', header: 'Cause', cell: (row) => <Button small busy={busy === `run-${row.id}`} disabled={busy !== ''} aria-label={`Why did it fail? ${row.title || row.workflow}`} onClick={() => void explain(row)}>Why did it fail?</Button> },
  ];

  return (
    <>
      <LoadState failure={failure} onRetry={() => void load()} />
      {!data && !failure ? <Card aria-label="Builds" loading /> : null}
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {data?.provider === 'gitlab' ? null : <section className="portal-surface" aria-labelledby="release">
        <h2 className="portal-surface__title" id="release">Is this release safe?</h2>
        <form className="app-check__line" onSubmit={(event) => { event.preventDefault(); void judge(); }}>
          <Field label="Pull request number"><input className="input" inputMode="numeric" pattern="[0-9]{1,7}" title="Digits only" required value={number} onChange={(event) => setNumber(event.target.value)} /></Field>
          <Button type="submit" look="primary" busy={busy === 'release'} disabled={busy !== ''}>{busy === 'release' ? 'Checking…' : 'Check this release'}</Button>
        </form>
        {release ? (
          <div role="status">
            <h3>{release.title}</h3>
            <p><Status level={riskOf(release.answer.risk).level}>{riskOf(release.answer.risk).text}</Status> {release.answer.words}</p>
            <ul className="platform-list">{release.answer.reasons.map((reason) => <li key={reason.text}><Status level={reasonLevel(reason.level)}>{reasonWord(reason.level)}</Status><span>{reason.text}</span></li>)}</ul>
            <h3>After the release</h3>
            <ul>{release.answer.after.map((item) => <li key={item}>{item}</li>)}</ul>
          </div>
        ) : null}
      </section>}
      {why ? (
        <section className="portal-surface" aria-labelledby="why" role="status">
          <h2 className="portal-surface__title" id="why">Why did it fail?</h2>
          <p>{why.run.title || why.run.workflow}: job {why.answer.job}{why.answer.step ? `, step ${why.answer.step}` : ''}</p>
          <p><strong>{why.answer.found.cause}</strong> {why.answer.found.advice}</p>
          <pre className="app-check__code" tabIndex={0} aria-label="Lines of the log">{why.answer.found.lines.join('\n') || 'The log is empty.'}</pre>
          {why.answer.ai ? (
            <>
              <h3>What the AI suggests</h3>
              <p>{why.answer.ai.cause} {why.answer.ai.suggestion}</p>
              <p className="alert-hint">Proof from the log: <code>{why.answer.ai.line}</code></p>
              {why.answer.ai.change ? <pre className="app-check__code" tabIndex={0} aria-label="Suggested change">{why.answer.ai.change}</pre> : null}
            </>
          ) : null}
          {why.answer.ai_note ? <p className="alert-hint">{why.answer.ai_note}</p> : null}
          <div className="app-check__line">
            {!why.answer.ai ? <Button busy={busy === 'ai'} disabled={busy !== ''} onClick={() => void explain(why.run, true)}>{busy === 'ai' ? 'Asking…' : 'Ask the AI for a fix'}</Button> : null}
            {data?.manager && !sure && !started ? <Button disabled={busy !== ''} onClick={() => setSure(true)}>Run the failed jobs again</Button> : null}
            <a href={why.answer.url} target="_blank" rel="noreferrer">Open on {data?.provider === 'gitlab' ? 'GitLab' : 'GitHub'}</a>
          </div>
          {sure ? (
            <div className="app-check__line">
              <p>{why.answer.found.retry ? 'Another try can help here.' : 'Another try helps only if the cause is gone.'} If this build also releases, it will release again.</p>
              <Button busy={busy === 'again'} disabled={busy !== ''} onClick={() => void again(why.run)}>{busy === 'again' ? 'Starting…' : 'Yes, run them again'}</Button>
              <Button disabled={busy !== ''} onClick={() => setSure(false)}>No</Button>
            </div>
          ) : null}
          {started ? <p>The failed jobs started again. Open the build to follow them.</p> : null}
        </section>
      ) : null}
      {data ? (
        <>
          <section className="portal-surface" aria-labelledby="failed">
            <h2 className="portal-surface__title" id="failed">Failed builds, the newest on top</h2>
            {data.failed.length ? <DataTable label="Failed builds" columns={failed} rows={data.failed} rowKey={(row) => row.id} /> : <p>{data.runs ? `None of the last ${data.runs} builds failed.` : 'This repository has no builds yet.'}</p>}
          </section>
          {data.workflows.length ? (
            <section className="portal-surface" aria-labelledby="health">
              <h2 className="portal-surface__title" id="health">Slow and unreliable builds</h2>
              <DataTable label="Build health" columns={health} rows={data.workflows} rowKey={(row) => row.workflow} />
            </section>
          ) : null}
          {data.manager ? <StartBuild id={id} onStarted={load} /> : null}
          <BuildTemplates provider={data.provider} />
        </>
      ) : null}
    </>
  );
}
