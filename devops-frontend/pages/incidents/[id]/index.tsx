import Head from 'next/head';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Button, ButtonLink, Card, Field, buttonClass, CopyButton, RecordActionHeader, Status, StatusBadge, StatusStepper, formatOperationalTime, levelOf, useConfirm, useNewLook } from '@infragate/ui';
import DevOpsLayout from '../../../components/DevOpsLayout';
import IncidentRecentChanges, { isProdLikeEnvironment } from '../../../components/IncidentRecentChanges';
import IncidentSimilar from '../../../components/IncidentSimilar';
import ITSMClock from '../../../components/ITSMClock';
import LinkedJiraWork from '../../../components/LinkedJiraWork';
import WhyDidItBreak from '../../../components/WhyDidItBreak';
import RecordBrief from '../../../components/RecordBrief';
import RecordDocuments from '../../../components/RecordDocuments';
import IncidentField from '../../../components/incident/IncidentField';
import IncidentReview, { type ImprovementAction, type IncidentReviewRecord, type ReviewOwner, type ReviewSave } from '../../../components/incident/IncidentReview';
import IncidentTimeline from '../../../components/incident/IncidentTimeline';
import { useIncidentDraft } from '../../../components/incident/useIncidentDraft';
import { useApiUrl } from '../../../context/ApiUrlContext';
import { confirmGuardedDay2Action } from '../../../lib/guardedDay2Action';
import { fieldChange, readConflicts, readTimeline, type IncidentFieldName, type SaveResult, type TimelineRow } from '../../../lib/incidentEdit';
import { readIncident, webLink, type IncidentRecord, type RollbackPlan } from '../../../lib/incidentRecord';
import {
  FALLBACK_ITSM_CATEGORIES,
  INCIDENT_LIFECYCLE_STEPS,
  ITSM_PRIORITIES,
  incidentCanFinish,
  incidentLifecycleStep,
  incidentNextAction,
  incidentStateLabel,
  incidentStateValue,
  normalizeCategories,
  personLabel,
  priorityLabel,
  severityToPriority,
  slaClockLabel,
  slaClockTone,
  slaWords,
  subcategoriesFor,
  type ITSMCategory,
} from '../../../lib/itsm';
import { asRecord, getString } from '../../../lib/payload';
import { minutesWords } from '../../../lib/overviewDay';
import { briefAsUpdate } from '../../../lib/recordBrief';
import { recordReference } from '../../../lib/recordRef';
import { expireSession } from '../../../lib/sessionExpiry';

const DEVOPS_TOKEN_KEY = 'devops_token';
const RETRY = 'The incident could not be updated. Try again.';

type Option = { value: string; label: string };
type Finish = 'resolve' | 'close';
type Choices = { teams: Option[]; members: Record<string, Option[]>; callers: Option[]; incidents: Option[]; categories: ITSMCategory[] };
type Gate = { id: number; source_environment: string; target_environment: string; summary: string; state: string; approved_by: string; approved_at: string };
type Rollback = { id: number; rollback_request_id: number; reason: string; notes: string; created_at: string };
type Runbook = { id: number; title: string; service: string; link_url: string };
type Surroundings = {
  onCall: string[];
  runbooks: Runbook[];
  gates: Gate[];
  rollbacks: Rollback[];
  owners: ReviewOwner[];
  review: IncidentReviewRecord | null;
  canReview: boolean;
  unavailable: string[];
};
type Extra = {
  timeline: TimelineRow[];
  notReached: string;
  actions: ImprovementAction[];
  rollback: RollbackPlan | null;
  downstream: { service?: string; team?: string }[];
  draft: { caused_by_change?: string; watch_result?: string; previous_sha?: string };
};

const NO_CHOICES: Choices = { teams: [], members: {}, callers: [], incidents: [], categories: FALLBACK_ITSM_CATEGORIES };
const NO_EXTRA: Extra = { timeline: [], notReached: '', actions: [], rollback: null, downstream: [], draft: {} };
const STATES: Option[] = [
  { value: 'open', label: 'New' },
  { value: 'acknowledged', label: 'Acknowledged' },
  { value: 'investigating', label: 'In progress' },
  { value: 'mitigating', label: 'Mitigating' },
  { value: 'on_hold', label: 'On hold' },
];
const ESCALATIONS: Option[] = [
  { value: 'monitoring', label: 'Monitoring' },
  { value: 'team_lead', label: 'Team lead' },
  { value: 'manager', label: 'Manager' },
  { value: 'executive', label: 'Executive' },
];
const YES_NO: Option[] = [
  { value: 'false', label: 'No' },
  { value: 'true', label: 'Yes' },
];

function list<T>(value: unknown): T[] {
  return Array.isArray(value) ? value.filter((item) => item && typeof item === 'object') : [];
}

/** Where it happens and for how long, in one line. */
function incidentPlace(item: IncidentRecord, finished: boolean): string {
  const place = [`${item.service || 'Service unknown'}${item.environment ? ` in ${item.environment}` : ''}`, item.project_name].filter(Boolean).join(', ');
  const started = Date.parse(item.created_at || '');
  if (finished || !started) return `${place}.`;
  return `${place}. Open for ${minutesWords(Math.floor((Date.now() - started) / 60_000))}.`;
}

function targetLabel(sla: IncidentRecord['sla'], kind: 'response' | 'resolve'): string {
  const label = slaClockLabel(sla, kind);
  return label === '—' || label === 'Stale' ? 'Unknown' : label === 'Met' ? label : label.charAt(0).toUpperCase() + label.slice(1);
}

function readSurroundings(body: Record<string, unknown>): Surroundings {
  return {
    onCall: Array.isArray(body.on_call) ? body.on_call.filter((name): name is string => typeof name === 'string') : [],
    runbooks: list<Runbook>(body.runbooks),
    gates: list<Gate>(body.gate_approvals),
    rollbacks: list<Rollback>(body.rollbacks),
    owners: list<ReviewOwner>(body.owners),
    review: body.review && typeof body.review === 'object' ? (body.review as IncidentReviewRecord) : null,
    canReview: body.can_review === true,
    unavailable: Array.isArray(body.unavailable) ? body.unavailable.filter((name): name is string => typeof name === 'string') : [],
  };
}

function readChoices(body: Record<string, unknown>): Choices {
  const members: Choices['members'] = {};
  for (const [team, people] of Object.entries(asRecord(body.team_members_by_team))) {
    members[team] = list<{ user_id: number; username?: string; role?: string }>(people).map((person) => ({
      value: String(person.user_id),
      label: `${personLabel(person.username, 'Name unavailable')}${person.role ? ` (${person.role})` : ''}`,
    }));
  }
  return {
    teams: list<{ id: number; name?: string }>(body.teams).map((team) => ({ value: String(team.id), label: team.name || 'Unnamed group' })),
    members,
    callers: list<{ id: number; username?: string }>(body.callers).map((person) => ({ value: String(person.id), label: personLabel(person.username, 'Name unavailable') })),
    incidents: list<{ id: number; incident_number?: string; summary?: string }>(body.incidents).map((other) => ({
      value: String(other.id),
      label: `${other.incident_number || recordReference('INC', other.id)}${other.summary ? ` · ${other.summary.slice(0, 60)}` : ''}`,
    })),
    categories: normalizeCategories(body.categories),
  };
}

export default function IncidentPage() {
  const router = useRouter();
  const apiUrl = useApiUrl();
  const confirm = useConfirm();
  const newLook = useNewLook();
  const incidentId = Number(Array.isArray(router.query.id) ? router.query.id[0] : router.query.id) || 0;
  const [item, setItem] = useState<IncidentRecord | null>(null);
  const [extra, setExtra] = useState<Extra>(NO_EXTRA);
  const [around, setAround] = useState<Surroundings | null>(null);
  const [aroundFailed, setAroundFailed] = useState(false);
  const [choices, setChoices] = useState<Choices>(NO_CHOICES);
  const [choicesState, setChoicesState] = useState<'idle' | 'loading' | 'ready' | 'failed'>('idle');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [canUpdate, setCanUpdate] = useState(false);
  const [busy, setBusy] = useState('');
  const [finishing, setFinishing] = useState<Finish | ''>('');
  const [recoveryNote, setRecoveryNote] = useIncidentDraft(incidentId, 'recovery');
  const [actionError, setActionError] = useState('');
  const [notice, setNotice] = useState('');
  const [reviewOpen, setReviewOpen] = useState(false);
  const [causeTurn, setCauseTurn] = useState(0);
  const [suggestion, setSuggestion] = useState({ turn: 0, text: '' });
  const noteRef = useRef<HTMLTextAreaElement>(null);
  const moreRef = useRef<HTMLDetailsElement>(null);
  const latest = useRef(0);
  const placed = useRef(0);
  const [goTo, setGoTo] = useState('');
  const openId = useRef(incidentId);
  openId.current = incidentId;

  /** Every call reads the current sign-in token, which is renewed while the page is open. */
  const call = useCallback(
    async (path: string, init: { method?: string; body?: unknown } = {}): Promise<{ status: number; ok: boolean; body: Record<string, unknown> } | null> => {
      const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
      if (!token) {
        expireSession();
        return null;
      }
      const response = await fetch(`${apiUrl}${path}`, {
        method: init.method || 'GET',
        headers: { Authorization: `Bearer ${token}`, ...(init.body === undefined ? {} : { 'Content-Type': 'application/json' }) },
        body: init.body === undefined ? undefined : JSON.stringify(init.body),
      });
      if (response.status === 401) {
        expireSession();
        return null;
      }
      return { status: response.status, ok: response.ok, body: asRecord(await response.json().catch(() => ({}))) };
    },
    [apiUrl],
  );

  const load = useCallback(
    async (quiet: boolean) => {
      if (incidentId <= 0) return;
      const turn = ++latest.current;
      if (!quiet) {
        setLoading(true);
        setError('');
      }
      try {
        const result = await call(`/api/devops/incidents/${incidentId}`);
        if (!result || turn !== latest.current) return;
        const incident = readIncident(result.body.incident);
        if (!result.ok || !incident.id) throw new Error(getString(result.body.error, 'Incident could not be loaded.'));
        setItem(incident);
        setCanUpdate(result.body.can_update === true);
        setExtra({
          timeline: readTimeline(result.body.timeline),
          notReached: asRecord(result.body.paging).state === 'not_reached' ? getString(asRecord(result.body.paging).detail, 'The pages were not delivered.') : '',
          actions: list<ImprovementAction>(result.body.actions),
          rollback: result.body.rollback && typeof result.body.rollback === 'object' ? (result.body.rollback as RollbackPlan) : null,
          downstream: list(asRecord(result.body.downstream).services),
          draft: asRecord(result.body.review) as Extra['draft'],
        });
      } catch (err) {
        if (turn !== latest.current || quiet) return;
        setItem(null);
        setError(err instanceof Error ? err.message : 'Incident could not be loaded.');
      } finally {
        if (turn === latest.current) setLoading(false);
      }
    },
    [call, incidentId],
  );

  const loadAround = useCallback(async () => {
    if (incidentId <= 0) return;
    try {
      const result = await call(`/api/devops/incidents/${incidentId}/context`);
      if (!result) return;
      if (openId.current !== incidentId) return;
      if (!result.ok) throw new Error();
      setAround(readSurroundings(result.body));
      setAroundFailed(false);
    } catch {
      if (openId.current === incidentId) setAroundFailed(true);
    }
  }, [call, incidentId]);

  useEffect(() => {
    if (!router.isReady) return;
    if (incidentId <= 0) {
      setLoading(false);
      setError('This address does not name an incident.');
      return;
    }
    setItem(null);
    setExtra(NO_EXTRA);
    setAround(null);
    setAroundFailed(false);
    setCanUpdate(false);
    setFinishing('');
    setActionError('');
    setNotice('');
    setReviewOpen(false);
    setSuggestion({ turn: 0, text: '' });
    placed.current = 0;
    setGoTo('');
    void load(false);
    void loadAround();
    return () => {
      latest.current += 1;
    };
  }, [incidentId, load, loadAround, router.isReady]);

  const stateKey = item ? incidentStateValue(item.status) : '';
  const finished = ['resolved', 'closed', 'cancelled'].includes(stateKey);
  const itemId = item?.id || 0;

  // The review appears by itself once the incident is over.
  useEffect(() => {
    if (stateKey === 'resolved' || stateKey === 'closed') setReviewOpen(true);
  }, [stateKey, itemId]);

  // The record loads after the address, so the section in the address is opened here.
  useEffect(() => {
    if (!itemId) return;
    const go = () => {
      const section = window.location.hash.slice(1);
      if (!['details', 'timeline', 'review', 'recent-changes'].includes(section)) return;
      if (section === 'review') setReviewOpen(true);
      setGoTo(section);
    };
    if (placed.current !== itemId) {
      placed.current = itemId;
      go();
    }
    // Links inside the app change the hash without the browser's own event.
    window.addEventListener('hashchange', go);
    router.events.on('hashChangeComplete', go);
    return () => {
      window.removeEventListener('hashchange', go);
      router.events.off('hashChangeComplete', go);
    };
  }, [itemId, router.events]);

  // The review loads separately, so the jump waits until its section is on the page.
  useEffect(() => {
    const target = goTo ? document.getElementById(goTo) : null;
    if (!target) return;
    target.scrollIntoView();
    target.focus({ preventScroll: true });
    setGoTo('');
  }, [goTo, around, itemId]);

  useEffect(() => {
    if (finishing) noteRef.current?.focus();
  }, [finishing]);

  const loadChoices = async () => {
    if (choicesState === 'loading' || choicesState === 'ready') return;
    setChoicesState('loading');
    try {
      const result = await call('/api/devops/incidents');
      if (!result?.ok) throw new Error();
      setChoices(readChoices(result.body));
      setChoicesState('ready');
    } catch {
      setChoicesState('failed');
    }
  };

  /** Shows a saved incident and ignores any slower reload that began before it. */
  const show = (raw: unknown) => {
    const next = readIncident(raw);
    latest.current += 1;
    if (next.id === incidentId) setItem(next);
  };

  const display = (field: string, value: string): string => {
    if (!value) return 'empty';
    const from: Record<string, Option[]> = {
      status: STATES,
      escalation_level: ESCALATIONS,
      major: YES_NO,
      team_id: choices.teams,
      owner_user_id: Object.values(choices.members).flat(),
      caller_user_id: choices.callers,
      parent_incident_id: choices.incidents,
    };
    if (field === 'severity') return priorityLabel(value);
    if (field === 'status') return STATES.find((state) => state.value === value)?.label || incidentStateLabel(value);
    return from[field]?.find((option) => option.value === value)?.label || (field.endsWith('_id') ? 'someone or something else' : `“${value.length > 120 ? `${value.slice(0, 120)}…` : value}”`);
  };

  const saveField = async (field: IncidentFieldName, from: string, to: string): Promise<SaveResult> => {
    if (field === 'major' && to === 'true') {
      const sure = await confirm({
        title: 'Declare a major incident',
        message: 'This posts to Slack and pages the people on call. It cannot be unsent.',
        confirmLabel: 'Declare and page',
        destructive: true,
      });
      if (!sure) return { ok: false, error: 'Nothing was changed.' };
    }
    try {
      const result = await call(`/api/devops/incidents/${incidentId}/fields`, { method: 'PATCH', body: fieldChange(field, from, to) });
      if (!result) return { ok: false, error: 'Sign in again to save this.' };
      if (result.status === 409) {
        const conflict = readConflicts(result.body.conflicts)[0];
        show(result.body.incident);
        void load(true);
        if (!conflict) return { ok: false, error: 'Someone else changed this incident. Check it and save again.' };
        return {
          ok: false,
          conflict,
          error: `Someone else changed ${conflict.label.toLowerCase()} to ${display(field, conflict.current)} while you were editing. Save again to replace it, or cancel to keep theirs.`,
        };
      }
      if (!result.ok) return { ok: false, error: getString(result.body.error, RETRY) };
      show(result.body.incident);
      setNotice('Saved.');
      void load(true);
      if (field === 'team_id' || field === 'major') void loadAround();
      return { ok: true };
    } catch {
      return { ok: false, error: RETRY };
    }
  };

  const run = async (name: string, path: string, body: unknown, done: string | ((body: Record<string, unknown>) => string)): Promise<boolean> => {
    if (busy) return false;
    setBusy(name);
    setActionError('');
    setNotice('');
    moreRef.current?.removeAttribute('open');
    try {
      const result = await call(`/api/devops/incidents/${incidentId}/${path}`, { method: 'POST', body });
      if (!result) return false;
      if (!result.ok) {
        setActionError(getString(result.body.error, RETRY));
        if (result.status === 409) void load(true);
        return false;
      }
      if (result.body.incident) show(result.body.incident);
      setNotice(typeof done === 'string' ? done : done(result.body));
      void load(true);
      return true;
    } catch {
      setActionError(RETRY);
      return false;
    } finally {
      setBusy('');
    }
  };

  const submitFinish = async () => {
    if (!finishing) return;
    const note = recoveryNote.trim();
    if (!note) {
      setActionError(finishing === 'resolve' ? 'Say how the service recovered before resolving.' : 'Say how it ended before closing.');
      noteRef.current?.focus();
      return;
    }
    if (await run(finishing, finishing, { note }, finishing === 'resolve' ? 'Incident resolved. The review is open below.' : 'Incident closed.')) {
      setFinishing('');
      setRecoveryNote('');
    }
  };

  const cancelIncident = async () => {
    const sure = await confirm({ title: 'Cancel this incident', message: 'Use this for a false alarm. The record is kept.', confirmLabel: 'Cancel incident', cancelLabel: 'Go back', destructive: true });
    if (sure) await run('cancel', 'cancel', { note: 'Cancelled.' }, 'Incident cancelled.');
  };

  const rollBack = async () => {
    const token = localStorage.getItem(DEVOPS_TOKEN_KEY);
    const previous = extra.rollback?.previous_sha;
    if (!token || !item || !previous) return;
    moreRef.current?.removeAttribute('open');
    const words = {
      title: 'Roll back the linked change',
      message: `Record an emergency change back to ${previous.slice(0, 7)}? This records the change. It does not deploy it.`,
      confirmLabel: 'Record rollback',
      destructive: true,
    };
    if (isProdLikeEnvironment(item.environment) && item.suspected_change_id) {
      const gate = await confirmGuardedDay2Action({ apiUrl, token, confirm, action: 'rollback', params: { change_id: String(item.suspected_change_id) }, ...words });
      if (gate.blocked) setActionError(gate.blocked);
      if (!gate.confirmed) return;
    } else if (!(await confirm(words))) return;
    let changeId = 0;
    const recorded = await run('rollback', 'rollback', {}, (body) => {
      changeId = Number(asRecord(body.change).id) || 0;
      return 'Rollback recorded.';
    });
    if (recorded && changeId) void router.push(`/changes/${changeId}`);
  };

  const postNote = async (kind: string, body: string): Promise<string> => {
    try {
      const result = await call(`/api/devops/incidents/${incidentId}/journal`, { method: 'POST', body: { kind, body } });
      if (!result) return 'Sign in again to post this note.';
      if (!result.ok) return getString(result.body.error, 'The note could not be posted. Try again.');
      const entry = asRecord(result.body.entry);
      setExtra((current) => ({
        ...current,
        timeline: [...current.timeline, { at: getString(entry.created_at, new Date().toISOString()), kind: 'note', title: kind === 'comment' ? 'Customer comment' : 'Work note', detail: body, actor: 'You' }],
      }));
      void load(true);
      return '';
    } catch {
      return 'The note could not be posted. Try again.';
    }
  };

  const ruleOut = async (changeId: number, undo = false): Promise<string> => {
    const problem = 'The change could not be updated. Try again.';
    try {
      const result = await call(`/api/devops/incidents/${incidentId}/recent-changes/${changeId}/not-cause`, { method: undo ? 'DELETE' : 'POST' });
      if (!result) return 'Sign in again to do this.';
      if (!result.ok) return getString(result.body.error, problem);
      setCauseTurn((turn) => turn + 1);
      void load(true);
      return '';
    } catch {
      return problem;
    }
  };

  const saveReview = async (form: Record<string, unknown>): Promise<ReviewSave> => {
    try {
      const result = await call('/api/devops/incident-workspace', { method: 'POST', body: { incident_id: incidentId, ...form } });
      if (!result) return { error: 'Sign in again to save this review.' };
      const saved = result.body.postmortem && typeof result.body.postmortem === 'object' ? (result.body.postmortem as IncidentReviewRecord) : null;
      if (!result.ok) return { error: `${getString(result.body.error, 'The review could not be saved. Try again.')}${result.status === 409 ? '. Nothing of yours is lost.' : ''}`, latest: saved };
      setAround((current) => (current ? { ...current, review: saved } : current));
      setNotice('Review saved.');
      return { error: '', latest: saved };
    } catch {
      return { error: 'The review could not be saved. Try again.' };
    }
  };

  const generateReview = async (): Promise<string> => {
    try {
      const result = await call(`/api/devops/incidents/${incidentId}/review`, { method: 'POST', body: {} });
      if (!result) return 'Sign in again to do this.';
      if (!result.ok) return getString(result.body.error, 'The blanks could not be filled in. Try again.');
      setNotice('Blank parts of the review were filled from the timeline. Check them before completing it.');
      await loadAround();
      return '';
    } catch {
      return 'The blanks could not be filled in. Try again.';
    }
  };

  const openArticle = async (): Promise<string> => {
    const problem = 'The article could not be drafted. Try again.';
    try {
      const result = await call(`/api/devops/incidents/${incidentId}/knowledge`, { method: 'POST', body: {} });
      if (!result) return 'Sign in again to do this.';
      if (!result.ok || typeof result.body.article_id !== 'number') return getString(result.body.error, problem);
      await router.push(`/knowledge/${result.body.article_id}`);
      return '';
    } catch {
      return problem;
    }
  };

  const saveAction = async (method: 'POST' | 'PATCH', id: number, body: Record<string, unknown>): Promise<string> => {
    try {
      const result = await call(`/api/devops/incidents/${incidentId}/actions${id ? `/${id}` : ''}`, { method, body });
      if (!result) return 'Sign in again to do this.';
      if (!result.ok) return getString(result.body.error, 'The action could not be saved. Try again.');
      await load(true);
      return '';
    } catch {
      return 'The action could not be saved. Try again.';
    }
  };

  const number = item?.incident_number || (incidentId ? recordReference('INC', incidentId) : 'Incident');
  const nextAction = item && canUpdate ? incidentNextAction(item.status) : '';
  const draft = item?.status.toLowerCase() === 'draft';
  const canClose = Boolean(item && canUpdate && !draft && incidentCanFinish(item.status));
  const states = useMemo(() => {
    if (!item || STATES.some((state) => state.value === item.status)) return STATES;
    return [{ value: item.status, label: draft ? 'Draft' : incidentStateLabel(item.status) }, ...STATES];
  }, [draft, item]);
  const subcategories = item ? subcategoriesFor(choices.categories, item.category) : [];
  const choiceHint = choicesState === 'failed' ? 'The choices could not be loaded. Cancel and try again.' : undefined;
  const picking = { canEdit: canUpdate, onSave: saveField, onOpen: () => void loadChoices(), loading: choicesState === 'loading' };
  const bridge = item ? webLink(item.conference_url) : '';
  const review = around?.review || null;
  const draftNote = [
    extra.draft.caused_by_change ? `Suspected change ${extra.draft.caused_by_change}. This is not a confirmed cause.` : '',
    extra.draft.watch_result ? `Watch result: ${extra.draft.watch_result}.` : '',
    extra.draft.previous_sha ? `Previous version: ${extra.draft.previous_sha.slice(0, 7)}.` : '',
  ].filter(Boolean).join(' ');

  const summaryCard = item ? (
    <Card className="incident-section" aria-labelledby="incident-summary-title">
      <h2 id="incident-summary-title" className="portal-surface__title">
        Summary
      </h2>
      <dl className="incident-facts">
        <IncidentField field="summary" label="Summary" value={item.summary} canEdit={canUpdate} onSave={saveField}>
          {item.summary || 'No summary yet'}
        </IncidentField>
        <IncidentField field="notes" label="Description" kind="textarea" value={item.notes} canEdit={canUpdate} onSave={saveField}>
          <span className="incident-text">{item.notes || 'No description yet'}</span>
        </IncidentField>
        <IncidentField field="status_note" label="Status update" kind="textarea" value={item.status_note} canEdit={canUpdate} onSave={saveField} placeholder="Where things stand now" suggestion={suggestion}>
          <span className="incident-text">{item.status_note || 'None yet'}</span>
        </IncidentField>
        <div className="incident-field">
          <dt>Suspected cause</dt>
          <dd>
            {item.suspected_change_id ? (
              <span>
                <Link href={`/changes/${item.suspected_change_id}`}>{item.suspected_change_number || recordReference('CHG', item.suspected_change_id)}</Link>. Not confirmed.
              </span>
            ) : (
              'No change linked'
            )}
          </dd>
        </div>
        <div className="incident-field">
          <dt>Confirmed cause</dt>
          <dd className="incident-text">{review?.status === 'completed' && review.root_cause ? review.root_cause : 'Not confirmed'}</dd>
        </div>
        {extra.downstream.length ? (
          <div className="incident-field">
            <dt>Also affected</dt>
            <dd>{extra.downstream.map((entry) => `${entry.service || 'Unknown'}${entry.team ? ` (${entry.team})` : ''}`).join(', ')}</dd>
          </div>
        ) : null}
      </dl>
      {item.source === 'change_regression' ? <p className="incident-muted">Opened by the check that watches a service after a release.</p> : null}
      {extra.rollback?.previous_sha && !extra.rollback.allowed ? <p className="incident-muted">Rollback is blocked: {extra.rollback.block_reason || 'no reason was given'}.</p> : null}
    </Card>
  ) : null;
  const similarCard = item && !finished ? <IncidentSimilar incidentId={item.id} /> : null;
  const recentCard = item ? (
    <IncidentRecentChanges
      incidentId={item.id}
      linkedChangeId={item.suspected_change_id || undefined}
      canUpdate={canUpdate}
      turn={causeTurn}
      onRuleOut={ruleOut}
      onLinked={(changeId, changeNumber) => {
        setItem((current) => (current ? { ...current, suspected_change_id: changeId, suspected_change_number: changeNumber || recordReference('CHG', changeId) } : current));
        void load(true);
      }}
    />
  ) : null;
  const timelineCard = item ? (
    <IncidentTimeline key={`timeline-${item.id}`} incidentId={item.id} rows={extra.timeline} canUpdate={canUpdate} onPost={postNote} />
  ) : null;
  // Acknowledging makes the person the owner when there is none. Later stages would go backwards.
  const takesOwner = Boolean(item && !item.owner_user_id && ['new', 'acknowledged'].includes(incidentLifecycleStep(item.status)) && canUpdate && !draft);
  const showAcknowledge = nextAction === 'acknowledge' || (newLook && takesOwner);

  return (
    <DevOpsLayout>
      <Head>
        <title>{`${number} · OpsTrellis`}</title>
      </Head>
      <div className="portal-page incident-page">
        <RecordActionHeader
          idLabel={
            <>
              {number}
              {item?.incident_number ? <CopyButton value={item.incident_number} label="incident number" /> : null}
            </>
          }
          title={item?.summary.trim() || 'Incident'}
          badges={
            item && newLook ? (
              <>
                <Status level={levelOf('severity', severityToPriority(item.severity))}>{priorityLabel(item.severity).replace(' — ', ' ')}</Status>
                {item.major ? <Status level="critical">Major incident</Status> : null}
                {finished ? null : <span className={`incident-due incident-due--${slaClockTone(item.sla, item.sla?.responded_at ? 'resolve' : 'response')}`}>{slaWords(item.sla)}</span>}
              </>
            ) : item ? (
              <>
                <StatusBadge kind="severity" value={severityToPriority(item.severity)} label={priorityLabel(item.severity)} />
                <StatusBadge kind="status" value={stateKey === 'cancelled' ? 'cancelled' : incidentLifecycleStep(item.status)} label={draft ? 'Draft' : incidentStateLabel(item.status)} />
                {item.major ? <StatusBadge kind="severity" value="p1" label="Major incident" /> : null}
              </>
            ) : null
          }
          meta={loading && !item ? 'Loading this incident.' : item && newLook ? incidentPlace(item, finished) : item ? (item.owner_user_id ? `Owner: ${personLabel(item.owner_username, 'Name unavailable')}` : 'Unassigned') : 'Incident record'}
          actions={
            <>
              {draft && canUpdate ? (
                <Button
                  look="primary"
                  disabled={Boolean(busy)}
                  onClick={async () => {
                    setBusy('submit');
                    setActionError('');
                    const result = await saveField('status', 'draft', 'open');
                    setBusy('');
                    if (!result.ok) setActionError(result.error);
                  }}
                >
                  {busy === 'submit' ? 'Submitting…' : 'Submit incident'}
                </Button>
              ) : null}
              {showAcknowledge ? (
                <Button look="primary" disabled={Boolean(busy)} onClick={() => void run('acknowledge', 'acknowledge', {}, newLook && takesOwner ? 'You own this incident now. It is acknowledged.' : 'Incident acknowledged.')}>
                  {busy === 'acknowledge' ? (newLook && takesOwner ? 'Taking ownership…' : 'Acknowledging…') : newLook && takesOwner ? 'Take ownership' : 'Acknowledge'}
                </Button>
              ) : null}
              {nextAction ? (
                <Button
                  look={nextAction === 'resolve' && !(newLook && takesOwner) ? 'primary' : 'secondary'}
                  disabled={Boolean(busy)}
                  aria-expanded={finishing === 'resolve'}
                  onClick={() => setFinishing('resolve')}
                >
                  Resolve
                </Button>
              ) : null}
              {item ? (
                <details ref={moreRef} className="incident-queue-more">
                  <summary className={buttonClass('secondary')}>More</summary>
                  <div className="incident-queue-more__panel">
                    {canClose ? (
                      <Button
                        small
                        disabled={Boolean(busy)}
                        onClick={() => {
                          moreRef.current?.removeAttribute('open');
                          setFinishing('close');
                        }}
                      >
                        Close incident
                      </Button>
                    ) : null}
                    {canClose && !finished ? (
                      <>
                        <Button
                          small
                          disabled={Boolean(busy)}
                          onClick={() =>
                            void run('page', 'page', {}, (body) => {
                              const page = asRecord(body.page);
                              return page.paged === true
                                ? `Paged${typeof page.team === 'string' && page.team ? ` ${page.team}` : ' the owners'}.`
                                : 'Nobody was paged. Coverage may be missing, or the priority is below P2.';
                            })
                          }
                        >
                          Page on-call
                        </Button>
                        <Button small disabled={Boolean(busy)} onClick={() => void cancelIncident()}>
                          Cancel incident
                        </Button>
                      </>
                    ) : null}
                    {canUpdate ? (
                      <Button small disabled={Boolean(busy)} onClick={() => void run('silence', 'silence', { minutes: 120 }, 'This alert is silenced for 2 hours.')}>
                        Silence 2 hours
                      </Button>
                    ) : null}
                    {canUpdate && extra.rollback?.allowed && extra.rollback.previous_sha ? (
                      <Button small disabled={Boolean(busy)} onClick={() => void rollBack()}>
                        Roll back to {extra.rollback.previous_sha.slice(0, 7)}
                      </Button>
                    ) : null}
                    {item.problem_id ? (
                      <ButtonLink small href={`/problems/${item.problem_id}`}>
                        Open problem
                      </ButtonLink>
                    ) : (
                      <ButtonLink
                        small
                        href={`/problems/new?incident_id=${item.id}&title=${encodeURIComponent(item.summary || number)}&priority=${encodeURIComponent(severityToPriority(item.severity))}`}
                      >
                        Mark recurring
                      </ButtonLink>
                    )}
                    <ButtonLink small href={item.service ? `/runbooks/new?service=${encodeURIComponent(item.service)}` : '/runbooks'}>
                      Start runbook
                    </ButtonLink>
                  </div>
                </details>
              ) : null}
              {newLook ? null : <ButtonLink href="/incidents">Back to incidents</ButtonLink>}
            </>
          }
        />
        {item ? <StatusStepper steps={INCIDENT_LIFECYCLE_STEPS} current={incidentLifecycleStep(item.status)} label="Incident lifecycle" /> : null}

        {error ? (
          <div className="alert alert-error" role="alert">
            {error}{' '}
            {incidentId > 0 ? (
              <Button small onClick={() => void load(false)}>
                Try again
              </Button>
            ) : null}
          </div>
        ) : null}
        <div role="status">{notice ? <div className="alert alert-success">{notice}</div> : null}</div>
        {actionError ? (
          <div className="alert alert-error" role="alert" id="incident-action-error">
            {actionError}
          </div>
        ) : null}
        {finishing && canClose ? (
          <Card
            as="form"
            className="incident-section"
            onSubmit={(event) => {
              event.preventDefault();
              void submitFinish();
            }}
          >
            <Field htmlFor="incident-recovery-note" label={finishing === 'resolve' ? 'How did the service recover?' : 'How did it end?'} />
            <textarea
              ref={noteRef}
              id="incident-recovery-note"
              className="input"
              rows={3}
              value={recoveryNote}
              onChange={(event) => setRecoveryNote(event.target.value)}
              aria-invalid={Boolean(actionError)}
              aria-describedby={actionError ? 'incident-action-error' : undefined}
              placeholder="For example: rolled back CHG0000123, error rate back to normal at 14:20."
            />
            {item?.owner_user_id ? null : <small className="incident-field__hint">Choose an owner first. An incident needs one before it can be resolved or closed.</small>}
            <div className="incident-field__actions">
              <Button type="submit" look="primary" disabled={Boolean(busy)}>
                {busy === finishing ? 'Saving…' : finishing === 'resolve' ? 'Resolve incident' : 'Close incident'}
              </Button>
              <Button
                disabled={Boolean(busy)}
                onClick={() => {
                  setFinishing('');
                  setActionError('');
                }}
              >
                Cancel
              </Button>
            </div>
          </Card>
        ) : null}
        {loading && !item ? <p className="work-empty">Loading incident…</p> : null}

        {item && item.status === 'open' && extra.notReached ? (
          <div className="alert alert-error" role="alert">
            <strong>No one was reached.</strong> {extra.notReached}
          </div>
        ) : null}

        {item ? (
          <>
            <nav className="incident-jump" aria-label="On this page">
              <a href="#timeline">Timeline</a>
              <a href="#details">Details</a>
              <a href="#review">Review</a>
            </nav>
            <div className="incident-layout">
              <div className="incident-main">
                <RecordBrief
                  key={`brief-${item.id}`}
                  kind="incident"
                  id={item.id}
                  title="Where things stand"
                  home="details"
                  changed={JSON.stringify([item, extra.timeline.length, causeTurn])}
                  onCopy={canUpdate ? (sections) => setSuggestion((current) => ({ turn: current.turn + 1, text: briefAsUpdate(sections) })) : undefined}
                  onRuleOut={canUpdate ? ruleOut : undefined}
                />
                <WhyDidItBreak key={`why-${item.id}-${causeTurn}`} incidentId={item.id} canRunbook={canUpdate} />

                {newLook ? <>{timelineCard}{recentCard}{summaryCard}</> : <>{summaryCard}{similarCard}{recentCard}{timelineCard}</>}

                {around ? (
                  <IncidentReview
                    key={`review-${item.id}`}
                    incidentId={item.id}
                    changed={JSON.stringify([item, extra.timeline.length, causeTurn])}
                    open={reviewOpen}
                    onToggle={setReviewOpen}
                    finished={finished}
                    review={review}
                    draftNote={draftNote}
                    actions={extra.actions}
                    owners={around.owners}
                    canReview={around.canReview && canUpdate && !around.unavailable.includes('review')}
                    canUpdate={canUpdate}
                    onSave={saveReview}
                    onGenerate={generateReview}
                    onAction={saveAction}
                    onArticle={openArticle}
                  />
                ) : null}

                {around && (around.gates.length || around.rollbacks.length) ? (
                  <Card className="incident-section" aria-labelledby="incident-recovery-title">
                    <h2 id="incident-recovery-title" className="portal-surface__title">
                      Approvals and rollbacks
                    </h2>
                    <ul className="incident-list">
                      {around.gates.map((gate) => (
                        <li key={`gate-${gate.id}`}>
                          <strong>
                            {gate.source_environment} → {gate.target_environment}
                          </strong>{' '}
                          <StatusBadge kind="status" value={gate.state} />
                          {gate.summary ? <p>{gate.summary}</p> : null}
                          <p className="incident-muted">
                            {personLabel(gate.approved_by, 'Name unavailable')} · {formatOperationalTime(gate.approved_at)}
                          </p>
                        </li>
                      ))}
                      {around.rollbacks.map((operation) => (
                        <li key={`rollback-${operation.id}`}>
                          <strong>Rollback request {recordReference('REQ', operation.rollback_request_id)}</strong>
                          <p>{operation.reason}</p>
                          {operation.notes ? <p>{operation.notes}</p> : null}
                          <p className="incident-muted">{formatOperationalTime(operation.created_at)}</p>
                        </li>
                      ))}
                    </ul>
                  </Card>
                ) : null}

                <LinkedJiraWork apiUrl={apiUrl} source={{ sourceType: 'incident', sourceId: item.id, defaultSummary: item.summary || number, defaultDescription: item.summary }} />
                <RecordDocuments apiUrl={apiUrl} kind="incidents" recordId={item.id} />
              </div>

              <aside id="details" tabIndex={-1} className="incident-side" aria-label="Incident details">
                <Card className="incident-section" aria-labelledby="incident-people-title">
                  <h2 id="incident-people-title" className="portal-surface__title">
                    {newLook ? 'People and targets' : 'People and state'}
                  </h2>
                  <dl className="incident-facts">
                    <IncidentField {...picking} field="owner_user_id" label="Owner" kind="select" value={item.owner_user_id ? String(item.owner_user_id) : ''} options={[{ value: '', label: 'Unassigned' }, ...(choices.members[String(item.team_id)] || [])]} hint={choiceHint || (item.team_id ? 'Naming an owner does not acknowledge the incident.' : 'Choose an assignment group first.')}>
                      {item.owner_user_id ? personLabel(item.owner_username, 'Name unavailable') : 'Unassigned'}
                    </IncidentField>
                    <IncidentField {...picking} field="team_id" label="Assignment group" kind="select" value={item.team_id ? String(item.team_id) : ''} options={[{ value: '', label: 'None' }, ...choices.teams]} hint={choiceHint || 'An owner outside the new group is cleared.'}>
                      {item.team_name || (item.team_id ? 'Name unavailable' : 'None')}
                    </IncidentField>
                    <div className="incident-field">
                      <dt>On call now</dt>
                      <dd>{around ? around.onCall.join(', ') || 'Nobody is scheduled' : aroundFailed ? 'Unknown' : 'Loading…'}</dd>
                    </div>
                    {newLook ? (
                      <>
                        <div className="incident-field">
                          <dt>Time to respond</dt>
                          <dd>{targetLabel(item.sla, 'response')}</dd>
                        </div>
                        <div className="incident-field">
                          <dt>Time to resolve</dt>
                          <dd>{targetLabel(item.sla, 'resolve')}</dd>
                        </div>
                      </>
                    ) : null}
                    <IncidentField field="severity" label="Priority" kind="select" value={severityToPriority(item.severity)} options={ITSM_PRIORITIES} canEdit={canUpdate} onSave={saveField}>
                      {priorityLabel(item.severity)}
                    </IncidentField>
                    <IncidentField field="status" label="State" kind="select" value={item.status} options={states} canEdit={canUpdate} onSave={saveField} hint={finished ? 'Choosing a state reopens this incident.' : 'Use Resolve or More to finish the incident.'}>
                      {draft ? 'Draft' : incidentStateLabel(item.status)}
                    </IncidentField>
                    <IncidentField field="escalation_level" label="Escalation" kind="select" value={item.escalation_level} options={ESCALATIONS} canEdit={canUpdate} onSave={saveField}>
                      {ESCALATIONS.find((level) => level.value === item.escalation_level)?.label || item.escalation_level}
                    </IncidentField>
                  </dl>
                </Card>

                {newLook ? similarCard : null}

                {item.sla && !newLook ? (
                  <Card className="incident-section" aria-labelledby="incident-targets-title">
                    <h2 id="incident-targets-title" className="portal-surface__title">
                      Targets
                    </h2>
                    <div className="request-facts incident-targets">
                      <ITSMClock sla={item.sla} />
                    </div>
                  </Card>
                ) : null}

                <Card className="incident-section" aria-labelledby="incident-bridge-title">
                  <h2 id="incident-bridge-title" className="portal-surface__title">
                    Bridge
                  </h2>
                  <dl className="incident-facts">
                    <IncidentField field="major" label="Major incident" kind="select" value={String(item.major)} options={YES_NO} canEdit={canUpdate} onSave={saveField} hint="Yes posts to Slack and pages the people on call.">
                      {item.major ? 'Yes' : 'No'}
                    </IncidentField>
                    <IncidentField field="conference_url" label="Bridge link" value={item.conference_url} canEdit={canUpdate} onSave={saveField} placeholder="https://meet.example.com/major-inc">
                      {bridge ? (
                        <a href={bridge} target="_blank" rel="noreferrer">
                          Join the bridge
                        </a>
                      ) : (
                        item.conference_url || 'None'
                      )}
                    </IncidentField>
                    <IncidentField field="conference_notes" label="Bridge notes" kind="textarea" value={item.conference_notes} canEdit={canUpdate} onSave={saveField} placeholder="Channel, next update">
                      <span className="incident-text">{item.conference_notes || 'None'}</span>
                    </IncidentField>
                  </dl>
                </Card>

                <Card className="incident-section" aria-labelledby="incident-runbook-title">
                  <h2 id="incident-runbook-title" className="portal-surface__title">
                    Runbooks and problem
                  </h2>
                  {aroundFailed || around?.unavailable.length ? (
                    <p className="incident-muted">
                      {aroundFailed ? 'On-call, runbooks and the review could not be loaded.' : `Could not load: ${around?.unavailable.join(', ')}.`}{' '}
                      <Button small onClick={() => void loadAround()}>
                        Try again
                      </Button>
                    </p>
                  ) : null}
                  {around?.runbooks.length ? (
                    <ul className="incident-list">
                      {around.runbooks.slice(0, 5).map((book) => (
                        <li key={book.id}>
                          {webLink(book.link_url) ? (
                            <a href={webLink(book.link_url)} target="_blank" rel="noreferrer">
                              {book.title}
                            </a>
                          ) : (
                            <Link href="/runbooks">{book.title}</Link>
                          )}
                          <span className="incident-muted"> · {book.service || 'General'}</span>
                        </li>
                      ))}
                    </ul>
                  ) : around && !around.unavailable.includes('runbooks') ? (
                    <p className="incident-muted">No runbooks for this project yet.</p>
                  ) : null}
                  <dl className="incident-facts">
                    <div className="incident-field">
                      <dt>Linked problem</dt>
                      <dd>{item.problem_id ? <Link href={`/problems/${item.problem_id}`}>{recordReference('PRB', item.problem_id)}</Link> : 'None'}</dd>
                    </div>
                  </dl>
                </Card>

                <Card className="incident-section" aria-labelledby="incident-record-title">
                  <h2 id="incident-record-title" className="portal-surface__title">
                    Record
                  </h2>
                  <dl className="incident-facts">
                    <div className="incident-field">
                      <dt>Service</dt>
                      <dd>{[item.service || 'Unknown', item.environment].filter(Boolean).join(' · ')}</dd>
                    </div>
                    <div className="incident-field">
                      <dt>Project</dt>
                      <dd>{item.project_name ? `${item.project_name}${item.project_code ? ` (${item.project_code})` : ''}` : 'None'}</dd>
                    </div>
                    <IncidentField {...picking} field="caller_user_id" label="Caller" kind="select" value={item.caller_user_id ? String(item.caller_user_id) : ''} options={[{ value: '', label: 'Unknown caller' }, ...choices.callers]} hint={choiceHint}>
                      {item.caller_user_id ? personLabel(item.caller_username, 'Name unavailable') : 'Unknown'}
                    </IncidentField>
                    <IncidentField {...picking} field="category" label="Category" kind="select" value={item.category} options={[{ value: '', label: 'None' }, ...choices.categories]} hint={choiceHint}>
                      {choices.categories.find((entry) => entry.value === item.category)?.label || item.category || 'None'}
                    </IncidentField>
                    <IncidentField {...picking} field="subcategory" label="Subcategory" kind="select" value={item.subcategory} options={[{ value: '', label: 'None' }, ...subcategories.map((entry) => ({ value: entry, label: entry }))]} hint={choiceHint}>
                      {item.subcategory || 'None'}
                    </IncidentField>
                    <IncidentField {...picking} field="parent_incident_id" label="Parent incident" kind="select" value={item.parent_incident_id ? String(item.parent_incident_id) : ''} options={[{ value: '', label: 'None' }, ...choices.incidents.filter((other) => other.value !== String(item.id))]} hint={choiceHint}>
                      {item.parent_incident_id ? <Link href={`/incidents/${item.parent_incident_id}`}>{item.parent_incident_number || recordReference('INC', item.parent_incident_id)}</Link> : 'None'}
                    </IncidentField>
                    {item.child_incidents.length ? (
                      <div className="incident-field">
                        <dt>Child incidents</dt>
                        <dd>
                          <ul className="incident-list">
                            {item.child_incidents.map((child) => (
                              <li key={child.id}>
                                <Link href={`/incidents/${child.id}`}>{child.incident_number || recordReference('INC', child.id)}</Link>
                                {child.summary ? ` · ${child.summary}` : ''}
                                {child.status ? ` · ${incidentStateLabel(child.status)}` : ''}
                              </li>
                            ))}
                          </ul>
                        </dd>
                      </div>
                    ) : null}
                    <div className="incident-field">
                      <dt>Linked request</dt>
                      <dd>{item.request_id ? <Link href={`/requests/${item.request_id}`}>{recordReference('REQ', item.request_id)}</Link> : 'None'}</dd>
                    </div>
                    <div className="incident-field">
                      <dt>Source</dt>
                      <dd>
                        {item.source === 'alert' ? [item.alert_source || 'Alert', item.fingerprint].filter(Boolean).join(' · ') : item.source.replaceAll('_', ' ')}
                        {webLink(item.dashboard_url) ? (
                          <>
                            {' · '}
                            <a href={webLink(item.dashboard_url)} target="_blank" rel="noreferrer">
                              Dashboard
                            </a>
                          </>
                        ) : null}
                      </dd>
                    </div>
                    {item.external_id ? (
                      <div className="incident-field">
                        <dt>Paging tool record</dt>
                        <dd>{[item.external_provider, item.external_id].filter(Boolean).join(' · ')}</dd>
                      </div>
                    ) : null}
                    {item.silenced_until ? (
                      <div className="incident-field">
                        <dt>Silenced until</dt>
                        <dd>{formatOperationalTime(item.silenced_until)}</dd>
                      </div>
                    ) : null}
                  </dl>
                </Card>
              </aside>
            </div>
          </>
        ) : null}
      </div>
    </DevOpsLayout>
  );
}
