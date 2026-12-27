import Link from 'next/link';
import { useCallback, useEffect, useState } from 'react';
import { Button, ButtonLink, Card, DataTable, Dialog, EmptyState, Field, LoadState, PageHead, Status, type LoadFailure } from '@infragate/ui';
import { CheckPage, When } from '../../../components/appCheck';
import CodeRepositories from '../../../components/CodeRepositories';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { answerError, kindName, type CheckOptions, type CheckRepository } from '../../../lib/appCheck';
import { navigateTo } from '../../../lib/navigate';
import { asRows, vulnRequest } from '../../../lib/securityVuln';

interface Connection { id: number; account: string; state: string; detail: string; can_comment: boolean; repositories: number; checked_at: string; manage_url: string }
interface Schedule { id: number; place: string; kind: string; every_days: number; next_at: string; last_problem: string }
interface SavedKey { id: number; name: string; purpose: string; owner: string; last_used_at: string | null; ends_at: string | null; ended: boolean }
type Method = 'POST' | 'PUT' | 'DELETE';
type Open = { kind: 'site' } | { kind: 'key'; replace?: SavedKey } | { kind: 'delete-key'; key: SavedKey } | { kind: 'repo'; repo: CheckRepository } | null;

const often = (days: number) => (days === 1 ? 'Every day' : days === 7 ? 'Every week' : 'Every month');

export default function CheckSetupPage() {
  const apiUrl = useApiUrl();
  const [options, setOptions] = useState<CheckOptions | null>(null);
  const [connections, setConnections] = useState<Connection[]>([]);
  const [schedules, setSchedules] = useState<Schedule[]>([]);
  const [keys, setKeys] = useState<SavedKey[]>([]);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [project, setProject] = useState('');
  const [open, setOpen] = useState<Open>(null);
  const [form, setForm] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const load = useCallback(async () => {
    const answers = await Promise.all(['/api/devops/checks/options', '/api/devops/github-app', '/api/devops/checks/schedules', '/api/devops/secrets'].map((path) => vulnRequest(apiUrl, path).catch(() => ({ status: 0, body: {} as Record<string, unknown> }))));
    // Saved keys are for managers. The other lists are for everyone who may check.
    const wrong = answers.slice(0, 3).find((answer) => answer.status !== 200);
    setFailure(wrong ? { label: 'the places and settings', status: wrong.status || undefined, message: 'request failed' } : null);
    if (wrong) return;
    const next = answers[0].body as unknown as CheckOptions;
    setOptions(next);
    setProject((now) => now || (next.projects[0] ? String(next.projects[0].id) : ''));
    setConnections(asRows<Connection>(answers[1].body.connections));
    setSchedules(asRows<Schedule>(answers[2].body.schedules));
    setKeys(asRows<SavedKey>(answers[3].body.secrets));
  }, [apiUrl]);

  useEffect(() => {
    void load();
  }, [load]);

  const send = async (path: string, method: Method, body: unknown, done: string) => {
    setBusy(true);
    setError('');
    setNotice('');
    const answer = await vulnRequest(apiUrl, path, method, body).catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    setBusy(false);
    if (answer.status !== 200 && answer.status !== 201) {
      setError(answerError(answer.body, 'That did not work. Try again.'));
      return null;
    }
    setNotice(done);
    setOpen(null);
    await load();
    return answer.body;
  };

  const show = (next: Open, values: Record<string, string> = {}) => {
    setError('');
    setForm(values);
    setOpen(next);
  };
  const connect = async () => {
    const answer = await send('/api/devops/github-app/start', 'POST', { project_id: Number(project) }, '');
    if (typeof answer?.url === 'string' && answer.url.startsWith('https://github.com/')) navigateTo(answer.url);
  };
  const type = (key: string) => (event: { target: { value: string } }) => setForm((now) => ({ ...now, [key]: event.target.value }));
  const manager = options?.manager;
  const repositories = options?.repositories.filter((one) => String(one.project_id) === project || !one.project_id) || [];
  const targets = options?.targets.filter((one) => String(one.project_id) === project) || [];
  const only = manager ? undefined : 'Ask a manager to change this.';

  return (
    <CheckPage title="Places and settings">
      <PageHead eyebrow="Security" title="Places and settings" subtitle="What may be checked, how far a check may go, and what repeats by itself." actions={<ButtonLink href="/security/check">Back to your apps</ButtonLink>} />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!options && !failure ? <Card aria-label="Places and settings" loading /> : null}
      {error && !open ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {notice ? <p className="alert alert-success" role="status">{notice}</p> : null}
      {options ? (
        <>
          <Field label="Project" className="label app-check__project">
            <select className="input" value={project} onChange={(event) => setProject(event.target.value)}>
              {options.projects.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}
            </select>
          </Field>

          <section className="portal-surface" aria-labelledby="sites">
            <div className="app-check__head"><h2 className="portal-surface__title" id="sites">Sites</h2>{manager ? <Button small onClick={() => show({ kind: 'site' }, { environment: 'unknown' })}>Add a site</Button> : null}</div>
            {targets.length ? (
              <DataTable
                label="Sites"
                rows={targets}
                rowKey={(row) => row.id}
                columns={[
                  { id: 'address', header: 'Address', cell: (row) => <Link href={`/security/check/site?id=${row.id}`}>{row.address}</Link> },
                  { id: 'environment', header: 'Environment', cell: (row) => row.environment || 'Unknown' },
                  { id: 'proof', header: 'Yours?', cell: (row) => (row.proof_until && Date.parse(row.proof_until) > Date.now() ? <Status level="healthy">Proven</Status> : <Status level="unknown">Not proven</Status>) },
                ]}
              />
            ) : <EmptyState title="No sites yet" body="A site is saved when you check a web address. Prove that it is yours to allow active tests." blockedHint={only} action={manager ? <Button onClick={() => show({ kind: 'site' }, { environment: 'unknown' })}>Add a site</Button> : undefined} />}
          </section>

          <section className="portal-surface" aria-labelledby="repositories">
            <div className="app-check__head"><h2 className="portal-surface__title" id="repositories">Repositories</h2>{manager && options.github_app ? <Button small busy={busy} onClick={() => void connect()}>Connect GitHub</Button> : null}</div>
            {!options.github_app ? <p className="alert-hint">The GitHub App is not set up on the server yet. Until then, repositories are read with the shared server access.</p> : null}
            {connections.map((one) => (
              <p key={one.id} className="app-check__line">
                <Status level={one.state === 'connected' ? 'healthy' : 'critical'}>{one.state === 'connected' ? 'Connected' : 'Access removed'}</Status>
                <span>{one.account}: {one.repositories} {one.repositories === 1 ? 'repository' : 'repositories'}</span>
                {one.detail ? <span>{one.detail}</span> : null}
                <a href={one.manage_url} target="_blank" rel="noreferrer">Change on GitHub</a>
              </p>
            ))}
            {repositories.length ? (
              <DataTable
                label="Repositories"
                rows={repositories}
                rowKey={(row) => row.id}
                columns={[
                  { id: 'name', header: 'Repository', cell: (row) => <div className="app-check__cell"><strong>{row.name}</strong><small>{[...(row.facts?.languages || []), ...(row.facts?.frameworks || [])].join(', ') || 'Not read yet'}</small></div> },
                  { id: 'service', header: 'Service', cell: (row) => row.service || (row.suggested_service ? `Maybe ${row.suggested_service}` : 'Unknown') },
                  { id: 'owner', header: 'Owner', cell: (row) => row.owner_team || 'No owner' },
                  { id: 'pr', header: 'Pull requests', cell: (row) => (row.pr_checks ? (row.pr_block ? 'Checked, serious problems fail' : 'Checked') : 'Not checked') },
                  { id: 'edit', header: '', cell: (row) => (manager ? <Button small aria-label={`Change ${row.name}`} onClick={() => show({ kind: 'repo', repo: row }, { owner: row.owner_team || row.suggested_owner, service: String(row.service_id || row.suggested_service_id || ''), pr: row.pr_block ? 'block' : row.pr_checks ? 'on' : 'off' })}>Change</Button> : null) },
                ]}
              />
            ) : <EmptyState title="No repositories yet" body="Connect GitHub and choose which repositories may be read, or add one when you start a check." blockedHint={only} action={manager ? <Link className="btn btn-secondary" href="/security/check/new?kind=code">Check a repository</Link> : undefined} />}
          </section>

          <CodeRepositories projectId={Number(project)} />

          <section className="portal-surface" aria-labelledby="repeats">
            <h2 className="portal-surface__title" id="repeats">Checks that repeat</h2>
            {schedules.length ? (
              <DataTable
                label="Checks that repeat"
                rows={schedules}
                rowKey={(row) => row.id}
                columns={[
                  { id: 'place', header: 'What', cell: (row) => <div className="app-check__cell"><strong>{row.place}</strong><small>{kindName(row.kind)}</small></div> },
                  { id: 'often', header: 'How often', cell: (row) => often(row.every_days) },
                  { id: 'next', header: 'Next', cell: (row) => <When value={row.next_at} /> },
                  { id: 'problem', header: 'Last start', cell: (row) => row.last_problem || 'No problem' },
                  { id: 'end', header: '', cell: (row) => (manager ? <Button small busy={busy} aria-label={`Stop repeating the check of ${row.place}`} onClick={() => void send(`/api/devops/checks/schedules/${row.id}`, 'DELETE', {}, 'This check no longer repeats.')}>Stop repeating</Button> : null) },
                ]}
              />
            ) : <EmptyState title="Nothing repeats yet" body="Open a finished check and choose how often it repeats." action={<Link className="btn btn-secondary" href="/security/check">See the last checks</Link>} />}
          </section>

          {manager ? (
            <section className="portal-surface" aria-labelledby="keys">
              <div className="app-check__head"><h2 className="portal-surface__title" id="keys">Saved keys</h2>{options.secrets_ready ? <Button small onClick={() => show({ kind: 'key' })}>Save a key</Button> : null}</div>
              <p className="alert-hint">For test sign-ins of an API check. A key is locked when you save it and is never shown again.</p>
              {!options.secrets_ready ? <p className="alert alert-warning">The server has no master key yet, so no key can be saved. The owner must set SECRET_MASTER_KEY.</p> : keys.length ? (
                <DataTable
                  label="Saved keys"
                  rows={keys}
                  rowKey={(row) => row.id}
                  columns={[
                    { id: 'name', header: 'Name', cell: (row) => <div className="app-check__cell"><strong>{row.name}</strong><small>{row.purpose}</small></div> },
                    { id: 'owner', header: 'Saved by', cell: (row) => row.owner || 'Unknown' },
                    { id: 'used', header: 'Last used', cell: (row) => <When value={row.last_used_at} empty="Never" /> },
                    { id: 'ends', header: 'Ends', cell: (row) => (row.ended ? <Status level="critical">Ended</Status> : <When value={row.ends_at} empty="No end date" />) },
                    { id: 'edit', header: '', cell: (row) => <span className="app-check__line"><Button small aria-label={`Replace ${row.name}`} onClick={() => show({ kind: 'key', replace: row })}>Replace</Button><Button small aria-label={`Delete ${row.name}`} onClick={() => show({ kind: 'delete-key', key: row })}>Delete</Button></span> },
                  ]}
                />
              ) : <EmptyState title="No saved keys" body="You need two test sign-ins to find out if one person can read the data of another." action={<Button onClick={() => show({ kind: 'key' })}>Save a key</Button>} />}
            </section>
          ) : null}
        </>
      ) : null}

      {open?.kind === 'site' ? (
        <Dialog title="Add a site" onClose={() => setOpen(null)} busy={busy} error={error} actions={<><Button onClick={() => setOpen(null)}>Cancel</Button><Button look="primary" busy={busy} disabled={!form.address?.trim()} onClick={() => void send('/api/devops/check-targets', 'POST', { project_id: Number(project), address: form.address, environment: form.environment }, 'The site was added.')}>Add</Button></>}>
          <Field label="Address" required><input className="input" type="url" placeholder="https://shop.example.com" value={form.address || ''} onChange={type('address')} /></Field>
          <Field label="Environment"><select className="input" value={form.environment} onChange={type('environment')}><option value="unknown">I do not know</option><option value="development">Development</option><option value="staging">Staging</option><option value="production">Production</option></select></Field>
        </Dialog>
      ) : null}
      {open?.kind === 'key' ? (
        <Dialog
          title={open.replace ? `Replace ${open.replace.name}` : 'Save a key'}
          onClose={() => setOpen(null)}
          busy={busy}
          error={error}
          actions={<><Button onClick={() => setOpen(null)}>Cancel</Button><Button look="primary" busy={busy} disabled={!form.value?.trim() || (!open.replace && !form.name?.trim())} onClick={() => void send(open.replace ? `/api/devops/secrets/${open.replace.id}` : '/api/devops/secrets', open.replace ? 'PUT' : 'POST', { project_id: Number(project), name: form.name, purpose: form.purpose, value: form.value, ends_at: form.ends ? new Date(form.ends).toISOString() : null }, 'The key was saved.')}>Save</Button></>}
        >
          {open.replace ? null : <><Field label="Name" required><input className="input" placeholder="Test user 1" value={form.name || ''} onChange={type('name')} /></Field><Field label="What it is for" required><input className="input" placeholder="API check of the test shop" value={form.purpose || ''} onChange={type('purpose')} /></Field></>}
          <Field label="Key" required hint="For an API check: the whole value of the Authorization header, such as Bearer and the token."><input className="input" type="password" autoComplete="off" value={form.value || ''} onChange={type('value')} /></Field>
          <Field label="Ends on"><input className="input" type="date" value={form.ends || ''} onChange={type('ends')} /></Field>
        </Dialog>
      ) : null}
      {open?.kind === 'delete-key' ? (
        <Dialog title={`Delete ${open.key.name}?`} onClose={() => setOpen(null)} busy={busy} error={error} actions={<><Button onClick={() => setOpen(null)}>Cancel</Button><Button look="danger" busy={busy} onClick={() => void send(`/api/devops/secrets/${open.key.id}`, 'DELETE', {}, 'The key was deleted.')}>Delete</Button></>}>
          <p className="ig-confirm__message">Checks that use this key stop working. This cannot be undone.</p>
        </Dialog>
      ) : null}
      {open?.kind === 'repo' ? (
        <Dialog
          title={open.repo.name}
          onClose={() => setOpen(null)}
          busy={busy}
          error={error}
          actions={<><Button onClick={() => setOpen(null)}>Cancel</Button><Button look="primary" busy={busy} onClick={() => void (async () => {
            const saved = await send(`/api/devops/checks/repositories/${open.repo.id}/service`, 'PUT', { service_id: Number(form.service) || 0, owner_team: form.owner }, 'Saved.');
            if (saved) await send(`/api/devops/checks/repositories/${open.repo.id}/pull-requests`, 'PUT', { enabled: form.pr !== 'off', block: form.pr === 'block' }, 'Saved.');
          })()}>Save</Button></>}
        >
          {open.repo.suggested_service && !open.repo.service_id ? <Field label="Service" hint="We think it belongs to this service. Confirm or leave it open."><select className="input" value={form.service} onChange={type('service')}><option value="">Not decided</option><option value={open.repo.suggested_service_id}>{open.repo.suggested_service}</option></select></Field> : null}
          <Field label="Owner"><input className="input" value={form.owner || ''} placeholder="Team" onChange={type('owner')} /></Field>
          <Field label="Pull requests" hint="One comment lists only the problems that the pull request adds. Your code never waits for the check.">
            <select className="input" value={form.pr} onChange={type('pr')}><option value="off">Do not check</option><option value="on">Check and comment</option><option value="block">Check, comment, and mark serious problems as failed</option></select>
          </Field>
        </Dialog>
      ) : null}
    </CheckPage>
  );
}
