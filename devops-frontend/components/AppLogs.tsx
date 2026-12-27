import { Button, Card, Field, LoadState, MoreDetails, Status } from '@infragate/ui';
import { useState } from 'react';
import { logText, type AppLogs as Logs, type LogSource } from '../lib/repair';
import { usePlatform } from '../lib/usePlatform';

function SourceForm({ projectId, onSaved }: { projectId: number; onSaved: () => void }) {
  const { data, failure, load, send, busy, error } = usePlatform<{ source: LogSource; set: boolean; logs_key_ready: boolean; traces_key_ready: boolean }>(`/api/devops/log-source?project_id=${projectId}`, 'the log tool');
  const [typed, setTyped] = useState<Partial<LogSource>>({});
  if (!data) return <LoadState failure={failure} onRetry={() => void load()} />;
  const now = { ...data.source, ...typed, project_id: projectId };
  const text = (name: keyof LogSource) => ({ className: 'input', value: String(now[name] || ''), maxLength: 500, onChange: (event: { target: { value: string } }) => setTyped((before) => ({ ...before, [name]: event.target.value })) });
  const address = { type: 'url', pattern: 'https://.+', title: 'It must start with https://' };
  const key = { pattern: 'LOG_KEY_[A-Z0-9_]+', title: 'It must start with LOG_KEY_', placeholder: 'LOG_KEY_SHOP' };
  return (
    <form className="app-check__form" onSubmit={(event) => { event.preventDefault(); void send('save', '/api/devops/log-source', now, 'PUT').then((ok) => { if (ok) { void load(); onSaved(); } }); }}>
      <p>It works with Loki for log lines and Tempo for failed requests. With Grafana, use https://your-grafana/api/datasources/proxy/uid/ and the id of the data source.</p>
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      <Field label="Address for log lines"><input {...text('logs_address')} {...address} /></Field>
      <Field label="Search for one service" hint={'"{service}" stands for the name of the service, and {environment} for the environment.'}><input {...text('logs_query')} required={Boolean(now.logs_address)} placeholder={'{app="{service}"}'} /></Field>
      <Field label="Server setting with the key for log lines" hint={now.logs_key && now.logs_key === data.source.logs_key && !data.logs_key_ready ? 'This setting is empty on the server.' : 'The name only, never the key. The key must be read-only.'}><input {...text('logs_key')} {...key} required={Boolean(now.logs_address)} /></Field>
      <Field label="Address for failed requests"><input {...text('traces_address')} {...address} /></Field>
      <Field label="Server setting with the key for failed requests" hint={now.traces_key && now.traces_key === data.source.traces_key && !data.traces_key_ready ? 'This setting is empty on the server.' : undefined}><input {...text('traces_key')} {...key} required={Boolean(now.traces_address)} /></Field>
      <div><Button type="submit" small busy={busy === 'save'}>Save the log tool</Button></div>
    </form>
  );
}

/** The log lines around one time, read from the team's own tool. Nothing loads before a person asks, because every view is recorded. */
export default function AppLogs({ path, title }: { path: string; title: string }) {
  const { data, failure, load, send, busy, error } = usePlatform<Logs>(`${path}?look=true`, 'the logs');
  const [got, setGot] = useState<Logs | null>(null);
  const [what, setWhat] = useState<'lines' | 'requests'>('lines');
  const [onlyErrors, setOnlyErrors] = useState(false);
  const show = async (next: 'lines' | 'requests', ai = false) => {
    const answer = await send(ai ? 'ai' : next, `${path}?what=${next}${ai ? '&ai=true' : ''}`, undefined, 'GET');
    if (!answer) return;
    setWhat(next);
    setGot(answer as unknown as Logs);
  };
  if (!data && !failure) return null;
  const lines = got && what === 'lines' && got.lines.length ? logText(got.lines, got.at, onlyErrors) : '';
  return (
    <Card className="incident-section" aria-labelledby="app-logs">
      <h2 id="app-logs" className="portal-surface__title">{title}</h2>
      <LoadState failure={failure} onRetry={() => void load()} />
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {data && !data.has_logs && !data.has_requests ? <p><Status level="unknown">Unknown</Status> {data.project_id ? 'No log tool is connected to this project.' : 'This record has no project, so we don’t know where its logs are.'}</p> : null}
      {data?.has_logs || data?.has_requests ? <p className="access-hint">Ten minutes before and after. Keys, emails and phone numbers are hidden. We can’t recognise the names of people. Each view is recorded.</p> : null}
      <div className="incident-field__actions">
        {data?.has_logs ? <Button small busy={busy === 'lines'} disabled={busy !== ''} onClick={() => void show('lines')}>{busy === 'lines' ? 'Reading…' : 'Show the log lines'}</Button> : null}
        {data?.has_requests ? <Button small busy={busy === 'requests'} disabled={busy !== ''} onClick={() => void show('requests')}>{busy === 'requests' ? 'Reading…' : 'Show failed requests'}</Button> : null}
        {data?.link ? <a href={data.link} target="_blank" rel="noreferrer">Open the full list</a> : null}
      </div>
      {got?.why ? <p role="status"><Status level="unknown">Unknown</Status> {got.why}</p> : null}
      {got && what === 'lines' && got.lines.length ? (
        <>
          <Field look="check" label="Only errors"><input type="checkbox" checked={onlyErrors} onChange={(event) => setOnlyErrors(event.target.checked)} /></Field>
          <pre className="app-check__code" tabIndex={0} aria-label="Log lines, times in UTC">{lines || 'None of these lines looks like an error.'}</pre>
          {got.ai ? <p role="status">{got.ai.summary} First check: {got.ai.first_check}</p> : null}
          {got.ai_note ? <p className="access-hint" role="status">{got.ai_note}</p> : null}
          {got.ai ? null : <div><Button small busy={busy === 'ai'} disabled={busy !== ''} onClick={() => void show('lines', true)}>{busy === 'ai' ? 'Asking…' : 'Ask the AI what stands out'}</Button></div>}
        </>
      ) : null}
      {got && what === 'requests' && got.requests.length ? (
        <ul className="sre-monitor-list">{got.requests.map((one) => <li key={one.id + one.at}><strong>{one.name || 'Unknown'}</strong><span>{one.at.slice(11, 19)} UTC, {one.service || 'Unknown'}, {one.ms} ms, trace {one.id}</span></li>)}</ul>
      ) : null}
      {data?.admin && data.project_id ? <MoreDetails title="Connect a log tool" note={data.has_logs ? 'Connected' : 'Not connected'}><SourceForm projectId={data.project_id} onSaved={() => { setGot(null); void load(); }} /></MoreDetails> : null}
    </Card>
  );
}
