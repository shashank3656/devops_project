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
    <span className={`ig-status-badge ig-status-badge--${resolvedTone}${/^(unknown|none|—)?$/i.test(value.trim()) ? ' ig-status-badge--unknown' : ''}`} data-kind={kind} title={text}>
      <span className="ig-status-badge__icon" aria-hidden>
        {mark}
      </span>
      <span className="ig-status-badge__text">{text}</span>
    </span>
  );
}

export type StatusLevel = 'critical' | 'warning' | 'healthy' | 'info' | 'unknown';

const LEVEL_WORDS: Record<StatusLevel, string> = { critical: 'Critical', warning: 'Warning', healthy: 'Healthy', info: 'Information', unknown: 'Unknown' };

/** The state of something in one shape and one word (SHA-90). The shape is different for each level, so it can be read without colour. */
export function Status({ level, children }: { level: StatusLevel; children?: ReactNode }) {
  return (
    <span className={`ig-status ig-status--${level}`}>
      <span className="ig-status__mark" aria-hidden />
      {children || LEVEL_WORDS[level]}
    </span>
  );
}

/** The level of a priority or severity. A value nobody set is Unknown, never healthy or critical. */
export function levelOf(kind: StatusBadgeKind, value: string | undefined): StatusLevel {
  const key = normalize(value || '');
  const known = kind === 'risk' ? RISK_TONES : kind === 'status' ? STATUS_TONES : SEV_TONES;
  const tone = known[key];
  if (!tone || tone === 'neutral') return 'unknown';
  // A low priority is only information: it does not say that the record is healthy.
  if (key === 'low' && (kind === 'severity' || kind === 'priority')) return 'info';
  if (tone === 'danger' || tone === 'high') return 'critical';
  if (tone === 'medium') return 'warning';
  return tone === 'info' ? 'info' : 'healthy';
}
