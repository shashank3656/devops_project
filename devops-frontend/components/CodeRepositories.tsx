import { Field, LoadState, Status } from '@infragate/ui';
import { When } from './appCheck';
import { changeState, type CodeChanges } from '../lib/helpers';
import { usePlatform } from '../lib/usePlatform';

/** Which repositories may get a pull request from a suggestion, and the ones that were opened. */
export default function CodeRepositories({ projectId }: { projectId: number }) {
  const { data, failure, load, send, busy, error } = usePlatform<CodeChanges>('/api/devops/code-changes', 'the repositories');
  const rows = data?.repositories.filter((one) => one.project_id === projectId) || [];
  const set = async (id: number, on: boolean) => {
    if (await send('set', '/api/devops/code-changes/repositories', { repo_id: id, on }, 'PUT')) void load();
  };
  return (
    <section className="portal-surface" aria-labelledby="suggested">
      <h2 className="portal-surface__title" id="suggested">Pull requests from suggestions</h2>
      <p>For a repository that is on, a person can turn a suggested fix into a draft pull request. They see the exact lines first. OpsTrellis never merges.</p>
      <LoadState failure={failure} onRetry={() => void load()} />
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {data && !rows.length ? <p>No GitHub repository belongs to this project yet.</p> : null}
      {rows.map((one) => <Field key={one.id} look="check" label={one.name}><input type="checkbox" checked={one.on} disabled={!data?.manager || busy !== ''} onChange={(event) => void set(one.id, event.target.checked)} /></Field>)}
      {data && rows.length && !data.manager ? <p className="access-hint">A DevOps manager can change this.</p> : null}
      {data?.changes.length ? (
        <>
          <h3>Opened from here</h3>
          <ul className="sre-monitor-list">{data.changes.slice(0, 10).map((one) => <li key={one.id}><strong><a href={one.address} target="_blank" rel="noreferrer">{one.title}</a></strong><span><Status level={changeState(one.state).level}>{changeState(one.state).text}</Status> <When value={one.created_at} /></span></li>)}</ul>
        </>
      ) : null}
    </section>
  );
}
