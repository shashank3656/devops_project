package main

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// approvalCall is one person approving one request, from any page or address.
type approvalCall struct {
	ActorID                   int
	Route                     string // "admin" or "devops_manager"
	From                      []string
	RunbookAcknowledged       bool     `json:"runbook_acknowledged"`
	HighRiskMergeAcknowledged bool     `json:"high_risk_merge_acknowledged"`
	AckReasons                []string `json:"ack_reasons"`
}

type approvalResult struct {
	OK       bool
	Status   int
	Problem  string
	Message  string
	Note     string
	PRURL    string
	Runbook  *prodRunbookGateResult
	HighRisk *highRiskMergeGateResult
}

// approvalChecks are the reads and actions an approval needs. Tests replace them.
var approvalChecks = struct {
	Visible  func(userID int, projectID *int) (bool, error)
	Freeze   func(req *PRRequest) string
	Runbook  func(req *PRRequest) prodRunbookGateResult
	HighRisk func(req *PRRequest) highRiskMergeGateResult
	OpenPR   func(req *PRRequest) (string, error)
	After    func(req *PRRequest, prURL string, call approvalCall)
}{
	Visible:  projectPointerVisible,
	Freeze:   requestHeldByFreeze,
	Runbook:  evaluateProdRunbookGate,
	HighRisk: evaluateHighRiskMergeAck,
	OpenPR:   openPullRequestOnce,
	After:    announceApproval,
}

func approvalRefused(status int, problem string) approvalResult {
	return approvalResult{Status: status, Problem: problem}
}

// approveRequest is the only way a request is approved. Every route makes the same checks,
// writes the same audit entry and sends the same notices.
func approveRequest(req *PRRequest, call approvalCall) approvalResult {
	if len(call.From) == 0 {
		call.From = []string{"pending_devops_approval"}
	}
	if !slices.Contains(call.From, req.Status) {
		return approvalRefused(http.StatusConflict, "This request is not waiting for your approval ("+strings.ReplaceAll(req.Status, "_", " ")+").")
	}
	if visible, err := approvalChecks.Visible(call.ActorID, req.ProjectID); err != nil {
		return approvalRefused(http.StatusServiceUnavailable, "Your access to this project could not be checked. Try again in a minute.")
	} else if !visible {
		return approvalRefused(http.StatusNotFound, "request not found")
	}
	own := req.CreatedBy != nil && *req.CreatedBy == call.ActorID
	if own && isProductionEnvironment(req.Env) {
		return approvalRefused(http.StatusForbidden, "You created this production request, so someone else has to approve it.")
	}
	note := ""
	if own {
		note = "You approved your own request. This is recorded in the audit log."
	}

	if req.Status == "pending_user_manager_approval" {
		err := moveRequest(requestMove{ID: req.ID, From: []string{req.Status}, To: "pending_devops_approval",
			ActorID: &call.ActorID, Action: "request_approve", Details: approvalAuditText(call, own, "manager step approved")})
		if err != nil {
			return approvalMoveFailed(err)
		}
		NotifyRequestApproved(req, "Request #"+strconv.Itoa(req.ID)+" was approved by your manager and is now pending DevOps approval.")
		FireOutboundWebhooks("approved", RequestPayloadForWebhook(req))
		return approvalResult{OK: true, Status: http.StatusOK, Message: "Request moved to pending DevOps approval", Note: note}
	}

	if held := approvalChecks.Freeze(req); held != "" {
		return approvalRefused(http.StatusConflict, held)
	}
	if gate := approvalChecks.Runbook(req); gate.Required && !call.RunbookAcknowledged {
		return approvalResult{Status: http.StatusPreconditionRequired, Problem: gate.Message, Runbook: &gate}
	}
	highRisk := approvalChecks.HighRisk(req)
	if highRisk.Required && !call.HighRiskMergeAcknowledged {
		return approvalResult{Status: http.StatusPreconditionRequired, Problem: highRisk.Message, HighRisk: &highRisk}
	}
	if highRisk.Event != nil && (call.HighRiskMergeAcknowledged || highRisk.Required) {
		persistAckForGate(req, highRisk, call.ActorID, call.AckReasons)
	}

	from := req.Status
	if err := moveRequest(requestMove{ID: req.ID, From: []string{from}, To: requestOpeningPR,
		ActorID: &call.ActorID, Action: "request_approve_start", Details: approvalAuditText(call, own, "")}); err != nil {
		return approvalMoveFailed(err)
	}
	prURL, err := approvalChecks.OpenPR(req)
	if err != nil {
		log.Printf("approve request %d: pull request not opened: %v", req.ID, err)
		putBackForApproval(req.ID, from, call, "the pull request was not opened")
		return approvalRefused(http.StatusBadGateway, "The pull request could not be opened, so this request is still waiting. Check the GitHub connection and try again.")
	}
	if err := moveRequest(requestMove{ID: req.ID, From: []string{requestOpeningPR}, To: "in_progress", PRURL: prURL,
		ActorID: &call.ActorID, Action: "request_approve", Details: approvalAuditText(call, own, prURL)}); err != nil {
		log.Printf("approve request %d: %s was opened but not saved: %v", req.ID, prURL, err)
		putBackForApproval(req.ID, from, call, "the pull request was opened but not saved")
		return approvalRefused(http.StatusInternalServerError, "The pull request was opened but could not be saved here. Approve again: the same pull request is used.")
	}
	approvalChecks.After(req, prURL, call)
	return approvalResult{OK: true, Status: http.StatusOK, PRURL: prURL, Message: "PR created and request set to in_progress", Note: note}
}

func approvalAuditText(call approvalCall, own bool, detail string) string {
	parts := []string{call.Route}
	if own {
		parts = append(parts, "own request")
	}
	if call.RunbookAcknowledged {
		parts = append(parts, "runbook acknowledged")
	}
	if call.HighRiskMergeAcknowledged {
		parts = append(parts, "high risk acknowledged")
	}
	if detail != "" {
		parts = append(parts, detail)
	}
	return strings.Join(parts, ": ")
}

func approvalMoveFailed(err error) approvalResult {
	if errors.Is(err, errRequestMoved) {
		return approvalRefused(http.StatusConflict, "Someone else already decided this request, or it is being approved now. Reload it.")
	}
	log.Printf("request decision not saved: %v", err)
	return approvalRefused(http.StatusInternalServerError, "The decision was not saved. Nothing changed. Try again.")
}

func putBackForApproval(id int, status string, call approvalCall, why string) {
	if err := moveRequest(requestMove{ID: id, From: []string{requestOpeningPR}, To: status,
		ActorID: &call.ActorID, Action: "request_approve_failed", Details: call.Route + ": " + why}); err != nil {
		log.Printf("request %d is put back later: %v", id, err)
	}
}

// openPullRequestOnce uses the pull request that is already open on the branch, if there is one.
func openPullRequestOnce(req *PRRequest) (string, error) {
	existing, err := openPullRequestOnBranch(githubIdentityForRequest(req), req.Branch)
	if err != nil {
		return "", err
	}
	if existing != "" {
		return existing, nil
	}
	return createPullRequestForRequest(req)
}

func announceApproval(req *PRRequest, prURL string, call approvalCall) {
	_ = AssignRequestByPriority(req.ID)
	if updated, _ := GetPRRequestByID(req.ID); updated != nil {
		NotifyPRCreated(updated, prURL)
		payload := RequestPayloadForWebhook(updated)
		payload["pr_url"] = prURL
		FireOutboundWebhooks("pr_created", payload)
		if updated.AssignedTo != nil && *updated.AssignedTo > 0 {
			NotifyTicketAssigned(updated, *updated.AssignedTo)
			FireOutboundWebhooks("assigned", RequestPayloadForWebhook(updated))
		}
	}
	LogCredentialAuditFromConfig(req.ID, req.Team, req.Env, req.Cloud, req.Config, req.CreatedBy, &call.ActorID)
}

// rejectRequest is the only way an approver turns a request down.
func rejectRequest(req *PRRequest, actorID int, route, reason string, from []string) approvalResult {
	if !slices.Contains(from, req.Status) {
		return approvalRefused(http.StatusConflict, "This request is not waiting for your decision ("+strings.ReplaceAll(req.Status, "_", " ")+").")
	}
	if visible, err := approvalChecks.Visible(actorID, req.ProjectID); err != nil {
		return approvalRefused(http.StatusServiceUnavailable, "Your access to this project could not be checked. Try again in a minute.")
	} else if !visible {
		return approvalRefused(http.StatusNotFound, "request not found")
	}
	reason = strings.TrimSpace(reason)
	if err := moveRequest(requestMove{ID: req.ID, From: []string{req.Status}, To: "rejected", Reason: reason,
		ActorID: &actorID, Action: "request_reject", Details: route + ":" + reason}); err != nil {
		return approvalMoveFailed(err)
	}
	NotifyRequestRejected(req, reason)
	payload := RequestPayloadForWebhook(req)
	payload["reject_reason"] = reason
	FireOutboundWebhooks("rejected", payload)
	return approvalResult{OK: true, Status: http.StatusOK, Message: "Request rejected"}
}

func writeApprovalResult(w http.ResponseWriter, result approvalResult) {
	if result.HighRisk != nil {
		writeHighRiskMergeAckRequired(w, *result.HighRisk)
		return
	}
	body := map[string]any{"status": "ok", "message": result.Message}
	if result.PRURL != "" {
		body["pr_url"] = result.PRURL
	}
	if result.Note != "" {
		body["note"] = result.Note
	}
	if !result.OK {
		body = map[string]any{"status": "error", "error": result.Problem}
	}
	if result.Runbook != nil {
		body["runbook_required"] = true
		body["runbooks"] = result.Runbook.Runbooks
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(result.Status)
	encodeJSON(w, body)
}

type bulkDecision struct {
	Done   []int
	Failed []int
	Errors []string
}

// decideMany runs the same decision for each request. One that needs an acknowledgement is left out and named.
func decideMany(ids []int, decide func(req *PRRequest) approvalResult) bulkDecision {
	out := bulkDecision{Done: []int{}, Failed: []int{}, Errors: []string{}}
	seen := map[int]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		result := approvalRefused(http.StatusNotFound, "request not found")
		if req, err := GetPRRequestByID(id); err == nil && req != nil {
			result = decide(req)
		}
		if result.OK {
			out.Done = append(out.Done, id)
			continue
		}
		problem := result.Problem
		if result.Runbook != nil || result.HighRisk != nil {
			problem = "needs an acknowledgement. Open it to approve it on its own"
		}
		out.Failed = append(out.Failed, id)
		out.Errors = append(out.Errors, "#"+strconv.Itoa(id)+": "+problem)
	}
	return out
}
