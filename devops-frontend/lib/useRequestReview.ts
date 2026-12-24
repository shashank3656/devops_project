import { useRef, useState } from 'react';
import { buildPortalApiUrl, portalFetch, type PlanReview } from '@infragate/ui';
import { asRecord, getString } from './payload';
import { expireSession } from './sessionExpiry';
import type { RequestComment, RequestTimelineEvent, TicketDetail } from './requestReview';

/** One open request: its details, comments, activity, and what the reviewer has typed. */
export function useRequestReview(options: { apiUrl: string; token: string | null; onLoaded?: (id: number) => void }) {
  const { apiUrl, token } = options;
  const seqRef = useRef(0);
  const loadedRef = useRef<number | null>(null);
  const [detailId, setDetailId] = useState<number | null>(null);
  const [detailRequest, setDetailRequest] = useState<TicketDetail | null>(null);
  const [detailComments, setDetailComments] = useState<RequestComment[]>([]);
  const [detailTimeline, setDetailTimeline] = useState<RequestTimelineEvent[]>([]);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState('');
  const [detailNotice, setDetailNotice] = useState('');
  const [commentBody, setCommentBody] = useState('');
  const [commentSubmitting, setCommentSubmitting] = useState(false);
  const [rejectReason, setRejectReason] = useState('');
  const [ackHighRiskMerge, setAckHighRiskMerge] = useState(false);
  const [ackReasons, setAckReasons] = useState('');

  const load = async (id: number) => {
    if (!token) return;
    seqRef.current += 1;
    const seq = seqRef.current;
    const isStale = () => seq !== seqRef.current;
    setDetailId(id);
    if (loadedRef.current !== id) {
      // Never leave another request's decision buttons on screen while this one loads.
      setDetailRequest(null);
      setDetailComments([]);
      setDetailTimeline([]);
    }
    setDetailLoading(true);
    setDetailError('');
    setDetailNotice('');
    try {
      const [detailRes, commentsRes, timelineRes] = await Promise.all([
        portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/requests/${id}`), { token }),
        portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/requests/${id}/comments`), { token }),
        portalFetch(buildPortalApiUrl(apiUrl, `/api/devops/requests/${id}/timeline`), { token }),
      ]);

      if ([detailRes, commentsRes, timelineRes].some((res) => res.status === 401)) {
        expireSession();
        return;
      }
      if (!detailRes.ok) {
        const data = asRecord(await detailRes.json().catch(() => ({})));
        throw new Error(getString(data.error, 'Failed to load request'));
      }

      const detailData = asRecord(await detailRes.json());
      const commentsData = commentsRes.ok ? asRecord(await commentsRes.json().catch(() => ({}))) : {};
      const timelineData = timelineRes.ok ? asRecord(await timelineRes.json().catch(() => ({}))) : {};
      if (isStale()) return;
      const loadedId = Number(asRecord(detailData.request).id);
      if (loadedId && loadedId !== id) return;

      const detailRequestData = asRecord(detailData.request);
      setDetailRequest((detailData.request as TicketDetail | null) || null);
      setDetailComments(Array.isArray(commentsData.comments) ? (commentsData.comments as RequestComment[]) : []);
      const baseTimeline = Array.isArray(timelineData.timeline) ? (timelineData.timeline as RequestTimelineEvent[]) : [];
      const operatorRaw = detailRequestData.operator_activity;
      const operatorEvents = Array.isArray(operatorRaw) ? operatorRaw : [];
      const mergedTimeline: RequestTimelineEvent[] = [...baseTimeline];
      for (const raw of operatorEvents) {
        const op = asRecord(raw);
        const opId = typeof op.id === 'number' ? op.id : Number(op.id) || 0;
        const action = getString(op.action, 'operator_action');
        const result = getString(op.result, '');
        const summary = getString(op.summary, '');
        mergedTimeline.push({
          id: opId > 0 ? opId : mergedTimeline.length + 1,
          kind: 'operator_audit',
          action,
          username: getString(op.actor_username, 'Operator'),
          details: summary,
          body: result ? `${action} (${result})${summary ? ` — ${summary}` : ''}` : action,
          created_at: getString(op.created_at, new Date().toISOString()),
        });
      }
      mergedTimeline.sort(
        (a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
      );
      setDetailTimeline(mergedTimeline);
      // A reload of the same request keeps what was typed.
      if (loadedRef.current !== id) {
        setRejectReason(getString(detailRequestData.reject_reason));
        setAckHighRiskMerge(false);
        setAckReasons('');
        setCommentBody('');
        loadedRef.current = id;
      }

      options.onLoaded?.(id);
    } catch (error) {
      if (isStale()) return;
      const timedOut = asRecord(error).name === 'AbortError';
      const message = timedOut
        ? 'This request took too long to load. Refresh to try again.'
        : error instanceof Error ? error.message : 'Failed to load request';
      setDetailError(message);
      setDetailRequest(null);
      setDetailComments([]);
      setDetailTimeline([]);
    } finally {
      if (!isStale()) setDetailLoading(false);
    }
  };

  const clear = () => {
    seqRef.current += 1;
    loadedRef.current = null;
    setDetailLoading(false);
    setDetailId(null);
    setDetailRequest(null);
    setDetailComments([]);
    setDetailTimeline([]);
    setDetailError('');
    setDetailNotice('');
    setCommentBody('');
    setRejectReason('');
    setAckHighRiskMerge(false);
    setAckReasons('');
  };

  const acknowledgePlan = async (planHash: string, note: string) => {
    if (!token || !detailRequest) return;
    const id = detailRequest.id;
    const res = await fetch(`${apiUrl}/api/devops/requests/${id}/plan-review/acknowledge`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ plan_hash: planHash, note }),
    });
    const data = asRecord(await res.json().catch(() => ({})));
    const review = data.plan_review as PlanReview | undefined;
    if (review) setDetailRequest((prev) => (prev && prev.id === id ? { ...prev, plan_review: review } : prev));
    if (!res.ok) throw new Error(getString(data.error, 'Could not save the acknowledgement.'));
    setDetailNotice('Destructive plan acknowledged. The pull request can merge once its other checks pass.');
  };

  const submitComment = async () => {
    if (!token || !detailRequest || !commentBody.trim()) return;
    setCommentSubmitting(true);
    setDetailError('');
    try {
      const res = await fetch(`${apiUrl}/api/devops/requests/${detailRequest.id}/comments`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ body: commentBody.trim() }),
      });
      const data = asRecord(await res.json().catch(() => ({})));
      if (!res.ok) {
        setDetailError(getString(data.error, 'Failed to add comment'));
        return;
      }
      setCommentBody('');
      setDetailNotice('Comment added.');
      await load(detailRequest.id);
    } catch (_) {
      setDetailError('Failed to add comment');
    } finally {
      setCommentSubmitting(false);
    }
  };

  return {
    detailId, detailRequest, detailComments, detailTimeline, detailLoading, detailError, detailNotice,
    commentBody, commentSubmitting, rejectReason, ackHighRiskMerge, ackReasons,
    setDetailError, setDetailNotice, setCommentBody, setRejectReason, setAckHighRiskMerge, setAckReasons,
    load, clear, acknowledgePlan, submitComment,
  };
}

export type RequestReview = ReturnType<typeof useRequestReview>;
