import type { SupportArticle } from './supportTypes';

export type AssistantRecordKind = 'incident' | 'change' | 'request';

/** The record open on the page. The server checks again that this person may read it. */
export interface AssistantRecord {
  kind: AssistantRecordKind;
  id: number;
}

export interface AssistantCitation {
  kind: string;
  id: number;
  number: string;
  title?: string;
  href?: string;
}

export interface AssistantStatement {
  text: string;
  citations: AssistantCitation[];
}

export interface AssistantReply {
  answerId: number;
  mode: 'answer' | 'evidence' | 'refused' | 'none';
  notice: string;
  statements: AssistantStatement[];
  unknowns: string[];
  links: { label: string; href: string }[];
  record: AssistantCitation | null;
}

export interface ChatMessage {
  id: number;
  question?: string;
  reply?: AssistantReply;
  guide?: SupportArticle;
  /** Set when no answer came back, so the question can be asked again. */
  failed?: { question: string; reason: string };
}

const REMEMBERED_KINDS = ['incident', 'change', 'request', 'runbook'];
const list = <T,>(value: unknown): T[] => (Array.isArray(value) ? (value as T[]) : []);

export function readReply(raw: unknown): AssistantReply {
  const item = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {};
  const mode = ['answer', 'evidence', 'refused'].includes(String(item.mode)) ? (item.mode as AssistantReply['mode']) : 'none';
  return {
    answerId: typeof item.answer_id === 'number' ? item.answer_id : 0,
    mode,
    notice: typeof item.notice === 'string' ? item.notice : '',
    // A statement without a link to its record is never shown.
    statements: list<AssistantStatement>(item.statements).filter((statement) => statement?.text && list(statement.citations).length > 0),
    unknowns: list<string>(item.unknowns).filter((text) => typeof text === 'string' && text),
    links: list<AssistantReply['links'][number]>(item.links).filter((link) => link?.href?.startsWith('/')),
    record: (item.record as AssistantCitation) || null,
  };
}

/** Earlier questions and the records they cited. The answers themselves are not sent back. */
export function chatHistory(messages: ChatMessage[]): { question: string; records: { kind: string; id: number }[] }[] {
  const turns: { question: string; records: { kind: string; id: number }[] }[] = [];
  for (const message of messages) {
    if (message.question) turns.push({ question: message.question, records: [] });
    const turn = turns[turns.length - 1];
    if (!turn || !message.reply) continue;
    for (const { citations } of message.reply.statements) {
      for (const { kind, id } of citations) {
        if (REMEMBERED_KINDS.includes(kind) && id > 0 && !turn.records.some((record) => record.kind === kind && record.id === id)) turn.records.push({ kind, id });
      }
    }
  }
  return turns.slice(-6);
}

/** The help guide that shares the most keywords with the question, if any is a close match. */
export function findGuide(question: string, articles: SupportArticle[]): SupportArticle | null {
  const asked = question.toLowerCase();
  let best: SupportArticle | null = null;
  let bestScore = 0;
  for (const article of articles) {
    const score = article.keywords.filter((keyword) => asked.includes(keyword.toLowerCase())).length + (asked.includes(article.title.toLowerCase()) ? 2 : 0);
    if (score > bestScore) {
      best = article;
      bestScore = score;
    }
  }
  return bestScore >= 2 ? best : null;
}

/** "How do gates work?" is about the portal, not about a record. */
export function asksHowThePortalWorks(question: string): boolean {
  return /^\s*(how (do|does|should|can)|where (do|should|can)|what (do|does)\b.*\bmean)\b/i.test(question);
}
