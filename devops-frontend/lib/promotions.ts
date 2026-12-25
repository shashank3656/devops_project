export interface PromotionItem {
  request_id: number;
  project_id?: number | null;
  project_name?: string;
  project_code?: string;
  team: string;
  environment: string;
  next_environment: string;
  cloud: string;
  service: string;
  status: string;
  client_name: string;
  latest_promoted_id?: number | null;
  latest_promoted_env?: string;
  latest_promoted_status?: string;
  gate?: PromotionGateDecision | null;
}

export interface PromotionGateCheck {
  key: string;
  label: string;
  status: string;
  detail: string;
  pr_url?: string;
  change_brief?: {
    headline?: string;
    changing?: { key: string; label: string; count: number }[];
    risk_because?: string[];
  };
}

export interface PromotionGateDecision {
  target_environment: string;
  status: string;
  summary: string;
  can_promote: boolean;
  requires_acknowledgement: boolean;
  comment_required: boolean;
  review_message: string;
  blocking_check_count: number;
  attention_check_count: number;
  checks: PromotionGateCheck[];
  approved: boolean;
  approval?: PromotionGateApproval | null;
  approval_history: PromotionGateApproval[];
}

export interface PromotionGateApproval {
  id: number;
  approved_by: number;
  approved_by_username: string;
  approved_at: string;
  expires_at?: string | null;
  note: string;
  revoked_at?: string | null;
  revoked_by?: number | null;
  revoked_by_username?: string;
  revoke_note?: string;
  state: string;
}

export function normalizeGate(value: unknown): PromotionGateDecision | null {
  if (!value || typeof value !== 'object') return null;
  const record = value as Record<string, unknown>;
  const checks = Array.isArray(record.checks) ? record.checks : [];
  const approvalRecord = record.approval && typeof record.approval === 'object' ? (record.approval as Record<string, unknown>) : null;
  return {
    target_environment: typeof record.target_environment === 'string' ? record.target_environment : '',
    status: typeof record.status === 'string' ? record.status : 'attention',
    summary: typeof record.summary === 'string' ? record.summary : '',
    can_promote: typeof record.can_promote === 'boolean' ? record.can_promote : false,
    requires_acknowledgement: typeof record.requires_acknowledgement === 'boolean' ? record.requires_acknowledgement : false,
    comment_required: typeof record.comment_required === 'boolean' ? record.comment_required : false,
    review_message: typeof record.review_message === 'string' ? record.review_message : '',
    blocking_check_count: typeof record.blocking_check_count === 'number' ? record.blocking_check_count : 0,
    attention_check_count: typeof record.attention_check_count === 'number' ? record.attention_check_count : 0,
    approved: typeof record.approved === 'boolean' ? record.approved : false,
    approval: approvalRecord
      ? {
          id: typeof approvalRecord.id === 'number' ? approvalRecord.id : 0,
          approved_by: typeof approvalRecord.approved_by === 'number' ? approvalRecord.approved_by : 0,
          approved_by_username: typeof approvalRecord.approved_by_username === 'string' ? approvalRecord.approved_by_username : '',
          approved_at: typeof approvalRecord.approved_at === 'string' ? approvalRecord.approved_at : '',
          expires_at: typeof approvalRecord.expires_at === 'string' ? approvalRecord.expires_at : null,
          note: typeof approvalRecord.note === 'string' ? approvalRecord.note : '',
          revoked_at: typeof approvalRecord.revoked_at === 'string' ? approvalRecord.revoked_at : null,
          revoked_by: typeof approvalRecord.revoked_by === 'number' ? approvalRecord.revoked_by : null,
          revoked_by_username: typeof approvalRecord.revoked_by_username === 'string' ? approvalRecord.revoked_by_username : '',
          revoke_note: typeof approvalRecord.revoke_note === 'string' ? approvalRecord.revoke_note : '',
          state: typeof approvalRecord.state === 'string' ? approvalRecord.state : 'active',
        }
      : null,
    approval_history: Array.isArray(record.approval_history)
      ? record.approval_history.map((entry) => {
          const historyRecord = entry && typeof entry === 'object' ? (entry as Record<string, unknown>) : {};
          return {
            id: typeof historyRecord.id === 'number' ? historyRecord.id : 0,
            approved_by: typeof historyRecord.approved_by === 'number' ? historyRecord.approved_by : 0,
            approved_by_username: typeof historyRecord.approved_by_username === 'string' ? historyRecord.approved_by_username : '',
            approved_at: typeof historyRecord.approved_at === 'string' ? historyRecord.approved_at : '',
            expires_at: typeof historyRecord.expires_at === 'string' ? historyRecord.expires_at : null,
            note: typeof historyRecord.note === 'string' ? historyRecord.note : '',
            revoked_at: typeof historyRecord.revoked_at === 'string' ? historyRecord.revoked_at : null,
            revoked_by: typeof historyRecord.revoked_by === 'number' ? historyRecord.revoked_by : null,
            revoked_by_username: typeof historyRecord.revoked_by_username === 'string' ? historyRecord.revoked_by_username : '',
            revoke_note: typeof historyRecord.revoke_note === 'string' ? historyRecord.revoke_note : '',
            state: typeof historyRecord.state === 'string' ? historyRecord.state : 'active',
          };
        })
      : [],
    checks: checks.map((check) => {
      const checkRecord = check && typeof check === 'object' ? (check as Record<string, unknown>) : {};
      const brief = checkRecord.change_brief && typeof checkRecord.change_brief === 'object'
        ? (checkRecord.change_brief as Record<string, unknown>)
        : null;
      return {
        key: typeof checkRecord.key === 'string' ? checkRecord.key : '',
        label: typeof checkRecord.label === 'string' ? checkRecord.label : '',
        status: typeof checkRecord.status === 'string' ? checkRecord.status : '',
        detail: typeof checkRecord.detail === 'string' ? checkRecord.detail : '',
        pr_url: typeof checkRecord.pr_url === 'string' ? checkRecord.pr_url : '',
        change_brief: brief
          ? {
              headline: typeof brief.headline === 'string' ? brief.headline : '',
              changing: Array.isArray(brief.changing)
                ? brief.changing.map((item) => {
                    const group = item && typeof item === 'object' ? (item as Record<string, unknown>) : {};
                    return {
                      key: typeof group.key === 'string' ? group.key : '',
                      label: typeof group.label === 'string' ? group.label : '',
                      count: typeof group.count === 'number' ? group.count : 0,
                    };
                  })
                : [],
              risk_because: Array.isArray(brief.risk_because)
                ? brief.risk_because.filter((item): item is string => typeof item === 'string')
                : [],
            }
          : undefined,
      };
    }),
  };
}

export function normalizePromotions(value: unknown): PromotionItem[] {
  if (!Array.isArray(value)) return [];
  return value.map((promotion) => {
    const item = promotion && typeof promotion === 'object' ? (promotion as Record<string, unknown>) : {};
    return {
      request_id: typeof item.request_id === 'number' ? item.request_id : 0,
      project_id: typeof item.project_id === 'number' ? item.project_id : null,
      project_name: typeof item.project_name === 'string' ? item.project_name : '',
      project_code: typeof item.project_code === 'string' ? item.project_code : '',
      team: typeof item.team === 'string' ? item.team : '',
      environment: typeof item.environment === 'string' ? item.environment : '',
      next_environment: typeof item.next_environment === 'string' ? item.next_environment : '',
      cloud: typeof item.cloud === 'string' ? item.cloud : '',
      service: typeof item.service === 'string' ? item.service : '',
      status: typeof item.status === 'string' ? item.status : '',
      client_name: typeof item.client_name === 'string' ? item.client_name : '',
      latest_promoted_id: typeof item.latest_promoted_id === 'number' ? item.latest_promoted_id : null,
      latest_promoted_env: typeof item.latest_promoted_env === 'string' ? item.latest_promoted_env : '',
      latest_promoted_status: typeof item.latest_promoted_status === 'string' ? item.latest_promoted_status : '',
      gate: normalizeGate(item.gate),
    };
  });
}
