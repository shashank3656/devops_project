import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import { Button, ButtonLink, Card, Field, LoadState, MoreDetails, PageHead, Status, type LoadFailure } from '@infragate/ui';
import { CheckPage, IncidentOf, When } from '../../../components/appCheck';
import CodeChange from '../../../components/CodeChange';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { answerError, fixesOf, incidentHref, openProblem, partName, proofName, severityLevel, severityName, updateCommand, whereIs, type Problem } from '../../../lib/appCheck';
import { canUpdatePackage, packageRecord } from '../../../lib/helpers';
import { asRows, lifecycleLabel, queryText, vulnRequest } from '../../../lib/securityVuln';

interface DraftTest { test: string; runs: string; note: string }
interface ProblemEvent { kind: string; detail: string; created_at: string }
interface ExceptionRow { id: number; kind: string; status: string; reason: string; expires_at: string }

export default function CheckProblemPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const id = router.isReady ? queryText(router.query.id) : '';
  const [problem, setProblem] = useState<Problem | null>(null);
  const [events, setEvents] = useState<ProblemEvent[]>([]);
  const [exceptions, setExceptions] = useState<ExceptionRow[]>([]);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [owner, setOwner] = useState('');
  const [due, setDue] = useState('');
  const [reason, setReason] = useState('');
  const [until, setUntil] = useState('');
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [draft, setDraft] = useState<DraftTest | null>(null);

  const load = useCallback(async () => {
    if (!id) return;
    const answer = await vulnRequest(apiUrl, `/api/devops/checks/problems/${id}`).catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    if (answer.status !== 200) {
      setFailure({ label: 'this problem', status: answer.status || undefined, message: answerError(answer.body, 'request failed') });
      return;
    }
    const next = answer.body.problem as Problem;
    setFailure(null);
    setProblem(next);
    setOwner(next.owner);
    setDue(next.due_at ? next.due_at.slice(0, 10) : '');
    setEvents(asRows<ProblemEvent>(answer.body.events));
    setExceptions(asRows<ExceptionRow>(answer.body.exceptions));
  }, [apiUrl, id]);

  useEffect(() => {
    void load();
  }, [load]);

  const send = async (name: string, path: string, method: 'POST' | 'PATCH', body: unknown, done: string) => {
    setBusy(name);
    setError('');
    setNotice('');
    const answer = await vulnRequest(apiUrl, path, method, body).catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    setBusy('');
    if (answer.status !== 200 && answer.status !== 201) {
      setError(answerError(answer.body, 'That did not work. Try again.'));
      return null;
    }
    if (done) setNotice(done);
    await load();
    return answer.body;
  };

  const again = async () => {
    const answer = await send('again', `/api/devops/checks/problems/${id}/check-again`, 'POST', {}, '');
    if (answer?.id) void router.push(`/security/check/run?id=${answer.id}`);
  };
  const explain = async () => {
    const answer = await send('explain', `/api/devops/checks/problems/${id}/explain`, 'POST', {}, '');
    if (typeof answer?.note === 'string' && answer.note) setNotice(answer.note);
  };

  const draftTest = async () => {
    const answer = await send('test', `/api/devops/checks/problems/${id}/draft-test`, 'POST', {}, '');
    setDraft((answer?.draft as DraftTest | undefined) || null);
    if (typeof answer?.note === 'string' && answer.note) setNotice(answer.note);
  };

  const ai = problem?.ai;
  const open = problem ? openProblem(problem) : false;
  const fix = problem ? { ...fixesOf([problem])[0], title: problem.title } : null;
  const here = `/security/check/problem?id=${id}`;
  return (
    <CheckPage title={problem?.title || 'Problem'}>
      <PageHead
        eyebrow="Security"
        title={problem?.title || 'Problem'}
        subtitle={problem ? `${partName(problem.part)} of ${problem.place}` : undefined}
        actions={<><ButtonLink href={problem?.last_check_id ? `/security/check/run?id=${problem.last_check_id}` : '/security/check'}>Back to the check</ButtonLink>{problem && open ? <Button look="primary" busy={busy === 'again'} disabled={busy !== ''} onClick={() => void again()}>{busy === 'again' ? 'Starting…' : 'Check again'}</Button> : null}</>}
      />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!problem && !failure ? <Card aria-label="Problem" loading /> : null}
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {notice ? <p className="alert alert-success" role="status">{notice}</p> : null}
      {problem && fix ? (
        <>
          <section className="portal-surface" aria-label="In short">
            <div className="app-check__line">
              <Status level={severityLevel(problem.severity)}>{severityName(problem.severity)}</Status>
              <span>{proofName(problem.state)}</span>
              <span>{open ? 'Open' : lifecycleLabel(problem.status)}</span>
              <span className="app-check__incident"><IncidentOf fix={fix} back={here} /></span>
            </div>
            {problem.reasons?.length ? <p>Place {problem.rank || 1} in the list: {problem.reasons.join('. ')}.</p> : null}
          </section>
          <section className="portal-surface" aria-labelledby="wrong">
            <h2 className="portal-surface__title" id="wrong">What is wrong</h2>
            <p>{ai?.explanation || problem.why || 'Unknown'}</p>
            {ai?.impact ? <><h3>What could happen</h3><p>{ai.impact}</p></> : null}
            <h3>Proof</h3>
            <p><code>{whereIs(problem)}</code>{problem.source_url ? <> <a href={problem.source_url} target="_blank" rel="noreferrer">Open the line</a></> : null}</p>
            {problem.proof ? <pre className="app-check__code" tabIndex={0} aria-label="What was found">{problem.proof}</pre> : null}
          </section>
          <section className="portal-surface" aria-labelledby="fix">
            <h2 className="portal-surface__title" id="fix">How to fix it</h2>
            <p>{ai?.fix || problem.fix || 'Unknown'}</p>
            {open && updateCommand(problem) ? <><h3>Command</h3><pre className="app-check__code" tabIndex={0} aria-label="Command">{updateCommand(problem)}</pre><p className="alert-hint">{problem.direct ? 'Run' : 'Another package brings this one in. Run'} this on a new branch, run your tests, then check the app again.</p></> : null}
            {open && canUpdatePackage(problem) ? <><h3>Open a pull request</h3><CodeChange ask={{ source: 'package_fix', problem_id: problem.id }} projectId={problem.project_id} record={packageRecord(problem.file, problem.package || '')} only={problem.place} /></> : null}
            {ai?.code_change ? <><h3>Suggested change</h3><pre className="app-check__code" tabIndex={0} aria-label="Suggested change">{ai.code_change}</pre><p className="alert-hint">Test this before you use it.</p></> : null}
            {ai?.likely_false_alarm ? <p>AI thinks this may be a false alarm: {ai.false_alarm_reason} Only a person can close it.</p> : null}
            {ai ? (
              <div className="app-check__line">
                <span>Written by AI. Is it right?</span>
                <Button small disabled={busy !== ''} onClick={() => void send('rate', `/api/devops/checks/problems/${id}/feedback`, 'POST', { helpful: true }, 'Thank you.')}>Yes</Button>
                <Button small disabled={busy !== ''} onClick={() => void send('rate', `/api/devops/checks/problems/${id}/feedback`, 'POST', { helpful: false }, 'Thank you. This helps us to find wrong texts.')}>No</Button>
              </div>
            ) : <Button busy={busy === 'explain'} disabled={busy !== ''} onClick={() => void explain()}>{busy === 'explain' ? 'Asking…' : 'Explain with AI'}</Button>}
            {draft ? (
              <>
                <h3>Test written by AI</h3>
                <pre className="app-check__code" tabIndex={0} aria-label="Drafted test">{draft.test}</pre>
                <p>Run it with <code>{draft.runs}</code>. {draft.note}</p>
                <p className="alert-hint">Read it before you run it. It must fail now, and pass after the fix.</p>
              </>
            ) : open && problem.kind === 'code' && problem.part !== 'secret' ? <Button busy={busy === 'test'} disabled={busy !== ''} onClick={() => void draftTest()}>{busy === 'test' ? 'Writing…' : 'Draft a test with AI'}</Button> : null}
          </section>
          <section className="portal-surface" aria-labelledby="who">
            <h2 className="portal-surface__title" id="who">Who fixes it</h2>
            <form
              onSubmit={(event) => {
                event.preventDefault();
                void send('save', `/api/devops/security/findings/${id}`, 'PATCH', { owner, due_at: due }, 'Saved.');
              }}
            >
              <div className="portal-form-grid">
                <Field label="Owner"><input className="input" value={owner} placeholder="A person or team" onChange={(event) => setOwner(event.target.value)} /></Field>
                <Field label="Fix before"><input className="input" type="date" value={due} onChange={(event) => setDue(event.target.value)} /></Field>
              </div>
              <div className="portal-form-actions">
                <Button type="submit" busy={busy === 'save'} disabled={busy !== ''}>Save</Button>
                {open && !fix.incident?.open && !fix.suggested ? <Link href={incidentHref(fix, here)}>Open an incident</Link> : null}
                <Link href={`/security/vulnerabilities/findings/${problem.id}`}>Link a change, ticket or Jira</Link>
              </div>
            </form>
            {open ? (
              <MoreDetails title="Accept it for now" note="A manager decides, until a date">
                <form
                  onSubmit={(event) => {
                    event.preventDefault();
                    void send('accept', `/api/devops/security/findings/${id}/exceptions`, 'POST', { kind: 'exception', reason, evidence: '', issuer: '', expires_at: until }, 'Saved. The problem comes back after that date.');
                  }}
                >
                  <div className="portal-form-grid">
                    <Field label="Reason" required><input className="input" required value={reason} onChange={(event) => setReason(event.target.value)} /></Field>
                    <Field label="Until" required><input className="input" type="date" required value={until} onChange={(event) => setUntil(event.target.value)} /></Field>
                  </div>
                  <Button type="submit" busy={busy === 'accept'} disabled={busy !== ''}>Send</Button>
                </form>
              </MoreDetails>
            ) : null}
            {exceptions.length ? <ul className="sre-monitor-list">{exceptions.map((one) => <li key={one.id}><strong>Accepted for now, {one.status}</strong><span>{one.reason}, until <When value={one.expires_at} /></span></li>)}</ul> : null}
          </section>
          <MoreDetails title="Record of this problem" note={`First seen ${problem.first_seen_at.slice(0, 10)}`}>
            <dl className="sre-meta">
              <div className="sre-meta__item"><dt>Found by</dt><dd>{problem.tool || 'Unknown'}</dd></div>
              <div className="sre-meta__item"><dt>Rule</dt><dd>{problem.rule || 'Unknown'}</dd></div>
              <div className="sre-meta__item"><dt>Kind of weakness</dt><dd>{problem.cwe || 'Unknown'}</dd></div>
              <div className="sre-meta__item"><dt>Service</dt><dd>{problem.service || 'Unknown'}</dd></div>
              <div className="sre-meta__item"><dt>Open to the internet</dt><dd>{problem.internet === 'yes' ? 'Yes' : 'Unknown'}</dd></div>
              <div className="sre-meta__item"><dt>Live</dt><dd>{problem.live === 'yes' ? 'Yes' : problem.live === 'no' ? 'No' : 'Unknown'}</dd></div>
              <div className="sre-meta__item"><dt>Last seen</dt><dd><When value={problem.last_seen_at} /></dd></div>
            </dl>
            {events.length ? <ul className="sre-monitor-list">{events.map((event, index) => <li key={`${event.created_at}-${index}`}><strong>{event.kind.replace(/_/g, ' ')}</strong><span>{event.detail} <When value={event.created_at} /></span></li>)}</ul> : null}
          </MoreDetails>
        </>
      ) : null}
    </CheckPage>
  );
}
