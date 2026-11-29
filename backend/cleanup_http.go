package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func cleanupHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	rest := cleanupRouteRest(r.URL.Path)

	switch {
	case rest == "" || rest == "summary":
		serveCleanupHome(w, r, userID)
	case rest == "accounts":
		serveCleanupAccounts(w, r, userID)
	case rest == "runs":
		serveCleanupRuns(w, r, userID)
	case strings.HasPrefix(rest, "runs/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "runs/"))
		serveCleanupRunDetail(w, r, userID, id)
	case rest == "scan":
		serveCleanupScan(w, r, userID)
	case rest == "decommission":
		serveCleanupDecommission(w, r, userID)
	case rest == "seed-fixtures":
		serveCleanupSeedFixtures(w, r, userID)
	case rest == "candidates":
		serveCleanupCandidates(w, r, userID)
	case rest == "candidates/bulk-decision":
		serveCleanupCandidatesBulkDecision(w, r, userID)
	case strings.HasPrefix(rest, "candidates/") && strings.HasSuffix(rest, "/decision"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "candidates/"), "/decision"))
		serveCleanupCandidateDecision(w, r, userID, id)
	case strings.HasPrefix(rest, "candidates/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "candidates/"))
		serveCleanupCandidateDetail(w, r, userID, id)
	case rest == "plans":
		serveCleanupPlans(w, r, userID)
	case strings.HasPrefix(rest, "plans/") && strings.HasSuffix(rest, "/preflight"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "plans/"), "/preflight"))
		serveCleanupPlanPreflight(w, r, userID, id)
	case strings.HasPrefix(rest, "plans/") && strings.HasSuffix(rest, "/approve"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "plans/"), "/approve"))
		serveCleanupPlanApprove(w, r, userID, id)
	case strings.HasPrefix(rest, "plans/") && strings.HasSuffix(rest, "/execute"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "plans/"), "/execute"))
		serveCleanupPlanExecute(w, r, userID, id)
	case strings.HasPrefix(rest, "plans/") && strings.HasSuffix(rest, "/verify-savings"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "plans/"), "/verify-savings"))
		serveCleanupPlanVerifySavings(w, r, userID, id)
	case strings.HasPrefix(rest, "plans/") && strings.HasSuffix(rest, "/cancel"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "plans/"), "/cancel"))
		serveCleanupPlanCancel(w, r, userID, id)
	case rest == "schedules":
		serveCleanupSchedules(w, r, userID)
	case strings.HasPrefix(rest, "plans/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "plans/"))
		serveCleanupPlanDetail(w, r, userID, id)
	default:
		writeAPIError(w, r, http.StatusNotFound, "Unknown cleanup route.", nil)
	}
}

func cleanupRouteRest(path string) string {
	path = strings.Trim(path, "/")
	for _, prefix := range []string{"api/devops/cleanup/", "api/cleanup/", "api/devops/cleanup", "api/cleanup"} {
		if strings.HasPrefix(path, strings.TrimSuffix(prefix, "/")) {
			rest := strings.TrimPrefix(path, strings.TrimSuffix(prefix, "/"))
			return strings.Trim(rest, "/")
		}
	}
	return path
}

func serveCleanupHome(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
	if projectID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "project_id is required.", errCleanupInvalid)
		return
	}
	if !userCanAccessCleanupProject(userID, projectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	environment := strings.TrimSpace(r.URL.Query().Get("environment"))
	demoMode := strings.EqualFold(r.URL.Query().Get("demo"), "1") || strings.EqualFold(r.URL.Query().Get("demo"), "true")
	summary, err := summarizeCleanup(projectID, environment)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Cleanup summary could not be loaded.", err)
		return
	}
	summary.DemoMode = demoMode
	accounts, _ := listCleanupAccountOptions(projectID, userID)
	summary.AccountsAvailable = len(accounts)
	healthy := 0
	for _, a := range accounts {
		st := strings.ToLower(a.Status)
		if st != "disabled" && st != "error" {
			healthy++
		}
	}
	summary.AccountsHealthy = healthy
	if summary.AccountsAvailable == 0 {
		summary.InventoryCoverage = "no_accounts"
		summary.InventoryNote = "No onboarded cloud accounts are available for this project. Connect an account before running a cleanup scan."
	}
	candidates, _ := listCleanupCandidatesFiltered(projectID, environment, "", 0, 25)
	demoOnly, _ := listCleanupDemoCandidates(projectID, environment, 25)
	// Sample fixtures stay in demo_candidates only — never mixed into operational candidate lists or scorecards.
	plans, _ := listCleanupRetirementPlans(projectID, environment, 10)
	runs, _ := listCleanupRuns(projectID, environment, 10)
	charts := buildCleanupCharts(projectID, environment)
	execLabel := "Execution disabled"
	if !cleanupExecutionDisabled() {
		if cleanupExecutionMode() == "live" && cleanupLiveDeleteEnabled() {
			execLabel = "Live execution enabled"
		} else {
			execLabel = "Simulation only"
		}
	}
	note := "Potentially unused is evidence for review, not permission to delete. Sample resources are shown separately when enabled and stay out of operational scorecards."
	if !demoMode && len(demoOnly) > 0 {
		note = "Potentially unused is evidence for review, not permission to delete. Turn on Show sample resources to preview samples (still excluded from scorecards)."
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"summary":             summary,
		"candidates":          candidates,
		"demo_candidates":     demoOnly,
		"plans":               plans,
		"runs":                runs,
		"accounts":            accounts,
		"charts":              charts,
		"execution_disabled":  cleanupExecutionDisabled(),
		"execution_mode":      cleanupExecutionMode(),
		"execution_status":    execLabel,
		"demo_mode":           demoMode,
		"schedule_available":  true,
		"note":                note,
	})
}

func serveCleanupAccounts(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
	if projectID <= 0 || !userCanAccessCleanupProject(userID, projectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	accounts, err := listCleanupAccountOptions(projectID, userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Cloud accounts could not be loaded.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"accounts": accounts})
}

func serveCleanupRuns(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		if projectID <= 0 || !userCanAccessCleanupProject(userID, projectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
			return
		}
		runs, err := listCleanupRuns(projectID, r.URL.Query().Get("environment"), 50)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Runs could not be loaded.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"runs": runs})
	case http.MethodPost:
		var body struct {
			ProjectID          int      `json:"project_id"`
			Environment        string   `json:"environment"`
			CloudAccountIDs    []int    `json:"cloud_account_ids"`
			Regions            []string `json:"regions"`
			Rules              []string `json:"rules"`
			EvidenceWindowDays int      `json:"evidence_window_days"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
			return
		}
		if body.ProjectID <= 0 || !userCanAccessCleanupProject(userID, body.ProjectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
			return
		}
		if !requireCleanupMutation(w, r, userID, body.ProjectID) {
			return
		}
		if len(body.CloudAccountIDs) == 0 {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Select at least one onboarded cloud account.", errCleanupInvalid)
			return
		}
		if len(body.Regions) == 0 {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Select at least one region.", errCleanupInvalid)
			return
		}
		run, err := createAndExecuteCleanupRun(body.ProjectID, body.Environment, body.CloudAccountIDs, body.Regions, body.Rules, body.EvidenceWindowDays, userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Cleanup run could not be started.", err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]interface{}{"run": run, "execution_disabled": cleanupExecutionDisabled()})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveCleanupRunDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	run, err := getCleanupRun(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Run not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, run.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	candidates, _ := listCleanupCandidatesFiltered(run.ProjectID, run.Environment, "", run.ID, 100)
	writeJSON(w, http.StatusOK, map[string]interface{}{"run": run, "candidates": candidates})
}

func serveCleanupScan(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		ProjectID   int    `json:"project_id"`
		Environment string `json:"environment"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
		return
	}
	if body.ProjectID <= 0 || !userCanAccessCleanupProject(userID, body.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, body.ProjectID) {
		return
	}
	created, note, err := discoverCleanupCandidates(body.ProjectID, body.Environment)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Discovery scan failed.", err)
		return
	}
	recordCleanupActivity(body.ProjectID, 0, 0, userID, "scan", note)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"created_or_updated": created,
		"note":               note,
		"inventory_coverage": "see summary",
	})
}

func serveCleanupSeedFixtures(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		ProjectID   int    `json:"project_id"`
		Environment string `json:"environment"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
		return
	}
	if body.ProjectID <= 0 || !userCanAccessCleanupProject(userID, body.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, body.ProjectID) {
		return
	}
	n, err := seedCleanupDemoCandidates(body.ProjectID, body.Environment)
	if err != nil {
		writeAPIError(w, r, http.StatusConflict, "Sample resources are not available in this environment.", err)
		return
	}
	recordCleanupActivity(body.ProjectID, 0, 0, userID, "seed_fixtures", "Loaded sample resources.")
	writeJSON(w, http.StatusOK, map[string]interface{}{"seeded": n})
}

func serveCleanupCandidates(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
	if projectID <= 0 || !userCanAccessCleanupProject(userID, projectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	environment := strings.TrimSpace(r.URL.Query().Get("environment"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	runID, _ := strconv.Atoi(r.URL.Query().Get("cleanup_run_id"))
	includeDemo := strings.EqualFold(r.URL.Query().Get("demo"), "1") || strings.EqualFold(r.URL.Query().Get("demo"), "true")
	var items []cleanupCandidate
	var err error
	if includeDemo {
		items, err = listCleanupDemoCandidates(projectID, environment, 100)
	} else {
		items, err = listCleanupCandidatesFiltered(projectID, environment, state, runID, 100)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Candidates could not be loaded.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"candidates": items, "demo_mode": includeDemo})
}

func serveCleanupCandidateDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	item, err := getCleanupCandidate(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Candidate not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	activity, _ := listCleanupActivity(item.ProjectID, item.ID, 0, 40)
	linkedPlans := make([]cleanupRetirementPlan, 0)
	if plans, err := listCleanupRetirementPlans(item.ProjectID, item.Environment, 50); err == nil {
		for _, p := range plans {
			for _, cid := range p.CandidateIDs {
				if cid == item.ID {
					linkedPlans = append(linkedPlans, p)
					break
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"candidate":            item,
		"activity":             activity,
		"linked_plans":         linkedPlans,
		"retirement_readiness": buildCleanupRetirementReadiness(item, linkedPlans),
	})
}

func serveCleanupCandidatesBulkDecision(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		ProjectID    int    `json:"project_id"`
		CandidateIDs []int  `json:"candidate_ids"`
		Decision     string `json:"decision"`
		OwnerName    string `json:"owner_name"`
		Reason       string `json:"reason"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
		return
	}
	if body.ProjectID <= 0 || !userCanAccessCleanupProject(userID, body.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, body.ProjectID) {
		return
	}
	n, err := bulkCleanupCandidateDecision(body.ProjectID, body.CandidateIDs, body.Decision, body.OwnerName, body.Reason, userID)
	if err != nil {
		writeAPIError(w, r, http.StatusUnprocessableEntity, err.Error(), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"updated": n})
}

func serveCleanupCandidateDecision(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	item, err := getCleanupCandidate(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Candidate not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, item.ProjectID) {
		return
	}
	var body struct {
		Decision             string   `json:"decision"`
		Reason               string   `json:"reason"`
		OwnerName            string   `json:"owner_name"`
		ReviewDays           int      `json:"review_days"`
		ReviewUntil          string   `json:"review_until"`
		ExpectedUpdatedAt    string   `json:"expected_updated_at"`
		SafetyConfirmations  []string `json:"safety_confirmations"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
		return
	}
	decision := strings.ToLower(strings.TrimSpace(body.Decision))
	var keepUntil *time.Time
	if body.ReviewUntil != "" {
		if t, parseErr := time.Parse(time.RFC3339, body.ReviewUntil); parseErr == nil {
			keepUntil = &t
		}
	} else if body.ReviewDays > 0 {
		t := time.Now().UTC().Add(time.Duration(body.ReviewDays) * 24 * time.Hour)
		keepUntil = &t
	}

	nextState := item.ReviewState
	switch decision {
	case cleanupDecisionKeep:
		nextState = cleanupCandKept
		if keepUntil == nil {
			// Keep without review date is allowed; expiry returns to review later via worker.
		}
	case cleanupDecisionInvestigate:
		nextState = cleanupCandInvestigating
	case cleanupDecisionAssign:
		nextState = cleanupCandOwnerReview
		if strings.TrimSpace(body.OwnerName) == "" {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Owner name is required when assigning.", errCleanupInvalid)
			return
		}
	case cleanupDecisionRetire:
		if item.IsFixture || cleanupCandidateIsFixture(*item) {
			writeAPIError(w, r, http.StatusConflict, "Sample resources cannot enter retirement or execution. Use Show sample resources for review only.", errCleanupBlocked)
			return
		}
		if strings.TrimSpace(body.OwnerName) == "" && strings.TrimSpace(item.OwnerName) == "" {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Owner is required before proposing retirement.", errCleanupInvalid)
			return
		}
		if !cleanupHasSafetyAck(body.SafetyConfirmations, "iac_unmanaged") && !cleanupHasSafetyAck(body.SafetyConfirmations, "iac_confirmed") {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "IaC acknowledgement is required before proposing retirement.", errCleanupInvalid)
			return
		}
		if !cleanupHasSafetyAck(body.SafetyConfirmations, "activity_reviewed") && !cleanupHasSafetyAck(body.SafetyConfirmations, "activity_confirmed") {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Activity acknowledgement is required before proposing retirement.", errCleanupInvalid)
			return
		}
		if !cleanupHasSafetyAck(body.SafetyConfirmations, "irreversible_effect") && !cleanupHasSafetyAck(body.SafetyConfirmations, "irreversibility_ack") {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Irreversible-effect acknowledgement is required before proposing retirement.", errCleanupInvalid)
			return
		}
		_ = confirmCleanupSafetyChecks(id, body.SafetyConfirmations, userID)
		if refreshed, rerr := getCleanupCandidate(id); rerr == nil && refreshed != nil {
			item = refreshed
		}
		if item.DependencyCoverage == cleanupDepBlocked {
			writeAPIError(w, r, http.StatusConflict, "Blocked dependency checks prevent proposing retirement.", errCleanupBlocked)
			return
		}
		nextState = cleanupCandRetireProposed
	default:
		writeAPIError(w, r, http.StatusUnprocessableEntity, "decision must be keep, investigate, assign, or retire.", errCleanupInvalid)
		return
	}

	ownerID := &userID
	var stateErr error
	if strings.TrimSpace(body.ExpectedUpdatedAt) != "" {
		expected, parseErr := time.Parse(time.RFC3339Nano, body.ExpectedUpdatedAt)
		if parseErr != nil {
			expected, parseErr = time.Parse(time.RFC3339, body.ExpectedUpdatedAt)
		}
		if parseErr != nil {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "expected_updated_at must be a valid timestamp.", errCleanupInvalid)
			return
		}
		stateErr = updateCleanupCandidateStateOptimistic(id, expected, nextState, body.OwnerName, ownerID, keepUntil)
	} else {
		stateErr = updateCleanupCandidateState(id, nextState, body.OwnerName, ownerID, keepUntil)
	}
	if stateErr != nil {
		status := http.StatusInternalServerError
		msg := "Decision could not be saved."
		if errors.Is(stateErr, errCleanupBlocked) {
			status = http.StatusConflict
			msg = cleanupUserFacingError(stateErr)
		}
		writeAPIError(w, r, status, msg, stateErr)
		return
	}
	_ = recordCleanupDecision(id, decision, body.Reason, keepUntil, userID)
	recordCleanupActivity(item.ProjectID, id, 0, userID, "decision_"+decision, body.Reason)
	if decision == cleanupDecisionAssign || decision == cleanupDecisionInvestigate || decision == cleanupDecisionRetire {
		updatedNotify, _ := getCleanupCandidate(id)
		notifyCleanupOwnerReview(updatedNotify, cleanupFirstNonEmpty(body.OwnerName, item.OwnerName), userID)
	}

	updated, _ := getCleanupCandidate(id)
	linkedPlans := make([]cleanupRetirementPlan, 0)
	if updated != nil {
		if plans, err := listCleanupRetirementPlans(updated.ProjectID, updated.Environment, 50); err == nil {
			for _, p := range plans {
				for _, cid := range p.CandidateIDs {
					if cid == updated.ID {
						linkedPlans = append(linkedPlans, p)
						break
					}
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"candidate":            updated,
		"retirement_readiness": buildCleanupRetirementReadiness(updated, linkedPlans),
	})
}

func serveCleanupPlans(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		if projectID <= 0 || !userCanAccessCleanupProject(userID, projectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
			return
		}
		plans, err := listCleanupRetirementPlans(projectID, r.URL.Query().Get("environment"), 50)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Plans could not be loaded.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"plans": plans, "execution_disabled": cleanupExecutionDisabled()})
	case http.MethodPost:
		var body struct {
			ProjectID            int      `json:"project_id"`
			Environment          string   `json:"environment"`
			Title                string   `json:"title"`
			Rationale            string   `json:"rationale"`
			CandidateIDs         []int    `json:"candidate_ids"`
			BackupRefs           string   `json:"backup_refs"`
			IrreversibilityAck   bool     `json:"irreversibility_ack"`
			ExecutionWindowStart string   `json:"execution_window_start"`
			ExecutionWindowEnd   string   `json:"execution_window_end"`
			SafetyConfirmations  []string `json:"safety_confirmations"`
			DependencyEvidence   string   `json:"dependency_evidence"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
			return
		}
		if body.ProjectID <= 0 || !userCanAccessCleanupProject(userID, body.ProjectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
			return
		}
		if !requireCleanupMutation(w, r, userID, body.ProjectID) {
			return
		}
		if len(body.CandidateIDs) == 0 {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Select at least one candidate.", errCleanupInvalid)
			return
		}
		if !body.IrreversibilityAck {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Irreversibility acknowledgement is required.", errCleanupInvalid)
			return
		}
		if !cleanupHasSafetyAck(body.SafetyConfirmations, "iac_unmanaged") && !cleanupHasSafetyAck(body.SafetyConfirmations, "iac_confirmed") {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "IaC acknowledgement is required to create a retirement draft.", errCleanupInvalid)
			return
		}
		if !cleanupHasSafetyAck(body.SafetyConfirmations, "activity_reviewed") && !cleanupHasSafetyAck(body.SafetyConfirmations, "activity_confirmed") {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Activity acknowledgement is required to create a retirement draft.", errCleanupInvalid)
			return
		}
		for _, cid := range body.CandidateIDs {
			_ = confirmCleanupSafetyChecks(cid, body.SafetyConfirmations, userID)
		}
		targets := make([]map[string]interface{}, 0, len(body.CandidateIDs))
		var estimated float64
		knownCosts := 0
		depEvidence := make([]string, 0)
		if strings.TrimSpace(body.DependencyEvidence) != "" {
			depEvidence = append(depEvidence, strings.TrimSpace(body.DependencyEvidence))
		}
		for _, cid := range body.CandidateIDs {
			cand, err := getCleanupCandidate(cid)
			if err != nil || cand == nil || cand.ProjectID != body.ProjectID {
				writeAPIError(w, r, http.StatusUnprocessableEntity, "Every candidate must belong to this project.", errCleanupInvalid)
				return
			}
			if cand.IsFixture || cleanupCandidateIsFixture(*cand) {
				writeAPIError(w, r, http.StatusConflict, "Sample resources cannot be included in retirement plans or execution.", errCleanupBlocked)
				return
			}
			if cand.ReviewState != cleanupCandRetireProposed && cand.ReviewState != cleanupCandOwnerReview && cand.ReviewState != cleanupCandInvestigating {
				writeAPIError(w, r, http.StatusConflict, "Candidate "+cand.ResourceID+" is not ready for a retirement plan.", errCleanupBlocked)
				return
			}
			if cand.DependencyCoverage == cleanupDepBlocked {
				writeAPIError(w, r, http.StatusConflict, "Candidate "+cand.ResourceID+" has blocked dependencies.", errCleanupBlocked)
				return
			}
			targets = append(targets, map[string]interface{}{
				"candidate_id":        cand.ID,
				"resource_id":         cand.ResourceID,
				"resource_type":       cand.ResourceType,
				"account_id":          cand.AccountID,
				"region":              cand.Region,
				"display_name":        cand.DisplayName,
				"owner_name":          cand.OwnerName,
				"evidence_complete":   cand.EvidenceComplete,
				"dependency_coverage": cand.DependencyCoverage,
				"snapshot":            cand.SnapshotJSON,
			})
			if cand.EstimatedCostMonthly != nil {
				estimated += *cand.EstimatedCostMonthly
				knownCosts++
			}
			depEvidence = append(depEvidence, cand.ResourceID+": "+cleanupDepStatusLabel(cand.DependencyCoverage))
		}
		var estimatedPtr *float64
		savingsState := cleanupSavingsNotEstimated
		// Only persist a dollar amount when every target has an estimate — never coerce missing costs to 0.
		if knownCosts == len(body.CandidateIDs) && len(body.CandidateIDs) > 0 {
			estimatedPtr = &estimated
			savingsState = cleanupSavingsEstimated
		}
		targetsJSON, _ := json.Marshal(targets)
		planHash := buildCleanupPlanHash(body.ProjectID, body.CandidateIDs, string(targetsJSON), body.Rationale)
		expires := time.Now().UTC().Add(7 * 24 * time.Hour)
		var winStart, winEnd *time.Time
		if body.ExecutionWindowStart != "" {
			if t, err := time.Parse(time.RFC3339, body.ExecutionWindowStart); err == nil {
				winStart = &t
			}
		}
		if body.ExecutionWindowEnd != "" {
			if t, err := time.Parse(time.RFC3339, body.ExecutionWindowEnd); err == nil {
				winEnd = &t
			}
		}
		title := strings.TrimSpace(body.Title)
		if title == "" {
			title = "Retirement plan"
		}
		plan, err := createCleanupRetirementPlan(cleanupRetirementPlan{
			ProjectID:            body.ProjectID,
			Environment:          body.Environment,
			Title:                title,
			Rationale:            body.Rationale,
			Status:               cleanupPlanAwaitingApproval,
			PlanHash:             planHash,
			CandidateIDs:         body.CandidateIDs,
			TargetsJSON:          string(targetsJSON),
			DependencyEvidence:   strings.Join(depEvidence, "; "),
			BackupRefs:           body.BackupRefs,
			IrreversibilityAck:   body.IrreversibilityAck,
			ExecutionWindowStart: winStart,
			ExecutionWindowEnd:   winEnd,
			OwnerUserID:          &userID,
			ExpiresAt:            &expires,
			SavingsState:         savingsState,
			EstimatedMonthly:     estimatedPtr,
			CostCurrency:         "USD",
			CreatedBy:            &userID,
		})
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Retirement plan could not be created.", err)
			return
		}
		for _, cid := range body.CandidateIDs {
			_ = updateCleanupCandidateState(cid, cleanupCandRetireProposed, "", nil, nil)
		}
		recordCleanupActivity(body.ProjectID, 0, plan.ID, userID, "plan_created", title)
		full, _ := getCleanupRetirementPlan(plan.ID)
		writeJSON(w, http.StatusCreated, map[string]interface{}{"plan": full, "execution_disabled": cleanupExecutionDisabled()})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveCleanupPlanDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	plan, err := getCleanupRetirementPlan(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Plan not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, plan.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	activity, _ := listCleanupActivity(plan.ProjectID, 0, id, 40)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"plan":               plan,
		"activity":           activity,
		"execution_disabled": cleanupExecutionDisabled(),
		"execution_mode":     cleanupExecutionMode(),
	})
}

func serveCleanupPlanPreflight(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	plan, err := getCleanupRetirementPlan(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Plan not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, plan.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, plan.ProjectID) {
		return
	}
	result, status, err := runCleanupPreflight(plan)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Preflight failed.", err)
		return
	}
	recordCleanupActivity(plan.ProjectID, 0, id, userID, "preflight", "Result: "+cleanupPlanStatusLabel(status))
	updated, _ := getCleanupRetirementPlan(id)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"preflight":          result,
		"plan":               updated,
		"execution_disabled": cleanupExecutionDisabled(),
	})
}

func serveCleanupPlanCancel(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	plan, err := getCleanupRetirementPlan(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Plan not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, plan.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, plan.ProjectID) {
		return
	}
	updated, err := cancelCleanupPlan(id, userID)
	if err != nil {
		writeAPIError(w, r, http.StatusConflict, cleanupUserFacingError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"plan": updated})
}

func serveCleanupPlanApprove(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	plan, err := getCleanupRetirementPlan(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Plan not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, plan.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, plan.ProjectID) {
		return
	}
	updated, err := approveCleanupPlan(id, userID)
	if err != nil {
		status := http.StatusConflict
		if err == errCleanupNotFound {
			status = http.StatusNotFound
		}
		writeAPIError(w, r, status, cleanupUserFacingError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"plan":               updated,
		"execution_disabled": cleanupExecutionDisabled(),
		"execution_mode":     cleanupExecutionMode(),
	})
}

func serveCleanupPlanExecute(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if cleanupExecutionDisabled() {
		writeAPIError(w, r, http.StatusConflict, "Execution is turned off until operators enable it in configuration after recovery drills.", errCleanupBlocked)
		return
	}
	plan, err := getCleanupRetirementPlan(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Plan not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, plan.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, plan.ProjectID) {
		return
	}
	capture, finish, handled := beginIdempotentPost(w, r, userID, "cleanup_execute")
	if handled {
		return
	}
	defer finish()
	w = capture
	var body struct {
		ConfirmPhrase string `json:"confirm_phrase"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body)
	if !strings.EqualFold(strings.TrimSpace(body.ConfirmPhrase), "DELETE") {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "Type DELETE to confirm execution.", errCleanupInvalid)
		return
	}
	updated, attempts, err := executeCleanupPlan(id, userID)
	if err != nil {
		status := http.StatusConflict
		if err == errCleanupNotFound {
			status = http.StatusNotFound
		}
		writeAPIError(w, r, status, cleanupUserFacingError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"plan":               updated,
		"attempts":           attempts,
		"execution_disabled": false,
		"execution_mode":     cleanupExecutionMode(),
	})
}

func serveCleanupPlanVerifySavings(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	plan, err := getCleanupRetirementPlan(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Plan not found.", err)
		return
	}
	if !userCanAccessCleanupProject(userID, plan.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, plan.ProjectID) {
		return
	}
	var body struct {
		VerifiedMonthly float64 `json:"verified_monthly"`
		Evidence        string  `json:"evidence"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
		return
	}
	updated, err := verifyCleanupPlanSavings(id, userID, body.VerifiedMonthly, body.Evidence)
	if err != nil {
		status := http.StatusConflict
		if err == errCleanupInvalid {
			status = http.StatusUnprocessableEntity
		}
		writeAPIError(w, r, status, cleanupUserFacingError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"plan": updated})
}

func serveCleanupSchedules(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		if projectID <= 0 || !userCanAccessCleanupProject(userID, projectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
			return
		}
		item, _ := getCleanupSchedule(projectID, r.URL.Query().Get("environment"))
		writeJSON(w, http.StatusOK, map[string]interface{}{"schedule": item})
	case http.MethodPost:
		var body struct {
			ProjectID          int      `json:"project_id"`
			Environment        string   `json:"environment"`
			Enabled            bool     `json:"enabled"`
			CloudAccountIDs    []int    `json:"cloud_account_ids"`
			Regions            []string `json:"regions"`
			Rules              []string `json:"rules"`
			EvidenceWindowDays int      `json:"evidence_window_days"`
			CronNote           string   `json:"cron_note"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
			return
		}
		if body.ProjectID <= 0 || !userCanAccessCleanupProject(userID, body.ProjectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
			return
		}
		if !requireCleanupMutation(w, r, userID, body.ProjectID) {
			return
		}
		item, err := upsertCleanupSchedule(body.ProjectID, body.Environment, body.Enabled, body.CloudAccountIDs, body.Regions, body.Rules, body.EvidenceWindowDays, body.CronNote, userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Schedule could not be saved.", err)
			return
		}
		recordCleanupActivity(body.ProjectID, 0, 0, userID, "schedule_upsert", fmt.Sprintf("enabled=%v", body.Enabled))
		writeJSON(w, http.StatusOK, map[string]interface{}{"schedule": item})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func userCanAccessCleanupProject(userID, projectID int) bool {
	return userCanAccessCleanupProjectAction(userID, projectID, authzRead)
}

func userCanMutateCleanupProject(userID, projectID int) bool {
	return userCanAccessCleanupProjectAction(userID, projectID, authzWrite)
}

func userCanAccessCleanupProjectAction(userID, projectID int, action authzAction) bool {
	if userID <= 0 || projectID <= 0 {
		return false
	}
	user, err := GetUserByID(userID)
	if err != nil || user == nil {
		return false
	}
	if strings.EqualFold(user.Role, "admin") {
		return true
	}
	if strings.EqualFold(user.Role, "viewer") && action != authzRead {
		return false
	}
	return catalogEnvironmentsAllowed(authzSubjectForUser(userID), projectID, nil, action)
}

func requireCleanupMutation(w http.ResponseWriter, r *http.Request, userID, projectID int) bool {
	if userCanMutateCleanupProject(userID, projectID) {
		return true
	}
	writeAPIError(w, r, http.StatusForbidden, "You can view Cleanup in this project, but you do not have permission to change records.", errCleanupDenied)
	return false
}
