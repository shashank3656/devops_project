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
