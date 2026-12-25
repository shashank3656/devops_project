import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Button, ButtonLink, Counts, Dialog, EmptyState, Field, MoreDetails, NothingFound, PageHead, exactTimeTitle, formatShortTime, useConfirm } from '@infragate/ui';
import DevOpsLayout from '../components/DevOpsLayout';
import { useApiUrl } from '../context/ApiUrlContext';
import { confirmGuardedDay2Action, notifyDay2ActionComplete } from '../lib/guardedDay2Action';
import { asRecord, getString } from '../lib/payload';
import { normalizeGate, normalizePromotions, type PromotionGateApproval, type PromotionGateCheck, type PromotionItem } from '../lib/promotions';
import { mergedPullRequests, promotionOrder, promotionStep, releasedChanges, releaseState, releaseTime, repositoriesWithMerges, type MergedPullRequest, type ReleaseChange } from '../lib/releases';
import { expireSession } from '../lib/sessionExpiry';

const DEVOPS_TOKEN_KEY = 'devops_token';
const RECENT = 8;
const SHOWN = 5;

function clearSessionAndRedirect() {
  expireSession();
}

function parsePositiveIntQuery(value: string | string[] | undefined): number | null {
  const raw = Array.isArray(value) ? value[0] : value;
  if (typeof raw !== 'string') return null;
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) return null;
  const parsed = Number(trimmed);
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : null;
}

function normalizeQueryValue(value: string | string[] | undefined): string {
  const raw = Array.isArray(value) ? value[0] : value;
  return typeof raw === 'string' ? raw.trim().toLowerCase() : '';
}

function highRiskCheck(item: PromotionItem): PromotionGateCheck | undefined {
  return item.gate?.checks.find((check) => check.key === 'recent_high_risk_merge');
}

function gateChip(status?: string): string {
  const value = (status || '').toLowerCase();
  return `ig-chip ig-chip--${value === 'blocked' ? 'danger' : value === 'attention' ? 'medium' : value === 'ready' || value === 'ok' ? 'low' : 'neutral'}`;
}

function ApprovalFacts({ approval }: { approval: PromotionGateApproval }) {
  const at = (value?: string | null) => <span title={exactTimeTitle(value || undefined)}>{formatShortTime(value, 'Unknown')}</span>;
  return (
    <p>
      Approved by {approval.approved_by_username || 'a reviewer'} on {at(approval.approved_at)}{approval.expires_at ? <>, valid until {at(approval.expires_at)}</> : null}.
      {approval.note ? ` “${approval.note}”` : ''}
      {approval.revoked_at ? <> Withdrawn{approval.revoked_by_username ? ` by ${approval.revoked_by_username}` : ''} on {at(approval.revoked_at)}.{approval.revoke_note ? ` “${approval.revoke_note}”` : ''}</> : null}
    </p>
  );
}

function getPromoteActionLabel(item: PromotionItem, promotingId: number | null): string {
  if (promotingId === item.request_id) return 'Promoting…';
  return item.next_environment ? `Promote to ${item.next_environment.toUpperCase()}` : 'Promote';
}

function getPromoteActionHint(item: PromotionItem): string {
  if (!item.next_environment) return 'This request is already at the highest available environment.';
  if (item.gate?.status === 'blocked') {
    return item.gate.summary || item.gate.review_message || 'This promotion is blocked until the gate issue is resolved.';
  }
  if (item.gate?.requires_acknowledgement) {
    return item.gate.review_message || 'Approve the deployment gate before promoting this request.';
  }
  return `Promote this request into ${item.next_environment.toUpperCase()}.`;
}

export default function DevOpsPromotionsPage() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const confirm = useConfirm();
  const [items, setItems] = useState<PromotionItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [promotingId, setPromotingId] = useState<number | null>(null);
  const [approvingId, setApprovingId] = useState<number | null>(null);
  const [revokingId, setRevokingId] = useState<number | null>(null);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [asking, setAsking] = useState<{ item: PromotionItem; kind: 'approve' | 'revoke' } | null>(null);
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState('');
  const [hours, setHours] = useState('24');
  const [riskSeen, setRiskSeen] = useState(false);
  const [riskReasons, setRiskReasons] = useState('');
  const [all, setAll] = useState(false);
  const [loadFailed, setLoadFailed] = useState(false);
  const [changes, setChanges] = useState<ReleaseChange[] | null>(null);
  const [changesFailed, setChangesFailed] = useState(false);
  const [merges, setMerges] = useState<MergedPullRequest[] | null>(null);
  const [mergesNote, setMergesNote] = useState('');
  const activeProjectID = useMemo(() => parsePositiveIntQuery(router.query.project_id), [router.query.project_id]);
  const activeRequestID = useMemo(() => parsePositiveIntQuery(router.query.request_id), [router.query.request_id]);
  const activeEnvironment = useMemo(() => normalizeQueryValue(router.query.environment), [router.query.environment]);
  const activeNextEnvironment = useMemo(() => normalizeQueryValue(router.query.next_environment), [router.query.next_environment]);

  const filteredItems = useMemo(() => {
    return items.filter((item) => {
      if (activeProjectID && item.project_id !== activeProjectID) return false;
      if (activeRequestID && item.request_id !== activeRequestID) return false;
      if (activeEnvironment && item.environment.trim().toLowerCase() !== activeEnvironment) return false;
      if (activeNextEnvironment && item.next_environment.trim().toLowerCase() !== activeNextEnvironment) return false;
      return true;
    }).sort(promotionOrder);
  }, [activeEnvironment, activeNextEnvironment, activeProjectID, activeRequestID, items]);

  const hasActiveFilters = Boolean(activeProjectID || activeRequestID || activeEnvironment || activeNextEnvironment);

  const loadData = async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    setLoading(true);
    setError('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/promotions`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      if (response.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      const data = asRecord(await response.json().catch(() => ({})));
      if (!response.ok) {
        throw new Error(getString(data.error, 'Failed to load promotion flow'));
      }
      setItems(normalizePromotions(data.promotions));
      setLoadFailed(false);
    } catch (err) {
      setLoadFailed(true);
      setError(err instanceof Error ? err.message : 'Failed to load promotion flow');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadData();
  }, [apiUrl]);

  const loadHistory = useCallback(async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) return;
    const read = async (path: string) => {
      const response = await fetch(`${apiUrl}${path}`, { headers: { Authorization: `Bearer ${token}` } });
      if (!response.ok) throw new Error(path);
      return asRecord(await response.json());
    };
    const readMerges = async () => {
      // Merges are kept for each repository, so ask for the repositories first.
      const { repos } = await read('/api/devops/deploy-intelligence');
      const answers = await Promise.allSettled(repositoriesWithMerges(repos).map(({ owner, name }) => read(`/api/devops/deploy-intelligence?owner=${encodeURIComponent(owner)}&repo=${encodeURIComponent(name)}&limit=5`)));
      const missing = answers.filter((answer) => answer.status === 'rejected').length;
      setMerges(answers.flatMap((answer) => (answer.status === 'fulfilled' ? mergedPullRequests(answer.value.events) : []))
        .sort((left, right) => (Date.parse(right.mergedAt) || 0) - (Date.parse(left.mergedAt) || 0)).slice(0, RECENT));
      setMergesNote(missing ? `${missing} of ${answers.length} repositories did not answer, so newer merges there are Unknown.` : '');
    };
    await Promise.all([
      read(`/api/devops/changes${activeProjectID ? `?project_id=${activeProjectID}` : ''}`)
        .then((data) => { setChanges(Array.isArray(data.changes) ? data.changes as ReleaseChange[] : []); setChangesFailed(false); })
        .catch(() => setChangesFailed(true)),
      readMerges().catch(() => setMergesNote('Merges could not be loaded, so they are Unknown.')),
    ]);
  }, [activeProjectID, apiUrl]);

  useEffect(() => {
    if (router.isReady) void loadHistory();
  }, [loadHistory, router.isReady]);

  const ask = (item: PromotionItem, kind: 'approve' | 'revoke') => {
    setNote('');
    setHours('24');
    setRiskSeen(false);
    setRiskReasons('');
    setProblem('');
    setNotice('');
    setAsking({ item, kind });
  };

  const approveGate = async (item: PromotionItem) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    if (!item.gate?.requires_acknowledgement) {
      setNotice('This promotion does not need a gate approval.');
      return;
    }
    const highRisk = highRiskCheck(item);
    const reasons = riskReasons.split('\n').map((line) => line.trim()).filter(Boolean);
    const parsedExpiry = Number(hours.trim() || '24');
    if (highRisk && (!riskSeen || reasons.length === 0)) {
      setProblem('Confirm the risk and say why this can go ahead.');
      return;
    }
    if (item.gate.comment_required && !note.trim()) {
      setProblem('A reason is required before you approve a production promotion.');
      return;
    }
    if (!Number.isFinite(parsedExpiry) || parsedExpiry <= 0) {
      setProblem('Enter how many hours the approval lasts, from 1 to 168.');
      return;
    }

    setProblem('');
    setApprovingId(item.request_id);
    setError('');
    setNotice('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/promotions/${item.request_id}/approve-gate`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          note,
          expires_in_hours: Math.round(parsedExpiry),
          ack_reasons: reasons,
        }),
      });
      if (response.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      const data = asRecord(await response.json().catch(() => ({})));
      if (!response.ok) {
        const nextGate = normalizeGate(data.gate);
        if (nextGate) {
          setItems((current) =>
            current.map((candidate) =>
              candidate.request_id === item.request_id ? { ...candidate, gate: nextGate } : candidate
            )
          );
        }
        throw new Error(getString(data.error, 'Failed to approve deployment gate'));
      }
      const nextGate = normalizeGate(data.gate);
      if (nextGate) {
        setItems((current) =>
          current.map((candidate) =>
            candidate.request_id === item.request_id ? { ...candidate, gate: nextGate } : candidate
          )
        );
      } else {
        await loadData();
      }
      setAsking(null);
      setNotice(`Request #${item.request_id} is approved. Nothing is released until you promote it.`);
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'Failed to approve deployment gate');
    } finally {
      setApprovingId(null);
    }
  };

  const revokeGate = async (item: PromotionItem) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    if (!item.gate?.approved) {
      setNotice('There is no active gate approval to revoke.');
      return;
    }
    setProblem('');
    setRevokingId(item.request_id);
    setError('');
    setNotice('');
    try {
      const response = await fetch(`${apiUrl}/api/devops/promotions/${item.request_id}/revoke-gate`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ note }),
      });
      if (response.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      const data = asRecord(await response.json().catch(() => ({})));
      if (!response.ok) {
        throw new Error(getString(data.error, 'Failed to revoke deployment gate approval'));
      }
      const nextGate = normalizeGate(data.gate);
      if (nextGate) {
        setItems((current) =>
          current.map((candidate) =>
            candidate.request_id === item.request_id ? { ...candidate, gate: nextGate } : candidate
          )
        );
      } else {
        await loadData();
      }
      setAsking(null);
      setNotice(`The approval of request #${item.request_id} is withdrawn.`);
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'Failed to revoke deployment gate approval');
    } finally {
      setRevokingId(null);
    }
  };

  const promote = async (item: PromotionItem) => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    if (!token) {
      clearSessionAndRedirect();
      return;
    }
    if (item.gate?.status === 'blocked') {
      setError(item.gate.summary || 'This promotion is blocked by deployment gate policy.');
      return;
    }
    if (item.gate?.requires_acknowledgement) {
      setError(item.gate.review_message || 'A persisted deployment gate approval is required before promotion.');
      return;
    }

    setError('');
    setNotice('');
    const gate = await confirmGuardedDay2Action({
      apiUrl,
      token,
      confirm,
      action: 'promote',
      params: { request_id: String(item.request_id) },
      title: `Promote to ${item.next_environment.toUpperCase()}`,
      message: `Promote request #${item.request_id} (${item.service}) from ${item.environment} into ${item.next_environment}?`,
      confirmLabel: 'Promote request',
      destructive: item.next_environment.toLowerCase() === 'prod',
    });
    if (gate.blocked) {
      setError(gate.blocked);
      return;
    }
    if (!gate.confirmed) return;

    setPromotingId(item.request_id);
    try {
      const freshResponse = await fetch(`${apiUrl}/api/devops/promotions`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      if (freshResponse.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      const freshData = asRecord(await freshResponse.json().catch(() => ({})));
      if (!freshResponse.ok) {
        throw new Error(getString(freshData.error, 'This promotion could not be rechecked. It was not created.'));
      }
      const fresh = normalizePromotions(freshData.promotions).find((candidate) => candidate.request_id === item.request_id);
      if (!fresh) {
        setError('This promotion is no longer in the current list. It was not created. Refresh and check the record.');
        await loadData();
        return;
      }
      if (
        fresh.status !== item.status ||
        fresh.environment !== item.environment ||
        fresh.next_environment !== item.next_environment ||
        fresh.gate?.status !== item.gate?.status
      ) {
        setError(`This promotion changed before it could be applied. It is now ${fresh.status} (${fresh.environment} to ${fresh.next_environment}). The promotion was not created.`);
        await loadData();
        return;
      }
      const response = await fetch(`${apiUrl}/api/devops/promotions/${item.request_id}/promote`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({}),
      });
      if (response.status === 401) {
        clearSessionAndRedirect();
        return;
      }
      const data = asRecord(await response.json().catch(() => ({})));
      if (!response.ok) {
        const nextGate = normalizeGate(data.gate);
        if (nextGate) {
          setItems((current) =>
            current.map((candidate) =>
              candidate.request_id === item.request_id ? { ...candidate, gate: nextGate } : candidate
            )
          );
        }
        throw new Error(getString(data.error, 'Failed to promote request'));
      }
      const requestRecord = asRecord(data.request);
      const changeRecord = asRecord(data.change);
      const changeNumber = getString(changeRecord.change_number, '');
      const requestID = typeof requestRecord.id === 'number' ? requestRecord.id : '';
      if (changeNumber) {
        setNotice(`Created draft request #${requestID} for the next environment as ${changeNumber}.`);
      } else {
        setNotice(`Created draft request #${requestID} for the next environment.`);
      }
      notifyDay2ActionComplete();
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to promote request');
    } finally {
      setPromotingId(null);
    }
  };

  const steps = items.map((item) => promotionStep(item).kind);
  const wantedEnvironment = activeNextEnvironment || activeEnvironment;
  const released = releasedChanges(changes || []).filter((change) => !wantedEnvironment || (change.environment || '').toLowerCase() === wantedEnvironment);
  const total = (value: number) => (loadFailed ? 'Unknown' : loading && !items.length ? '…' : value);
  const inChanges = (label: string) => (changesFailed ? 'Unknown' : changes ? changes.filter((change) => releaseState(change.status)?.label === label).length : '…');
  const risk = asking?.kind === 'approve' ? highRiskCheck(asking.item) : undefined;
  const working = approvingId !== null || revokingId !== null;

  return (
    <DevOpsLayout>
      <Head>
        <title>Releases - OpsTrellis</title>
      </Head>
      <div className="portal-page">
        <PageHead
          eyebrow="Delivery"
          title="Releases"
          subtitle="Move finished work to its next environment, and see what went out."
          actions={<ButtonLink href="/changes">All changes</ButtonLink>}
        />
        {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
        {notice ? <div className="alert alert-success" role="status">{notice}</div> : null}
        <Counts
          label="Releases now"
          items={[
            { label: 'Can be promoted', value: total(steps.filter((kind) => kind === 'ready' || kind === 'unchecked').length) },
            { label: 'Need approval', value: total(steps.filter((kind) => kind === 'approval').length), act: true },
            { label: 'Blocked', value: total(steps.filter((kind) => kind === 'blocked').length), act: true },
            { label: 'Going out', value: inChanges('Going out') },
            { label: 'Being watched', value: inChanges('Being watched') },
            { label: 'Failed', value: inChanges('Failed'), act: true },
          ]}
        />

        {hasActiveFilters ? (
          <div className="alert alert-info ship-filter">
            <span>
              Showing promotions
              {activeProjectID ? ` for project #${activeProjectID}` : ''}
              {activeRequestID ? ` for request #${activeRequestID}` : ''}
              {activeEnvironment ? ` from ${activeEnvironment.toUpperCase()}` : ''}
              {activeNextEnvironment ? ` into ${activeNextEnvironment.toUpperCase()}` : ''}.
            </span>
            <Button small onClick={() => void router.push('/promotions')}>Clear filters</Button>
          </div>
        ) : null}

        <section className="portal-surface" aria-labelledby="ship-next">
          <h2 id="ship-next" className="portal-surface__title">Next to move</h2>
          {loading && !items.length ? (
            <p role="status" className="portal-surface__subtitle">Loading…</p>
          ) : loadFailed && !items.length ? (
            <EmptyState title="Promotions did not load" body="What is ready to move is Unknown right now." action={<Button onClick={() => void loadData()}>Try again</Button>} />
          ) : filteredItems.length === 0 ? (
            hasActiveFilters ? <NothingFound nouns="promotions" onClear={() => void router.push('/promotions')} /> : (
              <EmptyState
                title="Nothing is ready to promote"
                body="A request appears here when it can move to its next environment."
                action={<Link href="/tickets" className="btn btn-secondary">Open requests</Link>}
              />
            )
          ) : (
            <ul className="ship-list">
              {(all ? filteredItems : filteredItems.slice(0, SHOWN)).map((item, index) => {
                const step = promotionStep(item);
                const busyHere = [approvingId, promotingId, revokingId].includes(item.request_id);
                const checks = item.gate?.checks || [];
                return (
                  <li key={item.request_id}>
                    <div className="ship-list__what">
                      <Link href={`/requests/${item.request_id}`}>{item.service || `Request ${item.request_id}`}</Link>
                      <small>Request #{item.request_id}{item.client_name && item.client_name !== item.project_name ? ` · ${item.client_name}` : ''}{item.project_name ? ` · ${item.project_name}` : ''}{item.cloud ? ` · ${item.cloud.toUpperCase()}` : ''}</small>
                    </div>
                    <p className="ship-list__route">
                      <span>{item.environment.toUpperCase() || 'Unknown'}</span>
                      <i aria-hidden="true">→</i>
                      <span className="ig-sr-only">to</span>
                      <span>{item.next_environment ? item.next_environment.toUpperCase() : 'None'}</span>
                    </p>
                    <div className="ship-list__state">
                      <span className={`ig-chip ig-chip--${step.tone}`}>{step.label}</span>
                      <small>{step.kind === 'unchecked' ? 'Nothing is checked before this move.' : item.gate?.summary || (item.gate ? '' : 'The checks for this move could not be read.')}</small>
                    </div>
                    <div className="ship-list__act">
                      {item.gate?.requires_acknowledgement ? (
                        <Button small disabled={busyHere} aria-label={`Approve request ${item.request_id}`} onClick={() => ask(item, 'approve')}>Approve</Button>
                      ) : (
                        <Button
                          small
                          look={index === 0 && step.kind === 'ready' ? 'primary' : 'secondary'}
                          title={getPromoteActionHint(item)}
                          disabled={busyHere || !item.next_environment || item.gate?.can_promote === false}
                          onClick={() => void promote(item)}
                        >
                          {getPromoteActionLabel(item, promotingId)}
                        </Button>
                      )}
                      {item.gate?.approved ? <Button small look="ghost" disabled={busyHere} aria-label={`Withdraw approval of request ${item.request_id}`} onClick={() => ask(item, 'revoke')}>Withdraw approval</Button> : null}
                    </div>
                    {checks.length || item.gate?.approval_history.length || item.latest_promoted_id ? <div className="ship-list__more">
                      <MoreDetails title="Checks and approvals" note={checks.length ? `${checks.filter((check) => ['ready', 'ok'].includes(check.status.toLowerCase())).length} of ${checks.length} checks passed` : 'No checks set'}>
                        <ul className="ship-checks">
                          {checks.map((check) => (
                            <li key={check.key}>
                              <span className={gateChip(check.status)}>{check.status || 'Unknown'}</span>
                              <div>
                                <strong>{check.label}</strong>
                                <p>{check.detail}</p>
                                {check.change_brief?.headline ? <p>Changing: {check.change_brief.headline}{check.change_brief.risk_because?.length ? `. Risk: ${check.change_brief.risk_because[0]}` : ''}</p> : null}
                              </div>
                            </li>
                          ))}
                        </ul>
                        {item.gate?.approved && item.gate.approval ? <ApprovalFacts approval={item.gate.approval} /> : null}
                        {(item.gate?.approval_history || []).filter((entry) => !item.gate?.approved || entry.id !== item.gate.approval?.id).map((entry) => <ApprovalFacts key={entry.id} approval={entry} />)}
                        <p>Request status: {item.status.replace(/_/g, ' ') || 'Unknown'}. {item.latest_promoted_id
                          ? `Last promoted as request #${item.latest_promoted_id} in ${item.latest_promoted_env || 'Unknown'} (${(item.latest_promoted_status || 'Unknown').replace(/_/g, ' ')}).`
                          : 'No earlier promotion is recorded.'}</p>
                      </MoreDetails>
                    </div> : null}
                  </li>
                );
              })}
            </ul>
          )}
          {filteredItems.length > SHOWN ? <Button look="ghost" small onClick={() => setAll(!all)}>{all ? 'Show fewer' : `Show all ${filteredItems.length}`}</Button> : null}
        </section>

        <div className="ship-past">
          <section className="portal-surface" aria-labelledby="ship-out">
            <h2 id="ship-out" className="portal-surface__title">Recently released</h2>
            {changesFailed ? (
              <EmptyState title="Releases did not load" body="What went out recently is Unknown right now." action={<Button onClick={() => void loadHistory()}>Try again</Button>} />
            ) : !changes ? (
              <p role="status" className="portal-surface__subtitle">Loading…</p>
            ) : released.length ? (
              <ul className="ship-log">
                {released.slice(0, RECENT).map((change) => {
                  const state = releaseState(change.status);
                  return (
                    <li key={change.id}>
                      <div>
                        <Link href={`/changes/${change.id}`}>{change.title || change.change_number || `Change ${change.id}`}</Link>
                        <small>{[change.service, change.environment && change.environment !== 'unspecified' ? change.environment.toUpperCase() : '', change.change_number].filter(Boolean).join(' · ')}</small>
                      </div>
                      <span className="ship-log__state">
                        <span className={`ig-chip ig-chip--${state?.tone}`}>{state?.label}</span>
                        <small title={exactTimeTitle(releaseTime(change))}>{formatShortTime(releaseTime(change), 'Date Unknown')}</small>
                        {change.linked_incidents ? <small>{change.linked_incidents} linked incident{change.linked_incidents === 1 ? '' : 's'}</small> : null}
                      </span>
                    </li>
                  );
                })}
              </ul>
            ) : (
              <EmptyState title={wantedEnvironment ? `No releases in ${wantedEnvironment.toUpperCase()}` : 'Nothing has been released yet'} body="A change appears here once it starts to go out." action={<ButtonLink href="/changes">Open changes</ButtonLink>} />
            )}
          </section>

          <section className="portal-surface" aria-labelledby="ship-merged">
            <h2 id="ship-merged" className="portal-surface__title">Recently merged</h2>
            {mergesNote && merges ? <p className="portal-surface__subtitle">{mergesNote}</p> : null}
            {!merges ? (
              mergesNote
                ? <EmptyState title="Merges did not load" body={mergesNote} action={<Button onClick={() => void loadHistory()}>Try again</Button>} />
                : <p role="status" className="portal-surface__subtitle">Loading…</p>
            ) : merges.length ? (
              <ul className="ship-log">
                {merges.map((merge) => (
                  <li key={`${merge.repository}-${merge.number}`}>
                    <div>
                      {merge.url ? <a href={merge.url} target="_blank" rel="noreferrer">{merge.title || `Pull request ${merge.number}`}</a> : <strong>{merge.title || `Pull request ${merge.number}`}</strong>}
                      <small>{merge.repository} #{merge.number}{merge.author ? ` · ${merge.author}` : ''}</small>
                    </div>
                    <span className="ship-log__state">
                      <span className={`ig-chip ig-chip--${merge.risk === 'high' ? 'danger' : merge.risk === 'medium' ? 'medium' : merge.risk === 'low' ? 'low' : 'neutral'}`}>{merge.risk ? `${merge.risk[0].toUpperCase()}${merge.risk.slice(1)} risk` : 'Risk Unknown'}</span>
                      <small title={exactTimeTitle(merge.mergedAt)}>{formatShortTime(merge.mergedAt, 'Date Unknown')}</small>
                      {merge.requestId ? <Link href={`/requests/${merge.requestId}`}>Request #{merge.requestId}</Link> : null}
                    </span>
                  </li>
                ))}
              </ul>
            ) : mergesNote ? null : (
              <EmptyState title="No merges recorded" body="A pull request appears here after it merges in a connected repository." action={<ButtonLink href="/deploy-intelligence">Open repositories</ButtonLink>} />
            )}
          </section>
        </div>
      </div>
      {asking ? (
        <Dialog
          title={asking.kind === 'approve' ? `Approve the move to ${asking.item.next_environment.toUpperCase()}?` : 'Withdraw this approval?'}
          onClose={() => setAsking(null)}
          busy={working}
          error={problem}
          actions={(
            <>
              <Button onClick={() => setAsking(null)} disabled={working}>Cancel</Button>
              {asking.kind === 'approve'
                ? <Button look="primary" busy={working} disabled={Boolean(risk && (!riskSeen || !riskReasons.trim())) || Boolean(asking.item.gate?.comment_required && !note.trim())} onClick={() => void approveGate(asking.item)}>{working ? 'Approving…' : 'Approve'}</Button>
                : <Button look="danger" busy={working} onClick={() => void revokeGate(asking.item)}>{working ? 'Withdrawing…' : 'Withdraw approval'}</Button>}
            </>
          )}
        >
          <p>
            Request #{asking.item.request_id}, {asking.item.service}.{' '}
            {asking.kind === 'approve' ? 'Approving does not release anything. Somebody still has to promote it.' : 'It has to be approved again before it can be promoted.'}
          </p>
          <div className="ship-ask">
            {risk ? (
              <>
                <Field look="check" label={`I have read the high-risk merge${risk.change_brief?.headline ? `: ${risk.change_brief.headline}` : ''}`}>
                  <input type="checkbox" checked={riskSeen} onChange={(event) => setRiskSeen(event.target.checked)} />
                </Field>
                <Field label="Why this can go ahead" required>
                  <textarea className="input" rows={2} value={riskReasons} onChange={(event) => setRiskReasons(event.target.value)} />
                </Field>
              </>
            ) : null}
            <Field label={asking.kind === 'approve' && asking.item.gate?.comment_required ? 'Reason' : 'Note (optional)'} required={asking.kind === 'approve' && asking.item.gate?.comment_required}>
              <textarea className="input" rows={2} value={note} onChange={(event) => setNote(event.target.value)} />
            </Field>
            {asking.kind === 'approve' ? (
              <Field label="Hours it stays valid">
                <input className="input" type="number" min={1} max={168} value={hours} onChange={(event) => setHours(event.target.value)} />
              </Field>
            ) : null}
          </div>
        </Dialog>
      ) : null}
    </DevOpsLayout>
  );
}
