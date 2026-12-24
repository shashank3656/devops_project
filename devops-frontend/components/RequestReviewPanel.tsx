import {
  CostCheckCard,
  Day2Banner,
  DeliveryVisibilityCard,
  PlanReviewCard,
  PolicyChecksCard,
  RequestPRImpact,
  ResourceContextPanel,
} from '@infragate/ui';
import ApprovalEvidence from './ApprovalEvidence';
import RecordBrief from './RecordBrief';
import { recordReference } from '../lib/recordRef';
import { approvalLevel, requestPriorityName } from '../lib/requestPriority';
import {
  buildBundleTargetPath,
  filterText,
  formatDateOnly,
  formatDateTime,
  formatStatus,
  getPreviewRiskClass,
  getPreviewSignalClass,
  getRequestServiceBundle,
  getStatusBadgeClass,
  groupServiceBundleByEnvironment,
  isAccessRequest,
} from '../lib/requestReview';
import type { RequestReview } from '../lib/useRequestReview';

/** The evidence, decision, comments, and activity for one request. Requests and Approvals both use it. */
export default function RequestReviewPanel({
  apiUrl,
  token,
  review,
  outsideScope,
  pendingLabel,
  onDecide,
}: {
  apiUrl: string;
  token: string | null;
  review: RequestReview;
  outsideScope: boolean;
  pendingLabel?: string;
  onDecide: (action: 'approve' | 'reject') => void;
}) {
  const {
    detailId, detailRequest, detailComments, detailTimeline, detailLoading, detailError, detailNotice,
    commentBody, commentSubmitting, rejectReason, ackHighRiskMerge, ackReasons,
    setCommentBody, setRejectReason, setAckHighRiskMerge, setAckReasons, acknowledgePlan, submitComment,
  } = review;
  const detailOutsideScope = outsideScope;
  const canActOnDetail = detailRequest?.status === 'pending_devops_approval' && !outsideScope;
  const detailRequestIsAccess = isAccessRequest(detailRequest);
  const detailServiceBundle = getRequestServiceBundle(detailRequest);
  const detailServiceBundleGroups = groupServiceBundleByEnvironment(detailServiceBundle, detailRequest);

  return (
    <div className="devops-approval-workspace">
    {detailOutsideScope ? (
      <div className="alert" role="status">
        This request is outside the current project, environment, or filters. Approvals stay off until it is back in the list.
      </div>
    ) : null}
    {detailRequest?.evidence ? (
      <>
        <ApprovalEvidence evidence={detailRequest.evidence} />
        <RecordBrief
          key={`brief-${detailRequest.id}`}
          kind="request"
          id={detailRequest.id}
          title="Review brief"
          home="request-summary"
          planHash={detailRequest.plan_review?.plan_hash || ''}
          changed={JSON.stringify([detailRequest.updated_at, detailRequest.status, detailRequest.plan_review?.plan_hash, detailRequest.evidence])}
          onReload={() => void review.load(detailRequest.id)}
        />
      </>
    ) : null}
    {detailId ? (
      <ResourceContextPanel
        apiUrl={apiUrl}
        token={token}
        kind="ticket"
        resourceId={detailId}
        hideDelivery
      />
    ) : null}
    {detailLoading && !detailRequest ? (
      <div className="empty-state">Loading request…</div>
    ) : (
      <>
        {detailError && <div className="alert alert-error">{detailError}</div>}
        {detailNotice && <div className="devops-approval-workspace__notice">{detailNotice}</div>}

        {detailRequest ? (
          <>
            <Day2Banner operation={detailRequest.operation} />
            <DeliveryVisibilityCard delivery={detailRequest.delivery} portal="devops" />
            <PlanReviewCard review={detailRequest.plan_review} env={detailRequest.env} onAcknowledge={acknowledgePlan} />
            <PolicyChecksCard summary={detailRequest.policy_checks} />
            <CostCheckCard check={detailRequest.cost_check} />
          </>
        ) : null}

        {detailRequest && (
          <section id="request-summary" tabIndex={-1} className="portal-surface portal-surface--tight" aria-label="Decision summary">
            <div className="portal-surface__header">
              <div>
                <span className="portal-surface__eyebrow">Before you decide</span>
                <h3 className="portal-surface__title">Decision summary</h3>
              </div>
            </div>
            <div className="devops-approval-workspace__meta-grid">
              <div className="devops-approval-workspace__meta-item"><span>Requested change</span><strong>{detailRequest.service || 'Unknown'}</strong></div>
              <div className="devops-approval-workspace__meta-item"><span>Scope</span><strong>{[detailRequest.project_name, detailRequest.team, detailRequest.env].filter(Boolean).join(' · ') || 'Unknown'}</strong></div>
              <div className="devops-approval-workspace__meta-item"><span>Priority</span><strong>{requestPriorityName(detailRequest.priority)}</strong></div>
              <div className="devops-approval-workspace__meta-item"><span>Approval level</span><strong>{approvalLevel(detailRequest.priority)}</strong></div>
              <div className="devops-approval-workspace__meta-item"><span>Duration</span><strong>{detailRequest.due_date ? `Due ${formatDateOnly(detailRequest.due_date)}` : 'No duration recorded'}</strong></div>
              <div className="devops-approval-workspace__meta-item"><span>Pull request</span><strong>{detailRequest.pr_url ? 'Linked to this request' : 'No pull request yet'}</strong></div>
            </div>
          </section>
        )}

        {detailRequest && (
          <div className="devops-approval-workspace__grid">
            <section className="portal-surface portal-surface--tight devops-approval-workspace__summary-surface">
              <div className="portal-surface__header">
                <div>
                  <span className="portal-surface__eyebrow">Request Summary</span>
                  <h3 className="portal-surface__title">Execution Context</h3>
                </div>
                <span className={`ticket-status ${getStatusBadgeClass(detailRequest.status)} devops-approval-workspace__summary-status`}>
                  {formatStatus(detailRequest.status)}
                </span>
              </div>
              <div className="devops-approval-workspace__meta-grid">
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Project</span>
                  <strong>{detailRequest.project_name || 'Not set'}</strong>
                  {detailRequest.project_code ? <small>{detailRequest.project_code}</small> : null}
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Team</span>
                  <strong>{detailRequest.team}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Environment</span>
                  <strong>{detailRequest.env}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Cloud</span>
                  <strong>{detailRequest.cloud}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">{detailRequestIsAccess ? 'Target' : 'Service'}</span>
                  <strong>{detailRequest.service}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Requester</span>
                  <strong>{detailRequest.created_by_username || 'Not available'}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Priority</span>
                  <strong>{requestPriorityName(detailRequest.priority)}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Approval level</span>
                  <strong>{approvalLevel(detailRequest.priority)}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Due date</span>
                  <strong>{formatDateOnly(detailRequest.due_date)}</strong>
                  {detailRequest.due_status && (
                    <small className={`devops-approval-workspace__due devops-approval-workspace__due--${detailRequest.due_status}`}>
                      {detailRequest.due_status === 'stale' ? 'Stale' : detailRequest.due_status === 'overdue' && detailRequest.pr_url ? 'Awaiting verify' : detailRequest.due_status === 'overdue' ? 'Overdue' : 'Due in 24h'}
                    </small>
                  )}
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Application ID</span>
                  <strong>{detailRequest.application_id || 'Not set'}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Request branch</span>
                  <strong>{detailRequest.branch || 'Not set'}</strong>
                  <small>project/&lt;project-code&gt;/&lt;team-slug&gt;/&lt;cloud&gt;/&lt;env&gt;/&lt;service&gt;/&lt;request-id&gt;</small>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Config path</span>
                  <strong>{detailRequest.file_path || 'Not set'}</strong>
                  <small>project/&lt;project-code&gt;/&lt;team-slug&gt;/&lt;cloud&gt;/envs/&lt;env&gt;/&lt;service&gt;/&lt;application-id&gt;/request.json</small>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Created</span>
                  <strong>{formatDateTime(detailRequest.created_at)}</strong>
                </div>
                <div className="devops-approval-workspace__meta-item">
                  <span className="devops-approval-workspace__meta-label">Updated</span>
                  <strong>{formatDateTime(detailRequest.updated_at)}</strong>
                </div>
              </div>

              <div className="devops-approval-workspace__dependency-strip">
                <div className="devops-approval-workspace__dependency-card">
                  <span className="devops-approval-workspace__meta-label">Depends on</span>
                  <strong>{detailRequest.depends_on?.length || 0}</strong>
                  <p>{detailRequest.depends_on?.length ? detailRequest.depends_on.map((entry) => recordReference('REQ', entry)).join(', ') : 'No upstream dependencies'}</p>
                </div>
                <div className="devops-approval-workspace__dependency-card">
                  <span className="devops-approval-workspace__meta-label">Blocking</span>
                  <strong>{detailRequest.blocked_by_with_status?.length || 0}</strong>
                  <p>
                    {detailRequest.blocked_by_with_status?.length
                      ? detailRequest.blocked_by_with_status.map((entry) => `${recordReference('REQ', entry.id)} (${formatStatus(entry.status)})`).join(', ')
                      : 'No downstream dependencies'}
                  </p>
                </div>
              </div>

              {detailRequest.cost_risk_preview && (
                <div className="portal-preview-panel">
                  <div className="portal-surface__header">
                    <div>
                      <span className="portal-surface__eyebrow">Cost And Risk</span>
                      <h3 className="portal-surface__title">Approval Preview</h3>
                    </div>
                    {detailRequest.evidence ? null : (
                      <span className={getPreviewRiskClass(detailRequest.cost_risk_preview.risk_level)}>
                      {detailRequest.cost_risk_preview.risk_level} risk
                    </span>
                    )}
                  </div>

                  <div className="portal-preview-grid">
                    <div className="portal-preview-card">
                      <span className="portal-preview-eyebrow">Estimated monthly</span>
                      <strong className="portal-preview-value">{detailRequest.cost_risk_preview.estimated_monthly}</strong>
                      <p className="portal-preview-copy">
                        {detailRequest.cost_risk_preview.estimated_band} footprint. {detailRequest.cost_risk_preview.estimate_basis}
                      </p>
                    </div>
                    <div className="portal-preview-card">
                      <span className="portal-preview-eyebrow">Review summary</span>
                      <strong className="portal-preview-value">{detailRequest.cost_risk_preview.signals?.length || 0} signals</strong>
                      <p className="portal-preview-copy">{detailRequest.cost_risk_preview.summary}</p>
                    </div>
                  </div>

                  {detailRequest.cost_risk_preview.cost_link && (
                    <div className="portal-preview-actions">
                      <a href={detailRequest.cost_risk_preview.cost_link} target="_blank" rel="noopener noreferrer" className="btn btn-secondary btn-sm">
                        Open cost calculator
                      </a>
                    </div>
                  )}

                  <div className="portal-preview-signals">
                    {detailRequest.cost_risk_preview.signals.length > 0 ? (
                      detailRequest.cost_risk_preview.signals.map((signal) => (
                        <article key={`${signal.category}-${signal.title}`} className={getPreviewSignalClass(signal.severity)}>
                          <div className="portal-preview-signal__top">
                            <strong className="portal-preview-signal__title">{signal.title}</strong>
                            <span className={getPreviewRiskClass(signal.severity)}>{signal.severity}</span>
                          </div>
                          <p className="portal-preview-signal__detail">{signal.detail}</p>
                        </article>
                      ))
                    ) : detailRequest.evidence ? null : (
                      <article className={getPreviewSignalClass('low')}>
                        <div className="portal-preview-signal__top">
                          <strong className="portal-preview-signal__title">No major heuristic risks</strong>
                          <span className={getPreviewRiskClass('low')}>low</span>
                        </div>
                        <p className="portal-preview-signal__detail">
                          The request did not trigger major risk heuristics, but approval should still verify ownership, rollback, and expected spend.
                        </p>
                      </article>
                    )}
                  </div>
                </div>
              )}
              {detailRequest.approval_context && (
                <div className="portal-preview-panel">
                  <div className="portal-surface__header">
                    <div>
                      <span className="portal-surface__eyebrow">Approval Flow</span>
                      <h3 className="portal-surface__title">Project rule explanation</h3>
                    </div>
                    <span className={getPreviewRiskClass(detailRequest.approval_context.requires_devops_approval ? 'medium' : 'low')}>
                      {detailRequest.approval_context.current_stage}
                    </span>
                  </div>
                  <div className="portal-preview-grid">
                    <div className="portal-preview-card">
                      <span className="portal-preview-eyebrow">Current stage</span>
                      <strong className="portal-preview-value">{detailRequest.approval_context.current_stage}</strong>
                      <p className="portal-preview-copy">
                        {detailRequest.approval_context.next_stage
                          ? `Next stage: ${detailRequest.approval_context.next_stage}`
                          : 'No further approval stage is pending.'}
                      </p>
                    </div>
                    <div className="portal-preview-card">
                      <span className="portal-preview-eyebrow">Rule source</span>
                      <strong className="portal-preview-value">
                        {detailRequest.approval_context.rule_source === 'project_rule' ? 'Project rule' : 'Default flow'}
                      </strong>
                      <p className="portal-preview-copy">{detailRequest.approval_context.summary}</p>
                    </div>
                  </div>
                  <div className="devops-approval-workspace__signal-row">
                    <span className={getPreviewSignalClass(detailRequest.approval_context.requires_manager_approval ? 'medium' : 'low')}>
                      {detailRequest.approval_context.requires_manager_approval ? 'Manager gate enabled' : 'No manager gate'}
                    </span>
                    <span className={getPreviewSignalClass(detailRequest.approval_context.requires_devops_approval ? 'medium' : 'low')}>
                      {detailRequest.approval_context.requires_devops_approval ? 'DevOps gate enabled' : 'No DevOps gate'}
                    </span>
                  </div>
                </div>
              )}

              {detailRequest.reject_reason && (
                <div className="devops-approval-workspace__reason">
                  <span className="devops-approval-workspace__meta-label">Reject reason</span>
                  <p>{detailRequest.reject_reason}</p>
                </div>
              )}

              {detailServiceBundle.length > 1 && (
                <div className="portal-surface portal-surface--tight devops-approval-workspace__bundle-surface">
                  <div className="portal-surface__header">
                    <div>
                      <span className="portal-surface__eyebrow">Service Bundle</span>
                      <h3 className="portal-surface__title">Target file layout</h3>
                    </div>
                  </div>
                  <p className="devops-approval-workspace__bundle-copy">
                    This request carries multiple services. Review the exact per-environment target files before approving the delivery path.
                  </p>
                  <div className="devops-approval-workspace__bundle-groups">
                    {detailServiceBundleGroups.map((group) => (
                      <div key={group.environment} className="devops-approval-workspace__bundle-group">
                        <div className="devops-approval-workspace__bundle-group-head">
                          <strong>{group.environment}</strong>
                          <span className="devops-approval-workspace__bundle-group-count">
                            {group.entries.length} service{group.entries.length === 1 ? '' : 's'}
                          </span>
                        </div>
                        <div className="portal-detail-grid">
                          {group.entries.map((entry, index) => (
                            <article key={`${group.environment}-${entry.cloud}-${entry.service}-${index}`} className="portal-detail-card">
                              <span className="devops-approval-workspace__meta-label">Service {index + 1}</span>
                              <strong className="portal-detail-card__value">{entry.display_name || entry.service}</strong>
                              <p className="devops-approval-workspace__bundle-copy">
                                {group.environment} · {filterText(entry.cloud || detailRequest.cloud || 'cloud').toUpperCase()}
                              </p>
                              <code className="devops-approval-workspace__bundle-path">
                                {buildBundleTargetPath(detailRequest, entry)}
                              </code>
                            </article>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              <details className="devops-approval-workspace__details" open>
                <summary>{detailRequestIsAccess ? 'Access request details' : 'Request details'}</summary>
                <pre className="devops-approval-workspace__code">{detailRequest.config || '{}'}</pre>
              </details>

              {detailRequest.terraform_plan_output && (
                <details className="devops-approval-workspace__details">
                  <summary>Terraform plan output</summary>
                  <p className="portal-surface__subtitle" style={{ marginBottom: 8 }}>
                    Compare add/change/destroy counts with the PR file list in the impact brief. Destroys and “plan 2 / PR 12 files” mismatches are flagged there.
                  </p>
                  <pre className="devops-approval-workspace__code">{detailRequest.terraform_plan_output}</pre>
                </details>
              )}
            </section>

            <section className="portal-surface portal-surface--tight devops-approval-workspace__decision-surface">
              <div className="portal-surface__header">
                <div>
                  <span className="portal-surface__eyebrow">Decision Panel</span>
                  <h3 className="portal-surface__title">Approval Controls</h3>
                </div>
                {detailRequest.pr_url ? (
                  <a href={detailRequest.pr_url} target="_blank" rel="noopener noreferrer" className="btn btn-secondary btn-sm">
                    Open PR
                  </a>
                ) : null}
                <RequestPRImpact compact apiUrl={apiUrl} token={token} requestId={detailRequest.id} />
                <a href={`/incidents`} className="btn btn-secondary btn-sm">
                  Incident panel
                </a>
                <a href={`/runbooks`} className="btn btn-secondary btn-sm">
                  Runbooks
                </a>
              </div>

              <div className="devops-approval-workspace__decision-copy">
                <p>
                  {canActOnDetail
                    ? 'This request is waiting for DevOps approval. Review the configuration, comments, and dependency state before deciding.'
                    : 'This request is no longer waiting on DevOps approval. Use this workspace to review context and discussion.'}
                </p>
              </div>

              {detailRequest.high_risk_merge?.required || detailRequest.last_merge ? (
                <div className="admin-request-detail-modal__notice" style={{ marginBottom: 16 }}>
                  <strong className="admin-request-detail-modal__notice-title">
                    {detailRequest.high_risk_merge?.change_brief?.headline
                      || detailRequest.last_merge?.change_brief?.headline
                      || 'Recent merge'}
                  </strong>
                  <p className="admin-request-detail-modal__notice-copy">
                    {detailRequest.high_risk_merge?.message
                      || `Last merge PR #${detailRequest.last_merge?.pr_number} · ${detailRequest.last_merge?.risk_level} · score ${detailRequest.last_merge?.score}`}
                  </p>
                  {(detailRequest.high_risk_merge?.change_brief?.risk_because
                    || detailRequest.last_merge?.change_brief?.risk_because
                    || []).slice(0, 3).map((reason) => (
                      <p key={reason} className="admin-request-detail-modal__notice-copy">{reason}</p>
                    ))}
                  {(detailRequest.high_risk_merge?.similar_merges
                    || detailRequest.last_merge?.similar_merges
                    || []).slice(0, 3).map((item) => (
                      <p key={item.pr_number} className="admin-request-detail-modal__notice-copy">
                        Similar #{item.pr_number} {item.headline || item.title || ''}
                        {item.later_revert ? ` · later revert #${item.later_revert.pr_number}` : ''}
                      </p>
                    ))}
                  {detailRequest.high_risk_merge?.ack ? (
                    <p className="admin-request-detail-modal__notice-copy">
                      Acknowledged by {detailRequest.high_risk_merge.ack.username || 'reviewer'}
                      {detailRequest.high_risk_merge.ack.reasons?.length
                        ? `: ${detailRequest.high_risk_merge.ack.reasons.join('; ')}`
                        : ''}
                    </p>
                  ) : null}
                  {canActOnDetail && detailRequest.high_risk_merge?.required ? (
                    <>
                      <label className="portal-toolbar__item" style={{ flexDirection: 'row', alignItems: 'center', gap: 8, marginTop: 8 }}>
                        <input
                          type="checkbox"
                          checked={ackHighRiskMerge}
                          onChange={(event) => setAckHighRiskMerge(event.target.checked)}
                        />
                        <span>Acknowledge risks in this change brief</span>
                      </label>
                      <textarea aria-label="Exception reasons"
                        className="input devops-approval-workspace__textarea"
                        rows={3}
                        value={ackReasons}
                        onChange={(event) => setAckReasons(event.target.value)}
                        placeholder="Exception reasons (required)"
                      />
                    </>
                  ) : null}
                </div>
              ) : null}

              <label className="label" htmlFor="devops-reject-reason">Reject reason</label>
              <textarea
                id="devops-reject-reason"
                className="input devops-approval-workspace__textarea"
                rows={4}
                value={rejectReason}
                onChange={(event) => setRejectReason(event.target.value)}
                placeholder="Explain why this request should not move forward"
              />

              <div className="devops-approval-workspace__actions">
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={() => onDecide('approve')}
                  disabled={!canActOnDetail || Boolean(pendingLabel) || (Boolean(detailRequest.high_risk_merge?.required) && (!ackHighRiskMerge || !ackReasons.trim()))}
                >
                  Approve
                </button>
                <button
                  type="button"
                  className="btn btn-secondary"
                  onClick={() => onDecide('reject')}
                  disabled={!canActOnDetail || Boolean(pendingLabel)}
                >
                  Reject
                </button>
              </div>
            </section>

            <section className="portal-surface portal-surface--tight">
              <div className="portal-surface__header">
                <div>
                  <span className="portal-surface__eyebrow">Comments</span>
                  <h3 className="portal-surface__title">Request Discussion</h3>
                </div>
              </div>

              {detailComments.length === 0 ? (
                <div className="devops-approval-workspace__empty">No comments yet.</div>
              ) : (
                <div className="devops-approval-workspace__comment-list">
                  {detailComments.map((comment) => (
                    <article key={comment.id} className="devops-approval-workspace__comment-item">
                      <div className="devops-approval-workspace__comment-meta">
                        <strong>{comment.username}</strong>
                        <span>{formatDateTime(comment.created_at)}</span>
                      </div>
                      <p>{comment.body}</p>
                    </article>
                  ))}
                </div>
              )}

              <div className="devops-approval-workspace__comment-form">
                <label className="label" htmlFor="devops-comment-body">Add comment</label>
                <textarea
                  id="devops-comment-body"
                  className="input devops-approval-workspace__textarea"
                  rows={4}
                  value={commentBody}
                  onChange={(event) => setCommentBody(event.target.value)}
                  placeholder="Add a decision note, implementation concern, or follow-up"
                />
                <div className="devops-approval-workspace__actions">
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={submitComment}
                    disabled={!commentBody.trim() || commentSubmitting}
                  >
                    {commentSubmitting ? 'Posting...' : 'Post comment'}
                  </button>
                </div>
              </div>
            </section>

            <section className="portal-surface portal-surface--tight">
              <div className="portal-surface__header">
                <div>
                  <span className="portal-surface__eyebrow">Timeline</span>
                  <h3 className="portal-surface__title">Request Activity</h3>
                </div>
              </div>

              {detailTimeline.length === 0 ? (
                <div className="devops-approval-workspace__empty">No activity recorded yet.</div>
              ) : (
                <div className="devops-approval-workspace__timeline">
                  {detailTimeline.map((event) => {
                    const kind = (event.kind || event.action || 'update').toLowerCase();
                    const label = kind.includes('comment') ? 'Comment' : kind.includes('approv') ? 'Approval' : kind.includes('status') ? 'Status' : kind.includes('operator') || kind.includes('audit') ? 'Automated' : 'Update';
                    return (
                    <article key={`${event.kind}-${event.id}`} className={`devops-approval-workspace__timeline-item is-${label.toLowerCase()}`}>
                      <div className="devops-approval-workspace__timeline-meta">
                        <span className="ig-badge ig-badge--info">{label}</span>
                        <strong>{event.username || 'System'}</strong>
                        <span>{formatDateTime(event.created_at)}</span>
                        {kind.includes('internal') ? <span className="ig-badge ig-badge--medium">Internal note</span> : null}
                      </div>
                      <p>{event.body || event.details || event.action}</p>
                    </article>
                    );
                  })}
                </div>
              )}
            </section>
          </div>
        )}
      </>
    )}
    </div>
  );
}
