import type { ReactNode } from 'react';
import { formatOperationalTime } from './time';

export type ReleaseEvidenceSnapshot = {
  sha?: string;
  captured_at?: string;
  decision?: string;
  approvals?: string;
  checks?: string;
  security?: string;
  window?: string;
  rollback?: string;
  invalidated?: boolean;
  invalidated_reason?: string;
};

export interface ChangeDetailModel {
  id: number;
  change_number: string;
  project_id?: number;
  project_name?: string;
  project_code?: string;
  service: string;
  environment: string;
  repo: string;
  pr_number: number;
  pr_url?: string;
  sha: string;
  previous_sha?: string;
  title: string;
  author?: string;
  summary?: string;
  files?: string[];
  pipeline_url?: string;
  change_type: string;
  status: string;
  watch_minutes: number;
  watch_until?: string;
  watch_remaining_minutes?: number;
  linked_incidents: number;
  baseline?: { p95_ms?: number; error_ratio?: number; saturation?: number };
  latest_metrics?: { p95_ms?: number; error_ratio?: number; saturation?: number };
  rollback_hint?: string;
  cab_status?: string;
  cab_approved_by_username?: string;
  linked_incident_number?: string;
  assignee_username?: string;
  priority?: string;
  risk_level?: string;
  impact?: string;
  backout_plan?: string;
  sbom_url?: string;
  attestation_url?: string;
  image_digest?: string;
  provenance_signed?: boolean;
  rollout_stage?: string;
  rollout_percent?: number;
  rollout_halted?: boolean;
  rollout_note?: string;
  cost_delta_usd?: number;
  cost_monthly_after?: number;
  cost_currency?: string;
  policy_status?: string;
  policy_reasons?: string[];
  cab_window_start?: string;
  cab_window_end?: string;
  created_at: string;
  release_evidence?: ReleaseEvidenceSnapshot | null;
}

function normalizeStatus(raw: string): string {
  const s = (raw || '').toLowerCase().replace(/\s+/g, '_');
  if (s === 'authorized' || s === 'approved') return 'scheduled';
  if (s === 'implemented') return 'monitoring';
  return s;
}

function formatWhen(value?: string): string {
  return formatOperationalTime(value);
}

function DetailField({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div>
      <span>{label}</span>
      <strong>{value || '—'}</strong>
    </div>
  );
}

export type ChangeDetailActions = {
  canApprove?: boolean;
  canSchedule?: boolean;
  canImplement?: boolean;
  canResolve?: boolean;
  canClose?: boolean;
  canFail?: boolean;
  canCancel?: boolean;
  canReopen?: boolean;
  canRollout?: boolean;
  onApprove?: () => void;
  onSchedule?: () => void;
  onImplement?: () => void;
  onResolve?: () => void;
  onClose?: () => void;
  onFail?: () => void;
  onCancel?: () => void;
  onReopen?: () => void;
  onRollout?: (stage: string) => void;
  acting?: string;
};

export function changeScopeIncomplete(item: ChangeDetailModel): boolean {
  const env = (item.environment || '').trim().toLowerCase();
  const envMissing = !env || env === 'unspecified' || env === 'unknown' || env === '—' || env === '-';
  const projectMissing = !(item.project_name || '').trim() && !(item.project_code || '').trim() && !(item.project_id && item.project_id > 0);
  return envMissing || projectMissing;
}

export default function ChangeDetailPanel({
  item,
  actions,
  children,
}: {
  item: ChangeDetailModel;
  /** The next step is a button in the page header. These are the others. */
  actions?: ChangeDetailActions;
  /** Shown between the facts and the other actions. */
  children?: ReactNode;
}) {
  const status = (item.status || '').toLowerCase();
  const finished = status === 'resolved' || status === 'closed' || status === 'failed' || status === 'cancelled';
  const acting = actions?.acting || '';
  const hasOtherActions = Boolean(actions && !finished && (actions.canClose || actions.canFail || actions.canCancel || actions.canRollout));

  const scopeIncomplete = changeScopeIncomplete(item);

  return (
    <div className="chg-detail">
      <section className="work-board">
        {scopeIncomplete ? (
          <div className="alert alert-warning" role="status">
            Scope incomplete. The recorded project, environment, or both are missing. The title and description are not treated as the scope. Schedule and implement stay unavailable until both are recorded.
          </div>
        ) : null}
        {item.summary?.trim() ? <p className="chg-detail__prose" style={{ marginTop: 0 }}>{item.summary}</p> : null}
        <div className="request-facts">
          <DetailField label="Service" value={item.service || '—'} />
          <DetailField label="Environment" value={scopeIncomplete && (!(item.environment || '').trim() || item.environment === 'unspecified' || item.environment === 'unknown') ? 'Scope incomplete' : item.environment || '—'} />
          <DetailField label="Type" value={item.change_type || '—'} />
          <DetailField label="Priority" value={item.priority || 'medium'} />
          <DetailField label="Risk" value={item.risk_level || 'medium'} />
          <DetailField label="Assigned to" value={item.assignee_username || '—'} />
          <DetailField label="Author" value={item.author || '—'} />
          <DetailField label="Approval" value={item.cab_status === 'approved' && item.cab_approved_by_username ? `approved by ${item.cab_approved_by_username}` : item.cab_status || 'not required'} />
          <DetailField
            label="Project"
            value={item.project_name ? `${item.project_name}${item.project_code ? ` (${item.project_code})` : ''}` : scopeIncomplete ? 'Scope incomplete' : '—'}
          />
          <DetailField label="Planned window" value={item.cab_window_end ? `${formatWhen(item.cab_window_start)} to ${formatWhen(item.cab_window_end)}` : formatWhen(item.cab_window_start)} />
          <DetailField label="Repository" value={item.repo || '—'} />
          <DetailField label="Commit" value={item.sha ? item.sha.slice(0, 12) : '—'} />
          <DetailField label="Pull request" value={item.pr_url ? <a href={item.pr_url} target="_blank" rel="noreferrer">{item.pr_number ? `#${item.pr_number}` : 'Open'}</a> : item.pr_number ? `#${item.pr_number}` : 'None'} />
          {item.pipeline_url ? <DetailField label="Pipeline" value={<a href={item.pipeline_url} target="_blank" rel="noreferrer">Open</a>} /> : null}
          <DetailField
            label="Watch window"
            value={`${item.watch_minutes} min${item.watch_until ? ` · until ${formatWhen(item.watch_until)}` : ''}`}
          />
          <DetailField label="Linked incidents" value={String(item.linked_incidents || 0)} />
          <DetailField label="Created" value={formatWhen(item.created_at)} />
        </div>
        {item.impact ? <p className="chg-detail__prose"><strong>Impact. </strong>{item.impact}</p> : null}
        {item.backout_plan ? <p className="chg-detail__prose"><strong>Backout. </strong>{item.backout_plan}</p> : null}
      </section>

      {children}

      {hasOtherActions ? (
        <section className="work-board chg-detail__actions">
          <h2 className="chg-detail__section-title">Other actions</h2>
          <p className="chg-detail__hint">These record the result. They do not deploy anything.</p>
          <div className="chg-detail__action-row">
            {actions?.canClose && !finished ? (
              <button type="button" className="btn btn-secondary" disabled={!!acting} onClick={actions.onClose}>
                {acting === 'close' ? 'Closing…' : 'Close'}
              </button>
            ) : null}
            {actions?.canCancel && !finished ? (
              <button type="button" className="btn btn-secondary" disabled={!!acting} onClick={actions.onCancel}>
                {acting === 'cancel' ? 'Cancelling…' : 'Cancel'}
              </button>
            ) : null}
            {actions?.canFail && !finished ? (
              <button type="button" className="btn btn-secondary" disabled={!!acting} onClick={actions.onFail}>
                {acting === 'fail' ? 'Updating…' : 'Mark failed'}
              </button>
            ) : null}
          </div>
          {actions?.canRollout && !finished ? (
            <div className="chg-detail__action-row" role="group" aria-label="Rollout stage">
              <span className="chg-detail__hint">Rollout stage</span>
              {['canary', '10', '50', '100'].map((stage) => (
                <button
                  key={stage}
                  type="button"
                  className="btn btn-secondary"
                  disabled={!!acting}
                  onClick={() => actions.onRollout?.(stage)}
                >
                  {acting === `rollout-${stage}` ? 'Updating…' : stage === '100' ? '100%' : stage === 'canary' ? 'Canary' : `${stage}%`}
                </button>
              ))}
            </div>
          ) : null}
        </section>
      ) : null}

    </div>
  );
}

export function buildChangeDetailActions(
  item: ChangeDetailModel,
  opts: {
    portal: 'devops' | 'admin' | 'user';
    isManager?: boolean;
    canAuthorize?: boolean;
    finished: boolean;
  },
): ChangeDetailActions {
  const status = normalizeStatus(item.status);
  const cab = (item.cab_status || '').toLowerCase();
  const canAuthorize =
    opts.canAuthorize ?? (opts.portal === 'admin' || opts.portal === 'devops' || Boolean(opts.isManager));
  const canOperate =
    opts.portal === 'admin' ||
    (opts.portal === 'devops' && Boolean(opts.isManager)) ||
    (opts.portal === 'user' && Boolean(opts.isManager || opts.canAuthorize));
  const open = !opts.finished;
  const scoped = !changeScopeIncomplete(item);
  return {
    canApprove: canAuthorize && open && status === 'new' && cab !== 'approved',
    canSchedule: canOperate && open && scoped && status === 'new' && cab !== 'pending',
    canImplement: canOperate && open && scoped && status === 'scheduled',
    canResolve: canOperate && open && status !== 'resolved',
    canClose: canOperate && open,
    canFail: canOperate && open,
    canCancel: canOperate && open,
    canReopen: canOperate && opts.finished,
    canRollout: opts.portal === 'devops' && canOperate && open,
  };
}
