import Head from 'next/head';
import { useCallback, useEffect, useState } from 'react';
import { EmptyState, buildPortalApiUrl, formatCalendarDate, LoadState, portalFetch, type LoadFailure } from '@infragate/ui';
import AIAreas from '../components/AIAreas';
import HelperCounts from '../components/HelperCounts';
import DevOpsLayout from '../components/DevOpsLayout';
import { useApiUrl } from '../context/ApiUrlContext';
import { answerTime, featureName, usefulShare, type AssistantWeek } from '../lib/assistantUsage';
import { expireSession } from '../lib/sessionExpiry';

interface AssistantAdmin {
  settings: { enabled: boolean; hourly_limit: number; written_briefs?: boolean };
  model_ready: boolean;
  weeks: AssistantWeek[];
  complaints: { feature: string; reason: string; at: string }[];
}

/** The off switch and limit for written answers, and what people think of them. */
export default function AssistantSettingsPage() {
  const apiUrl = useApiUrl();
  const [data, setData] = useState<AssistantAdmin | null>(null);
  const [enabled, setEnabled] = useState(true);
  const [briefs, setBriefs] = useState(false);
  const [limit, setLimit] = useState('');
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const call = useCallback(
    async (init: { method?: string; body?: string } = {}) => {
      const token = localStorage.getItem('devops_token');
      const response = await portalFetch(buildPortalApiUrl(apiUrl, '/api/devops/assistant'), { ...init, token, headers: { 'Content-Type': 'application/json' } });
      if (response.status === 401) expireSession();
      const body = await response.json().catch(() => ({}));
      if (response.ok) {
        const next = body as AssistantAdmin;
        setData(next);
        setEnabled(next.settings.enabled);
        setBriefs(next.settings.written_briefs === true);
        setLimit(String(next.settings.hourly_limit));
      }
      return { ok: response.ok, status: response.status, message: (body as { error?: string }).error };
    },
    [apiUrl],
  );

  const load = useCallback(async () => {
    setFailure(null);
    const result = await call().catch(() => ({ ok: false, status: undefined, message: 'request failed' }));
    if (!result.ok) setFailure({ label: 'the assistant settings', status: result.status, message: result.message });
  }, [call]);

  useEffect(() => {
    void load();
  }, [load]);

  const save = async () => {
    setSaving(true);
    setError('');
    setNotice('');
    const result = await call({ method: 'PATCH', body: JSON.stringify({ enabled, hourly_limit: Number(limit), written_briefs: briefs }) }).catch(() => ({ ok: false, message: '' }));
    if (result.ok) setNotice('Assistant settings saved.');
    else setError(result.message || 'The assistant settings could not be saved. Try again.');
    setSaving(false);
  };

  const validLimit = /^[1-9]\d*$/.test(limit) && Number(limit) <= 500;
  return (
    <DevOpsLayout>
      <Head>
        <title>Assistant - OpsTrellis</title>
      </Head>
      <div className="alert-page">
        <header className="work-page__head">
          <div>
            <h1>Assistant</h1>
            <p>Turn written answers on or off, and see how people rate them.</p>
          </div>
        </header>
        <LoadState failure={failure} onRetry={() => void load()} />
        {error ? (
          <div className="alert alert-error" role="alert">
            {error}
          </div>
        ) : null}
        {notice ? (
          <div className="alert alert-success" role="status">
            {notice}
          </div>
        ) : null}
        {!data && !failure ? <div className="empty-state">Loading assistant settings…</div> : null}
        {data ? (
          <>
            <section className="portal-surface" aria-labelledby="assistant-controls">
              <h2 id="assistant-controls" className="portal-surface__title assistant-settings__head">
                Settings
              </h2>
              {!data.model_ready ? <p className="alert-hint">No model key is set on the server, so nothing is sent to a model. People see the matching records instead.</p> : null}
              <form
                className="alert-channels"
                onSubmit={(event) => {
                  event.preventDefault();
                  void save();
                }}
              >
                <label className="alert-switch-row">
                  <span className="alert-switch">
                    Written answers
                    <input type="checkbox" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} />
                  </span>
                  <span className="alert-hint">When off, nothing is sent to the model. People still see the matching records.</span>
                </label>
                <label className="alert-switch-row">
                  <span className="alert-switch">
                    Written summaries on incidents and requests
                    <input type="checkbox" checked={briefs} disabled={!enabled} onChange={(event) => setBriefs(event.target.checked)} />
                  </span>
                  <span className="alert-hint">Turn this on once the answer check has passed with your model. When off, fixed rules put the summaries together from the records.</span>
                </label>
                <label className="alert-switch-row">
                  <span className="alert-switch">
                    Written answers per person, per hour
                    <input className="input assistant-settings__limit" inputMode="numeric" value={limit} aria-invalid={!validLimit} onChange={(event) => setLimit(event.target.value)} />
                  </span>
                  <span className="alert-hint">{validLimit ? 'After this, people see the matching records until the hour has passed. Summaries have the same limit, counted separately.' : 'Enter a whole number from 1 to 500.'}</span>
                </label>
                <div className="assistant-settings__save">
                  <button type="submit" className="btn btn-primary" disabled={saving || !validLimit || (enabled === data.settings.enabled && briefs === (data.settings.written_briefs === true) && Number(limit) === data.settings.hourly_limit)}>
                    {saving ? 'Saving…' : 'Save'}
                  </button>
                </div>
              </form>
            </section>
            <section className="portal-surface" aria-labelledby="assistant-usage">
              <h2 id="assistant-usage" className="portal-surface__title">
                Use by week
              </h2>
              <p className="portal-surface__subtitle">The last 8 weeks. Questions and answers are not stored. Written summaries are kept without people’s names, so they can be shown again.</p>
              {data.weeks.length === 0 ? (
                <EmptyState title="No questions have been asked yet" body="Open Ask OpsTrellis on any page and ask one. The weekly counts appear here after that." />
              ) : (
                <div className="ig-table-wrap" tabIndex={0} role="region" aria-labelledby="assistant-usage">
                  <table className="ig-table">
                    <thead>
                      <tr>
                        <th scope="col">Week of</th>
                        <th scope="col">Where</th>
                        <th scope="col">Uses</th>
                        <th scope="col">Written by AI</th>
                        <th scope="col">People</th>
                        <th scope="col">Rated useful</th>
                        <th scope="col">Average time</th>
                      </tr>
                    </thead>
                    <tbody>
                      {data.weeks.map((week) => (
                        <tr key={`${week.week}-${week.feature}`}>
                          <td>{formatCalendarDate(week.week)}</td>
                          <td>{featureName(week.feature)}</td>
                          <td>{week.questions}</td>
                          <td>{week.written}</td>
                          <td>{week.people}</td>
                          <td>{usefulShare(week)}</td>
                          <td>{answerTime(week.average_ms)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              {data.complaints.length > 0 ? (
                <>
                  <h3 className="assistant-settings__reasons-title">Why answers were not right</h3>
                  <ul className="assistant-settings__reasons">
                    {data.complaints.map((item) => (
                      <li key={`${item.at}-${item.reason}`}>
                        {featureName(item.feature)}: {item.reason}
                      </li>
                    ))}
                  </ul>
                </>
              ) : null}
            </section>
          </>
        ) : null}
        <AIAreas />
        <HelperCounts />
      </div>
    </DevOpsLayout>
  );
}
