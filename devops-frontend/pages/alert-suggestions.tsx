import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Button, Card, Dialog, EmptyState, Field, PageHead, Status, buildPortalApiUrl, exactTimeTitle, formatOperationalTime, formatShortTime, portalFetch } from '@infragate/ui';
import DevOpsLayout from '../components/DevOpsLayout';
import RecordBrief from '../components/RecordBrief';
import { useApiUrl } from '../context/ApiUrlContext';
import { changeTitle, checkedWords, evidenceRows, exportText, lengthWords, outcomeWords, pageHeading, readSuggestions, underNewRule, type AlertSuggestion, type AlertSuggestions } from '../lib/alertSuggestions';
import { expireSession } from '../lib/sessionExpiry';

const PATH = '/api/devops/alert-suggestions';
const REASON_LIMIT = 500;

export default function AlertSuggestionsPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const [data, setData] = useState<AlertSuggestions | null>(null);
  const [error, setError] = useState('');
  const [said, setSaid] = useState('');
  const [turning, setTurning] = useState<AlertSuggestion | null>(null);
  const [reason, setReason] = useState('');
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);
  const latest = useRef(0);
  const project = typeof router.query.project_id === 'string' ? router.query.project_id : '';
  const environment = typeof router.query.environment === 'string' ? router.query.environment : '';
  const opened = Number(router.query.alert) || 0;

  const load = useCallback(async () => {
    const turn = ++latest.current;
    setError('');
    try {
      const query = new URLSearchParams({ ...(project ? { project_id: project } : {}), ...(environment ? { environment } : {}) });
      const response = await portalFetch(buildPortalApiUrl(apiUrl, `${PATH}?${query}`), { token: localStorage.getItem('devops_token') });
      if (response.status === 401) expireSession();
      const body = (await response.json().catch(() => ({}))) as Partial<AlertSuggestions> & { error?: string };
      if (turn !== latest.current) return;
      if (!response.ok) throw new Error(body.error);
      setData(readSuggestions(body));
    } catch (failure) {
      if (turn === latest.current) setError((failure instanceof Error && failure.message) || 'The alert history could not be loaded.');
    }
  }, [apiUrl, environment, project]);

  useEffect(() => {
    if (router.isReady) void load();
  }, [load, router.isReady]);

  const decide = async (item: AlertSuggestion, reject: boolean) => {
    setBusy(true);
    setProblem('');
    try {
      const response = await portalFetch(buildPortalApiUrl(apiUrl, PATH), {
        method: 'POST',
        token: localStorage.getItem('devops_token'),
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: item.id, reject, reason: reject ? reason.trim() : '' }),
      });
      if (response.status === 401) expireSession();
      const body = (await response.json().catch(() => ({}))) as { error?: string };
      if (!response.ok) throw new Error(body.error);
      setTurning(null);
      setReason('');
      setSaid(reject ? `Turned down the change for ${item.title}.` : `The change for ${item.title} is offered again.`);
      await load();
    } catch (failure) {
      setProblem((failure instanceof Error && failure.message) || 'The decision could not be saved. Try again.');
    } finally {
      setBusy(false);
    }
  };

  const copy = async (item: AlertSuggestion) => {
    try {
      await navigator.clipboard.writeText(exportText(item));
      setSaid(`Copied the change for ${item.title}.`);
    } catch {
      setSaid('The browser did not allow copying. Download the change instead.');
    }
  };

  const download = (item: AlertSuggestion) => {
    const url = URL.createObjectURL(new Blob([exportText(item)], { type: 'text/plain' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = `alert-change-${item.id}.txt`;
    link.click();
    URL.revokeObjectURL(url);
    setSaid(`Downloaded the change for ${item.title}.`);
  };

  return (
    <DevOpsLayout>
      <Head>
        <title>Alert suggestions - OpsTrellis</title>
      </Head>
      <div className="portal-page">
        <PageHead title={pageHeading(data)} subtitle="Changes that would have kept past alerts quiet without missing one that somebody acted on. You make the change in your monitoring tool." />
        <p role="status" className="alert-suggestion__said">{said}</p>
        {error ? (
          <div className="alert alert-error" role="alert">
            {error}{' '}
            <Button small onClick={() => void load()}>Try again</Button>
          </div>
        ) : null}
        {problem && !turning ? <div className="alert alert-error" role="alert">{problem}</div> : null}
        {!data && !error ? <Card loading /> : null}
        {data ? (
          <>
            {data.suggestions.length === 0 ? (
              <Card>
                <EmptyState title="No change to suggest" body={checkedWords(data)} action={data.alerts ? undefined : <Link className="btn btn-secondary" href="/integrations">Open integrations</Link>} />
              </Card>
            ) : (
              <p>{checkedWords(data)}</p>
            )}
            {data.suggestions.map((item) => (
              <Suggestion key={item.id} item={item} start={item.id === opened} onCopy={copy} onDownload={download}>
                {item.can_decide ? <Button look="ghost" onClick={() => { setProblem(''); setReason(''); setTurning(item); }}>Turn down</Button> : null}
              </Suggestion>
            ))}
            {data.rejected.length ? (
              <Card aria-labelledby="turned-down">
                <h2 id="turned-down" className="portal-surface__title">Turned down</h2>
                <ul className="alert-suggestion__rejected">
                  {data.rejected.map((item) => (
                    <li key={item.id}>
                      <div>
                        <strong>{item.title}</strong> on {item.service}: {changeTitle(item)}
                        <p>
                          “{item.rejected?.reason}” {item.rejected?.by || 'Unknown'}, <span title={exactTimeTitle(item.rejected?.at)}>{formatOperationalTime(item.rejected?.at)}</span>
                        </p>
                      </div>
                      {item.can_decide ? <Button small disabled={busy} aria-label={`Offer the change for ${item.title} again`} onClick={() => void decide(item, false)}>Offer again</Button> : null}
                    </li>
                  ))}
                </ul>
              </Card>
            ) : null}
          </>
        ) : null}
      </div>
      {turning ? (
        <Dialog
          title="Turn down this change?"
          onClose={() => setTurning(null)}
          busy={busy}
          error={problem}
          actions={
            <>
              <Button onClick={() => setTurning(null)} disabled={busy}>Cancel</Button>
              <Button look="primary" busy={busy} disabled={!reason.trim()} onClick={() => void decide(turning, true)}>Turn down</Button>
            </>
          }
        >
          <p>{turning.title}: {changeTitle(turning)}. It is not offered again unless someone brings it back.</p>
          <Field label="Reason" required>
            <textarea className="input" rows={3} maxLength={REASON_LIMIT} value={reason} onChange={(event) => setReason(event.target.value)} />
          </Field>
        </Dialog>
      ) : null}
    </DevOpsLayout>
  );
}

function Suggestion({ item, start, onCopy, onDownload, children }: { item: AlertSuggestion; start: boolean; onCopy: (item: AlertSuggestion) => void; onDownload: (item: AlertSuggestion) => void; children: ReactNode }) {
  const [open, setOpen] = useState(start);
  const heading = `alert-${item.id}`;
  return (
    <Card className="alert-suggestion" aria-labelledby={heading}>
      <p className="alert-suggestion__what">
        {item.title} · <Link href={`/services/${item.service_id}`}>{item.service}</Link>{item.environment ? ` · ${item.environment}` : ''}
      </p>
      <h2 id={heading} className="portal-surface__title">{changeTitle(item)}</h2>
      <p>{item.text}</p>
      <dl className="alert-suggestion__facts">
        {evidenceRows(item).map(([name, value]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      <div className="alert-suggestion__actions">
        <Button look="primary" onClick={() => onCopy(item)}>Copy the change</Button>
        <Button onClick={() => onDownload(item)}>Download</Button>
        <Button look="ghost" aria-expanded={open} aria-controls={`${heading}-past`} onClick={() => setOpen(!open)}>{open ? 'Hide past alerts' : 'See past alerts'}</Button>
        {children}
      </div>
      <div id={`${heading}-past`} hidden={!open} tabIndex={-1}>
        {open ? (
          <>
            <RecordBrief kind="alert" id={item.id} title="In plain words" changed={`${item.fired}-${item.quieted}`} home={`${heading}-past`} live={false} />
            <div className="alert-suggestion__table" role="region" aria-label={`Past alerts of ${item.title}`} tabIndex={0}>
              <table className="templates-table">
                <thead>
                  <tr>
                    <th scope="col">Fired</th>
                    <th scope="col">Lasted</th>
                    <th scope="col">What happened</th>
                    <th scope="col">Under the new rule</th>
                  </tr>
                </thead>
                <tbody>
                  {item.past.map((past, index) => (
                    <tr key={`${past.started_at}-${index}`}>
                      <td title={exactTimeTitle(past.started_at)}>{formatShortTime(past.started_at)}</td>
                      <td>{lengthWords(past.minutes)}</td>
                      <td>
                        {outcomeWords(past)}
                        {past.incident_id ? <> (<Link href={`/incidents/${past.incident_id}`}>{past.incident_number}</Link>)</> : null}
                      </td>
                      <td>{past.quiet ? <Status level="info">{underNewRule(item, past)}</Status> : underNewRule(item, past)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {item.past.length < item.fired ? <p>The {item.past.length} most recent of {item.fired} are listed.</p> : null}
          </>
        ) : null}
      </div>
    </Card>
  );
}
