export type SimilarIncident = {
  id: number;
  incident_number: string;
  summary: string;
  service: string;
  why: string;
  recovery_note: string;
  change_id: number;
  change_number: string;
  minutes_to_resolve: number | null;
  started_at: string;
};

export type KnownError = { id: number; problem_number: string; summary: string; workaround: string; why: string };

export type KnowledgeMatch = { id: number; article_number: string; title: string; why: string };

export type SimilarResult = { articles: KnowledgeMatch[]; similar: SimilarIncident[]; knownError: KnownError | null; canDismiss: boolean };

const text = (value: unknown): string => (typeof value === 'string' ? value : '');
const number = (value: unknown): number => (typeof value === 'number' ? value : 0);
const record = (value: unknown): Record<string, unknown> => (value && typeof value === 'object' ? (value as Record<string, unknown>) : {});

export function readSimilarResult(raw: unknown): SimilarResult {
  const body = record(raw);
  const known = record(body.known_error);
  return {
    articles: (Array.isArray(body.articles) ? body.articles : []).map(record).filter((row) => number(row.id) > 0).map((row) => ({
      id: number(row.id),
      article_number: text(row.article_number),
      title: text(row.title),
      why: text(row.why),
    })),
    similar: (Array.isArray(body.similar) ? body.similar : []).map(record).filter((row) => number(row.id) > 0).map((row) => ({
      id: number(row.id),
      incident_number: text(row.incident_number),
      summary: text(row.summary),
      service: text(row.service),
      why: text(row.why),
      recovery_note: text(row.recovery_note),
      change_id: number(row.change_id),
      change_number: text(row.change_number),
      minutes_to_resolve: typeof row.minutes_to_resolve === 'number' ? row.minutes_to_resolve : null,
      started_at: text(row.started_at),
    })),
    knownError: number(known.id) > 0
      ? { id: number(known.id), problem_number: text(known.problem_number), summary: text(known.summary), workaround: text(known.workaround), why: text(known.why) }
      : null,
    canDismiss: body.can_dismiss === true,
  };
}

export function resolveTimeLabel(minutes: number | null): string {
  if (minutes === null) return 'Unknown';
  if (minutes < 1) return 'Under 1 min';
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return minutes % 60 ? `${hours} hr ${minutes % 60} min` : `${hours} hr`;
  return `${Math.floor(hours / 24)} days`;
}
