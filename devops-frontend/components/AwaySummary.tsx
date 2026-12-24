import { useEffect, useState } from 'react';
import { AssistantStatements, buildPortalApiUrl, portalFetch } from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import { readBrief, type RecordBriefData } from '../lib/recordBrief';

/** What changed since this person last opened the Overview (SHA-84). Nothing is shown when they were not away. */
export default function AwaySummary({ projectId }: { projectId: number }) {
  const apiUrl = useApiUrl();
  const [brief, setBrief] = useState<RecordBriefData | null>(null);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    let current = true;
    const token = localStorage.getItem('devops_token');
    if (!apiUrl || !token) return;
    setBrief(null);
    // Extra to the page, so a failure is left out instead of taking space from the work below.
    portalFetch(buildPortalApiUrl(apiUrl, '/api/copilot/brief'), {
      method: 'POST',
      token,
      timeoutMs: 30_000,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ record: { kind: 'overview', id: projectId } }),
    })
      .then((response) => (response.ok ? response.json() : null))
      .then((body) => {
        if (current) setBrief(readBrief(body));
      })
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [apiUrl, projectId]);

  const dismiss = async () => {
    setProblem('');
    try {
      const response = await portalFetch(buildPortalApiUrl(apiUrl, '/api/workspace/away'), { method: 'DELETE', token: localStorage.getItem('devops_token') });
      if (!response.ok) throw new Error();
      setBrief(null);
    } catch {
      setProblem('This could not be hidden. Try again.');
    }
  };

  if (!brief) return null;
  return (
    <section className="ops-card away-summary" aria-labelledby="away-title">
      <div className="ops-card__head">
        <h2 id="away-title">Since you were last here</h2>
        <button type="button" className="btn btn-secondary btn-sm" onClick={() => void dismiss()}>
          Dismiss
        </button>
      </div>
      {problem ? (
        <div className="alert alert-error" role="alert">
          {problem}
        </div>
      ) : null}
      <div className="assistant-answer">
        {brief.sections.map((section) => (
          <div key={section.key} className="record-brief__part">
            <h3>{section.title}</h3>
            <AssistantStatements statements={section.statements} />
          </div>
        ))}
        <p className="assistant-answer__notice">{brief.notice}</p>
      </div>
    </section>
  );
}
