export type ApprovalRiskLevel = 'high' | 'medium' | 'unknown' | 'low';
type PlanNumbers = { has_plan: boolean; add: number; change: number; replace: number; destroy_only: number } | null | undefined;

/** What the plan does, in the order people read it. Without a plan every number is unknown, not zero. */
export function planCounts(plan: PlanNumbers): [string, number | null][] {
  const known = plan?.has_plan ? plan : null;
  return [
    ['Create', known ? Math.max(0, known.add - known.replace) : null],
    ['Update', known ? known.change : null],
    ['Replace', known ? known.replace : null],
    ['Delete', known ? known.destroy_only : null],
  ];
}

/** Risk reasons that no evidence panel already says. A panel that reads Unknown stands for what is missing. */
export function newReasons(evidence: ApprovalEvidenceData): string[] {
  const plain = (text: string) => text.toLowerCase().replace(/[.\s]+$/, '');
  const said = evidence.cards.map((card) => plain(card.summary));
  const missing = evidence.cards.some((card) => evidenceStateLabel(card.state) === 'Unknown') ? [] : evidence.risk.missing;
  return [...evidence.risk.reasons, ...missing].filter((reason) => !said.some((text) => text.includes(plain(reason))));
}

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
