export type ApprovalRiskLevel = 'high' | 'medium' | 'unknown' | 'low';
export type EvidenceState = 'problem' | 'review' | 'unknown' | 'clear';

export interface ApprovalRiskData {
  level: ApprovalRiskLevel;
  /** Rules that raised the level. */
  reasons: string[];
  /** Evidence that has not arrived. */
  missing: string[];
}

export interface EvidenceCardData {
  key: string;
  title: string;
  state: EvidenceState;
  summary: string;
  details: string[];
}

export interface ApprovalEvidenceData {
  risk: ApprovalRiskData;
  cards: EvidenceCardData[];
}

const RISK_LABELS: Record<string, string> = { high: 'High risk', medium: 'Medium risk', low: 'Low risk' };

/** Any level the page does not recognise reads as unknown, never as low. */
export function riskLabel(level: string | undefined): string {
  return RISK_LABELS[level || ''] || 'Risk unknown';
}

export function riskTone(level: string | undefined): string {
  if (level === 'high') return 'danger';
  if (level === 'medium') return 'medium';
  return level === 'low' ? 'low' : 'neutral';
}

const STATE_LABELS: Record<string, string> = { problem: 'Problem', review: 'Check', clear: 'Clear' };

export function evidenceStateLabel(state: string | undefined): string {
  return STATE_LABELS[state || ''] || 'Unknown';
}

export function evidenceStateTone(state: string | undefined): string {
  if (state === 'problem') return 'danger';
  if (state === 'review') return 'medium';
  return state === 'clear' ? 'low' : 'neutral';
}
