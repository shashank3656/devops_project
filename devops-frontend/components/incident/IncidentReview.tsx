import { useEffect, useMemo, useState } from 'react';
import { formatOperationalTime } from '@infragate/ui';
import { personLabel } from '../../lib/itsm';
import { draftIntoReview, type BriefSection } from '../../lib/recordBrief';
import { useUnsavedChanges } from '../../lib/useUnsavedChanges';
import RecordBrief from '../RecordBrief';

export interface IncidentReviewRecord {
  status?: string;
  impact_summary?: string;
  root_cause?: string;
  detection_summary?: string;
  mitigation_summary?: string;
  corrective_actions?: string;
  follow_up_owner_user_id?: number | null;
  review_notes?: string;
  updated_by_username?: string;
  updated_at?: string;
}

export interface ImprovementAction {
  id: number;
  title: string;
  owner_username?: string;
  due_at?: string | null;
  status: string;
  evidence_ref?: string;
}

export type ReviewOwner = { id: number; username: string };
type ReviewForm = {
  status: string;
  impact_summary: string;
  root_cause: string;
  detection_summary: string;
  mitigation_summary: string;
  corrective_actions: string;
  follow_up_owner_user_id: string;
  review_notes: string;
};
export type ReviewSave = { error: string; latest?: IncidentReviewRecord | null };

const TEXT_FIELDS: { key: Exclude<keyof ReviewForm, 'status' | 'follow_up_owner_user_id'>; label: string }[] = [
  { key: 'impact_summary', label: 'Impact' },
  { key: 'root_cause', label: 'Why it happened' },
  { key: 'detection_summary', label: 'How it was detected' },
  { key: 'mitigation_summary', label: 'What we did' },
  { key: 'corrective_actions', label: 'Follow-up actions' },
  { key: 'review_notes', label: 'Handover summary' },
];

function formFrom(review: IncidentReviewRecord | null): ReviewForm {
  return {
    status: review?.status || 'draft',
    impact_summary: review?.impact_summary || '',
    root_cause: review?.root_cause || '',
    detection_summary: review?.detection_summary || '',
    mitigation_summary: review?.mitigation_summary || '',
    corrective_actions: review?.corrective_actions || '',
    follow_up_owner_user_id: review?.follow_up_owner_user_id ? String(review.follow_up_owner_user_id) : '',
    review_notes: review?.review_notes || '',
  };
}

/** What was learned, and the work that follows from it. */
export default function IncidentReview({
  incidentId,
  changed,
  open,
  onToggle,
  finished,
  review,
  draftNote,
  actions,
  owners,
  canReview,
  canUpdate,
  onSave,
  onGenerate,
  onAction,
  onArticle,
}: {
  incidentId: number;
  changed: string;
  open: boolean;
  onToggle: (open: boolean) => void;
  finished: boolean;
  review: IncidentReviewRecord | null;
  draftNote: string;
  actions: ImprovementAction[];
  owners: ReviewOwner[];
  canReview: boolean;
  canUpdate: boolean;
  onSave: (form: Record<string, unknown>) => Promise<ReviewSave>;
  onGenerate: () => Promise<string>;
  onAction: (method: 'POST' | 'PATCH', id: number, body: Record<string, unknown>) => Promise<string>;
  onArticle: () => Promise<string>;
}) {
  const [saved, setSaved] = useState<IncidentReviewRecord | null>(review);
  const [form, setForm] = useState<ReviewForm>(() => formFrom(review));
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [latest, setLatest] = useState<IncidentReviewRecord | null>(null);
  const [title, setTitle] = useState('');
  const [owner, setOwner] = useState('');
  const [due, setDue] = useState('');
  const [evidence, setEvidence] = useState<Record<number, string>>({});
  const [actionError, setActionError] = useState('');
  const [draftUsed, setDraftUsed] = useState('');

  const dirty = useMemo(() => JSON.stringify(form) !== JSON.stringify(formFrom(saved)), [form, saved]);
  useUnsavedChanges(dirty);

  const accept = (next: IncidentReviewRecord | null) => {
    setSaved(next);
    setForm(formFrom(next));
    setLatest(null);
    setError('');
  };
  // A newer saved review is shown at once, unless that would throw away what is being typed.
  useEffect(() => {
    if (!dirty && review?.updated_at !== saved?.updated_at) accept(review);
  }, [dirty, review, saved?.updated_at]);

  const save = async (over: IncidentReviewRecord | null) => {
    setBusy('save');
    setError('');
    const result = await onSave({
      ...form,
      follow_up_owner_user_id: form.follow_up_owner_user_id ? Number(form.follow_up_owner_user_id) : null,
      expected_updated_at: over?.updated_at || '',
    });
    setBusy('');
    if (!result.error) {
      accept(result.latest || null);
      return;
    }
    setError(result.error);
    setLatest(result.latest || null);
  };

  const takeDraft = (sections: BriefSection[]) => {
    const next = draftIntoReview(form, sections);
    setForm(next.form);
    setDraftUsed(next.filled ? 'The draft is in the empty fields below. Correct it, then save.' : 'Every field already has text, so nothing was changed.');
  };

  const article = async () => {
    setBusy('article');
    setError(await onArticle());
    setBusy('');
  };

  const generate = async () => {
    setBusy('generate');
    setError(await onGenerate());
    setBusy('');
  };

  const act = async (key: string, method: 'POST' | 'PATCH', id: number, body: Record<string, unknown>) => {
    setBusy(key);
    const problem = await onAction(method, id, body);
    setBusy('');
    setActionError(problem);
    return !problem;
  };

  return (
    <details id="review" tabIndex={-1} className="portal-surface incident-section incident-review" open={open} onToggle={(event) => onToggle(event.currentTarget.open)}>
      <summary>
        <h2 className="portal-surface__title">{finished ? 'Post-incident review' : 'Review and handover'}</h2>
        <span>{saved ? (saved.status === 'completed' ? 'Completed' : saved.status === 'review' ? 'In review' : 'Draft') : 'Not started'}</span>
      </summary>
      {draftNote ? <p className="portal-surface__subtitle">{draftNote}</p> : null}
      {error ? (
        <div className="alert alert-error" role="alert">
          {error}
          {latest ? (
            <div className="incident-field__actions">
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => accept(latest)}>
                Discard mine and show theirs
              </button>
              <button type="button" className="btn btn-secondary btn-sm" disabled={Boolean(busy)} onClick={() => void save(latest)}>
                Replace theirs with mine
              </button>
            </div>
          ) : null}
        </div>
      ) : null}
      {open ? (
        <RecordBrief
          kind="review"
          id={incidentId}
          title="Draft from the records"
          home="details"
          changed={changed}
          live={false}
          onCopy={canReview ? takeDraft : undefined}
          copyLabel="Use in the empty fields"
          after={(section, statement) => {
            if (section !== 'actions' || !canUpdate) return null;
            const added = actions.some((item) => item.title === statement.text.slice(0, 180));
            return (
              <button type="button" className="record-brief__rule-out" disabled={added || Boolean(busy)} aria-label={`Add as an improvement action: ${statement.text}`} onClick={() => void act('suggested', 'POST', 0, { title: statement.text.slice(0, 180), owner_user_id: null, due_at: '' })}>
                {added ? 'Added' : 'Add as action'}
              </button>
            );
          }}
        />
      ) : null}
      <p role="status">{draftUsed}</p>
      {canReview ? (
        <form
          className="incident-review__form"
          onSubmit={(event) => {
            event.preventDefault();
            void save(saved);
          }}
        >
          <div className="incident-review__pair">
            <label className="label">
              Status
              <select className="input" value={form.status} onChange={(event) => setForm({ ...form, status: event.target.value })}>
                <option value="draft">Draft</option>
                <option value="review">Review</option>
                <option value="completed">Completed</option>
              </select>
            </label>
            <label className="label">
              Follow-up owner
              <select className="input" value={form.follow_up_owner_user_id} onChange={(event) => setForm({ ...form, follow_up_owner_user_id: event.target.value })}>
                <option value="">Unassigned</option>
                {form.follow_up_owner_user_id && !owners.some((person) => String(person.id) === form.follow_up_owner_user_id) ? (
                  <option value={form.follow_up_owner_user_id}>Current owner</option>
                ) : null}
                {owners.map((person) => (
                  <option key={person.id} value={person.id}>
                    {personLabel(person.username, 'Name unavailable')}
                  </option>
                ))}
              </select>
            </label>
          </div>
          {TEXT_FIELDS.map((item) => (
            <label key={item.key} className="label">
              {item.label}
              <textarea className="input" rows={3} value={form[item.key]} onChange={(event) => setForm({ ...form, [item.key]: event.target.value })} />
            </label>
          ))}
          <div className="incident-field__actions">
            <button type="submit" className="btn btn-primary" disabled={Boolean(busy) || !dirty}>
              {busy === 'save' ? 'Saving…' : 'Save review'}
            </button>
            <button type="button" className="btn btn-secondary" disabled={Boolean(busy) || dirty} title={dirty ? 'Save your changes first.' : undefined} onClick={() => void generate()}>
              {busy === 'generate' ? 'Filling in…' : 'Fill blanks from the timeline'}
            </button>
            {finished ? (
              <button type="button" className="btn btn-secondary" disabled={Boolean(busy) || dirty} title={dirty ? 'Save your changes first.' : undefined} onClick={() => void article()}>
                {busy === 'article' ? 'Opening…' : 'Write a knowledge article'}
              </button>
            ) : null}
          </div>
        </form>
      ) : (
        <dl className="incident-facts">
          {TEXT_FIELDS.filter((item) => form[item.key]).map((item) => (
            <div key={item.key} className="incident-field">
              <dt>{item.label}</dt>
              <dd className="incident-text">{form[item.key]}</dd>
            </div>
          ))}
          {saved ? null : <p className="incident-muted">No review yet. A manager can write one.</p>}
        </dl>
      )}
      {saved?.updated_at ? (
        <p className="incident-muted">
          Last saved {formatOperationalTime(saved.updated_at)} by {personLabel(saved.updated_by_username, 'a reviewer')}
        </p>
      ) : null}

      <h3 className="incident-review__subtitle">Improvement actions</h3>
      <p className="incident-muted">Implemented means the change was made. Verified means there is evidence that it worked.</p>
      {actionError ? (
        <p className="incident-field__error" role="alert">
          {actionError}
        </p>
      ) : null}
      {actions.length ? (
        <ul className="incident-list">
          {actions.map((item) => (
            <li key={item.id}>
              <strong>{item.title}</strong>
              <p className="incident-muted">
                {item.status === 'verified' ? 'Verified effective' : item.status === 'implemented' ? 'Implemented' : 'Open'} · {personLabel(item.owner_username, 'Unassigned')} · Due{' '}
                {item.due_at ? formatOperationalTime(item.due_at) : 'not set'}
                {item.evidence_ref ? ` · Evidence: ${item.evidence_ref}` : ''}
              </p>
              {canUpdate && item.status === 'open' ? (
                <button type="button" className="btn btn-secondary btn-sm" disabled={Boolean(busy)} onClick={() => void act(`action-${item.id}`, 'PATCH', item.id, { status: 'implemented' })}>
                  Mark implemented
                </button>
              ) : null}
              {canUpdate && item.status === 'implemented' ? (
                <div className="incident-review__verify">
                  <input
                    className="input"
                    aria-label={`Evidence for ${item.title}`}
                    placeholder="Change, SLO, or watch evidence"
                    value={evidence[item.id] ?? item.evidence_ref ?? ''}
                    onChange={(event) => setEvidence({ ...evidence, [item.id]: event.target.value })}
                  />
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    disabled={Boolean(busy)}
                    onClick={() => void act(`action-${item.id}`, 'PATCH', item.id, { status: 'verified', evidence_ref: evidence[item.id] ?? item.evidence_ref ?? '' })}
                  >
                    Verify effective
                  </button>
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      ) : (
        <p className="incident-muted">No improvement actions yet.</p>
      )}
      {canUpdate ? (
        <form
          className="incident-review__new"
          onSubmit={async (event) => {
            event.preventDefault();
            if (!title.trim() || busy) return;
            if (await act('new', 'POST', 0, { title: title.trim(), owner_user_id: owner ? Number(owner) : null, due_at: due })) {
              setTitle('');
              setDue('');
            }
          }}
        >
          <label className="label">
            New action
            <input className="input" value={title} maxLength={180} onChange={(event) => setTitle(event.target.value)} placeholder="What should change" />
          </label>
          <label className="label">
            Owner
            <select className="input" value={owner} onChange={(event) => setOwner(event.target.value)}>
              <option value="">Unassigned</option>
              {owners.map((person) => (
                <option key={person.id} value={person.id}>
                  {personLabel(person.username, 'Name unavailable')}
                </option>
              ))}
            </select>
          </label>
          <label className="label">
            Due date
            <input className="input" type="date" value={due} onChange={(event) => setDue(event.target.value)} />
          </label>
          <button type="submit" className="btn btn-secondary" disabled={Boolean(busy) || !title.trim()}>
            {busy === 'new' ? 'Adding…' : 'Add action'}
          </button>
        </form>
      ) : null}
    </details>
  );
}
