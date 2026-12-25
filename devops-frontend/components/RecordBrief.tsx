import { useCallback, useEffect, useId, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { Button, Card, AssistantFeedback, AssistantStatements, buildPortalApiUrl, exactTimeTitle, formatOperationalTime, portalFetch, type AssistantCitation, type AssistantStatement } from '@infragate/ui';
import { useApiUrl } from '../context/ApiUrlContext';
import { emptyPart, readBrief, type BriefSection, type RecordBriefData } from '../lib/recordBrief';
import { expireSession } from '../lib/sessionExpiry';

const CHECK_EVERY_MS = 60_000;
const TIMEOUT_MS = 30_000;

/**
 * The short summary of one record (SHA-79, SHA-81), or a draft for a person to correct (SHA-84,
 * SHA-87). It loads on its own, so the page never waits
 * for it, and it is made again when the record changes.
 */
export default function RecordBrief({
  kind,
  id,
  title,
  changed,
  home,
  planHash,
  onReload,
  onCopy,
  copyLabel = 'Copy as update',
  onRuleOut,
  after,
  live = true,
  questionFirst = false,
}: {
  kind: 'incident' | 'request' | 'review' | 'handover' | 'alert';
  id: number;
  title: string;
  /** Any text that is different once the record has changed. */
  changed: string;
  /** The part of this page a link to the open record itself goes to. */
  home: string;
  /** The plan shown on the page, when there is one. */
  planHash?: string;
  onReload?: () => void;
  onCopy?: (sections: BriefSection[]) => void;
  copyLabel?: string;
  onRuleOut?: (changeId: number) => Promise<string>;
  /** Something to show after a statement, such as a button that acts on it. */
  after?: (section: string, statement: AssistantStatement) => ReactNode;
  /** Checks for changes every minute. Off for a draft that somebody is working from. */
  live?: boolean;
  /** Shows the question by itself, with the rest of the brief one click away. */
  questionFirst?: boolean;
}) {
  const apiUrl = useApiUrl();
  const headingId = useId();
  const [brief, setBrief] = useState<RecordBriefData | null>(null);
  const [state, setState] = useState<'loading' | 'ready' | 'failed'>('loading');
  const [ruling, setRuling] = useState(false);
  const [problem, setProblem] = useState('');
  const latest = useRef(0);
  const version = useRef('');

  const call = useCallback(
    async (path: string, body: unknown) => {
      const response = await portalFetch(buildPortalApiUrl(apiUrl, path), {
        method: 'POST',
        token: localStorage.getItem('devops_token'),
        timeoutMs: TIMEOUT_MS,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      if (response.status === 401) expireSession();
      return response;
    },
    [apiUrl],
  );

  const load = useCallback(
    async (quiet: boolean) => {
      const turn = ++latest.current;
      if (!quiet) setState('loading');
      try {
        const response = await call('/api/copilot/brief', { record: { kind, id }, version: version.current });
        const body = (await response.json().catch(() => ({}))) as { unchanged?: boolean };
        if (turn !== latest.current) return;
        if (!response.ok) throw new Error();
        if (!body.unchanged) {
          const next = readBrief(body);
          if (!next) throw new Error();
          version.current = next.version;
          setBrief(next);
        }
        setState('ready');
      } catch {
        // A quiet check that fails leaves the summary, and its time, as they are.
        if (turn === latest.current && !quiet) setState('failed');
      }
    },
    [call, id, kind],
  );

  // The page gives this part a new key for each record, so an old summary never shows on a new one.
  useEffect(() => {
    void load(false);
    return () => {
      latest.current += 1;
    };
  }, [load, changed]);

  useEffect(() => {
    if (!live) return;
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') void load(true);
    }, CHECK_EVERY_MS);
    return () => window.clearInterval(timer);
  }, [live, load]);

  /** A link to something on this page moves there instead of loading the page again. */
  const open = (event: MouseEvent, citation: AssistantCitation) => {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const [page, part = ''] = (citation.href || '').split('#');
    const own = citation.kind === (kind === 'review' ? 'incident' : kind) && citation.id === id;
    const here = document.getElementById(part || home);
    if (!page || !own || !here) return;
    event.preventDefault();
    here.scrollIntoView();
    here.focus({ preventScroll: true });
  };

  const rate = async (rating: 'useful' | 'not_right', reason = '') => {
    try {
      return (await call('/api/copilot/feedback', { answer_id: brief?.answerId, rating, reason })).ok;
    } catch {
      return false;
    }
  };

  const ruleOut = async (changeId: number) => {
    if (!onRuleOut) return;
    setRuling(true);
    setProblem(await onRuleOut(changeId));
    setRuling(false);
  };

  const oldPlan = Boolean(brief && planHash !== undefined && brief.planHash !== planHash);
  const name = questionFirst ? 'review brief' : title.toLowerCase();
  return (
    <Card className="record-brief" aria-labelledby={headingId} aria-busy={state === 'loading'}>
      <div className="record-brief__head">
        <h2 id={headingId} className="portal-surface__title">
          {title}
        </h2>
        <span className="record-brief__time" role="status">
          {state === 'loading' ? (brief ? 'Checking for changes…' : `Loading the ${name}…`) : brief?.updatedAt ? <span title={exactTimeTitle(brief.updatedAt)}>Updated {formatOperationalTime(brief.updatedAt)}</span> : ''}
        </span>
      </div>
      {oldPlan && state !== 'loading' ? (
        <div className="alert" role="status">
          Out of date: this brief and the plan shown on this page do not match.{' '}
          {onReload ? (
            <Button small onClick={onReload}>
              Load the latest plan
            </Button>
          ) : null}
        </div>
      ) : null}
      {state === 'failed' ? (
        <div className="alert" role="status">
          {brief ? `The ${name} could not be updated, so it may be out of date.` : `The ${name} could not be loaded. Everything else on this page still works.`}{' '}
          <Button small onClick={() => void load(false)}>
            Try again
          </Button>
        </div>
      ) : null}
      {problem ? (
        <div className="alert alert-error" role="alert">
          {problem}
        </div>
      ) : null}
      {brief ? (
        <div className="assistant-answer">
          {questionFirst ? brief.question ? <AssistantStatements statements={[brief.question]} onOpen={open} /> : <p>No question stands out from the evidence.</p> : null}
          <Folded when={questionFirst}>
          {brief.sections.map((section) => (
            <div key={section.key} className="record-brief__part" data-part={section.key}>
              {section.title ? <h3>{section.title}</h3> : null}
              {section.statements.length > 0 ? (
                <AssistantStatements
                  statements={section.statements}
                  onOpen={open}
                  after={(statement) => {
                    const change = statement.citations.find((citation) => citation.kind === 'change');
                    return section.key === 'suspected' && onRuleOut && change ? (
                      <Button look="plain" className="record-brief__rule-out" disabled={ruling} aria-label={`${change.number} is not the cause`} onClick={() => void ruleOut(change.id)}>
                        Not the cause
                      </Button>
                    ) : (
                      after?.(section.key, statement) ?? null
                    );
                  }}
                />
              ) : (
                <p>{emptyPart(section.key)}</p>
              )}
            </div>
          ))}
          {brief.question && !questionFirst ? (
            <div className="record-brief__part">
              <h3>Worth asking</h3>
              <AssistantStatements statements={[brief.question]} onOpen={open} />
            </div>
          ) : null}
          <p className="assistant-answer__notice">{brief.notice}</p>
          <div className="record-brief__actions">
            {brief.answerId > 0 ? <AssistantFeedback key={brief.answerId} onRate={rate} /> : <span />}
            {onCopy ? (
              <Button small onClick={() => onCopy(brief.sections)}>
                {copyLabel}
              </Button>
            ) : null}
          </div>
          </Folded>
        </div>
      ) : null}
    </Card>
  );
}

function Folded({ when, children }: { when: boolean; children: ReactNode }) {
  if (!when) return <>{children}</>;
  return (
    <details className="record-brief__more">
      <summary>What this is based on</summary>
      {children}
    </details>
  );
}
