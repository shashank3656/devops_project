/** Editing one incident field at a time. Kept free of page code so it can be tested alone. */

export type IncidentFieldName =
  | 'summary'
  | 'notes'
  | 'severity'
  | 'status'
  | 'escalation_level'
  | 'team_id'
  | 'owner_user_id'
  | 'major'
  | 'status_note'
  | 'caller_user_id'
  | 'category'
  | 'subcategory'
  | 'parent_incident_id'
  | 'conference_url'
  | 'conference_notes';

export type FieldConflict = { field: string; label: string; current: string };
export type SaveResult = { ok: true } | { ok: false; error: string; conflict?: FieldConflict };

/** The body of a save: what the person saw, and what they want. */
export function fieldChange(field: IncidentFieldName, from: string, to: string) {
  return { changes: { [field]: { from, to } } };
}

export function readConflicts(value: unknown): FieldConflict[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((raw) => {
    const item = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {};
    if (typeof item.field !== 'string') return [];
    return [{ field: item.field, label: typeof item.label === 'string' ? item.label : item.field, current: typeof item.current === 'string' ? item.current : '' }];
  });
}

const SECTIONS: Record<string, string> = {
  'incident-journal': 'timeline',
  journal: 'timeline',
  notes: 'timeline',
  postmortem: 'review',
};

/** Where an old edit or workspace address now leads. */
export function incidentAddress(id: unknown, section: string, hash = ''): string {
  const raw = Array.isArray(id) ? id[0] : id;
  const text = String(raw ?? '').trim();
  if (!/^[1-9]\d*$/.test(text)) return '/incidents';
  const wanted = hash.replace(/^#/, '');
  return `/incidents/${text}#${SECTIONS[wanted] || wanted || section}`;
}

export type TimelineRow = { at: string; kind: string; title: string; detail: string; actor: string };

export function readTimeline(value: unknown): TimelineRow[] {
  if (!Array.isArray(value)) return [];
  const text = (raw: unknown) => (typeof raw === 'string' ? raw : '');
  return value
    .filter((raw): raw is Record<string, unknown> => Boolean(raw && typeof raw === 'object'))
    .map((item) => ({ at: text(item.at), kind: text(item.kind), title: text(item.title), detail: text(item.detail), actor: text(item.actor) }))
    .sort((a, b) => (Date.parse(a.at) || 0) - (Date.parse(b.at) || 0));
}

/** Who did it: a name without an address, or that nobody did. Unknown people are not guessed. */
export function timelineActor(row: TimelineRow): string {
  const name = row.actor.trim().split('@')[0];
  if (name) return name;
  return row.kind === 'alert' || row.kind === 'irm' ? 'Recorded automatically' : '';
}

const DRAFT_PREFIX = 'opstrellis-incident-draft';
type DraftStore = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

/** Unsent text stays in this browser tab until it is sent or the tab closes. */
export function readDraft(store: DraftStore, incidentId: number, name: string): string {
  try {
    return store.getItem(`${DRAFT_PREFIX}:${incidentId}:${name}`) || '';
  } catch {
    return '';
  }
}

export function writeDraft(store: DraftStore, incidentId: number, name: string, value: string): void {
  const key = `${DRAFT_PREFIX}:${incidentId}:${name}`;
  try {
    if (value) store.setItem(key, value);
    else store.removeItem(key);
  } catch {
    // Private windows can refuse storage. The text is still on the page.
  }
}
