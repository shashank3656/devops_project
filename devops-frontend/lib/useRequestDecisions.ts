import { useEffect, useRef, useState } from 'react';
import { useConfirm, useUndoQueue } from '@infragate/ui';
import { asRecord } from './payload';
import { recordReference } from './recordRef';
import { submitRequestDecision, type DecisionResponse, type RequestDecision } from './requestDecision';
import { expireSession } from './sessionExpiry';

export const DECISION_UNDO_MS = 6000;

/** Approve and reject with an undo window. Nothing reaches the server until the window closes. */
export function useRequestDecisions(options: {
  apiUrl: string;
  token: string | null;
  onStart?: () => void;
  onUndo?: (ids: number[]) => void;
  onError: (message: string, ids: number[]) => void;
  onCommitted: (ids: number[]) => void;
}) {
  const { apiUrl, token } = options;
  // A decision finishes seconds after it is made, so its callbacks must see the page as it is by then.
  const latest = useRef(options);
  useEffect(() => {
    latest.current = options;
  });
  const confirm = useConfirm();
  const undoQueue = useUndoQueue(DECISION_UNDO_MS);
  const [pendingDecisions, setPendingDecisions] = useState<Record<number, string>>({});

  const send = async (method: 'GET' | 'POST', path: string, body?: unknown): Promise<DecisionResponse> => {
    const res = await fetch(`${apiUrl}${path}`, {
      method,
      keepalive: method === 'POST',
      headers: { Authorization: `Bearer ${token}`, ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (res.status === 401) expireSession();
    return { status: res.status, ok: res.ok, data: asRecord(await res.json().catch(() => ({}))) };
  };

  const setPendingFor = (ids: number[], label: string | null) => {
    setPendingDecisions((prev) => {
      const next = { ...prev };
      ids.forEach((id) => {
        if (label) next[id] = label;
        else delete next[id];
      });
      return next;
    });
  };

  const scheduleDecision = (ids: number[], action: 'approve' | 'reject', message: string, commit: () => Promise<unknown>) => {
    if (ids.length === 0) return;
    latest.current.onStart?.();
    setPendingFor(ids, action === 'approve' ? 'Approving' : 'Rejecting');
    undoQueue.schedule({
      message,
      commit: async () => {
        await commit();
      },
      revert: () => {
        setPendingFor(ids, null);
        latest.current.onUndo?.(ids);
      },
      onError: (err) => latest.current.onError(err instanceof Error ? err.message : 'The change could not be applied', ids),
      onCommitted: () => {
        setPendingFor(ids, null);
        latest.current.onCommitted(ids);
        window.dispatchEvent(new CustomEvent('devops-notifications-refresh'));
      },
    });
  };

  const decide = (decision: RequestDecision) => {
    const verb = decision.action === 'approve' ? 'Approved' : 'Rejected';
    scheduleDecision([decision.id], decision.action, `${verb} ${recordReference('REQ', decision.id)}`, () =>
      submitRequestDecision(decision, send, confirm),
    );
  };

  return { undoQueue, pendingDecisions, send, scheduleDecision, decide };
}
