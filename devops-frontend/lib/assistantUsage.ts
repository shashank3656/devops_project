export interface AssistantWeek {
  week: string;
  feature: string;
  questions: number;
  written: number;
  people: number;
  useful: number;
  not_right: number;
  average_ms: number;
}

const FEATURES: Record<string, string> = { incident: 'Incidents', change: 'Changes', approval: 'Approvals', cost: 'Cost analysis', approval_brief: 'Review briefs', incident_summary: 'Incident summaries', review_draft: 'Incident review drafts', handover_draft: 'Handover drafts', away_summary: 'Since you were last here', alert_suggestion: 'Alert suggestions', request_describe: 'Describing a request', general: 'Everywhere else' };

export const featureName = (feature: string) => FEATURES[feature] || feature;

/** Share of rated answers that people called useful. No ratings is unknown, not zero. */
export function usefulShare({ useful, not_right: notRight }: Pick<AssistantWeek, 'useful' | 'not_right'>): string {
  const rated = useful + notRight;
  return rated === 0 ? 'Not rated yet' : `${Math.round((useful / rated) * 100)}% of ${rated}`;
}

export function answerTime(milliseconds: number): string {
  return milliseconds > 0 ? `${(milliseconds / 1000).toFixed(1)} s` : 'Unknown';
}
