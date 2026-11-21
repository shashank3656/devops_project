package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	errCleanupNotFound = errors.New("cleanup resource not found")
	errCleanupInvalid  = errors.New("cleanup request invalid")
	errCleanupDenied   = errors.New("cleanup access denied")
	errCleanupBlocked  = errors.New("cleanup action blocked")
)

func summarizeCleanup(projectID int, environment string) (cleanupSummary, error) {
	out := cleanupSummary{Currency: "USD", PeriodHours: 24, InventoryCoverage: "missing", InventoryNote: "No inventory scan recorded for this project yet."}
	if DB == nil || projectID <= 0 {
		return out, errCleanupInvalid
	}
	envClause := ""
	args := []interface{}{projectID}
	if isConcreteCleanupEnvironment(environment) {
		envClause = " AND environment = $2"
		args = append(args, environment)
	}

	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_candidates WHERE project_id = $1`+envClause+` AND review_state IN ('detected','investigating','owner_review')`, args...).Scan(&out.AwaitingReview)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_candidates WHERE project_id = $1`+envClause+` AND (evidence_complete = FALSE OR dependency_coverage IN ('blocked','unknown')) AND review_state NOT IN ('kept','ineligible')`, args...).Scan(&out.BlockedEvidence)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_retirement_plans WHERE project_id = $1`+envClause+` AND status = 'approved'`, args...).Scan(&out.ApprovedPlans)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_retirement_plans WHERE project_id = $1`+envClause+` AND savings_state = 'verified'`, args...).Scan(&out.VerifiedSavings)
	_ = DB.QueryRow(`SELECT COALESCE(SUM(estimated_cost_monthly),0) FROM cleanup_candidates WHERE project_id = $1`+envClause+` AND review_state IN ('detected','investigating','owner_review','retirement_proposed')`, args...).Scan(&out.PotentialMonthly)

	var snapComplete bool
	var snapNote string
	var snapAt sql.NullTime
	err := DB.QueryRow(`
		SELECT complete, note, scanned_at FROM cleanup_inventory_snapshots
		WHERE project_id = $1 ORDER BY scanned_at DESC LIMIT 1`, projectID).Scan(&snapComplete, &snapNote, &snapAt)
	if err == nil {
		if snapComplete {
			out.InventoryCoverage = "complete"
		} else {
			out.InventoryCoverage = "partial"
		}
		out.InventoryNote = snapNote
		if out.InventoryNote == "" && snapAt.Valid {
			out.InventoryNote = fmt.Sprintf("Last inventory scan %s.", snapAt.Time.UTC().Format(time.RFC3339))
		}
	}
	return out, nil
}

func listCleanupCandidates(projectID int, environment, state string, limit int) ([]cleanupCandidate, error) {
	if DB == nil || projectID <= 0 {
		return nil, errCleanupInvalid
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args := []interface{}{projectID}
	q := `SELECT id, project_id, environment, provider, account_id, region, resource_type, resource_id, display_name,
		rule_id, rule_version, reason, evidence_window_days, evidence_complete, evidence_summary, dependency_coverage,
		owner_name, owner_user_id, estimated_cost_monthly, cost_currency, cost_confidence, review_state, keep_until,
		inventory_resource_id, snapshot_json, created_at, updated_at
		FROM cleanup_candidates WHERE project_id = $1`
	if isConcreteCleanupEnvironment(environment) {
		args = append(args, environment)
		q += fmt.Sprintf(` AND environment = $%d`, len(args))
	}
	if strings.TrimSpace(state) != "" {
		args = append(args, strings.TrimSpace(state))
		q += fmt.Sprintf(` AND review_state = $%d`, len(args))
	}
	args = append(args, limit)
	q += fmt.Sprintf(` ORDER BY updated_at DESC LIMIT $%d`, len(args))

	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]cleanupCandidate, 0)
	for rows.Next() {
		item, scanErr := scanCleanupCandidate(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func getCleanupCandidate(id int) (*cleanupCandidate, error) {
	if DB == nil || id <= 0 {
		return nil, errCleanupNotFound
	}
	row := DB.QueryRow(`SELECT id, project_id, environment, provider, account_id, region, resource_type, resource_id, display_name,
		rule_id, rule_version, reason, evidence_window_days, evidence_complete, evidence_summary, dependency_coverage,
		owner_name, owner_user_id, estimated_cost_monthly, cost_currency, cost_confidence, review_state, keep_until,
		inventory_resource_id, snapshot_json, created_at, updated_at
		FROM cleanup_candidates WHERE id = $1`, id)
	item, err := scanCleanupCandidate(row)
	if err == sql.ErrNoRows {
		return nil, errCleanupNotFound
	}
	if err != nil {
		return nil, err
	}
	deps, _ := listCleanupDependencyChecks(id)
	item.Dependencies = deps
	decisions, _ := listCleanupOwnershipDecisions(id)
	item.Decisions = decisions
	return &item, nil
}

type scannable interface {
	Scan(dest ...interface{}) error
}

func scanCleanupCandidate(row scannable) (cleanupCandidate, error) {
	var item cleanupCandidate
	var ownerID sql.NullInt64
	var keepUntil sql.NullTime
	var invID sql.NullInt64
	var cost sql.NullFloat64
	err := row.Scan(
		&item.ID, &item.ProjectID, &item.Environment, &item.Provider, &item.AccountID, &item.Region,
		&item.ResourceType, &item.ResourceID, &item.DisplayName, &item.RuleID, &item.RuleVersion, &item.Reason,
		&item.EvidenceWindowDays, &item.EvidenceComplete, &item.EvidenceSummary, &item.DependencyCoverage,
		&item.OwnerName, &ownerID, &cost, &item.CostCurrency, &item.CostConfidence, &item.ReviewState, &keepUntil,
		&invID, &item.SnapshotJSON, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return item, err
	}
	if ownerID.Valid {
		v := int(ownerID.Int64)
		item.OwnerUserID = &v
	}
	if keepUntil.Valid {
		t := keepUntil.Time
		item.KeepUntil = &t
	}
	if invID.Valid {
		v := int(invID.Int64)
		item.InventoryResourceID = &v
	}
	if cost.Valid {
		v := cost.Float64
		item.EstimatedCostMonthly = &v
	}
	return item, nil
}

func upsertCleanupCandidate(item cleanupCandidate) (cleanupCandidate, error) {
	if DB == nil || item.ProjectID <= 0 || strings.TrimSpace(item.ResourceID) == "" || strings.TrimSpace(item.RuleID) == "" {
		return item, errCleanupInvalid
	}
	if item.ReviewState == "" {
		item.ReviewState = cleanupCandDetected
	}
	if item.CostCurrency == "" {
		item.CostCurrency = "USD"
	}
	if item.CostConfidence == "" {
		item.CostConfidence = "unknown"
	}
	if item.DependencyCoverage == "" {
		item.DependencyCoverage = cleanupDepUnknown
	}
	if item.RuleVersion == "" {
		item.RuleVersion = "1"
	}
	if item.EvidenceWindowDays <= 0 {
		item.EvidenceWindowDays = cleanupInactivityDays()
	}
	if item.SnapshotJSON == "" {
		item.SnapshotJSON = "{}"
	}

	var existingID int
	_ = DB.QueryRow(`
		SELECT id FROM cleanup_candidates
		WHERE provider = $1 AND account_id = $2 AND region = $3 AND resource_id = $4 AND rule_id = $5
		  AND review_state NOT IN ('kept','ineligible')
		ORDER BY id DESC LIMIT 1`,
		item.Provider, item.AccountID, item.Region, item.ResourceID, item.RuleID,
	).Scan(&existingID)

	if existingID > 0 {
		_, err := DB.Exec(`
			UPDATE cleanup_candidates SET
				project_id=$2, environment=$3, display_name=$4, reason=$5, evidence_window_days=$6,
				evidence_complete=$7, evidence_summary=$8, dependency_coverage=$9, owner_name=$10,
				estimated_cost_monthly=$11, cost_currency=$12, cost_confidence=$13, inventory_resource_id=$14,
				snapshot_json=$15, updated_at=CURRENT_TIMESTAMP
			WHERE id=$1`,
			existingID, item.ProjectID, item.Environment, item.DisplayName, item.Reason, item.EvidenceWindowDays,
			item.EvidenceComplete, item.EvidenceSummary, item.DependencyCoverage, item.OwnerName,
			item.EstimatedCostMonthly, item.CostCurrency, item.CostConfidence, item.InventoryResourceID, item.SnapshotJSON,
		)
		if err != nil {
			return item, err
		}
		return getCleanupCandidateOrBare(existingID)
	}

	err := DB.QueryRow(`
		INSERT INTO cleanup_candidates (
			project_id, environment, provider, account_id, region, resource_type, resource_id, display_name,
			rule_id, rule_version, reason, evidence_window_days, evidence_complete, evidence_summary,
			dependency_coverage, owner_name, owner_user_id, estimated_cost_monthly, cost_currency, cost_confidence,
			review_state, inventory_resource_id, snapshot_json
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23
		) RETURNING id`,
		item.ProjectID, item.Environment, item.Provider, item.AccountID, item.Region, item.ResourceType, item.ResourceID,
		item.DisplayName, item.RuleID, item.RuleVersion, item.Reason, item.EvidenceWindowDays, item.EvidenceComplete,
		item.EvidenceSummary, item.DependencyCoverage, item.OwnerName, item.OwnerUserID, item.EstimatedCostMonthly,
		item.CostCurrency, item.CostConfidence, item.ReviewState, item.InventoryResourceID, item.SnapshotJSON,
	).Scan(&item.ID)
	if err != nil {
		return item, err
	}
	return getCleanupCandidateOrBare(item.ID)
}

func getCleanupCandidateOrBare(id int) (cleanupCandidate, error) {
	c, err := getCleanupCandidate(id)
	if err != nil {
		return cleanupCandidate{}, err
	}
	return *c, nil
}

func replaceCleanupDependencyChecks(candidateID int, checks []cleanupDependencyCheck) error {
	if DB == nil || candidateID <= 0 {
		return errCleanupInvalid
	}
	_, _ = DB.Exec(`DELETE FROM cleanup_dependency_checks WHERE candidate_id = $1`, candidateID)
	rollup := cleanupDepPassed
	for _, check := range checks {
		status := strings.ToLower(strings.TrimSpace(check.Status))
		if status == "" {
			status = cleanupDepUnknown
		}
		_, err := DB.Exec(`
			INSERT INTO cleanup_dependency_checks (candidate_id, check_key, label, status, detail, source, checked_at)
			VALUES ($1,$2,$3,$4,$5,$6,CURRENT_TIMESTAMP)`,
			candidateID, check.CheckKey, check.Label, status, check.Detail, check.Source,
		)
		if err != nil {
			return err
		}
		if status == cleanupDepBlocked {
			rollup = cleanupDepBlocked
		} else if status == cleanupDepUnknown && rollup != cleanupDepBlocked {
			rollup = cleanupDepUnknown
		}
	}
	_, err := DB.Exec(`UPDATE cleanup_candidates SET dependency_coverage=$2, updated_at=CURRENT_TIMESTAMP WHERE id=$1`, candidateID, rollup)
	return err
}

func listCleanupDependencyChecks(candidateID int) ([]cleanupDependencyCheck, error) {
	rows, err := DB.Query(`
		SELECT id, candidate_id, check_key, label, status, detail, source, checked_at
		FROM cleanup_dependency_checks WHERE candidate_id = $1 ORDER BY id`, candidateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]cleanupDependencyCheck, 0)
	for rows.Next() {
		var item cleanupDependencyCheck
		if err := rows.Scan(&item.ID, &item.CandidateID, &item.CheckKey, &item.Label, &item.Status, &item.Detail, &item.Source, &item.CheckedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func recordCleanupDecision(candidateID int, decision, reason string, reviewUntil *time.Time, actorUserID int) error {
	if DB == nil || candidateID <= 0 {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		INSERT INTO cleanup_ownership_decisions (candidate_id, decision, reason, review_until, actor_user_id)
		VALUES ($1,$2,$3,$4,$5)`, candidateID, decision, reason, reviewUntil, cleanupNullInt(actorUserID))
	return err
}

func listCleanupOwnershipDecisions(candidateID int) ([]cleanupOwnershipDecision, error) {
	rows, err := DB.Query(`
		SELECT id, candidate_id, decision, reason, review_until, actor_user_id, created_at
		FROM cleanup_ownership_decisions WHERE candidate_id = $1 ORDER BY created_at DESC`, candidateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]cleanupOwnershipDecision, 0)
	for rows.Next() {
		var item cleanupOwnershipDecision
		var until sql.NullTime
		var actor sql.NullInt64
		if err := rows.Scan(&item.ID, &item.CandidateID, &item.Decision, &item.Reason, &until, &actor, &item.CreatedAt); err != nil {
			return nil, err
		}
		if until.Valid {
			t := until.Time
			item.ReviewUntil = &t
		}
		if actor.Valid {
			v := int(actor.Int64)
			item.ActorUserID = &v
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func updateCleanupCandidateState(id int, state string, ownerName string, ownerUserID *int, keepUntil *time.Time) error {
	if DB == nil || id <= 0 || state == "" {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		UPDATE cleanup_candidates SET
			review_state=$2, owner_name=COALESCE(NULLIF($3,''), owner_name),
			owner_user_id=COALESCE($4, owner_user_id), keep_until=$5, updated_at=CURRENT_TIMESTAMP
		WHERE id=$1`, id, state, ownerName, ownerUserID, keepUntil)
	return err
}

func markCleanupCandidateIneligible(id int, reason string) error {
	if DB == nil || id <= 0 {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		UPDATE cleanup_candidates SET review_state=$2, evidence_summary=$3, updated_at=CURRENT_TIMESTAMP WHERE id=$1`,
		id, cleanupCandIneligible, reason)
	return err
}

func createCleanupRetirementPlan(plan cleanupRetirementPlan) (cleanupRetirementPlan, error) {
	if DB == nil || plan.ProjectID <= 0 || len(plan.CandidateIDs) == 0 {
		return plan, errCleanupInvalid
	}
	if plan.Status == "" {
		plan.Status = cleanupPlanAwaitingApproval
	}
	if plan.SavingsState == "" {
		plan.SavingsState = cleanupSavingsEstimated
	}
	if plan.CostCurrency == "" {
		plan.CostCurrency = "USD"
	}
	idsJSON, _ := json.Marshal(plan.CandidateIDs)
	if plan.TargetsJSON == "" {
		plan.TargetsJSON = "[]"
	}
	if plan.PreflightJSON == "" {
		plan.PreflightJSON = "{}"
	}
	err := DB.QueryRow(`
		INSERT INTO cleanup_retirement_plans (
			project_id, environment, title, rationale, status, plan_hash, candidate_ids_json, targets_json,
			dependency_evidence, backup_refs, irreversibility_ack, execution_window_start, execution_window_end,
			owner_user_id, expires_at, savings_state, estimated_monthly, cost_currency, preflight_json, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		RETURNING id, created_at, updated_at`,
		plan.ProjectID, plan.Environment, plan.Title, plan.Rationale, plan.Status, plan.PlanHash, string(idsJSON), plan.TargetsJSON,
		plan.DependencyEvidence, plan.BackupRefs, plan.IrreversibilityAck, plan.ExecutionWindowStart, plan.ExecutionWindowEnd,
		plan.OwnerUserID, plan.ExpiresAt, plan.SavingsState, plan.EstimatedMonthly, plan.CostCurrency, plan.PreflightJSON, plan.CreatedBy,
	).Scan(&plan.ID, &plan.CreatedAt, &plan.UpdatedAt)
	if err != nil {
		return plan, err
	}
	plan.ExecutionDisabled = cleanupExecutionDisabled()
	return plan, nil
}

func getCleanupRetirementPlan(id int) (*cleanupRetirementPlan, error) {
	if DB == nil || id <= 0 {
		return nil, errCleanupNotFound
	}
	var plan cleanupRetirementPlan
	var idsJSON string
	var owner, approver, changeID sql.NullInt64
	var winStart, winEnd, approvedAt, expiresAt sql.NullTime
	var estimated, verified sql.NullFloat64
	err := DB.QueryRow(`
		SELECT id, project_id, environment, title, rationale, status, plan_hash, candidate_ids_json, targets_json,
			dependency_evidence, backup_refs, irreversibility_ack, execution_window_start, execution_window_end,
			owner_user_id, approver_user_id, approved_at, expires_at, change_id, change_number, savings_state,
			estimated_monthly, verified_monthly, cost_currency, preflight_json, created_by, created_at, updated_at
		FROM cleanup_retirement_plans WHERE id = $1`, id,
	).Scan(
		&plan.ID, &plan.ProjectID, &plan.Environment, &plan.Title, &plan.Rationale, &plan.Status, &plan.PlanHash, &idsJSON, &plan.TargetsJSON,
		&plan.DependencyEvidence, &plan.BackupRefs, &plan.IrreversibilityAck, &winStart, &winEnd,
		&owner, &approver, &approvedAt, &expiresAt, &changeID, &plan.ChangeNumber, &plan.SavingsState,
		&estimated, &verified, &plan.CostCurrency, &plan.PreflightJSON, &plan.CreatedBy, &plan.CreatedAt, &plan.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, errCleanupNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(idsJSON), &plan.CandidateIDs)
	if owner.Valid {
		v := int(owner.Int64)
		plan.OwnerUserID = &v
	}
	if approver.Valid {
		v := int(approver.Int64)
		plan.ApproverUserID = &v
	}
	if changeID.Valid {
		v := int(changeID.Int64)
		plan.ChangeID = &v
	}
	if winStart.Valid {
		t := winStart.Time
		plan.ExecutionWindowStart = &t
	}
	if winEnd.Valid {
		t := winEnd.Time
		plan.ExecutionWindowEnd = &t
	}
	if approvedAt.Valid {
		t := approvedAt.Time
		plan.ApprovedAt = &t
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		plan.ExpiresAt = &t
	}
	if estimated.Valid {
		v := estimated.Float64
		plan.EstimatedMonthly = &v
	}
	if verified.Valid {
		v := verified.Float64
		plan.VerifiedMonthly = &v
	}
	plan.ExecutionDisabled = cleanupExecutionDisabled()
	for _, cid := range plan.CandidateIDs {
		if c, err := getCleanupCandidate(cid); err == nil && c != nil {
			plan.Candidates = append(plan.Candidates, *c)
		}
	}
	return &plan, nil
}

func listCleanupRetirementPlans(projectID int, environment string, limit int) ([]cleanupRetirementPlan, error) {
	if DB == nil || projectID <= 0 {
		return nil, errCleanupInvalid
	}
	if limit <= 0 {
		limit = 25
	}
	args := []interface{}{projectID}
	q := `SELECT id FROM cleanup_retirement_plans WHERE project_id = $1`
	if isConcreteCleanupEnvironment(environment) {
		args = append(args, environment)
		q += fmt.Sprintf(` AND environment = $%d`, len(args))
	}
	args = append(args, limit)
	q += fmt.Sprintf(` ORDER BY updated_at DESC LIMIT $%d`, len(args))
	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]cleanupRetirementPlan, 0)
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		plan, err := getCleanupRetirementPlan(id)
		if err != nil {
			continue
		}
		out = append(out, *plan)
	}
	return out, rows.Err()
}

func updateCleanupPlanPreflight(id int, preflightJSON, status string) error {
	if DB == nil || id <= 0 {
		return errCleanupInvalid
	}
	if status == "" {
		_, err := DB.Exec(`UPDATE cleanup_retirement_plans SET preflight_json=$2, updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, preflightJSON)
		return err
	}
	_, err := DB.Exec(`UPDATE cleanup_retirement_plans SET preflight_json=$2, status=$3, updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, preflightJSON, status)
	return err
}

func recordCleanupActivity(projectID, candidateID, planID, actorUserID int, action, summary string) {
	if DB == nil || projectID <= 0 || action == "" {
		return
	}
	_, _ = DB.Exec(`
		INSERT INTO cleanup_activity (project_id, candidate_id, plan_id, actor_user_id, action, summary)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		projectID, cleanupNullInt(candidateID), cleanupNullInt(planID), cleanupNullInt(actorUserID), action, summary,
	)
}

func insertCleanupInventorySnapshot(snap cleanupInventorySnapshot) error {
	if DB == nil || snap.ProjectID <= 0 {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		INSERT INTO cleanup_inventory_snapshots (project_id, provider, account_id, region, complete, resource_count, version, note, scanned_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,CURRENT_TIMESTAMP)`,
		snap.ProjectID, snap.Provider, snap.AccountID, snap.Region, snap.Complete, snap.ResourceCount, snap.Version, snap.Note,
	)
	return err
}

func cleanupNullInt(v int) interface{} {
	if v <= 0 {
		return nil
	}
	return v
}

func isConcreteCleanupEnvironment(env string) bool {
	e := strings.ToLower(strings.TrimSpace(env))
	return e != "" && e != "all" && e != "*" && e != "all environments"
}
