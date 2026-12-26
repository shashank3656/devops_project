import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import { Button, ButtonLink, Card, CopyButton, DataTable, Dialog, Field, LoadState, MoreDetails, PageHead, Status, type LoadFailure } from '@infragate/ui';
import { CheckPage, When } from '../../../components/appCheck';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { answerError, lines, type CheckOptions, type CheckTarget } from '../../../lib/appCheck';
import { asRows, queryText, vulnRequest } from '../../../lib/securityVuln';

interface Approval { id: number; requested_by: number; requester: string; reason: string; state: string; approvals: number; expires_at: string }
interface RuleEvent { person: string; action: string; outcome: string; reason: string; at: string }
interface APIFile { base: string; first_secret_id: number; second_secret_id: number; samples: Record<string, string>; operations: { method: string; path: string; needs: string[] | null }[] }
type Method = 'POST' | 'PUT' | 'DELETE';

const HOURS = Array.from({ length: 24 }, (_, hour) => hour);

export default function CheckSitePage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const id = router.isReady ? queryText(router.query.id) : '';
  const [site, setSite] = useState<CheckTarget | null>(null);
  const [proven, setProven] = useState(false);
  const [filePath, setFilePath] = useState('');
  const [approvals, setApprovals] = useState<Approval[]>([]);
  const [events, setEvents] = useState<RuleEvent[]>([]);
  const [file, setFile] = useState<APIFile | null>(null);
  const [keys, setKeys] = useState<{ id: number; name: string; project_id: number }[]>([]);
  const [options, setOptions] = useState<CheckOptions | null>(null);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [way, setWay] = useState('dns');
  const [repo, setRepo] = useState('');
  const [reason, setReason] = useState('');
  const [limits, setLimits] = useState<Record<string, string>>({});
  const [api, setApi] = useState<Record<string, string>>({});
  const [samples, setSamples] = useState<Record<string, string>>({});
  const [removing, setRemoving] = useState(false);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const load = useCallback(async () => {
    if (!id) return;
    const [one, apiFile, all, saved] = await Promise.all([`/api/devops/check-targets/${id}`, `/api/devops/check-targets/${id}/api-file`, '/api/devops/checks/options', '/api/devops/secrets']
      .map((path) => vulnRequest(apiUrl, path).catch(() => ({ status: 0, body: {} as Record<string, unknown> }))));
    const wrong = [one, apiFile, all].find((answer) => answer.status !== 200);
    setFailure(wrong ? { label: 'this site', status: wrong.status || undefined, message: answerError(wrong.body, 'request failed') } : null);
    if (wrong) return;
    const next = one.body.target as CheckTarget;
    const nextFile = (apiFile.body.file || null) as APIFile | null;
    setSite(next);
    setProven(one.body.proven === true);
    setFilePath(String(one.body.file_path || ''));
    setApprovals(asRows<Approval>(one.body.approvals));
    setEvents(asRows<RuleEvent>(one.body.events));
    setFile(nextFile);
    setOptions(all.body as unknown as CheckOptions);
    setKeys(asRows<{ id: number; name: string; project_id: number }>(saved.body.secrets).filter((key) => key.project_id === next.project_id));
    setLimits({ environment: next.environment || 'unknown', owner: next.owner, hosts: (next.hosts || []).join('\n'), paths: (next.paths || []).join('\n'), blocked: (next.blocked_paths || []).join('\n'), speed: String(next.speed), from: String(next.window_from), to: String(next.window_to) });
    setApi({ base: nextFile?.base || next.address, first: String(nextFile?.first_secret_id || ''), second: String(nextFile?.second_secret_id || ''), description: '', name: '' });
    setSamples(nextFile?.samples || {});
  }, [apiUrl, id]);

  useEffect(() => {
    void load();
  }, [load]);

  const send = async (name: string, step: string, method: Method, body: unknown, done: string) => {
    setBusy(name);
    setError('');
    setNotice('');
    const answer = await vulnRequest(apiUrl, `/api/devops/check-targets/${id}${step}`, method, body).catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    setBusy('');
    if (answer.status !== 200 && answer.status !== 201) {
      setError(answerError(answer.body, 'That did not work. Try again.'));
      return false;
    }
    setNotice(done);
    if (method !== 'DELETE') await load();
    return true;
  };

  const type = (key: string) => (event: { target: { value: string } }) => setLimits((now) => ({ ...now, [key]: event.target.value }));
  const typeApi = (key: string) => (event: { target: { value: string } }) => setApi((now) => ({ ...now, [key]: event.target.value }));
  const manager = options?.manager;
  const production = ['production', 'prod', 'live'].includes(site?.environment || '');
  const needed = [...new Set([...(file?.operations.flatMap((one) => one.needs || []) || []), ...Object.keys(samples)])];
  const dns = `_opstrellis-check.${site?.host || ''}`;

  return (
    <CheckPage title={site?.host || 'Site'}>
      <PageHead eyebrow="Security" title={site?.host || 'Site'} subtitle={site?.address} actions={<><ButtonLink href="/security/check/setup">All places</ButtonLink>{site ? <ButtonLink look="primary" href={`/security/check/new?kind=${file ? 'api' : 'web'}&target_id=${site.id}`}>Start a check</ButtonLink> : null}</>} />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!site && !failure ? <Card aria-label="Site" loading /> : null}
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {notice ? <p className="alert alert-success" role="status">{notice}</p> : null}
      {site ? (
        <>
          <section className="portal-surface" aria-labelledby="proof">
            <h2 className="portal-surface__title" id="proof">Is this site yours?</h2>
            <p className="app-check__line"><Status level={proven ? 'healthy' : 'unknown'}>{proven ? 'Proven' : 'Not proven'}</Status>{proven ? <span>Until <When value={site.proof_until} />. It is looked up again before each active test.</span> : <span>A normal check works without proof. An active test needs it.</span>}</p>
            {manager ? (
              <>
                <Field label="How do you want to prove it?">
                  <select className="input" value={way} onChange={(event) => setWay(event.target.value)}>
                    <option value="dns">Add a DNS record</option><option value="file">Put a file on the site</option><option value="repository">Put a file in its repository</option>
                  </select>
                </Field>
                <ol className="app-check__plan">
                  {way === 'dns' ? <li>Add a TXT record named <code>{dns}</code>.</li> : null}
                  {way === 'file' ? <li>Put a text file at <code>{`https://${site.host}${filePath}`}</code>.</li> : null}
                  {way === 'repository' ? <li>Add a file named <code>.opstrellis-check</code> to the main branch.</li> : null}
                  <li>Its content is <code>{site.token}</code> <CopyButton value={site.token} label="Copy" /></li>
                  <li>Press the button below. A DNS record can take some minutes.</li>
                </ol>
                {way === 'repository' ? <Field label="Repository"><select className="input" value={repo} onChange={(event) => setRepo(event.target.value)}><option value="">Choose a repository</option>{options?.repositories.filter((one) => one.project_id === site.project_id).map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}</select></Field> : null}
                <Button busy={busy === 'prove'} disabled={busy !== '' || (way === 'repository' && !repo)} onClick={() => void send('prove', '/prove', 'POST', { way, repo_id: Number(repo) || 0 }, 'Proven for 90 days.')}>{busy === 'prove' ? 'Looking…' : 'I did this, look now'}</Button>
              </>
            ) : <p>Ask a manager to prove it.</p>}
          </section>

          <section className="portal-surface" aria-labelledby="api">
            <h2 className="portal-surface__title" id="api">API file</h2>
            <p>{file ? `${file.operations.length} calls are known.` : 'Add the OpenAPI file of your API as JSON to check the API too.'}</p>
            {manager ? (
              <form
                onSubmit={(event) => {
                  event.preventDefault();
                  void send('api', '/api-file', 'PUT', { description: api.description, base: api.base, first_secret_id: Number(api.first) || 0, second_secret_id: Number(api.second) || 0, samples }, 'The API file was saved.');
                }}
              >
                <div className="portal-form-grid">
                  <Field label={file ? 'New API file' : 'API file'} required={!file} hint="A JSON file with OpenAPI 3 or Swagger 2.">
                    <input
                      className="input"
                      type="file"
                      accept=".json,application/json"
                      onChange={(event) => {
                        const chosen = event.target.files?.[0];
                        if (chosen) void chosen.text().then((text) => setApi((now) => ({ ...now, description: text, name: chosen.name })));
                      }}
                    />
                  </Field>
                  <Field label="Address of the API"><input className="input" type="url" value={api.base || ''} onChange={typeApi('base')} /></Field>
                  <Field label="Test sign-in 1" hint="Saved keys are in Places and settings."><select className="input" value={api.first} onChange={typeApi('first')}><option value="">None</option>{keys.map((key) => <option key={key.id} value={key.id}>{key.name}</option>)}</select></Field>
                  <Field label="Test sign-in 2" hint="Another person without access to the data of the first."><select className="input" value={api.second} onChange={typeApi('second')}><option value="">None</option>{keys.map((key) => <option key={key.id} value={key.id}>{key.name}</option>)}</select></Field>
                  {needed.map((name) => <Field key={name} label={`Example for ${name}`} hint="A record of test sign-in 1."><input className="input" value={samples[name] || ''} onChange={(event) => setSamples((now) => ({ ...now, [name]: event.target.value }))} /></Field>)}
                </div>
                <Button type="submit" busy={busy === 'api'} disabled={busy !== '' || (!file && !api.description)}>Save the API file</Button>
              </form>
            ) : null}
            {file ? (
              <MoreDetails title="Known calls" note={String(file.operations.length)}>
                <DataTable label="Known calls" rows={file.operations} rowKey={(row) => `${row.method} ${row.path}`} columns={[{ id: 'method', header: 'Method', cell: (row) => row.method }, { id: 'path', header: 'Path', cell: (row) => row.path }, { id: 'tested', header: 'In an active test', cell: (row) => (row.method !== 'GET' ? 'No, it changes data' : row.needs?.length ? `Needs an example for ${row.needs.join(', ')}` : 'Yes') }]} />
              </MoreDetails>
            ) : null}
          </section>

          {production ? (
            <section className="portal-surface" aria-labelledby="approval">
              <h2 className="portal-surface__title" id="approval">Active test on production</h2>
              <p>Two other managers must approve it. An approval ends after seven days.</p>
              {approvals.length ? <ul className="sre-monitor-list">{approvals.map((one) => (
                <li key={one.id}>
                  <strong>{one.reason}</strong>
                  <span>{one.requester || 'Unknown'}, {one.approvals} of 2 approvals, {one.state === 'open' ? 'open until' : `${one.state}, ended`} <When value={one.expires_at} /></span>
                  {one.state === 'open' && manager ? <span className="app-check__line"><Button small disabled={busy !== ''} onClick={() => void send('vote', '/approvals', 'POST', { approval_id: one.id, approve: true }, 'Your approval was saved.')}>Approve</Button><Button small disabled={busy !== ''} onClick={() => void send('vote', '/approvals', 'POST', { approval_id: one.id, approve: false }, 'You refused the test.')}>Refuse</Button></span> : null}
                </li>
              ))}</ul> : null}
              {manager ? (
                <form onSubmit={(event) => { event.preventDefault(); void send('ask', '/approvals', 'POST', { reason }, 'Two other managers can now approve it here.').then((ok) => { if (ok) setReason(''); }); }}>
                  <Field label="Why must production be tested?" required><input className="input" required value={reason} onChange={(event) => setReason(event.target.value)} /></Field>
                  <Button type="submit" busy={busy === 'ask'} disabled={busy !== ''}>Ask for approval</Button>
                </form>
              ) : null}
            </section>
          ) : null}

          {manager ? (
            <section className="portal-surface" aria-labelledby="limits">
              <h2 className="portal-surface__title" id="limits">Limits</h2>
              <form
                onSubmit={(event) => {
                  event.preventDefault();
                  void send('limits', '', 'PUT', { environment: limits.environment, owner: limits.owner, service_id: site.service_id, hosts: lines(limits.hosts), paths: lines(limits.paths), blocked_paths: lines(limits.blocked), speed: Number(limits.speed), window_from: Number(limits.from), window_to: Number(limits.to) }, 'The limits were saved.');
                }}
              >
                <div className="portal-form-grid">
                  <Field label="Environment"><select className="input" value={limits.environment} onChange={type('environment')}><option value="unknown">I do not know</option><option value="development">Development</option><option value="staging">Staging</option><option value="production">Production</option></select></Field>
                  <Field label="Owner"><input className="input" value={limits.owner || ''} placeholder="Team" onChange={type('owner')} /></Field>
                  <Field label="Requests a second" hint="1 to 10"><input className="input" type="number" min={1} max={10} value={limits.speed} onChange={type('speed')} /></Field>
                  <Field label="From hour (UTC)" hint="The same hour twice means any time."><select className="input" value={limits.from} onChange={type('from')}>{HOURS.map((hour) => <option key={hour} value={hour}>{`${hour}:00`}</option>)}</select></Field>
                  <Field label="To hour (UTC)"><select className="input" value={limits.to} onChange={type('to')}>{HOURS.map((hour) => <option key={hour} value={hour}>{`${hour}:00`}</option>)}</select></Field>
                  <Field label="Only these paths" hint="One on each line. Empty means all."><textarea className="input" rows={3} value={limits.paths} onChange={type('paths')} /></Field>
                  <Field label="Never these paths" hint="One on each line."><textarea className="input" rows={3} value={limits.blocked} onChange={type('blocked')} /></Field>
                  <Field label="Other hosts" hint={`One on each line. Each ends with .${site.host}`}><textarea className="input" rows={3} value={limits.hosts} onChange={type('hosts')} /></Field>
                </div>
                <div className="portal-form-actions"><Button type="submit" busy={busy === 'limits'} disabled={busy !== ''}>Save the limits</Button><Button look="danger" disabled={busy !== ''} onClick={() => setRemoving(true)}>Remove this site</Button></div>
              </form>
            </section>
          ) : null}
          {events.length ? <MoreDetails title="Who allowed what" note="The last decisions"><ul className="sre-monitor-list">{events.map((event, index) => <li key={`${event.at}-${index}`}><strong>{event.action}: {event.outcome}</strong><span>{event.person || 'Unknown'}{event.reason ? `. ${event.reason}` : ''} <When value={event.at} /></span></li>)}</ul></MoreDetails> : null}
          {removing ? (
            <Dialog title={`Remove ${site.host}?`} onClose={() => setRemoving(false)} busy={busy !== ''} error={error} actions={<><Button onClick={() => setRemoving(false)}>Cancel</Button><Button look="danger" busy={busy === 'remove'} onClick={() => void send('remove', '', 'DELETE', {}, '').then((ok) => { if (ok) void router.push('/security/check/setup'); })}>Remove</Button></>}>
              <p className="ig-confirm__message">Its proof ends and it is not checked any more. Problems that were found stay in the list.</p>
            </Dialog>
          ) : null}
        </>
      ) : null}
    </CheckPage>
  );
}
