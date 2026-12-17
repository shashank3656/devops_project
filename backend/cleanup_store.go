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
	out := cleanupSummary{Currency: "USD", PeriodHours: 24, InventoryCoverage: "missing", InventoryNote: "No manual cleanup scan recorded for this project yet. Select onboarded cloud accounts and run a scan."}
	if DB == nil || projectID <= 0 {
		return out, errCleanupInvalid
	}
	envClause := ""
	args := []interface{}{projectID}
	if isConcreteCleanupEnvironment(environment) {
		envClause = " AND environment = $2"
		args = append(args, environment)
	}
	fixtureExclude := cleanupFixtureSQLExclude("")

	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_candidates WHERE project_id = $1`+envClause+fixtureExclude+` AND review_state IN ('detected','investigating','owner_review')`, args...).Scan(&out.AwaitingReview)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_candidates WHERE project_id = $1`+envClause+fixtureExclude+` AND (evidence_complete = FALSE OR dependency_coverage IN ('blocked','unknown')) AND review_state NOT IN ('kept','ineligible','retired')`, args...).Scan(&out.BlockedEvidence)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_retirement_plans WHERE project_id = $1`+envClause+` AND status = 'approved'`, args...).Scan(&out.ApprovedPlans)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_retirement_plans WHERE project_id = $1`+envClause+` AND status = 'awaiting_approval'`, args...).Scan(&out.PlansAwaiting)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_retirement_plans WHERE project_id = $1`+envClause+` AND savings_state = 'verified'`, args...).Scan(&out.VerifiedSavings)
	_ = DB.QueryRow(`SELECT COALESCE(SUM(estimated_cost_monthly),0) FROM cleanup_candidates WHERE project_id = $1`+envClause+fixtureExclude+` AND review_state IN ('detected','investigating','owner_review','retirement_proposed')`, args...).Scan(&out.PotentialMonthly)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_runs WHERE project_id = $1`+envClause+` AND status IN ('completed','partial')`, args...).Scan(&out.RunsCompleted)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_candidates WHERE project_id = $1`+envClause+` AND (display_name LIKE '%[FIXTURE]%' OR LOWER(resource_id) LIKE '%demo%' OR COALESCE(snapshot_json,'') ILIKE '%"fixture":true%' OR COALESCE(snapshot_json,'') ILIKE '%"fixture": true%')`, args...).Scan(&out.DemoExcluded)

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
			out.InventoryNote = fmt.Sprintf("Last cleanup scan %s.", snapAt.Time.UTC().Format(time.RFC3339))
		}
	}
	return out, nil
}

func listCleanupCandidates(projectID int, environment, state string, limit int) ([]cleanupCandidate, error) {
	return listCleanupCandidatesFiltered(projectID, environment, state, 0, limit)
}

func listCleanupCandidatesFiltered(projectID int, environment, state string, runID, limit int) ([]cleanupCandidate, error) {
	if DB == nil || projectID <= 0 {
		return nil, errCleanupInvalid
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args := []interface{}{projectID}
	q := `SELECT id, project_id, environment, provider, account_id, cloud_account_id, cleanup_run_id, region, resource_type, resource_id, display_name,
		rule_id, rule_version, reason, evidence_window_days, evidence_complete, evidence_summary, dependency_coverage,
		owner_name, owner_user_id, estimated_cost_monthly, cost_currency, cost_confidence, review_state, keep_until,
		inventory_resource_id, snapshot_json, created_at, updated_at
		FROM cleanup_candidates WHERE project_id = $1` + cleanupFixtureSQLExclude("")
	if isConcreteCleanupEnvironment(environment) {
		args = append(args, environment)
		q += fmt.Sprintf(` AND environment = $%d`, len(args))
	}
	if strings.TrimSpace(state) != "" {
		args = append(args, strings.TrimSpace(state))
		q += fmt.Sprintf(` AND review_state = $%d`, len(args))
	}
	if runID > 0 {
		args = append(args, runID)
		q += fmt.Sprintf(` AND cleanup_run_id = $%d`, len(args))
	}
	args = append(args, limit)
	q += fmt.Sprintf(` ORDER BY updated_at DESC LIMIT $%d`, len(args))

	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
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
	row := DB.QueryRow(`SELECT id, project_id, environment, provider, account_id, cloud_account_id, cleanup_run_id, region, resource_type, resource_id, display_name,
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
	var cloudAcct sql.NullInt64
	var runID sql.NullInt64
	var cost sql.NullFloat64
	err := row.Scan(
		&item.ID, &item.ProjectID, &item.Environment, &item.Provider, &item.AccountID, &cloudAcct, &runID, &item.Region,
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
	if cloudAcct.Valid {
		v := int(cloudAcct.Int64)
		item.CloudAccountID = &v
	}
	if runID.Valid {
		v := int(runID.Int64)
		item.CleanupRunID = &v
	}
	if cost.Valid {
		v := cost.Float64
		item.EstimatedCostMonthly = &v
	}
	decorateCleanupCandidate(&item)
	return item, nil
}

func cleanupCandidateIsFixture(item cleanupCandidate) bool {
	if strings.Contains(item.DisplayName, "[FIXTURE]") {
		return true
	}
	if strings.Contains(strings.ToLower(item.ResourceID), "demo") {
		return true
	}
	raw := strings.TrimSpace(item.SnapshotJSON)
	if raw == "" {
		return false
	}
	var snap map[string]interface{}
	if json.Unmarshal([]byte(raw), &snap) != nil {
		return false
	}
	if v, ok := snap["fixture"]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case string:
			return strings.EqualFold(t, "true") || t == "1"
		}
	}
	return false
}

func decorateCleanupCandidate(item *cleanupCandidate) {
	if item == nil {
		return
	}
	item.IsFixture = cleanupCandidateIsFixture(*item)
	if item.IsFixture {
		item.Provenance = "demo"
		// Fixtures never claim continuous telemetry coverage.
		item.EvidenceComplete = false
		summaryLower := strings.ToLower(item.EvidenceSummary)
		claimsComplete := strings.Contains(summaryLower, "complete") && !strings.Contains(summaryLower, "incomplete")
		if strings.TrimSpace(item.EvidenceSummary) == "" || claimsComplete {
			item.EvidenceSummary = "Incomplete evidence (demo fixture): continuous attachment/activity telemetry is not available."
		}
		item.Reason = cleanupCandidateReason(item.ResourceType, item.EvidenceWindowDays, false)
		return
	}
	if !item.EvidenceComplete && cleanupReasonClaimsContinuous(item.Reason) {
		item.Reason = cleanupCandidateReason(item.ResourceType, item.EvidenceWindowDays, false)
	}
	if item.CloudAccountID != nil && *item.CloudAccountID > 0 && item.CleanupRunID != nil && *item.CleanupRunID > 0 {
		item.Provenance = "linked"
		return
	}
	item.Provenance = "legacy_unlinked"
}

func cleanupReasonClaimsContinuous(reason string) bool {
	lower := strings.ToLower(reason)
	return strings.Contains(lower, "continuously unattached") ||
		strings.Contains(lower, "unassociated for evidence window") ||
		strings.Contains(lower, "continuously ") ||
		(strings.Contains(lower, "for ") && strings.Contains(lower, " days") && !strings.Contains(lower, "has not been verified"))
}

func cleanupFixtureSQLExclude(alias string) string {
	colDisplay := "display_name"
	colResource := "resource_id"
	colSnap := "snapshot_json"
	if alias != "" {
		colDisplay = alias + ".display_name"
		colResource = alias + ".resource_id"
		colSnap = alias + ".snapshot_json"
	}
	return fmt.Sprintf(` AND %s NOT LIKE '%%[FIXTURE]%%' AND LOWER(%s) NOT LIKE '%%demo%%' AND COALESCE(%s,'') NOT ILIKE '%%"fixture":true%%' AND COALESCE(%s,'') NOT ILIKE '%%"fixture": true%%'`, colDisplay, colResource, colSnap, colSnap)
}

func cleanupFixtureSQLInclude(alias string) string {
	colDisplay := "display_name"
	colResource := "resource_id"
	colSnap := "snapshot_json"
	if alias != "" {
		colDisplay = alias + ".display_name"
		colResource = alias + ".resource_id"
		colSnap = alias + ".snapshot_json"
	}
	return fmt.Sprintf(` AND (%s LIKE '%%[FIXTURE]%%' OR LOWER(%s) LIKE '%%demo%%' OR COALESCE(%s,'') ILIKE '%%"fixture":true%%' OR COALESCE(%s,'') ILIKE '%%"fixture": true%%')`, colDisplay, colResource, colSnap, colSnap)
}

// listCleanupDemoCandidates returns only fixture/demo candidates for sample-resources preview.
func listCleanupDemoCandidates(projectID int, environment string, limit int) ([]cleanupCandidate, error) {
	if DB == nil || projectID <= 0 {
		return nil, errCleanupInvalid
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args := []interface{}{projectID}
	q := `SELECT id, project_id, environment, provider, account_id, cloud_account_id, cleanup_run_id, region, resource_type, resource_id, display_name,
		rule_id, rule_version, reason, evidence_window_days, evidence_complete, evidence_summary, dependency_coverage,
		owner_name, owner_user_id, estimated_cost_monthly, cost_currency, cost_confidence, review_state, keep_until,
		inventory_resource_id, snapshot_json, created_at, updated_at
		FROM cleanup_candidates WHERE project_id = $1` + cleanupFixtureSQLInclude("")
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
	defer func() { _ = rows.Close() }()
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

func cleanupHasSafetyAck(confirmations []string, keys ...string) bool {
	set := map[string]bool{}
	for _, c := range confirmations {
		set[strings.ToLower(strings.TrimSpace(c))] = true
	}
	for _, key := range keys {
		if !set[strings.ToLower(strings.TrimSpace(key))] {
			return false
		}
	}
	return true
}

func upsertCleanupCandidate(item cleanupCandidate) (cleanupCandidate, bool, error) {
	if DB == nil || item.ProjectID <= 0 || strings.TrimSpace(item.ResourceID) == "" || strings.TrimSpace(item.RuleID) == "" {
		return item, false, errCleanupInvalid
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
				snapshot_json=$15, cloud_account_id=COALESCE($16, cloud_account_id),
				cleanup_run_id=COALESCE($17, cleanup_run_id), updated_at=CURRENT_TIMESTAMP
			WHERE id=$1`,
			existingID, item.ProjectID, item.Environment, item.DisplayName, item.Reason, item.EvidenceWindowDays,
			item.EvidenceComplete, item.EvidenceSummary, item.DependencyCoverage, item.OwnerName,
			item.EstimatedCostMonthly, item.CostCurrency, item.CostConfidence, item.InventoryResourceID, item.SnapshotJSON,
			item.CloudAccountID, item.CleanupRunID,
		)
		if err != nil {
			return item, false, err
		}
		updated, gerr := getCleanupCandidateOrBare(existingID)
		return updated, false, gerr
	}

	err := DB.QueryRow(`
		INSERT INTO cleanup_candidates (
			project_id, environment, provider, account_id, region, resource_type, resource_id, display_name,
			rule_id, rule_version, reason, evidence_window_days, evidence_complete, evidence_summary,
			dependency_coverage, owner_name, owner_user_id, estimated_cost_monthly, cost_currency, cost_confidence,
			review_state, inventory_resource_id, snapshot_json, cloud_account_id, cleanup_run_id
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25
		) RETURNING id`,
		item.ProjectID, item.Environment, item.Provider, item.AccountID, item.Region, item.ResourceType, item.ResourceID,
		item.DisplayName, item.RuleID, item.RuleVersion, item.Reason, item.EvidenceWindowDays, item.EvidenceComplete,
		item.EvidenceSummary, item.DependencyCoverage, item.OwnerName, item.OwnerUserID, item.EstimatedCostMonthly,
		item.CostCurrency, item.CostConfidence, item.ReviewState, item.InventoryResourceID, item.SnapshotJSON,
		item.CloudAccountID, item.CleanupRunID,
	).Scan(&item.ID)
	if err != nil {
		return item, false, err
	}
	created, gerr := getCleanupCandidateOrBare(item.ID)
	return created, true, gerr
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
	defer func() { _ = rows.Close() }()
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
	defer func() { _ = rows.Close() }()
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
	if err == nil {
		if cand, gerr := getCleanupCandidate(id); gerr == nil && cand != nil {
			recordCleanupActivity(cand.ProjectID, id, 0, 0, "state_transition", cleanupFirstNonEmpty(reason, "Marked ineligible"))
			invalidateCleanupPlansForCandidate(cand.ProjectID, id, cleanupFirstNonEmpty(reason, "Candidate became ineligible"))
		}
	}
	return err
}

func invalidateCleanupPlansForCandidate(projectID, candidateID int, reason string) {
	if DB == nil || projectID <= 0 || candidateID <= 0 {
		return
	}
	plans, err := listCleanupRetirementPlans(projectID, "", 100)
	if err != nil {
		return
	}
	for _, plan := range plans {
		switch plan.Status {
		case cleanupPlanAwaitingApproval, cleanupPlanApproved, cleanupPlanScheduled, cleanupPlanRechecking:
		default:
			continue
		}
		includes := false
		for _, cid := range plan.CandidateIDs {
			if cid == candidateID {
				includes = true
				break
			}
		}
		if !includes {
			continue
		}
		_ = updateCleanupPlanStatus(plan.ID, cleanupPlanInvalidated)
		recordCleanupActivity(projectID, candidateID, plan.ID, 0, "plan_invalidated", reason)
	}
}

func updateCleanupCandidateStateOptimistic(id int, expectedUpdatedAt time.Time, state string, ownerName string, ownerUserID *int, keepUntil *time.Time) error {
	if DB == nil || id <= 0 || state == "" {
		return errCleanupInvalid
	}
	res, err := DB.Exec(`
		UPDATE cleanup_candidates SET
			review_state=$2, owner_name=COALESCE(NULLIF($3,''), owner_name),
			owner_user_id=COALESCE($4, owner_user_id), keep_until=$5, updated_at=CURRENT_TIMESTAMP
		WHERE id=$1 AND updated_at = $6`,
		id, state, ownerName, ownerUserID, keepUntil, expectedUpdatedAt)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: this candidate changed since you loaded it — refresh and try again", errCleanupBlocked)
	}
	return nil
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
	plan.ExecutionMode = cleanupExecutionMode()
	for _, cid := range plan.CandidateIDs {
		if c, err := getCleanupCandidate(cid); err == nil && c != nil {
			plan.Candidates = append(plan.Candidates, *c)
			if plan.RecoveryLimits == "" {
				plan.RecoveryLimits = cleanupRecoveryLimitsForType(c.ResourceType)
			} else if !strings.Contains(plan.RecoveryLimits, cleanupRecoveryLimitsForType(c.ResourceType)) {
				plan.RecoveryLimits += " " + cleanupRecoveryLimitsForType(c.ResourceType)
			}
		}
	}
	if atts, err := listCleanupExecutionAttempts(plan.ID); err == nil {
		plan.ExecutionAttempts = atts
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
	defer func() { _ = rows.Close() }()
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

func updateCleanupPlanStatus(id int, status string) error {
	if DB == nil || id <= 0 || status == "" {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`UPDATE cleanup_retirement_plans SET status=$2, updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, status)
	return err
}

// claimCleanupPlanForExecution CAS-locks a plan into rechecking so concurrent executes cannot both run deletes.
func claimCleanupPlanForExecution(id int) error {
	if DB == nil || id <= 0 {
		return errCleanupInvalid
	}
	res, err := DB.Exec(`
		UPDATE cleanup_retirement_plans
		SET status=$2, updated_at=CURRENT_TIMESTAMP
		WHERE id=$1 AND status IN ($3,$4,$5)`,
		id, cleanupPlanRechecking, cleanupPlanApproved, cleanupPlanScheduled, cleanupPlanPartial,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: this plan is already executing or is not eligible for execution", errCleanupBlocked)
	}
	return nil
}

func cleanupSuccessfulAttemptByCandidate(planID int) map[int]cleanupExecutionAttempt {
	out := map[int]cleanupExecutionAttempt{}
	atts, err := listCleanupExecutionAttempts(planID)
	if err != nil {
		return out
	}
	for _, att := range atts {
		if att.Status == cleanupAttemptSucceeded || att.Status == cleanupAttemptSimulated {
			out[att.CandidateID] = att
		}
	}
	return out
}

func markCleanupPlanApproved(id, approverUserID int, approvedAt time.Time) error {
	if DB == nil || id <= 0 || approverUserID <= 0 {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		UPDATE cleanup_retirement_plans
		SET status=$2, approver_user_id=$3, approved_at=$4, updated_at=CURRENT_TIMESTAMP
		WHERE id=$1`, id, cleanupPlanApproved, approverUserID, approvedAt)
	return err
}

func updateCleanupPlanSavingsState(id int, state string, verifiedMonthly *float64) error {
	if DB == nil || id <= 0 || state == "" {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		UPDATE cleanup_retirement_plans
		SET savings_state=$2, verified_monthly=$3, updated_at=CURRENT_TIMESTAMP
		WHERE id=$1`, id, state, verifiedMonthly)
	return err
}

func insertCleanupExecutionAttempt(att cleanupExecutionAttempt) cleanupExecutionAttempt {
	if DB == nil {
		return att
	}
	if att.Status == "" {
		att.Status = cleanupAttemptQueued
	}
	if att.Mode == "" {
		att.Mode = cleanupExecutionMode()
	}
	if att.IntentJSON == "" {
		att.IntentJSON = "{}"
	}
	if att.ResultJSON == "" {
		att.ResultJSON = "{}"
	}
	now := time.Now().UTC()
	att.StartedAt = &now
	_ = DB.QueryRow(`
		INSERT INTO cleanup_execution_attempts (
			plan_id, candidate_id, resource_id, resource_type, status, mode, provider_op_id,
			intent_json, result_json, error, recovery_note, verified_absent, actor_user_id, started_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING id, created_at`,
		att.PlanID, att.CandidateID, att.ResourceID, att.ResourceType, att.Status, att.Mode, att.ProviderOpID,
		att.IntentJSON, att.ResultJSON, att.Error, att.RecoveryNote, att.VerifiedAbsent, att.ActorUserID, att.StartedAt,
	).Scan(&att.ID, &att.CreatedAt)
	return att
}

func touchCleanupExecutionAttempt(id int, status, opID, resultJSON string, verified bool, started, finished *time.Time) error {
	if DB == nil || id <= 0 {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		UPDATE cleanup_execution_attempts SET
			status=$2, provider_op_id=COALESCE(NULLIF($3,''), provider_op_id),
			result_json=COALESCE(NULLIF($4,''), result_json), verified_absent=$5,
			started_at=COALESCE($6, started_at), finished_at=COALESCE($7, finished_at)
		WHERE id=$1`, id, status, opID, resultJSON, verified, started, finished)
	return err
}

func finishCleanupExecutionAttempt(id int, status, opID, resultJSON, errMsg string, verified bool, finished time.Time) error {
	if DB == nil || id <= 0 {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		UPDATE cleanup_execution_attempts SET
			status=$2, provider_op_id=$3, result_json=$4, error=$5, verified_absent=$6, finished_at=$7
		WHERE id=$1`, id, status, opID, resultJSON, errMsg, verified, finished)
	return err
}

func getCleanupExecutionAttempt(id int) (*cleanupExecutionAttempt, error) {
	if DB == nil || id <= 0 {
		return nil, errCleanupNotFound
	}
	var att cleanupExecutionAttempt
	var actor sql.NullInt64
	var started, finished sql.NullTime
	err := DB.QueryRow(`
		SELECT id, plan_id, candidate_id, resource_id, resource_type, status, mode, provider_op_id,
			intent_json, result_json, error, recovery_note, verified_absent, actor_user_id, started_at, finished_at, created_at
		FROM cleanup_execution_attempts WHERE id=$1`, id,
	).Scan(
		&att.ID, &att.PlanID, &att.CandidateID, &att.ResourceID, &att.ResourceType, &att.Status, &att.Mode, &att.ProviderOpID,
		&att.IntentJSON, &att.ResultJSON, &att.Error, &att.RecoveryNote, &att.VerifiedAbsent, &actor, &started, &finished, &att.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, errCleanupNotFound
	}
	if err != nil {
		return nil, err
	}
	if actor.Valid {
		v := int(actor.Int64)
		att.ActorUserID = &v
	}
	if started.Valid {
		t := started.Time
		att.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		att.FinishedAt = &t
	}
	return &att, nil
}

func listCleanupExecutionAttempts(planID int) ([]cleanupExecutionAttempt, error) {
	if DB == nil || planID <= 0 {
		return nil, errCleanupInvalid
	}
	rows, err := DB.Query(`
		SELECT id FROM cleanup_execution_attempts WHERE plan_id=$1 ORDER BY id`, planID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]cleanupExecutionAttempt, 0)
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		att, err := getCleanupExecutionAttempt(id)
		if err != nil {
			continue
		}
		out = append(out, *att)
	}
	return out, rows.Err()
}

func confirmCleanupSafetyChecks(candidateID int, confirmations []string, actorUserID int) error {
	if DB == nil || candidateID <= 0 {
		return errCleanupInvalid
	}
	deps, err := listCleanupDependencyChecks(candidateID)
	if err != nil {
		return err
	}
	set := map[string]bool{}
	for _, c := range confirmations {
		set[strings.ToLower(strings.TrimSpace(c))] = true
	}
	changed := false
	for i := range deps {
		key := strings.ToLower(deps[i].CheckKey)
		if key == "iac" && (set["iac_unmanaged"] || set["iac_confirmed"]) {
			deps[i].Status = cleanupDepPassed
			deps[i].Detail = "Operator confirmed resource is not IaC-managed (or change applied in source of truth)."
			changed = true
		}
		if key == "activity" && (set["activity_reviewed"] || set["activity_confirmed"]) {
			// Operator acknowledgement is recorded, but incomplete evidence must not become Passed.
			complete := false
			if cand, cerr := getCleanupCandidate(candidateID); cerr == nil && cand != nil {
				complete = cand.EvidenceComplete
			}
			if complete {
				deps[i].Status = cleanupDepPassed
				deps[i].Detail = "Operator reviewed activity evidence for a complete observation window."
			} else {
				deps[i].Status = cleanupDepUnknown
				deps[i].Detail = "Operator acknowledged activity review, but continuous telemetry for the full evidence window remains incomplete — not a pass."
			}
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := replaceCleanupDependencyChecks(candidateID, deps); err != nil {
		return err
	}
	if cand, err := getCleanupCandidate(candidateID); err == nil && cand != nil {
		labels := make([]string, 0, len(confirmations))
		for _, c := range confirmations {
			labels = append(labels, cleanupSafetyAckLabel(c))
		}
		recordCleanupActivity(cand.ProjectID, candidateID, 0, actorUserID, "safety_confirmed", strings.Join(labels, "; "))
	}
	return nil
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

func listCleanupActivity(projectID, candidateID, planID, limit int) ([]cleanupActivityItem, error) {
	if DB == nil {
		return nil, errCleanupInvalid
	}
	if limit <= 0 {
		limit = 50
	}
	args := []interface{}{}
	q := `SELECT id, project_id, candidate_id, plan_id, actor_user_id, action, summary, created_at FROM cleanup_activity WHERE 1=1`
	if projectID > 0 {
		args = append(args, projectID)
		q += fmt.Sprintf(` AND project_id=$%d`, len(args))
	}
	if candidateID > 0 {
		args = append(args, candidateID)
		q += fmt.Sprintf(` AND candidate_id=$%d`, len(args))
	}
	if planID > 0 {
		args = append(args, planID)
		q += fmt.Sprintf(` AND plan_id=$%d`, len(args))
	}
	args = append(args, limit)
	q += fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d`, len(args))
	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]cleanupActivityItem, 0)
	for rows.Next() {
		var item cleanupActivityItem
		var cand, plan, actor sql.NullInt64
		if err := rows.Scan(&item.ID, &item.ProjectID, &cand, &plan, &actor, &item.Action, &item.Summary, &item.CreatedAt); err != nil {
			return nil, err
		}
		if cand.Valid {
			v := int(cand.Int64)
			item.CandidateID = &v
		}
		if plan.Valid {
			v := int(plan.Int64)
			item.PlanID = &v
		}
		if actor.Valid {
			v := int(actor.Int64)
			item.ActorUserID = &v
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func cancelCleanupPlan(planID, actorUserID int) (*cleanupRetirementPlan, error) {
	plan, err := getCleanupRetirementPlan(planID)
	if err != nil || plan == nil {
		return nil, errCleanupNotFound
	}
	switch plan.Status {
	case cleanupPlanCompleted, cleanupPlanCancelled:
		return nil, fmt.Errorf("%w: plan is already %s", errCleanupBlocked, cleanupPlanStatusLabel(plan.Status))
	case cleanupPlanExecuting:
		return nil, fmt.Errorf("%w: cannot cancel while execution is in progress", errCleanupBlocked)
	}
	if err := updateCleanupPlanStatus(plan.ID, cleanupPlanCancelled); err != nil {
		return nil, err
	}
	recordCleanupActivity(plan.ProjectID, 0, plan.ID, actorUserID, "plan_cancelled", "Retirement plan cancelled.")
	return getCleanupRetirementPlan(plan.ID)
}

func bulkCleanupCandidateDecision(projectID int, candidateIDs []int, decision, ownerName, reason string, actorUserID int) (int, error) {
	if DB == nil || projectID <= 0 || len(candidateIDs) == 0 {
		return 0, errCleanupInvalid
	}
	decision = strings.ToLower(strings.TrimSpace(decision))
	updated := 0
	for _, id := range candidateIDs {
		cand, err := getCleanupCandidate(id)
		if err != nil || cand == nil || cand.ProjectID != projectID {
			continue
		}
		next := cand.ReviewState
		switch decision {
		case cleanupDecisionAssign:
			if strings.TrimSpace(ownerName) == "" {
				continue
			}
			next = cleanupCandOwnerReview
		case cleanupDecisionInvestigate:
			next = cleanupCandInvestigating
		default:
			continue
		}
		ownerID := &actorUserID
		if err := updateCleanupCandidateState(id, next, ownerName, ownerID, nil); err != nil {
			continue
		}
		_ = recordCleanupDecision(id, decision, reason, nil, actorUserID)
		recordCleanupActivity(projectID, id, 0, actorUserID, "decision_"+decision, reason)
		notifyCleanupOwnerReview(cand, ownerName, actorUserID)
		updated++
	}
	return updated, nil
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
