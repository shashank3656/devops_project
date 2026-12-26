import { useRouter } from 'next/router';
import { useCallback, useEffect, useState } from 'react';
import { Button, ButtonLink, Card, EmptyState, LoadState, PageHead, Status, buildPortalApiUrl, portalFetch, type LoadFailure } from '@infragate/ui';
import { CheckedLists, CheckPage, FixList, When } from '../../../components/appCheck';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { answerError, checkState, fixesOf, isOpenCheck, kindName, openProblem, severityLevel, severityName, whereIs, type AppCheck, type Problem } from '../../../lib/appCheck';
import { asRows, queryText, vulnRequest } from '../../../lib/securityVuln';

interface PullRequestProblem { key: string; title: string; severity: string; file: string; line: number; fixed: boolean }

export default function CheckRunPage() {
  const apiUrl = useApiUrl();
  const router = useRouter();
  const id = router.isReady ? queryText(router.query.id) : '';
  const [check, setCheck] = useState<AppCheck | null>(null);
  const [problems, setProblems] = useState<Problem[]>([]);
  const [added, setAdded] = useState<PullRequestProblem[]>([]);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    if (!id) return;
    const answer = await vulnRequest(apiUrl, `/api/devops/checks/${id}`).catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    if (answer.status !== 200) {
      setFailure({ label: 'this check', status: answer.status || undefined, message: answerError(answer.body, 'request failed') });
      return;
    }
    setFailure(null);
    setCheck(answer.body.check as AppCheck);
    setProblems(asRows<Problem>(answer.body.problems));
    setAdded(asRows<PullRequestProblem>(answer.body.pull_request_problems));
  }, [apiUrl, id]);

  useEffect(() => {
    void load();
  }, [load]);

  const open = isOpenCheck(check);
  useEffect(() => {
    if (!open) return undefined;
    const timer = window.setInterval(() => void load(), 2000);
    return () => window.clearInterval(timer);
  }, [load, open]);

  const send = async (path: string, body: unknown, done: string, method: 'POST' | 'DELETE' = 'POST') => {
    setBusy(true);
    setError('');
    const answer = await vulnRequest(apiUrl, path, method, body).catch(() => ({ status: 0, body: {} as Record<string, unknown> }));
    setBusy(false);
    if (answer.status !== 200 && answer.status !== 201) setError(answerError(answer.body, 'That did not work. Try again.'));
    else setNotice(done);
    await load();
  };

  const report = async () => {
    setError('');
    const response = await portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/checks/${id}/report`), { token: localStorage.getItem('devops_token') }).catch(() => null);
    if (!response?.ok) {
      setError('The report could not be made. Try again.');
      return;
    }
    const link = document.createElement('a');
    link.href = URL.createObjectURL(await response.blob());
    link.download = `check-${id}.html`;
    link.click();
    URL.revokeObjectURL(link.href);
  };

  const state = check ? checkState(check) : null;
  const still = problems.filter(openProblem);
  const again = check && `/security/check/new?kind=${check.kind}${check.kind === 'code' ? `&repo_id=${check.repo_id}` : `&target_id=${check.target_id}`}`;

  return (
    <CheckPage title={check?.place ? `Check of ${check.place}` : 'Check'}>
      <PageHead
        eyebrow="Security"
        title={check?.place || 'Check'}
        subtitle={check ? <>{check.pr_number ? `Pull request ${check.pr_number}` : kindName(check.kind)}. Started <When value={check.created_at} />.</> : undefined}
        actions={<><ButtonLink href="/security/check">All checks</ButtonLink>{check && !open ? <Button onClick={() => void report()}>Download the report</Button> : null}</>}
      />
      <LoadState failure={failure} onRetry={() => void load()} />
      {!check && !failure ? <Card aria-label="Check" loading /> : null}
      {error ? <p className="alert alert-error" role="alert">{error}</p> : null}
      {notice ? <p className="alert alert-success" role="status">{notice}</p> : null}
      {check && state ? (
        <>
          <section className="portal-surface" aria-label="Progress">
            <Status level={state.level}>{state.text}</Status>
            {open ? (
              <>
                <progress className="app-check__bar" value={check.percent} max={100} aria-label="Progress of the check" />
                <p role="status">{check.step || 'Waiting to start'}</p>
                <p className="alert-hint">You can leave this page. The check goes on.</p>
                <Button look="danger" busy={busy || check.stop_asked} onClick={() => void send(`/api/devops/checks/${check.id}/stop`, {}, 'The check stops within ten seconds.')}>{check.stop_asked ? 'Stopping…' : 'Stop'}</Button>
              </>
            ) : null}
            {check.state === 'failed' ? <><p role="alert">{check.error || 'The check did not finish.'} No older problem was marked as fixed.</p>{again ? <ButtonLink look="primary" href={again}>Try again</ButtonLink> : null}</> : null}
            {check.state === 'stopped' ? <><p>Problems found before the stop are below. No older problem was marked as fixed.</p>{again ? <ButtonLink look="primary" href={again}>Start again</ButtonLink> : null}</> : null}
          </section>
          {added.length ? (
            <section className="portal-surface" aria-labelledby="pull-request">
              <h2 className="portal-surface__title" id="pull-request">Added by this pull request</h2>
              <ul className="sre-monitor-list">
                {added.map((one) => <li key={one.key}><strong>{one.title}</strong><span><Status level={one.fixed ? 'healthy' : severityLevel(one.severity)}>{one.fixed ? 'Fixed' : severityName(one.severity)}</Status> {whereIs({ ...one, place: '' })}</span></li>)}
              </ul>
            </section>
          ) : null}
          {still.length ? (
            <section className="portal-surface" aria-labelledby="found">
              <h2 className="portal-surface__title" id="found">What to fix, the most urgent first</h2>
              <FixList fixes={fixesOf(still)} back={`/security/check/run?id=${check.id}`} />
            </section>
          ) : null}
          {check.state === 'done' && !still.length && !added.length ? <EmptyState title={check.not_checked?.length ? 'Nothing found in what was checked' : 'No open problems'} body="See below what was looked at and what was not." action={<ButtonLink href="/security/check/new">Check another place</ButtonLink>} /> : null}
          {!open ? <CheckedLists check={check} /> : null}
          {check.state === 'done' && !check.pr_number && (check.kind === 'web' || check.kind === 'code' || check.kind === 'api') ? (
            <section className="portal-surface" aria-labelledby="repeat">
              <h2 className="portal-surface__title" id="repeat">Repeat this check</h2>
              <p>New problems then show up without anyone starting it.</p>
              <div className="portal-form-actions">
                {[[1, 'Every day'], [7, 'Every week'], [30, 'Every month']].map(([days, label]) => <Button key={days} busy={busy} onClick={() => void send('/api/devops/checks/schedules', { check_id: check.id, every_days: days }, `Saved. The check repeats: ${String(label).toLowerCase()}.`)}>{label}</Button>)}
              </div>
            </section>
          ) : null}
        </>
      ) : null}
    </CheckPage>
  );
}
