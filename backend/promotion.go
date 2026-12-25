package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
)

// handleRequestPromote POST /api/request/:id/promote - create new request for next environment (the order is in release_order.go)
func handleRequestPromote(w http.ResponseWriter, r *http.Request, id int, req *PRRequest, userID int) {
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	canPromote := req.CreatedBy != nil && *req.CreatedBy == userID
	if !canPromote {
		_, isAdmin := requireAdmin(w, r)
		canPromote = isAdmin
	}
	if !canPromote {
		writeAPIError(w, r, http.StatusForbidden, "only creator or admin can promote", nil)
		return
	}
	if req.Status != "completed" && req.Status != "in_progress" {
		writeAPIError(w, r, http.StatusBadRequest, "only completed or in_progress requests can be promoted", nil)
		return
	}
	if !requestHasVerificationEvidence(req) {
		writeAPIError(w, r, http.StatusBadRequest, "resource verification is required before promotion. A pull request or approval is not enough", nil)
		return
	}
	nextEnvironment, stepErr := releaseStep(req.ProjectID, req.Env)
	if stepErr != nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "the project's environments could not be read. Try again in a minute", stepErr)
		return
	}
	if nextEnvironment == "" {
		writeAPIError(w, r, http.StatusBadRequest, "already at production; no next environment", nil)
		return
	}
	if held := releaseHeldReason(req.ProjectID, nextEnvironment, req.Service); held != "" {
		writeAPIError(w, r, http.StatusConflict, "releases to "+nextEnvironment+" are held: "+held, nil)
		return
	}
	var promoteBody struct {
		HighRiskMergeAcknowledged bool     `json:"high_risk_merge_acknowledged"`
		AckReasons                []string `json:"ack_reasons"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&promoteBody)
	}
	if isHighControlEnvironment(nextEnvironment) {
		highRiskGate := evaluateHighRiskMergeAck(req)
		if highRiskGate.Required && !promoteBody.HighRiskMergeAcknowledged {
			writeHighRiskMergeAckRequired(w, highRiskGate)
			return
		}
		if highRiskGate.Event != nil && (promoteBody.HighRiskMergeAcknowledged || highRiskGate.Required) {
			persistAckForGate(req, highRiskGate, userID, promoteBody.AckReasons)
		}
	}
	appID, err := GenerateApplicationID()
	if err != nil {
		log.Printf("Promote GenerateApplicationID: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	filePath, branchName := BuildRequestGitArtifacts(req.ProjectID, req.Team, req.Cloud, nextEnvironment, req.Service, appID)
	createdBy := req.CreatedBy
	if createdBy == nil && userID > 0 {
		createdBy = &userID
	}
	newReq := &PRRequest{
		ProjectID:     req.ProjectID,
		Team:          req.Team,
		Env:           nextEnvironment,
		Cloud:         req.Cloud,
		Service:       req.Service,
		ClientName:    req.ClientName + " (promoted from " + req.Env + ")",
		ApplicationID: appID,
		Priority:      req.Priority,
		DueDate:       req.DueDate,
		PRURL:         "",
		Branch:        branchName,
		FilePath:      filePath,
		Status:        "draft",
		Config:        ensureRequestConfigApplicationID(req.Config, appID),
		CreatedBy:     createdBy,
	}
	if err := SavePRRequest(newReq); err != nil {
		log.Printf("Promote SavePRRequest: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	applyProjectDefaultLifetimeIfEligible(newReq.ID, newReq.ProjectID, newReq.Env)
	// Link: new request points to source
	_, _ = DB.Exec("UPDATE pr_requests SET linked_request_id = $1 WHERE id = $2", id, newReq.ID)
	AppendUserActivity(createdBy, "request_promote", "pr_request", strconv.Itoa(newReq.ID), "promoted from #"+strconv.Itoa(id)+" ("+req.Env+"→"+nextEnvironment+")")
	chg := recordPromotionChange(req, newReq)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	encodeJSON(w, map[string]interface{}{
		"status":  "ok",
		"id":      newReq.ID,
		"env":     nextEnvironment,
		"change":  chg,
		"message": promotionHopNotice(nextEnvironment, chg),
	})
}
