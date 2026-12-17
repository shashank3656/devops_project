import type { ReactNode } from 'react';

export type StatusBadgeKind = 'status' | 'severity' | 'environment' | 'risk' | 'priority';

export type StatusBadgeTone = 'ok' | 'info' | 'low' | 'medium' | 'high' | 'danger' | 'neutral' | 'prod';

const SEV_TONES: Record<string, StatusBadgeTone> = {
  sev1: 'danger',
  sev2: 'high',
  sev3: 'medium',
  sev4: 'low',
  sev5: 'info',
  critical: 'danger',
  high: 'high',
  medium: 'medium',
  low: 'low',
  p1: 'danger',
  p2: 'high',
  p3: 'medium',
  p4: 'low',
};

const STATUS_TONES: Record<string, StatusBadgeTone> = {
  new: 'info',
  open: 'info',
  acknowledged: 'medium',
  investigating: 'medium',
  in_progress: 'medium',
  inprogress: 'medium',
  on_hold: 'medium',
  onhold: 'medium',
  monitoring: 'info',
  resolved: 'ok',
  closed: 'ok',
  cancelled: 'neutral',
  canceled: 'neutral',
  failed: 'danger',
  authorized: 'ok',
  approved: 'ok',
  scheduled: 'info',
  implementing: 'medium',
  implemented: 'info',
  pending: 'medium',
  rejected: 'danger',
};

const RISK_TONES: Record<string, StatusBadgeTone> = {
  low: 'low',
  medium: 'medium',
  high: 'high',
  critical: 'danger',
};

const ICONS: Record<StatusBadgeTone, string> = {
  ok: '✓',
  info: 'i',
  low: '·',
  medium: '!',
  high: '!!',
  danger: '!!',
  neutral: '–',
  prod: '●',
};

function normalize(value: string): string {
  return value.trim().toLowerCase().replace(/\s+/g, '');
}

export function toneForBadge(kind: StatusBadgeKind, value: string): StatusBadgeTone {
  const key = normalize(value);
  if (kind === 'environment') {
    if (/^prod/.test(key) || key === 'production') return 'prod';
    if (/^uat|^stage|^staging/.test(key)) return 'medium';
    if (/^dev|^local|^test/.test(key)) return 'neutral';
    return 'info';
  }
  if (kind === 'severity' || kind === 'priority') return SEV_TONES[key] || 'info';
  if (kind === 'risk') return RISK_TONES[key] || 'info';
  return STATUS_TONES[key] || 'info';
}

export default function StatusBadge({
  kind = 'status',
  value,
  label,
  tone,
  icon,
}: {
  kind?: StatusBadgeKind;
  value: string;
  label?: string;
  tone?: StatusBadgeTone;
  icon?: ReactNode;
}) {
  const resolvedTone = tone || toneForBadge(kind, value);
  const text = label || value;
  const mark = icon ?? ICONS[resolvedTone];
  return (
    <span className={`ig-status-badge ig-status-badge--${resolvedTone}`} title={text}>
      <span className="ig-status-badge__icon" aria-hidden>
        {mark}
      </span>
      <span className="ig-status-badge__text">{text}</span>
    </span>
  );
}
