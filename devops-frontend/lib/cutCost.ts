import type { StatusLevel } from '@infragate/ui';

export interface Saving {
  id: number; account: string; kind: string; resource: string; name: string; region: string; environment: string; owner: string; title: string; why: string; steps: string; undo: string; risk: string; code: string;
  monthly: number | null; currency: string; counted: string; state: string; note: string; planned_by: string; approved_by: string; changed_at: string | null; proven_monthly: number | null; proof: string; found_at: string; can_approve: boolean;
}

export interface CutAccount { id: number; name: string; number: string; provider: string; daily: boolean; weekly_message: boolean; can_read: boolean; state: string; problem: string; missed: string[] | null; read_at: string | null }
export interface CutBill {
  known: boolean; currency: string; from: string; to: string; total: number; forecast: number | null;
  services: { name: string; amount: number }[]; days: { name: string; amount: number }[]; rises: { service: string; day: string; amount: number; usual: number }[];
}
export interface CutCost { accounts: CutAccount[]; bill: CutBill; savings: Saving[]; possible_monthly: number; proven_monthly: number; can_operate: boolean; other_currencies?: string[] }

/** An amount that is not known is said in words. It is never shown as zero. */
export function amountText(value: number | null | undefined, currency: string): string {
  if (value === null || value === undefined) return 'Unknown';
  return new Intl.NumberFormat('en-US', { style: 'currency', currency: currency || 'USD', maximumFractionDigits: value >= 100 ? 0 : 2 }).format(value);
}

const STATES: Record<string, { level: StatusLevel; text: string }> = {
  found: { level: 'info', text: 'New' },
  planned: { level: 'warning', text: 'Waits for approval' },
  approved: { level: 'info', text: 'Approved, change it now' },
  changed: { level: 'info', text: 'Changed, waits for the bill' },
  proven: { level: 'healthy', text: 'Proven on the bill' },
  'not proven': { level: 'warning', text: 'Not seen on the bill' },
  dismissed: { level: 'unknown', text: 'Not wanted' },
};
export const savingState = (state: string) => STATES[state] || { level: 'unknown' as StatusLevel, text: 'Unknown' };
export const riskLevel = (risk: string): StatusLevel => (risk === 'high' ? 'critical' : risk === 'medium' ? 'warning' : 'healthy');

export type SavingAction = 'plan' | 'approve' | 'changed' | 'undo' | 'dismiss' | 'reopen';

/** The one next step of a saving, and why it is not possible when it isn't. */
export function nextStep(saving: Pick<Saving, 'state' | 'can_approve'>): { action: SavingAction; label: string; blocked?: string } | null {
  switch (saving.state) {
    case 'found':
    case 'not proven':
      return { action: 'plan', label: 'Ask for approval' };
    case 'planned':
      return { action: 'approve', label: 'Approve', blocked: saving.can_approve ? undefined : 'Another person must approve this change.' };
    case 'approved':
      return { action: 'changed', label: 'I made the change' };
    default:
      return null;
  }
}

export const isReading = (account: Pick<CutAccount, 'state'>) => account.state === 'queued' || account.state === 'running';
export const isOpenSaving = (saving: Pick<Saving, 'state'>) => saving.state !== 'dismissed' && saving.state !== 'proven';
