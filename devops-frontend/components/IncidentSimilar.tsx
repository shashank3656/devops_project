import Link from 'next/link';
import { useCallback, useEffect, useRef, useState } from 'react';
import { LoadState, buildPortalApiUrl, formatOperationalTime, portalFetch, type LoadFailure } from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import { recordReference } from '../lib/recordRef';
import { expireSession } from '../lib/sessionExpiry';
import { readSimilarResult, resolveTimeLabel, type SimilarIncident, type SimilarResult } from '../lib/similarIncidents';

const TOKEN_KEY = 'devops_token';
const EMPTY: SimilarResult = { articles: [], similar: [], knownError: null, canDismiss: false };

/** Up to three past incidents that match by written rules, and how each was fixed (SHA-80). */
export default function IncidentSimilar({ incidentId }: { incidentId: number }) {
  const apiUrl = useApiUrl();
  const [result, setResult] = useState<SimilarResult>(EMPTY);
  const [loading, setLoading] = useState(true);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [error, setError] = useState('');
  const [busyId, setBusyId] = useState(0);
  const [dismissed, setDismissed] = useState<SimilarIncident | null>(null);
  const latest = useRef(0);
  const statusRef = useRef<HTMLDivElement>(null);

  const load = useCallback(async () => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!apiUrl || incidentId <= 0) return;
    if (!token) {
      expireSession();
      return;
    }
    const call = ++latest.current;
    const url = buildPortalApiUrl(apiUrl, `/api/devops/incidents/${incidentId}/similar`);
    setLoading(true);
    setFailure(null);
    setError('');
    setDismissed(null);
    setResult(EMPTY);
    try {
      const response = await portalFetch(url, { token, timeoutMs: 12000 });
      if (call !== latest.current) return;
      if (response.status === 401) {
        expireSession();
        return;
      }
      if (!response.ok) {
        setFailure({ label: 'similar incidents', status: response.status, url });
        return;
      }
      const body = await response.json();
      if (call === latest.current) setResult(readSimilarResult(body));
    } catch (err) {
      if (call !== latest.current) return;
      const timedOut = err instanceof Error && err.name === 'AbortError';
      setFailure({ label: 'similar incidents', status: timedOut ? 'timed out' : undefined, url, message: timedOut ? 'timed out' : 'request failed' });
    } finally {
      if (call === latest.current) setLoading(false);
    }
  }, [apiUrl, incidentId]);

  useEffect(() => {
    void load();
    return () => {
      latest.current += 1;
    };
  }, [load]);

  const mark = async (item: SimilarIncident, relevant: boolean) => {
    const token = localStorage.getItem(TOKEN_KEY);
    if (!token || busyId) return;
    const call = latest.current;
    setBusyId(item.id);
    setError('');
    try {
      const response = await portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/incidents/${incidentId}/similar/${item.id}/not-relevant`), {
        method: relevant ? 'DELETE' : 'POST',
        token,
      });
      if (response.status === 401) {
        expireSession();
        return;
      }
      const body = await response.json().catch(() => ({}));
      if (call !== latest.current) return;
      if (!response.ok) {
        setError(typeof body.error === 'string' && body.error ? body.error : 'The match could not be updated. Try again.');
        return;
      }
      setResult(readSimilarResult(body));
      setDismissed(relevant ? null : item);
      statusRef.current?.focus();
    } catch {
      if (call === latest.current) setError('The match could not be updated. Check your connection and try again.');
    } finally {
      setBusyId(0);
    }
  };

  const { articles, similar, knownError, canDismiss } = result;
  const reference = (item: SimilarIncident) => item.incident_number || recordReference('INC', item.id);

  return (
    <section className="portal-surface similar-incidents" aria-labelledby="similar-incidents-title">
      <h2 className="portal-surface__title" id="similar-incidents-title">Similar past incidents</h2>
      <p className="portal-surface__subtitle">Matched by alert, service, category and words in the summary.</p>
      {failure ? <LoadState failure={failure} onRetry={() => void load()} /> : null}
      {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
      <div role="status" tabIndex={-1} ref={statusRef}>
        {loading ? <p className="work-empty">Looking for similar incidents…</p> : null}
        {dismissed ? (
          <p className="similar-incidents__notice">
            {reference(dismissed)} is hidden from this incident for everyone.{' '}
            <button type="button" className="btn btn-secondary btn-sm" disabled={busyId > 0} onClick={() => void mark(dismissed, true)}>Undo</button>
          </p>
        ) : null}
        {!loading && !failure && similar.length === 0 && articles.length === 0 ? <p className="work-empty">No similar incidents found.</p> : null}
      </div>
      {knownError ? (
        <article className="similar-incidents__item similar-incidents__item--known">
          <h3>
            Known error: <Link href={`/problems/${knownError.id}`}>{knownError.problem_number || recordReference('PRB', knownError.id)}</Link>
          </h3>
          <p>{knownError.summary}</p>
          <p className="similar-incidents__why">{knownError.why}</p>
          <dl>
            <div><dt>Workaround</dt><dd>{knownError.workaround}</dd></div>
          </dl>
        </article>
      ) : null}
      {articles.map((article) => (
        <article className="similar-incidents__item similar-incidents__item--known" key={`article-${article.id}`}>
          <h3>
            Article: <Link href={`/knowledge/${article.id}`}>{article.article_number}</Link> {article.title}
          </h3>
          <p className="similar-incidents__why">{article.why}</p>
        </article>
      ))}
      {similar.map((item) => (
        <article className="similar-incidents__item" key={item.id}>
          <h3><Link href={`/incidents/${item.id}`}>{reference(item)}</Link> {item.summary}</h3>
          <p className="similar-incidents__why">{item.why}</p>
          <dl>
            <div><dt>How it was fixed</dt><dd>{item.recovery_note || 'No recovery note was written.'}</dd></div>
            <div><dt>Linked change</dt><dd>{item.change_id ? <Link href={`/changes/${item.change_id}`}>{item.change_number || recordReference('CHG', item.change_id)}</Link> : 'None linked'}</dd></div>
            <div><dt>Time to resolve</dt><dd>{resolveTimeLabel(item.minutes_to_resolve)}</dd></div>
            <div><dt>Started</dt><dd>{item.started_at ? formatOperationalTime(item.started_at) : 'Unknown'}</dd></div>
          </dl>
          {canDismiss ? (
            <button type="button" className="btn btn-secondary btn-sm" disabled={busyId > 0} aria-label={`${reference(item)} is not relevant`} onClick={() => void mark(item, false)}>
              {busyId === item.id ? 'Hiding…' : 'Not relevant'}
            </button>
          ) : null}
        </article>
      ))}
    </section>
  );
}
