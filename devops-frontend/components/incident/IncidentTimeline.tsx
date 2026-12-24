import { useState } from 'react';
import { ActivityTimeline } from '@infragate/ui';
import { timelineActor, type TimelineRow } from '../../lib/incidentEdit';
import { useIncidentDraft } from './useIncidentDraft';

/** What happened, in order, and the box to add to it. */
export default function IncidentTimeline({
  incidentId,
  rows,
  canUpdate,
  onPost,
}: {
  incidentId: number;
  rows: TimelineRow[];
  canUpdate: boolean;
  onPost: (kind: string, body: string) => Promise<string>;
}) {
  const [body, setBody] = useIncidentDraft(incidentId, 'note');
  const [kind, setKind] = useIncidentDraft(incidentId, 'note-kind');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const comment = kind === 'comment';

  const post = async () => {
    if (saving || !body.trim()) return;
    setSaving(true);
    setError('');
    const problem = await onPost(comment ? 'comment' : 'work_note', body.trim());
    setSaving(false);
    if (problem) {
      setError(problem);
      return;
    }
    setBody('');
  };

  return (
    <section id="timeline" tabIndex={-1} className="portal-surface incident-section" aria-labelledby="incident-timeline-title">
      <h2 id="incident-timeline-title" className="portal-surface__title">
        Timeline and notes
      </h2>
      <p className="portal-surface__subtitle">Alerts, releases, state changes and notes, oldest first.</p>
      <ActivityTimeline
        label="Incident timeline"
        empty="Nothing has been recorded yet."
        entries={rows.map((row, index) => ({
          id: `${row.at}-${row.kind}-${index}`,
          at: row.at,
          kind: row.kind,
          title: row.title || row.kind,
          detail: row.detail,
          actor: timelineActor(row),
        }))}
      />
      {canUpdate ? (
        <form
          className="incident-note"
          onSubmit={(event) => {
            event.preventDefault();
            void post();
          }}
        >
          <label className="label" htmlFor="incident-note-body">
            Add a note
          </label>
          <textarea
            id="incident-note-body"
            className="input"
            rows={3}
            value={body}
            disabled={saving}
            onChange={(event) => setBody(event.target.value)}
            aria-describedby="incident-note-hint"
            placeholder={comment ? 'Visible update for the caller' : 'What did you find or try?'}
          />
          <small id="incident-note-hint" className="incident-field__hint">
            {comment ? 'Customer comments are the visible update.' : 'Work notes stay internal.'} Unsent text stays in this tab if you refresh.
          </small>
          {error ? (
            <p className="incident-field__error" role="alert">
              {error}
            </p>
          ) : null}
          <div className="incident-note__actions">
            <label className="incident-note__kind">
              Note type
              <select className="input" value={comment ? 'comment' : 'work_note'} disabled={saving} onChange={(event) => setKind(event.target.value)}>
                <option value="work_note">Work note (internal)</option>
                <option value="comment">Customer comment</option>
              </select>
            </label>
            <button type="submit" className="btn btn-primary" disabled={saving || !body.trim()}>
              {saving ? 'Posting…' : 'Post note'}
            </button>
          </div>
        </form>
      ) : null}
    </section>
  );
}
