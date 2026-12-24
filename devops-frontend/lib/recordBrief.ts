import type { AssistantCitation, AssistantStatement } from '@infragate/ui';

export interface BriefSection {
  key: string;
  title: string;
  statements: AssistantStatement[];
}

export interface RecordBriefData {
  answerId: number;
  notice: string;
  sections: BriefSection[];
  question: AssistantStatement | null;
  record: AssistantCitation | null;
  updatedAt: string;
  version: string;
  planHash: string;
}

const text = (value: unknown) => (typeof value === 'string' ? value : '');
const isObject = (value: unknown): value is Record<string, unknown> => Boolean(value) && typeof value === 'object';

/** A statement without a link to its record is never shown. */
function readStatement(raw: unknown): AssistantStatement | null {
  if (!isObject(raw) || !text(raw.text) || !Array.isArray(raw.citations) || raw.citations.length === 0) return null;
  return raw as unknown as AssistantStatement;
}

export function readBrief(raw: unknown): RecordBriefData | null {
  if (!isObject(raw) || !Array.isArray(raw.sections)) return null;
  const sections = raw.sections.filter(isObject).map((section) => ({
    key: text(section.key),
    title: text(section.title),
    statements: (Array.isArray(section.statements) ? section.statements : []).map(readStatement).filter((item): item is AssistantStatement => item !== null),
  }));
  return {
    answerId: typeof raw.answer_id === 'number' ? raw.answer_id : 0,
    notice: text(raw.notice),
    sections,
    question: readStatement(raw.question),
    record: isObject(raw.record) ? (raw.record as unknown as AssistantCitation) : null,
    updatedAt: text(raw.updated_at),
    version: text(raw.version),
    planHash: text(raw.plan_hash),
  };
}

/** What an empty part says, so nothing looks forgotten. */
export function emptyPart(key: string): string {
  const empty: Record<string, string> = {
    helped: 'Nothing that helped is written down.',
    slowed: 'Nothing in the records shows a delay.',
    actions: 'Nothing is suggested.',
    open: 'No open work is listed.',
    changed: 'Nothing has changed since the facts were collected.',
    risks: 'Nothing planned is listed.',
  };
  if (empty[key]) return empty[key];
  return key === 'suspected' ? 'No change is suspected yet.' : key === 'unknown' ? 'Nothing is listed as missing.' : 'Nothing has been recorded yet.';
}

/** Plain text for the status update, for a person to edit and save. */
export function briefAsUpdate(sections: BriefSection[]): string {
  return sections
    .filter((section) => section.statements.length > 0)
    .map((section) => `${section.title}:\n${section.statements.map((statement) => `- ${statement.text}`).join('\n')}`)
    .join('\n\n');
}

/** Adds the summary below anything already typed. */
export function addToDraft(typed: string, summary: string): string {
  return typed.trim() ? `${typed.trimEnd()}\n\n${summary}` : summary;
}

type ReviewText = { impact_summary: string; root_cause: string; detection_summary: string; mitigation_summary: string; corrective_actions: string };

/** Which part of the review each part of the draft belongs in. */
const REVIEW_FIELDS: { field: keyof ReviewText; parts: string[] }[] = [
  { field: 'impact_summary', parts: ['impact'] },
  { field: 'root_cause', parts: ['suspected'] },
  { field: 'detection_summary', parts: ['timeline'] },
  { field: 'mitigation_summary', parts: ['helped', 'slowed'] },
  { field: 'corrective_actions', parts: ['actions'] },
];

/** Puts the draft into the review form. Anything already written stays, and the draft goes only into empty fields. */
export function draftIntoReview<T extends ReviewText>(form: T, sections: BriefSection[]): { form: T; filled: number } {
  const next = { ...form };
  let filled = 0;
  for (const { field, parts } of REVIEW_FIELDS) {
    if (form[field].trim()) continue;
    const text = parts
      .map((key) => sections.find((section) => section.key === key))
      .filter((section): section is BriefSection => Boolean(section?.statements.length))
      .map((section) => (parts.length > 1 ? `${section.title}:\n` : '') + section.statements.map((statement) => statement.text).join('\n'))
      .join('\n\n');
    if (!text) continue;
    next[field] = text as T[typeof field];
    filled += 1;
  }
  return { form: next, filled };
}
