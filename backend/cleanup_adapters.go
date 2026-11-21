package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func cleanupInactivityDays() int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("CLEANUP_INACTIVITY_DAYS"))); err == nil && v > 0 {
		return v
	}
	return 14
}

func cleanupExecutionDisabled() bool {
	// Dual kill-switch: off until CLEANUP_EXECUTION_ENABLED after recovery drills.
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CLEANUP_EXECUTION_ENABLED")))
	return v != "1" && v != "true" && v != "yes"
}

func cleanupDiscoveryEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CLEANUP_DISABLE_DISCOVERY")))
	return v != "1" && v != "true" && v != "yes"
}

func cleanupPilotProvider() string {
	p := strings.ToLower(strings.TrimSpace(os.Getenv("CLEANUP_PILOT_PROVIDER")))
	if p == "" {
		return "aws"
	}
	return p
}

type cleanupInventoryRow struct {
	ID          int
	Cloud       string
	AccountID   string
	AccountName string
	Environment string
	Region      string
	ServiceType string
	ResourceID  string
	DisplayName string
	Status      string
	OwnerName   string
	Purpose     string
	Lifecycle   string
}

func discoverCleanupCandidates(projectID int, environment string) (created int, note string, err error) {
	// Legacy unscoped scan — prefer manual account-scoped runs.
	created, _, note, err = discoverCleanupCandidatesScoped(projectID, environment, 0, nil, "", nil, cleanupInactivityDays())
	return created, note, err
}

func discoverCleanupCandidatesScoped(
	projectID int,
	environment string,
	runID int,
	acct *cloudAccountRecord,
	region string,
	rules []string,
	windowDays int,
) (created int, scanned int, note string, err error) {
	if DB == nil || projectID <= 0 || !cleanupDiscoveryEnabled() {
		return 0, 0, "Discovery disabled or unavailable.", errCleanupInvalid
	}
	if windowDays <= 0 {
		windowDays = cleanupInactivityDays()
	}
	provider := cleanupPilotProvider()
	accountRef := ""
	var cloudAccountID *int
	if acct != nil {
		provider = acct.Provider
		accountRef = acct.AccountID
		id := acct.ID
		cloudAccountID = &id
	}
	rows, err := loadCleanupInventoryRowsScoped(environment, provider, accountRef, region)
	if err != nil {
		return 0, 0, "Inventory could not be read for the selected account/region.", err
	}
	scanned = len(rows)
	complete := scanned > 0
	note = "Scan used cloud inventory rows for the selected account and region."
	if !complete {
		note = "Inventory empty or incomplete for this account/region — candidates were not inferred as absent."
	}
	ruleSet := map[string]bool{}
	for _, r := range rules {
		ruleSet[strings.TrimSpace(r)] = true
	}
	allowAllRules := len(ruleSet) == 0

	for _, row := range rows {
		if !cleanupRowEligible(row) {
			continue
		}
		ruleID, reason, resourceType := cleanupRuleForInventoryRow(row)
		if ruleID == "" {
			continue
		}
		if !allowAllRules && !ruleSet[ruleID] {
			continue
		}
		cost := cleanupEstimateMarginalCost(resourceType)
		snap, _ := json.Marshal(map[string]interface{}{
			"inventory_id":     row.ID,
			"status":           row.Status,
			"purpose":          row.Purpose,
			"lifecycle":        row.Lifecycle,
			"cloud_account_id": cloudAccountID,
			"cleanup_run_id":   runID,
			"scanned_at":       time.Now().UTC().Format(time.RFC3339),
		})
		invID := row.ID
		var runPtr *int
		if runID > 0 {
			runPtr = &runID
		}
		item := cleanupCandidate{
			ProjectID:            projectID,
			Environment:          cleanupFirstNonEmpty(environment, row.Environment),
			Provider:             cleanupFirstNonEmpty(row.Cloud, provider),
			AccountID:            cleanupFirstNonEmpty(row.AccountID, accountRef),
			CloudAccountID:       cloudAccountID,
			CleanupRunID:         runPtr,
			Region:               cleanupFirstNonEmpty(row.Region, region),
			ResourceType:         resourceType,
			ResourceID:           row.ResourceID,
			DisplayName:          cleanupFirstNonEmpty(row.DisplayName, row.ResourceID),
			RuleID:               ruleID,
			RuleVersion:          "1",
			Reason:               reason,
			EvidenceWindowDays:   windowDays,
			EvidenceComplete:     complete && strings.TrimSpace(row.Status) != "",
			EvidenceSummary:      cleanupEvidenceSummary(row, windowDays, complete),
			OwnerName:            row.OwnerName,
			EstimatedCostMonthly: cost,
			CostCurrency:         "USD",
			CostConfidence:       cleanupCostConfidence(cost),
			ReviewState:          cleanupCandDetected,
			InventoryResourceID:  &invID,
			SnapshotJSON:         string(snap),
		}
		saved, upsertErr := upsertCleanupCandidate(item)
		if upsertErr != nil {
			continue
		}
		checks := buildCleanupDependencyChecks(saved, row)
		_ = replaceCleanupDependencyChecks(saved.ID, checks)
		created++
	}
	return created, scanned, note, nil
}

func loadCleanupInventoryRowsScoped(environment, provider, accountRef, region string) ([]cleanupInventoryRow, error) {
	q := `
		SELECT id, cloud, account_id, account_name, environment, region, service_type, resource_id, display_name,
			status, COALESCE(owner_name,''), COALESCE(purpose,''), COALESCE(lifecycle_state,'')
		FROM cloud_resources
		WHERE LOWER(cloud) = LOWER($1)
	`
	args := []interface{}{provider}
	if strings.TrimSpace(accountRef) != "" {
		args = append(args, accountRef)
		q += fmt.Sprintf(` AND account_id = $%d`, len(args))
	}
	if strings.TrimSpace(region) != "" {
		args = append(args, region)
		q += fmt.Sprintf(` AND LOWER(region) = LOWER($%d)`, len(args))
	}
	if isConcreteCleanupEnvironment(environment) {
		args = append(args, environment)
		q += fmt.Sprintf(` AND LOWER(environment) = LOWER($%d)`, len(args))
	}
	q += ` ORDER BY updated_at DESC LIMIT 500`
	rows, err := DB.Query(q, args...)
	if err != nil {
		rows, err = DB.Query(`
			SELECT id, cloud, account_id, account_name, environment, region, service_type, resource_id, display_name,
				status, '', '', ''
			FROM cloud_resources WHERE LOWER(cloud) = LOWER($1) ORDER BY updated_at DESC LIMIT 500`, provider)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()
	out := make([]cleanupInventoryRow, 0)
	for rows.Next() {
		var row cleanupInventoryRow
		if err := rows.Scan(
			&row.ID, &row.Cloud, &row.AccountID, &row.AccountName, &row.Environment, &row.Region,
			&row.ServiceType, &row.ResourceID, &row.DisplayName, &row.Status, &row.OwnerName, &row.Purpose, &row.Lifecycle,
		); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func cleanupRowEligible(row cleanupInventoryRow) bool {
	status := strings.ToLower(row.Status)
	lifecycle := strings.ToLower(row.Lifecycle)
	purpose := strings.ToLower(row.Purpose)
	if strings.Contains(purpose, "dr") || strings.Contains(purpose, "retain") || strings.Contains(purpose, "legal hold") {
		return false
	}
	if strings.Contains(lifecycle, "protected") || strings.Contains(lifecycle, "hold") {
		return false
	}
	svc := strings.ToLower(row.ServiceType + " " + row.DisplayName + " " + row.ResourceID)
	if strings.Contains(svc, "volume") || strings.Contains(svc, "ebs") || strings.Contains(svc, "disk") {
		return strings.Contains(status, "available") || strings.Contains(status, "unattached") || status == "" || status == "unused"
	}
	if strings.Contains(svc, "elasticip") || strings.Contains(svc, "eip") || strings.Contains(svc, "static") || strings.Contains(svc, "address") {
		return strings.Contains(status, "unassociated") || strings.Contains(status, "available") || status == "" || status == "unused"
	}
	return false
}

func cleanupRuleForInventoryRow(row cleanupInventoryRow) (ruleID, reason, resourceType string) {
	svc := strings.ToLower(row.ServiceType + " " + row.DisplayName + " " + row.ResourceID)
	window := cleanupInactivityDays()
	if strings.Contains(svc, "volume") || strings.Contains(svc, "ebs") || strings.Contains(svc, "disk") {
		return cleanupRuleUnattachedVolume,
			fmt.Sprintf("Potentially unused volume — continuously unattached evidence window of %d days (configurable).", window),
			"block_volume"
	}
	if strings.Contains(svc, "elasticip") || strings.Contains(svc, "eip") || strings.Contains(svc, "static") || strings.Contains(svc, "address") {
		return cleanupRuleUnassociatedIP,
			fmt.Sprintf("Potentially unused static address — unassociated for evidence window of %d days (configurable).", window),
			"static_address"
	}
	return "", "", ""
}

func cleanupEvidenceSummary(row cleanupInventoryRow, window int, complete bool) string {
	if !complete {
		return fmt.Sprintf("Evidence incomplete: inventory scan gaps cannot establish continuous inactivity over %d days.", window)
	}
	return fmt.Sprintf("Inventory status %q observed; eligibility requires continuous inactivity for %d days and dependency review.", cleanupFirstNonEmpty(row.Status, "unknown"), window)
}

func cleanupEstimateMarginalCost(resourceType string) *float64 {
	switch resourceType {
	case "block_volume":
		v := 4.0
		return &v
	case "static_address":
		v := 3.65
		return &v
	default:
		return nil
	}
}

func cleanupCostConfidence(cost *float64) string {
	if cost == nil {
		return "unknown"
	}
	return "low"
}

func buildCleanupDependencyChecks(cand cleanupCandidate, row cleanupInventoryRow) []cleanupDependencyCheck {
	nowSource := "cloud_inventory"
	checks := []cleanupDependencyCheck{
		{
			CheckKey: "attachment",
			Label:    "Known attachments / associations",
			Status:   cleanupDepPassed,
			Detail:   "No attachment recorded in inventory status for this resource.",
			Source:   nowSource,
		},
		{
			CheckKey: "ownership",
			Label:    "Ownership",
			Status:   cleanupDepUnknown,
			Detail:   "Owner silence is not consent. Assign an owner before retirement.",
			Source:   "catalogue",
		},
		{
			CheckKey: "iac",
			Label:    "IaC management",
			Status:   cleanupDepUnknown,
			Detail:   "Unknown IaC ownership remains a blocker for execution. Prefer a change in the source of truth.",
			Source:   "iac_metadata",
		},
		{
			CheckKey: "retention",
			Label:    "Retention / legal hold",
			Status:   cleanupDepPassed,
			Detail:   "No legal hold or retention tag detected in inventory purpose/lifecycle fields.",
			Source:   nowSource,
		},
		{
			CheckKey: "activity",
			Label:    "Recent activity",
			Status:   cleanupDepUnknown,
			Detail:   "Activity signals are incomplete without continuous cloud API telemetry for the full evidence window.",
			Source:   "activity_feed",
		},
		{
			CheckKey: "ops_hold",
			Label:    "Active incident / maintenance / freeze",
			Status:   cleanupDepPassed,
			Detail:   "No active incident, maintenance window, or deployment freeze found for this project/environment.",
			Source:   "ops_catalogue",
		},
	}
	if strings.TrimSpace(row.OwnerName) != "" || cand.OwnerName != "" {
		checks[1].Status = cleanupDepPassed
		checks[1].Detail = "Owner recorded as " + cleanupFirstNonEmpty(row.OwnerName, cand.OwnerName) + "."
	}
	purpose := strings.ToLower(row.Purpose + " " + row.Lifecycle)
	if strings.Contains(purpose, "hold") || strings.Contains(purpose, "retain") || strings.Contains(purpose, "dr") {
		checks[3].Status = cleanupDepBlocked
		checks[3].Detail = "Protected/DR/retention signal present — excluded from retirement execution."
	}
	if !cand.EvidenceComplete {
		checks[4].Status = cleanupDepUnknown
		checks[0].Status = cleanupDepUnknown
		checks[0].Detail = "Attachment check inconclusive because inventory evidence is incomplete."
	}
	if blocked, detail := cleanupOpsHoldBlocked(cand.ProjectID, cand.Environment); blocked {
		checks[5].Status = cleanupDepBlocked
		checks[5].Detail = detail
	}
	return checks
}

func cleanupOpsHoldBlocked(projectID int, environment string) (bool, string) {
	if DB == nil || projectID <= 0 {
		return false, ""
	}
	var freezeCount int
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM deployment_freezes
		WHERE ends_at > NOW()
		  AND (project_id IS NULL OR project_id = $1)
		  AND (
			$2 = '' OR environment IS NULL OR environment = '' OR LOWER(environment) = LOWER($2)
		  )`, projectID, strings.TrimSpace(environment)).Scan(&freezeCount)
	if freezeCount > 0 {
		return true, "Active deployment freeze — retirement execution is blocked until the freeze ends."
	}
	var maintCount int
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM maintenance_windows
		WHERE status IN ('approved','active','in_progress')
		  AND (project_id IS NULL OR project_id = $1)
		  AND starts_at <= NOW() AND (ends_at IS NULL OR ends_at >= NOW())`, projectID).Scan(&maintCount)
	if maintCount > 0 {
		return true, "Active maintenance window linked to this project — wait until maintenance completes."
	}
	var incidentCount int
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM sre_incidents
		WHERE project_id = $1
		  AND LOWER(COALESCE(status,'')) IN ('open','investigating','mitigating','active','triggered','firing')
	`, projectID).Scan(&incidentCount)
	if incidentCount > 0 {
		return true, fmt.Sprintf("%d open incident(s) on this project — exclude until incidents close.", incidentCount)
	}
	return false, ""
}

func notifyCleanupOwnerReview(cand *cleanupCandidate, ownerName string, actorUserID int) {
	if cand == nil {
		return
	}
	msg := fmt.Sprintf("Cleanup candidate %s needs owner review (%s).", cleanupFirstNonEmpty(cand.DisplayName, cand.ResourceID), cleanupFirstNonEmpty(ownerName, "unassigned"))
	// Prefer explicit owner user id; otherwise notify the actor so the request is not silent.
	target := actorUserID
	if cand.OwnerUserID != nil && *cand.OwnerUserID > 0 {
		target = *cand.OwnerUserID
	}
	if target <= 0 {
		return
	}
	pid := cand.ProjectID
	_ = InsertUserNotification(target, nil, &pid, "resource_lifecycle", msg)
}

func buildCleanupPlanHash(projectID int, candidateIDs []int, targetsJSON, rationale string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d|%v|%s|%s", projectID, candidateIDs, targetsJSON, rationale)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func runCleanupPreflight(plan *cleanupRetirementPlan) (map[string]interface{}, string, error) {
	if plan == nil {
		return nil, "", errCleanupInvalid
	}
	blockers := make([]string, 0)
	warnings := make([]string, 0)
	targets := make([]map[string]interface{}, 0)

	for _, cid := range plan.CandidateIDs {
		cand, err := getCleanupCandidate(cid)
		if err != nil || cand == nil {
			blockers = append(blockers, fmt.Sprintf("Candidate %d missing.", cid))
			continue
		}
		if cand.ReviewState == cleanupCandKept || cand.ReviewState == cleanupCandIneligible {
			blockers = append(blockers, fmt.Sprintf("%s is %s and no longer eligible.", cand.ResourceID, cand.ReviewState))
			continue
		}
		deps, _ := listCleanupDependencyChecks(cid)
		depStatus := cand.DependencyCoverage
		for _, d := range deps {
			if d.Status == cleanupDepBlocked {
				depStatus = cleanupDepBlocked
				blockers = append(blockers, fmt.Sprintf("%s blocked by %s: %s", cand.ResourceID, d.Label, d.Detail))
			} else if d.Status == cleanupDepUnknown && depStatus != cleanupDepBlocked {
				depStatus = cleanupDepUnknown
				warnings = append(warnings, fmt.Sprintf("%s has unknown dependency coverage (%s).", cand.ResourceID, d.Label))
			}
		}
		if !cand.EvidenceComplete {
			warnings = append(warnings, fmt.Sprintf("%s evidence window is incomplete.", cand.ResourceID))
		}
		if strings.TrimSpace(cand.OwnerName) == "" && cand.OwnerUserID == nil {
			blockers = append(blockers, fmt.Sprintf("%s has unresolved ownership.", cand.ResourceID))
		}
		targets = append(targets, map[string]interface{}{
			"candidate_id":        cand.ID,
			"resource_id":         cand.ResourceID,
			"resource_type":       cand.ResourceType,
			"dependency_coverage": depStatus,
			"review_state":        cand.ReviewState,
		})
	}

	if plan.ExpiresAt != nil && time.Now().After(*plan.ExpiresAt) {
		blockers = append(blockers, "Approval/plan expired — regenerate and re-approve.")
	}
	if !plan.IrreversibilityAck {
		if cleanupExecutionDisabled() {
			warnings = append(warnings, "Irreversibility acknowledgement is required before execution.")
		} else {
			blockers = append(blockers, "Irreversibility acknowledgement is required before approval or execution.")
		}
	}
	if cleanupExecutionDisabled() {
		warnings = append(warnings, "Execution stays disabled until CLEANUP_EXECUTION_ENABLED=true after recovery drills.")
	} else {
		warnings = append(warnings, fmt.Sprintf("Execution mode=%s. Live cloud deletes also require CLEANUP_LIVE_DELETE=true.", cleanupExecutionMode()))
	}

	status := cleanupPlanAwaitingApproval
	if plan.Status == cleanupPlanApproved {
		status = cleanupPlanApproved
	}
	if len(blockers) > 0 {
		status = cleanupPlanInvalidated
	}

	result := map[string]interface{}{
		"checked_at":          time.Now().UTC().Format(time.RFC3339),
		"blockers":            blockers,
		"warnings":            warnings,
		"targets":             targets,
		"execution_disabled":  cleanupExecutionDisabled(),
		"execution_mode":      cleanupExecutionMode(),
		"live_delete":         cleanupLiveDeleteEnabled(),
		"quarantine_supported": false,
		"ready_for_approval":  len(blockers) == 0,
		"summary":             "Preflight rechecks attachments, ownership, holds, and evidence freshness. Missing safety dependencies block execution.",
	}
	raw, _ := json.Marshal(result)
	_ = updateCleanupPlanPreflight(plan.ID, string(raw), status)
	return result, status, nil
}

func seedCleanupDemoCandidates(projectID int, environment string) (int, error) {
	if DB == nil || projectID <= 0 {
		return 0, errCleanupInvalid
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
		allow := strings.ToLower(strings.TrimSpace(os.Getenv("ALLOW_CLEANUP_FIXTURES")))
		if allow != "1" && allow != "true" {
			return 0, errCleanupBlocked
		}
	}
	env := environment
	if !isConcreteCleanupEnvironment(env) {
		env = "prod"
	}
	window := cleanupInactivityDays()
	demos := []cleanupCandidate{
		{
			ProjectID: projectID, Environment: env, Provider: "aws", AccountID: "123456789012", Region: "ap-south-1",
			ResourceType: "block_volume", ResourceID: "vol-0demo0001", DisplayName: "[FIXTURE] orphan-payments-vol",
			RuleID: cleanupRuleUnattachedVolume, RuleVersion: "1",
			Reason: fmt.Sprintf("Potentially unused volume — continuously unattached for %d days (fixture).", window),
			EvidenceWindowDays: window, EvidenceComplete: true,
			EvidenceSummary: "Fixture: volume available/unattached with no attachment record in demo inventory.",
			OwnerName: "", CostCurrency: "USD", CostConfidence: "low", ReviewState: cleanupCandOwnerReview,
		},
		{
			ProjectID: projectID, Environment: env, Provider: "aws", AccountID: "123456789012", Region: "ap-south-1",
			ResourceType: "static_address", ResourceID: "eipalloc-0demo0002", DisplayName: "[FIXTURE] unused-nat-eip",
			RuleID: cleanupRuleUnassociatedIP, RuleVersion: "1",
			Reason: fmt.Sprintf("Potentially unused static address — unassociated for %d days (fixture).", window),
			EvidenceWindowDays: window, EvidenceComplete: true,
			EvidenceSummary: "Fixture: elastic IP unassociated; release may be unrecoverable.",
			OwnerName: "platform-team", CostCurrency: "USD", CostConfidence: "low", ReviewState: cleanupCandDetected,
		},
	}
	c1 := 8.0
	c2 := 3.65
	demos[0].EstimatedCostMonthly = &c1
	demos[1].EstimatedCostMonthly = &c2

	created := 0
	for _, demo := range demos {
		snap, _ := json.Marshal(map[string]string{"fixture": "true"})
		demo.SnapshotJSON = string(snap)
		saved, err := upsertCleanupCandidate(demo)
		if err != nil {
			continue
		}
		_ = replaceCleanupDependencyChecks(saved.ID, buildCleanupDependencyChecks(saved, cleanupInventoryRow{
			Status: "available", OwnerName: demo.OwnerName,
		}))
		created++
	}
	_ = insertCleanupInventorySnapshot(cleanupInventorySnapshot{
		ProjectID: projectID, Provider: "aws", AccountID: "123456789012", Region: "ap-south-1",
		Complete: true, ResourceCount: created, Version: "fixture", Note: "Seeded non-production cleanup fixtures.",
	})
	return created, nil
}

func cleanupFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
