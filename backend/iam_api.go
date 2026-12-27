package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

type iamRequest struct {
	ID             string          `json:"id"`
	RequesterID    int             `json:"requesterId"`
	RequesterName  string          `json:"requesterName,omitempty"`
	Status         string          `json:"status"`
	Evaluation     iamEvaluation   `json:"evaluation"`
	VersionHash    string          `json:"versionHash"`
	AccessNumber   string          `json:"accessNumber,omitempty"`
	ProvisionFile  string          `json:"provisionFile,omitempty"`
	ProvisionURL   string          `json:"provisionUrl,omitempty"`
	IncidentID     int             `json:"incidentId,omitempty"`
	IncidentNumber string          `json:"incidentNumber,omitempty"`
	IdempotencyKey string          `json:"-"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
	Timeline       []iamAuditEvent `json:"timeline"`
}

type iamAuditEvent struct {
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	ActorID   int       `json:"actorId"`
	Action    string    `json:"action"`
	RequestID string    `json:"requestId,omitempty"`
	Detail    string    `json:"detail"`
}

type iamGrant struct {
	ID                 string    `json:"id"`
	RequestID          string    `json:"requestId"`
	RequesterID        int       `json:"requesterId"`
	PrincipalID        string    `json:"principalId"`
	RoleName           string    `json:"roleName"`
	RoleID             string    `json:"roleId"`
	Scope              string    `json:"scope"`
	Status             string    `json:"status"`
	AccessNumber       string    `json:"accessNumber,omitempty"`
	IncidentNumber     string    `json:"incidentNumber,omitempty"`
	GrantedAt          time.Time `json:"grantedAt"`
	ExpiresAt          time.Time `json:"expiresAt,omitempty"`
	ScheduledStatus    string    `json:"scheduledStatus"`
	ProviderRevocation string    `json:"providerRevocation"`

	removalAskedAt  time.Time
	removalNoticeAt time.Time
	removalTries    int
	removalReported string // access numbers the workflow reported as removed
}

type iamStore struct {
	mu     sync.Mutex
	evals  map[string]iamEvaluation
	byID   map[string]*iamRequest
	byKey  map[string]string
	grants []iamGrant
	audit  []iamAuditEvent
}

// cloudAccess is the in-memory fallback used only when DB is nil (unit tests, no-database runs).
// With a database, requests, grants, audit events and evaluations are persisted in Postgres (see iam_store.go).
var cloudAccess = &iamStore{
	evals: map[string]iamEvaluation{},
	byID:  map[string]*iamRequest{},
	byKey: map[string]string{},
}

func newIAMID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return hex.EncodeToString([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(buf)
}

func (s *iamStore) addAudit(actor int, action, requestID, detail string) iamAuditEvent {
	event := newIAMAuditEvent(actor, action, requestID, detail)
	s.audit = append(s.audit, event)
	return event
}

func iamHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/iam"), "/")
	parts := []string{}
	if path != "" {
		parts = strings.Split(path, "/")
	}
	switch {
	case path == "" || path == "summary":
		iamSummary(w, r, userID)
	case path == "teams":
		writeIAM(w, http.StatusOK, map[string]any{"teams": iamCatalogTeams()})
	case path == "principals":
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		items := []iamPrincipal{}
		for _, item := range iamCatalogPrincipals() {
			if q == "" || strings.Contains(strings.ToLower(item.Name+" "+item.ID), q) {
				items = append(items, item)
			}
		}
		writeIAM(w, http.StatusOK, map[string]any{"principals": items})
	case path == "cloud-accounts":
		writeIAM(w, http.StatusOK, map[string]any{"accounts": iamCatalogAccounts()})
	case path == "resources":
		team := strings.TrimSpace(r.URL.Query().Get("teamId"))
		items := []iamResource{}
		for _, item := range iamCatalogResources() {
			if team == "" || item.TeamID == team {
				items = append(items, item)
			}
		}
		writeIAM(w, http.StatusOK, map[string]any{"resources": items})
	case path == "policy":
		writeIAM(w, http.StatusOK, map[string]any{"policyVersion": iamPolicyVersion, "matrix": iamPolicyMatrix()})
	case path == "access-grants":
		seeAll := r.URL.Query().Get("scope") == "desk" && iamDevopsApprover(userID)
		grants, err := iamListGrants(userID, seeAll, time.Now().UTC())
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "could not load access grants", err)
			return
		}
		grants = iamFilterGrants(grants, r.URL.Query().Get("scheduledStatus"), r.URL.Query().Get("status"))
		writeIAM(w, http.StatusOK, map[string]any{"grants": grants, "provider_revocation_source": "unknown"})
	case path == "audit-events":
		events, err := iamListAuditEvents()
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "could not load audit events", err)
			return
		}
		for i := range events {
			if slices.Contains([]string{accessQuestion, accessAnswer, "reply"}, events[i].Action) {
				events[i].Detail = "" // Only the two people of the request read what they wrote.
			}
		}
		writeIAM(w, http.StatusOK, map[string]any{"events": events})
	case len(parts) == 2 && parts[0] == "access-requests" && parts[1] == "evaluate" && r.Method == http.MethodPost:
		iamEvaluate(w, r, userID)
	case len(parts) == 1 && parts[0] == "access-requests" && r.Method == http.MethodPost:
		iamCreate(w, r, userID)
	case len(parts) == 1 && parts[0] == "access-requests" && r.Method == http.MethodGet:
		iamList(w, r, userID)
	case len(parts) == 2 && parts[0] == "access-requests" && r.Method == http.MethodGet:
		iamGet(w, r, parts[1], userID)
	case len(parts) == 3 && parts[0] == "access-requests" && parts[2] == "cancel" && r.Method == http.MethodPost:
		iamCancel(w, r, parts[1], userID)
	case path == "approvals" && r.Method == http.MethodGet:
		iamApprovals(w, r, userID)
	case len(parts) == 3 && parts[0] == "access-requests" && parts[2] == "answer" && r.Method == http.MethodPost:
		iamAnswer(w, r, parts[1], userID)
	case len(parts) == 3 && parts[0] == "approvals" && parts[2] == "advice" && r.Method == http.MethodGet:
		iamAdvice(w, r, parts[1], userID)
	case len(parts) == 3 && parts[0] == "approvals" && parts[2] == "question" && r.Method == http.MethodPost:
		iamAsk(w, r, parts[1], userID)
	case len(parts) == 3 && parts[0] == "approvals" && parts[2] == "decision" && r.Method == http.MethodPost:
		iamDecide(w, r, parts[1], userID)
	case len(parts) == 3 && parts[0] == "access-grants" && parts[2] == "confirm-removed" && r.Method == http.MethodPost:
		if !iamDevopsApprover(userID) {
			writeAPIError(w, r, http.StatusForbidden, "Only a DevOps approver can confirm this.", nil)
			return
		}
		if problem, status := iamConfirmRemovalByHand(parts[1], userID); problem != "" {
			writeAPIError(w, r, status, problem, nil)
			return
		}
		writeIAM(w, http.StatusOK, map[string]string{"status": "ok", "providerRevocation": removalConfirmed})
	case len(parts) == 3 && parts[0] == "access-grants" && parts[2] == "revoke":
		writeAPIError(w, r, http.StatusConflict, "no provider-confirmed grant can be revoked", nil)
	default:
		http.NotFound(w, r)
	}
}

func iamPolicyMatrix() []map[string]string {
	return []map[string]string{
		{"risk": "Low", "condition": "Development monitoring read, narrow scope", "approval": "Resource owner", "max": "24 hours"},
		{"risk": "Medium", "condition": "Production monitoring or non-production privileged action", "approval": "Resource owner, conditional security review", "max": "8 hours"},
		{"risk": "High", "condition": "Production secret value read on one vault", "approval": "DevOps team, then the backend records the grant", "max": "4 hours"},
		{"risk": "Critical", "condition": "Broad secret scope, owner, or unknown owner", "approval": "Blocked in self-service", "max": "Not offered"},
	}
}

func iamSummary(w http.ResponseWriter, r *http.Request, userID int) {
	pending, approvals, active, err := iamSummaryCounts(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "could not load the access summary", err)
		return
	}
	writeIAM(w, http.StatusOK, map[string]any{
		"active": active, "pending": pending, "expiring": 0, "approvals": approvals,
		"note": "A request opens an access request. After the DevOps team approves, the access file workflow runs. The grant is recorded when that file is applied.",
	})
}

func iamEvaluate(w http.ResponseWriter, r *http.Request, userID int) {
	var in iamEvaluateInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	result := evaluateIAMAccess(in, time.Now().UTC(), false)
	if err := iamStoreEvaluation(result); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "could not store the evaluation", err)
		return
	}
	iamRecordAudit(userID, "evaluated", "", result.Decision+" "+result.Reason)
	writeIAM(w, http.StatusOK, result)
}

func iamCreate(w http.ResponseWriter, r *http.Request, userID int) {
	var body struct {
		EvaluationID string `json:"evaluationId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	item, status, msg := saveIAMRequest(userID, body.EvaluationID, key)
	if msg != "" {
		writeAPIError(w, r, status, msg, nil)
		return
	}
	writeIAM(w, status, item)
}

func saveIAMRequest(userID int, evalID, key string) (*iamRequest, int, string) {
	key = strings.TrimSpace(key)
	if key == "" || strings.TrimSpace(evalID) == "" {
		return nil, http.StatusBadRequest, "evaluationId and Idempotency-Key are required"
	}
	requesterName := ""
	if DB != nil {
		if user, userErr := GetUserByID(userID); userErr == nil && user != nil {
			requesterName = user.Username
		}
	}
	return iamCreateRequest(userID, evalID, key, requesterName)
}

func iamList(w http.ResponseWriter, r *http.Request, userID int) {
	scope := ""
	if r != nil {
		scope = r.URL.Query().Get("scope")
	}
	all := scope == "desk" && iamDevopsApprover(userID)
	visible := map[int]bool{userID: true}
	if !all && scope == "team" && DB != nil {
		if memberIDs, err := GetTeamMemberUserIDsForManager(userID); err == nil {
			for _, id := range memberIDs {
				visible[id] = true
			}
		}
	}
	items, err := iamListRequests(all, visible, "", 0)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "could not load access requests", err)
		return
	}
	writeIAM(w, http.StatusOK, map[string]any{"requests": items})
}

func iamGet(w http.ResponseWriter, r *http.Request, id string, userID int) {
	item, err := iamFetchRequest(id)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "could not load the access request", err)
		return
	}
	if item == nil || item.RequesterID != userID {
		writeAPIError(w, nil, http.StatusNotFound, "request not found", nil)
		return
	}
	writeIAM(w, http.StatusOK, item)
}

// writeIAMMutationError maps errors from iamMutateRequest callbacks to HTTP responses.
func writeIAMMutationError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var httpErr *iamHTTPError
	switch {
	case errors.As(err, &httpErr):
		writeAPIError(w, r, httpErr.Status, httpErr.Message, nil)
	case errors.Is(err, errIAMRequestNotFound):
		writeAPIError(w, r, http.StatusNotFound, "request not found", nil)
	default:
		writeAPIError(w, r, http.StatusInternalServerError, fallback, err)
	}
}

func iamCancel(w http.ResponseWriter, r *http.Request, id string, userID int) {
	item, err := iamMutateRequest(id, func(item *iamRequest, _ *iamMutation) error {
		if item.RequesterID != userID {
			return newIAMHTTPError(http.StatusNotFound, "request not found")
		}
		if item.Status == "ACTIVE" || item.Status == "PROVISIONING" || item.Status == "AWAITING_PIM_ACTIVATION" {
			return newIAMHTTPError(http.StatusConflict, "activation has started; cancel is no longer available")
		}
		item.Status = "CANCELED"
		item.UpdatedAt = time.Now().UTC()
		item.Timeline = append(item.Timeline, newIAMAuditEvent(userID, "canceled", item.ID, "canceled before activation"))
		return nil
	})
	if err != nil {
		writeIAMMutationError(w, r, err, "could not cancel the access request")
		return
	}
	writeIAM(w, http.StatusOK, item)
}

func iamApprovals(w http.ResponseWriter, r *http.Request, userID int) {
	items, err := iamListRequests(true, nil, "PENDING_DEVOPS_APPROVAL", userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "could not load approvals", err)
		return
	}
	writeIAM(w, http.StatusOK, map[string]any{"approvals": items})
}

func iamDecide(w http.ResponseWriter, r *http.Request, id string, userID int) {
	var body struct {
		Decision    string `json:"decision"`
		VersionHash string `json:"versionHash"`
		Comment     string `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	if iamContainsSecretPaste(body.Comment) {
		writeAPIError(w, r, http.StatusBadRequest, "comment must not include a secret value", nil)
		return
	}
	if len(body.Comment) > accessReplyMost {
		writeAPIError(w, r, http.StatusBadRequest, "The reply is too long.", nil)
		return
	}
	suggested := ""
	if waiting, err := iamFetchRequest(id); err == nil && waiting != nil && len(accessTalk(*waiting)) == 0 {
		if advice, err := loadAccessAdvice(*waiting); err == nil {
			suggested = advice.Kind
		}
	}
	reply := strings.TrimSpace(body.Comment)
	var dispatches []iamAccessDispatch
	item, err := iamMutateRequest(id, func(item *iamRequest, m *iamMutation) error {
		previous := item.Status
		if msg, code := applyIAMDecision(item, userID, body.Decision, body.VersionHash); msg != "" {
			return newIAMHTTPError(code, msg)
		}
		item.UpdatedAt = time.Now().UTC()
		if reply != "" {
			item.Timeline = append(item.Timeline, newIAMAuditEvent(userID, "reply", item.ID, reply))
		}
		switch item.Status {
		case "PROVISIONING":
			built, prepErr := buildIAMAccessDispatches(item)
			if prepErr != nil {
				item.Status = previous
				return newIAMHTTPError(http.StatusBadRequest, prepErr.Error())
			}
			dispatches = built
		case "ACTIVE":
			grant := newIAMGrantForRequest(item, item.UpdatedAt)
			m.Grant = &grant
			item.Timeline = append(item.Timeline, newIAMAuditEvent(userID, "provisioned", item.ID, item.Evaluation.RoleName))
			item.Timeline = append(item.Timeline, newIAMAuditEvent(userID, "access_request_closed", item.ID, item.AccessNumber))
		case "REJECTED":
			item.Timeline = append(item.Timeline, newIAMAuditEvent(userID, "rejected", item.ID, item.AccessNumber))
		}
		return nil
	})
	if err != nil {
		writeIAMMutationError(w, r, err, "could not record the decision")
		return
	}
	if item.Status == "PROVISIONING" {
		if err := dispatchIAMAccessWorkflows(dispatches); err != nil {
			_, _ = iamMutateRequest(id, func(item *iamRequest, _ *iamMutation) error {
				if item.Status == "PROVISIONING" {
					item.Status = "PENDING_DEVOPS_APPROVAL"
					item.UpdatedAt = time.Now().UTC()
				}
				return nil
			})
			writeAPIError(w, r, http.StatusBadGateway, "the access file workflow could not be started", nil)
			return
		}
		item, err = iamMutateRequest(id, func(item *iamRequest, _ *iamMutation) error {
			item.ProvisionFile = dispatches[0].File
			item.ProvisionURL = dispatches[0].URL
			item.UpdatedAt = time.Now().UTC()
			item.Timeline = append(item.Timeline, newIAMAuditEvent(userID, "access_file_requested", item.ID, item.ProvisionFile))
			return nil
		})
		if err != nil {
			writeIAMMutationError(w, r, err, "could not record the access file request")
			return
		}
	}
	countHelperChoice(helperAccess, followedAdvice(suggested, body.Decision), item.ID, 0, userID)
	if reply != "" {
		if err := InsertUserNotification(item.RequesterID, nil, nil, "access_reply", "Your access request "+item.AccessNumber+": "+reply); err != nil {
			log.Printf("[Access] the reply to request %s was saved, but no notification was sent: %v", item.ID, err)
		}
	}
	writeIAM(w, http.StatusOK, item)
}

func closeIAMIncident(id int, status, note string) {
	if DB == nil || id <= 0 {
		return
	}
	_, _ = execContext(`
		UPDATE request_incidents
		SET status = $2,
		    notes = CASE WHEN COALESCE(notes, '') = '' THEN $3 ELSE notes || E'\n' || $3 END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, id, normalizeIncidentStatus(status), note)
}

func classifyIAMGrant(grant iamGrant, now time.Time) iamGrant {
	if grant.ProviderRevocation == "" {
		grant.ProviderRevocation = "unknown"
	}
	switch {
	case grant.ExpiresAt.IsZero():
		grant.ScheduledStatus = "review"
	case !now.Before(grant.ExpiresAt):
		grant.ScheduledStatus = "expired"
	case grant.ExpiresAt.Sub(now) <= 24*time.Hour:
		grant.ScheduledStatus = "expiring"
	default:
		grant.ScheduledStatus = "active"
	}
	return grant
}

func iamDevopsApprover(userID int) bool {
	if DB == nil {
		return true
	}
	user, err := GetUserByID(userID)
	return err == nil && user != nil && (user.Role == "admin" || user.UserType == "devops_user")
}

func applyIAMDecision(item *iamRequest, actor int, decision, version string) (string, int) {
	if item.RequesterID == actor {
		return "you cannot approve a request you submitted", http.StatusForbidden
	}
	if !iamDevopsApprover(actor) {
		return "only the DevOps team can approve this access", http.StatusForbidden
	}
	if strings.TrimSpace(version) == "" || version != item.VersionHash {
		return "approval does not match the evaluated request", http.StatusConflict
	}
	if item.Status != "PENDING_DEVOPS_APPROVAL" {
		return "this request is not waiting for the DevOps team", http.StatusConflict
	}
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "rejected":
		item.Status = "REJECTED"
	case "approved":
		item.Status = "PROVISIONING"
	default:
		return "decision must be approved or rejected", http.StatusBadRequest
	}
	return "", 0
}

func writeIAM(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
