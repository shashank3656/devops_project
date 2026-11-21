package main

import (
	"encoding/json"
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
	case rest == "scan":
		serveCleanupScan(w, r, userID)
	case rest == "seed-fixtures":
		serveCleanupSeedFixtures(w, r, userID)
	case rest == "candidates":
		serveCleanupCandidates(w, r, userID)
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
	case strings.HasPrefix(rest, "plans/") && strings.HasSuffix(rest, "/execute"):
		writeAPIError(w, r, http.StatusConflict, "Execution is disabled in MVP. Enable only after Phase 3 recovery drills (CLEANUP_EXECUTION_ENABLED).", errCleanupBlocked)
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
	summary, err := summarizeCleanup(projectID, environment)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Cleanup summary could not be loaded.", err)
		return
	}
	candidates, _ := listCleanupCandidates(projectID, environment, "", 25)
	plans, _ := listCleanupRetirementPlans(projectID, environment, 10)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"summary":               summary,
		"candidates":            candidates,
		"plans":                 plans,
		"execution_disabled":    cleanupExecutionDisabled(),
		"note":                  "Potentially unused is evidence for review, not permission to delete. MVP is discovery and owner review only.",
	})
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
	n, err := seedCleanupDemoCandidates(body.ProjectID, body.Environment)
	if err != nil {
		writeAPIError(w, r, http.StatusConflict, "Fixtures are not available in this environment.", err)
		return
	}
	recordCleanupActivity(body.ProjectID, 0, 0, userID, "seed_fixtures", "Seeded cleanup fixtures.")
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
	items, err := listCleanupCandidates(projectID, environment, state, 100)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Candidates could not be loaded.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"candidates": items})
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
	writeJSON(w, http.StatusOK, map[string]interface{}{"candidate": item})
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
	var body struct {
		Decision    string `json:"decision"`
		Reason      string `json:"reason"`
		OwnerName   string `json:"owner_name"`
		ReviewDays  int    `json:"review_days"`
		ReviewUntil string `json:"review_until"`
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
			writeAPIError(w, r, http.StatusUnprocessableEntity, "owner_name is required when assigning.", errCleanupInvalid)
			return
		}
	case cleanupDecisionRetire:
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
	if err := updateCleanupCandidateState(id, nextState, body.OwnerName, ownerID, keepUntil); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Decision could not be saved.", err)
		return
	}
	_ = recordCleanupDecision(id, decision, body.Reason, keepUntil, userID)
	recordCleanupActivity(item.ProjectID, id, 0, userID, "decision_"+decision, body.Reason)

	updated, _ := getCleanupCandidate(id)
	writeJSON(w, http.StatusOK, map[string]interface{}{"candidate": updated})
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
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
			return
		}
		if body.ProjectID <= 0 || !userCanAccessCleanupProject(userID, body.ProjectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
			return
		}
		if len(body.CandidateIDs) == 0 {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "candidate_ids are required.", errCleanupInvalid)
			return
		}
		if !body.IrreversibilityAck {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Irreversibility acknowledgement is required.", errCleanupInvalid)
			return
		}

		targets := make([]map[string]interface{}, 0, len(body.CandidateIDs))
		var estimated float64
		depEvidence := make([]string, 0)
		for _, cid := range body.CandidateIDs {
			cand, err := getCleanupCandidate(cid)
			if err != nil || cand == nil || cand.ProjectID != body.ProjectID {
				writeAPIError(w, r, http.StatusUnprocessableEntity, "Every candidate must belong to this project.", errCleanupInvalid)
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
				"candidate_id":  cand.ID,
				"resource_id":   cand.ResourceID,
				"resource_type": cand.ResourceType,
				"account_id":    cand.AccountID,
				"region":        cand.Region,
				"display_name":  cand.DisplayName,
				"snapshot":      cand.SnapshotJSON,
			})
			if cand.EstimatedCostMonthly != nil {
				estimated += *cand.EstimatedCostMonthly
			}
			depEvidence = append(depEvidence, cand.ResourceID+":"+cand.DependencyCoverage)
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
			SavingsState:         cleanupSavingsEstimated,
			EstimatedMonthly:     &estimated,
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
	writeJSON(w, http.StatusOK, map[string]interface{}{"plan": plan, "execution_disabled": cleanupExecutionDisabled()})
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
	result, status, err := runCleanupPreflight(plan)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Preflight failed.", err)
		return
	}
	recordCleanupActivity(plan.ProjectID, 0, id, userID, "preflight", status)
	updated, _ := getCleanupRetirementPlan(id)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"preflight":          result,
		"plan":               updated,
		"execution_disabled": cleanupExecutionDisabled(),
	})
}

func userCanAccessCleanupProject(userID, projectID int) bool {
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
	return catalogEnvironmentsAllowed(authzSubjectForUser(userID), projectID, nil, authzRead)
}
