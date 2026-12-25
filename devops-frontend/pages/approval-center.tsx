import { useCallback, useEffect, useRef, useState } from 'react';
import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import {
  PageHead,
  Button,
  ButtonLink,
  LoadState,
  UndoToaster,
  buildPortalApiUrl,
  portalFetch,
  queryString,
  scopeToQuery,
  useNewLook,
  useWorkspaceScope,
  type LoadFailure,
} from '@infragate/ui';
import ApprovalsSectionNav from '../components/ApprovalsSectionNav';
import DevOpsLayout from '../components/DevOpsLayout';
import ApprovalReview, { RiskMark } from '../components/ApprovalReview';
import RecentDecisions from '../components/RecentDecisions';
import RequestReviewPanel from '../components/RequestReviewPanel';
import { useApiUrl } from '../context/ApiUrlContext';
import { riskLabel, riskTone, type ApprovalRiskData } from '../lib/approvalEvidence';
import { asRecord, getString } from '../lib/payload';
import { recordReference } from '../lib/recordRef';
import { formatDateOnly, formatStatus, type TicketRow } from '../lib/requestReview';
import { expireSession } from '../lib/sessionExpiry';
import { useRequestDecisions } from '../lib/useRequestDecisions';
import { useRequestReview } from '../lib/useRequestReview';

const DEVOPS_TOKEN_KEY = 'devops_token';
/** Matches the breakpoint in globals.css where the list and the request become separate views. */
const TWO_PANE_QUERY = '(min-width: 1101px)';

type ApprovalRow = TicketRow & { risk?: ApprovalRiskData };

const DUE_CHIPS: Record<string, { tone: string; label: string }> = {
  overdue: { tone: 'danger', label: 'Overdue' },
  due_soon: { tone: 'medium', label: 'Due soon' },
  stale: { tone: 'medium', label: 'Stale' },
};

export default function DevOpsApprovalCenter() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const { scope } = useWorkspaceScope();
  const newLook = useNewLook();
  const [said, setSaid] = useState('');
  const token = typeof window !== 'undefined' ? localStorage.getItem(DEVOPS_TOKEN_KEY) : null;
  const [requests, setRequests] = useState<ApprovalRow[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [failure, setFailure] = useState<LoadFailure | null>(null);
  const [actionError, setActionError] = useState('');
  const listSeq = useRef(0);
  const headingRef = useRef<HTMLHeadingElement | null>(null);
  const focusDetail = useRef(false);
  const returnFocusTo = useRef<number | null>(null);
  const autoOpened = useRef(false);

  const review = useRequestReview({ apiUrl, token });
  const { detailId, detailRequest, detailLoading } = review;
  const selectedId = Number(queryString(router.query, 'id')) || 0;

  // The portal renews the token on every address change, so it is read here and is not a reason to reload.
  const loadQueue = useCallback(async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    listSeq.current += 1;
    const seq = listSeq.current;
    setLoading(true);
    setFailure(null);
    const params = new URLSearchParams();
    if (scope.projectId) params.set('project_id', scope.projectId);
    if (scope.environment) params.set('environment', scope.environment);
    try {
      const res = await portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/approval-queue?${params.toString()}`), { token });
      if (seq !== listSeq.current) return;
      if (res.status === 401) {
        expireSession();
        return;
      }
      const data = asRecord(await res.json().catch(() => ({})));
      if (seq !== listSeq.current) return;
      if (!res.ok || !Array.isArray(data.requests)) {
        setRequests([]);
        setTotal(0);
        setFailure({ label: 'approvals', status: res.status, message: getString(data.error) || undefined });
        return;
      }
      setRequests(data.requests as ApprovalRow[]);
      setTotal(typeof data.total_count === 'number' ? data.total_count : data.requests.length);
    } catch {
      if (seq !== listSeq.current) return;
      setRequests([]);
      setTotal(0);
      setFailure({ label: 'approvals' });
    } finally {
      if (seq === listSeq.current) setLoading(false);
    }
  }, [apiUrl, scope.environment, scope.projectId]);

  const { undoQueue, pendingDecisions, decide } = useRequestDecisions({
    apiUrl,
    token,
    onStart: () => setActionError(''),
    onError: (message, ids) => {
      setActionError(newLook ? `${ids.map((id) => recordReference('REQ', id)).join(', ')}: ${message}` : message);
      void loadQueue();
      if (detailId) void review.load(detailId);
    },
    onCommitted: (ids) => {
      void loadQueue();
      if (detailId && ids.includes(detailId)) void review.load(detailId);
    },
  });

  const hrefFor = (id?: number) => ({
    pathname: '/approval-center',
    query: { ...scopeToQuery(scope), ...(id ? { id: String(id) } : {}) },
  });

  useEffect(() => {
    if (!token) void router.replace('/login');
  }, [token, router]);

  useEffect(() => {
    void loadQueue();
  }, [loadQueue]);

  // The address holds the open request, so links, Back, and refresh all work.
  useEffect(() => {
    if (!router.isReady || !token) return;
    if (selectedId) {
      autoOpened.current = true;
      if (selectedId !== detailId) void review.load(selectedId);
    } else if (detailId) {
      review.clear();
    }
  }, [router.isReady, selectedId, token]);

  // With both panes on screen, start on the first request instead of an empty pane.
  useEffect(() => {
    if (!router.isReady || loading || selectedId || autoOpened.current || requests.length === 0) return;
    autoOpened.current = true;
    if (window.matchMedia(TWO_PANE_QUERY).matches) void router.replace(hrefFor(requests[0].id), undefined, { shallow: true });
  }, [loading, requests, router.isReady, selectedId]);

  useEffect(() => {
    if (selectedId && focusDetail.current) {
      focusDetail.current = false;
      headingRef.current?.focus();
    } else if (!selectedId && returnFocusTo.current) {
      document.getElementById(`approval-item-${returnFocusTo.current}`)?.focus();
      returnFocusTo.current = null;
    }
  }, [selectedId]);

  const outsideScope = Boolean(
    detailRequest && (
      (scope.projectId && String(detailRequest.project_id || '') !== scope.projectId) ||
      (scope.environment && detailRequest.env.toLowerCase() !== scope.environment.toLowerCase())
    ),
  );
  const pendingLabel = detailRequest ? pendingDecisions[detailRequest.id] : undefined;
  const alreadyDecided = Boolean(detailRequest && detailRequest.status !== 'pending_devops_approval');

  const nothingWaiting = !loading && !failure && requests.length === 0;
  // Without a request to show beside it, the list takes the whole width.
  const oneColumn = !selectedId && requests.length === 0;

  const handleDecision = (action: 'approve' | 'reject') => {
    if (!token || !detailRequest) return;
    decide({
      id: detailRequest.id,
      action,
      reason: review.rejectReason.trim(),
      highRiskAcknowledged: review.ackHighRiskMerge,
      ackReasons: review.ackReasons.split('\n').map((line) => line.trim()).filter(Boolean),
    });
    if (!newLook) return;
    // The next request opens at once. The decision can still be undone from the message below.
    const next = requests.find((request) => request.id !== detailRequest.id && !pendingDecisions[request.id]);
    setSaid(`${recordReference('REQ', detailRequest.id)} ${action === 'approve' ? 'approved' : 'rejected'}. ${next ? `Next: ${recordReference('REQ', next.id)}.` : 'Nothing else is waiting.'}`);
    focusDetail.current = Boolean(next);
    void router.push(hrefFor(next?.id), undefined, { shallow: true });
  };

  return (
    <>
      <Head>
        <title>Approvals - OpsTrellis</title>
      </Head>
      <DevOpsLayout>
        <div className="portal-page">
          <PageHead
            title={newLook && !loading && !failure ? (total ? `${total} ${total === 1 ? 'approval is' : 'approvals are'} waiting` : 'No approvals are waiting') : 'Approvals'}
            subtitle={newLook && nothingWaiting ? undefined : 'Check the evidence for each request, then approve or reject it.'}
          />
          <p className="ig-sr-only" role="status">{said}</p>

          <ApprovalsSectionNav />

          {actionError ? <div className="alert alert-error" role="alert">{actionError}</div> : null}

          <div className={`approval-review${selectedId ? ' has-selection' : ''}${oneColumn ? ' is-empty' : ''}`}>
            <div className="approval-review__side">
              <section className="approval-review__list" aria-label="Requests waiting for approval" aria-busy={loading}>
                <header className="approval-review__list-header">
                  <h2>Waiting for approval</h2>
                  <span>{loading && !requests.length ? '' : failure ? '' : total > requests.length ? `${requests.length} of ${total}` : total}</span>
                </header>
                {failure ? <LoadState failure={failure} onRetry={() => void loadQueue()} /> : null}
                {loading && !requests.length ? <p className="approval-review__note" role="status">Loading approvals…</p> : null}
                {nothingWaiting ? (
                  <div className="approval-review__clear">
                    <span className="approval-review__clear-icon" aria-hidden="true">
                      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round"><path d="m5 12.5 4.5 4.5L19 7.5" /></svg>
                    </span>
                    <div>
                      <strong>You&apos;re all caught up</strong>
                      <p>No requests need approval{scope.projectId || scope.environment ? ' in the selected project and environment' : ''}. New ones appear here, highest risk first.</p>
                    </div>
                  </div>
                ) : null}
                <ul>
                  {requests.map((request) => {
                    const due = request.due_status ? DUE_CHIPS[request.due_status] : undefined;
                    const why = request.risk?.reasons[0] || request.risk?.missing[0];
                    return (
                      <li key={request.id}>
                        <Link
                          id={`approval-item-${request.id}`}
                          href={hrefFor(request.id)}
                          shallow
                          className="approval-review__item"
                          aria-current={request.id === selectedId ? 'true' : undefined}
                          onClick={() => {
                            focusDetail.current = true;
                          }}
                        >
                          <span className="approval-review__item-title">
                            <strong>{request.service || 'Request'}</strong>
                            {newLook ? <RiskMark level={request.risk?.level} /> : <span className={`ig-chip ig-chip--${riskTone(request.risk?.level)}`}>{riskLabel(request.risk?.level)}</span>}
                          </span>
                          <span className="approval-review__item-meta">
                            {[recordReference('REQ', request.id), request.project_name, request.env, newLook ? '' : request.created_by_username].filter(Boolean).join(' · ')}
                          </span>
                          {why ? <span className="approval-review__item-why">{why}</span> : null}
                          <span className="approval-review__item-meta">
                            {request.due_date ? `Due ${formatDateOnly(request.due_date)}` : 'No due date'}
                            {due ? <span className={`ig-chip ig-chip--${due.tone}`}>{due.label}</span> : null}
                            {pendingDecisions[request.id] ? <span className="ig-badge ig-badge--info">{pendingDecisions[request.id]}…</span> : null}
                          </span>
                        </Link>
                      </li>
                    );
                  })}
                </ul>
              </section>
              {nothingWaiting ? (
                <RecentDecisions
                  apiUrl={apiUrl}
                  projectId={scope.projectId}
                  environment={scope.environment}
                  selectedId={selectedId}
                  hrefFor={hrefFor}
                  onOpen={() => {
                    focusDetail.current = true;
                  }}
                />
              ) : null}
            </div>

            {oneColumn ? null : (
              <section className="approval-review__detail" aria-label="Selected request">
                {selectedId ? (
                  <>
                    <ButtonLink
                      href={hrefFor()}
                      shallow
                      small className="approval-review__back"
                      onClick={() => {
                        returnFocusTo.current = selectedId;
                      }}
                    >
                      Back to list
                    </ButtonLink>
                    <header className="approval-review__detail-header">
                      <h2 ref={headingRef} tabIndex={-1}>
                        {newLook ? <span className="ask__number">{recordReference('REQ', selectedId)}</span> : recordReference('REQ', selectedId)}
                        {detailRequest?.service ? `${newLook ? ' ' : ' · '}${detailRequest.service}` : ''}
                      </h2>
                      {newLook && detailRequest ? <RiskMark level={detailRequest.evidence?.risk.level} /> : null}
                      {pendingLabel ? <span className="ig-badge ig-badge--info">{pendingLabel}…</span> : null}
                      <Button look="ghost" small onClick={() => void review.load(selectedId)} disabled={detailLoading}>
                        Refresh
                      </Button>
                    </header>
                    {alreadyDecided && detailRequest && !newLook ? (
                      <div className="alert" role="status">
                        This request is no longer waiting for approval. Its status is {formatStatus(detailRequest.status)}.
                      </div>
                    ) : null}
                    {newLook ? (
                      <ApprovalReview apiUrl={apiUrl} token={token} review={review} outsideScope={outsideScope} pendingLabel={pendingLabel} onDecide={handleDecision} />
                    ) : (
                    <RequestReviewPanel
                      apiUrl={apiUrl}
                      token={token}
                      review={review}
                      outsideScope={outsideScope}
                      pendingLabel={pendingLabel}
                      onDecide={handleDecision}
                    />
                    )}
                  </>
                ) : (
                  <p className="approval-review__placeholder">Choose a request to see its evidence.</p>
                )}
              </section>
            )}
          </div>
          <UndoToaster
            entries={undoQueue.entries}
            onUndo={undoQueue.undo}
            onCommit={(id) => void undoQueue.commitNow(id)}
            onUndoLatest={undoQueue.undoLatest}
          />
        </div>
      </DevOpsLayout>
    </>
  );
}
