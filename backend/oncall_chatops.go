package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type oncallRotation struct {
	ID       int       `json:"id"`
	TeamID   *int      `json:"team_id,omitempty"`
	TeamName string    `json:"team_name,omitempty"`
	UserID   int       `json:"user_id"`
	Username string    `json:"username,omitempty"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Active   bool      `json:"active"`
}

type deploymentFreeze struct {
	ID            int       `json:"id"`
	ProjectID     *int      `json:"project_id,omitempty"`
	ProjectName   string    `json:"project_name,omitempty"`
	Environment   string    `json:"environment"`
	Reason        string    `json:"reason"`
	StartsAt      time.Time `json:"starts_at"`
	EndsAt        time.Time `json:"ends_at"`
	Active        bool      `json:"active"`
	Upcoming      bool      `json:"upcoming,omitempty"`
	Past          bool      `json:"past,omitempty"`
	CreatedBy     *int      `json:"created_by,omitempty"`
	CreatedByName string    `json:"created_by_name,omitempty"`
	Services      string    `json:"services,omitempty"`
}

func devopsOncallHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "rotations": listOncallRotations()})
	case http.MethodPost:
		var body struct {
			TeamID   *int   `json:"team_id"`
			UserID   int    `json:"user_id"`
			StartsAt string `json:"starts_at"`
			EndsAt   string `json:"ends_at"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return
		}
		if body.UserID <= 0 {
			body.UserID = userID
		}
		starts, ends := parseTimeWindow(body.StartsAt, body.EndsAt, 8*time.Hour)
		if err := insertOncallRotation(body.TeamID, body.UserID, starts, ends); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to save on-call", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok"})
	default:
		writeMethodNotAllowed(w, r, http.MethodGet, http.MethodPost)
	}
}

func devopsFreezesHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		// Any signed-in devops user can see freezes (banner/list); create stays manager-only (SHA-53).
		if _, ok := requireDevopsUser(w, r); !ok {
			return
		}
		projectID := 0
		if raw := strings.TrimSpace(r.URL.Query().Get("project_id")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil {
				projectID = n
			}
		}
		env := strings.TrimSpace(r.URL.Query().Get("environment"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":        "ok",
			"freezes":       listDeploymentFreezesFiltered(projectID, env),
			"active_reason": storedActiveFreezeReason(),
		})
	case http.MethodPost:
		userID, ok := requireDevopsManager(w, r)
		if !ok {
			return
		}
		var body struct {
			ID          int    `json:"id"`
			ProjectID   *int   `json:"project_id"`
			Environment string `json:"environment"`
			Reason      string `json:"reason"`
			StartsAt    string `json:"starts_at"`
			EndsAt      string `json:"ends_at"`
			Action      string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return
		}
		if strings.EqualFold(strings.TrimSpace(body.Action), "clear") {
			if body.ID <= 0 {
				writeAPIError(w, r, http.StatusBadRequest, "id of the freeze to end is required", nil)
				return
			}
			if !endFreezeByID(body.ID) {
				writeAPIError(w, r, http.StatusNotFound, "that freeze is not active", nil)
				return
			}
			AppendAuditLog(&userID, "deployment_freeze_end", "deployment_freeze", strconv.Itoa(body.ID), "")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok"})
			return
		}
		if strings.TrimSpace(body.Environment) == "" {
			body.Environment = "prod"
		}
		if strings.TrimSpace(body.Reason) == "" {
			body.Reason = "Production freeze"
		}
		starts, ends := parseTimeWindow(body.StartsAt, body.EndsAt, 24*time.Hour)
		if err := insertDeploymentFreeze(body.ProjectID, body.Environment, body.Reason, starts, ends, userID); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to save freeze", err)
			return
		}
		SendSlackNotification("🧊 Production freeze started: "+body.Reason, nil)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok"})
	default:
		writeMethodNotAllowed(w, r, http.MethodGet, http.MethodPost)
	}
}

func slackCommandsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r, http.MethodPost)
		return
	}
	text, caller, ok := readChatOpsCommand(w, r, "slack")
	if !ok {
		return
	}
	reply := runChatOpsCommand(text, caller)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"response_type": "ephemeral",
		"text":          reply,
	})
}

func teamsCommandsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r, http.MethodPost)
		return
	}
	text, caller, ok := readChatOpsCommand(w, r, "teams")
	if !ok {
		return
	}
	reply := runChatOpsCommand(text, caller)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "text": reply})
}

const chatOpsHelp = "Commands: ack INC0000001, freeze prod <reason>, unfreeze <number>, approve <request-id> <note>, oncall, impact <request-id>, rollback <request-id>"

// chatOpsRefusal says why a command that changes something is not allowed, or "" when it is.
func chatOpsRefusal(command string, caller chatOpsCaller, managerOnly bool) string {
	if caller.UserID <= 0 {
		return "Your chat account is not linked to a portal account, so " + command + " is not available. Ask an administrator to link it."
	}
	if err := mcpActorCanWrite(caller.UserID, managerOnly); err != nil {
		return err.Error() + "."
	}
	return ""
}

func runChatOpsCommand(text string, caller chatOpsCaller) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(text)))
	if len(fields) == 0 {
		return chatOpsHelp
	}
	switch fields[0] {
	case "ack", "acknowledge":
		if refusal := chatOpsRefusal("ack", caller, false); refusal != "" {
			return refusal
		}
		if len(fields) < 2 {
			return "Usage: ack INC0000001"
		}
		return acknowledgeIncidentByRef(fields[1], caller)
	case "freeze":
		if refusal := chatOpsRefusal("freeze", caller, true); refusal != "" {
			return refusal
		}
		reason := "ChatOps freeze"
		if len(fields) > 2 {
			reason = strings.Join(fields[2:], " ")
		}
		if err := insertDeploymentFreeze(nil, "prod", reason, time.Now(), time.Now().Add(24*time.Hour), caller.UserID); err != nil {
			return "The freeze was not saved. Try again."
		}
		AppendAuditLog(&caller.UserID, "deployment_freeze_start", "deployment_freeze", "prod", reason)
		SendSlackNotification("🧊 Production freeze started: "+reason, nil)
		return "Production freeze started: " + reason
	case "unfreeze":
		if refusal := chatOpsRefusal("unfreeze", caller, true); refusal != "" {
			return refusal
		}
		return chatOpsUnfreeze(fields, caller)
	case "approve":
		if refusal := chatOpsRefusal("approve", caller, true); refusal != "" {
			return refusal
		}
		if len(fields) < 2 {
			return "Usage: approve <request-id> <note>"
		}
		return chatOpsApproveGate(fields, caller)
	case "oncall":
		return currentOncallSummary()
	case "impact":
		if len(fields) < 2 {
			return "Usage: impact <request-id>"
		}
		id := atoiDefault(fields[1], 0)
		req, _ := GetPRRequestByID(id)
		if req == nil {
			return "Request not found."
		}
		brief := loadOrBuildPRImpact(req)
		return fmt.Sprintf("Request #%d is %s risk (%d/100). %s", req.ID, brief.RiskLevel, brief.Score, brief.RecommendedAction)
	case "rollback":
		if len(fields) < 2 {
			return "Usage: rollback <request-id>. Open the rollback console to choose a revision; ChatOps will not apply it automatically."
		}
		return "Rollback requested for request #" + fields[1] + ". Open the DevOps rollback console to choose a revision. ChatOps will not apply rollback automatically."
	default:
		return chatOpsHelp
	}
}

func chatOpsApproveGate(fields []string, caller chatOpsCaller) string {
	id := atoiDefault(fields[1], 0)
	if id <= 0 {
		return "Usage: approve <request-id> <note>"
	}
	note := "ChatOps approval"
	if len(fields) > 2 {
		note = strings.Join(fields[2:], " ")
	}
	req, lookupErr := GetPRRequestByID(id)
	if lookupErr != nil || !callerCanReadRequest(caller.UserID, req) {
		return "Request not found."
	}
	_, gate, err := approvePromotionGateAsDevops(id, caller.UserID, note, 24)
	if err != nil {
		return err.Error()
	}
	if gate != nil && gate.Status == "blocked" {
		return "Promotion is still blocked by deployment gate policy."
	}
	return fmt.Sprintf("Gate approved for request #%d.", id)
}

// endFreezeByID ends one freeze. It reports false when that freeze is not running or planned.
func endFreezeByID(id int) bool {
	if DB == nil || id <= 0 {
		return false
	}
	result, err := execContext(`UPDATE deployment_freezes SET ends_at = NOW(), starts_at = LEAST(starts_at, NOW()) WHERE id = $1 AND ends_at > NOW()`, id)
	if err != nil {
		return false
	}
	n, err := result.RowsAffected()
	return err == nil && n > 0
}

func chatOpsUnfreeze(fields []string, caller chatOpsCaller) string {
	id := 0
	if len(fields) > 1 {
		id = atoiDefault(strings.TrimPrefix(fields[1], "#"), 0)
	}
	if id <= 0 {
		lines := []string{}
		for _, freeze := range listDeploymentFreezes() {
			if freeze.Active {
				lines = append(lines, fmt.Sprintf("%d: %s, %s, %s", freeze.ID, freeze.Environment, firstNonEmpty(freeze.ProjectName, "all projects"), freeze.Reason))
			}
		}
		if len(lines) == 0 {
			return "No freeze is active."
		}
		return "Usage: unfreeze <number>. Active freezes:\n" + strings.Join(lines, "\n")
	}
	if !endFreezeByID(id) {
		return "That freeze is not active."
	}
	AppendAuditLog(&caller.UserID, "deployment_freeze_end", "deployment_freeze", strconv.Itoa(id), "ended from chat")
	return fmt.Sprintf("Freeze %d ended.", id)
}

// acknowledgeIncidentByRef follows the same rules as the Acknowledge button.
func acknowledgeIncidentByRef(ref string, caller chatOpsCaller) string {
	if DB == nil {
		return "Database unavailable."
	}
	ref = strings.ToUpper(strings.TrimSpace(ref))
	var id int
	if err := queryRowContext(`SELECT id FROM request_incidents WHERE UPPER(COALESCE(incident_number, '')) = $1 OR CAST(id AS TEXT) = $1 ORDER BY id LIMIT 1`, ref).Scan(&id); err != nil {
		return "Incident not found."
	}
	item, err := getRequestIncidentByID(id)
	subject := authzSubjectForUser(caller.UserID)
	if err != nil || item == nil || !incidentInScope(subject, *item, authzRead) {
		return "Incident not found."
	}
	if !incidentInScope(subject, *item, authzWrite) {
		return "You cannot change incidents in this project."
	}
	result, err := execContext(`
		UPDATE request_incidents
		SET status = 'acknowledged', owner_user_id = COALESCE(owner_user_id, $2), updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND status NOT IN ('resolved', 'closed', 'cancelled')
	`, id, caller.UserID)
	if err != nil {
		return "Could not acknowledge that incident."
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return "That incident is already finished."
	}
	applyIncidentSLATransition(id, "acknowledged")
	AppendAuditLog(&caller.UserID, "request_incident_acknowledge", "request_incident", strconv.Itoa(id), "acknowledged from chat")
	return "Incident " + ref + " acknowledged."
}

func currentOncallSummary() string {
	rotations := listOncallRotations()
	for _, rotation := range rotations {
		if rotation.Active {
			name := rotation.Username
			if name == "" {
				name = fmt.Sprintf("user %d", rotation.UserID)
			}
			return name + " is on call now."
		}
	}
	return "No active on-call rotation."
}

func listOncallRotations() []oncallRotation {
	out := []oncallRotation{}
	if DB == nil {
		return out
	}
	rows, err := DB.Query(`
		SELECT r.id, r.team_id, COALESCE(t.name, ''), r.user_id, COALESCE(u.username, ''), r.starts_at, r.ends_at
		FROM oncall_rotations r
		LEFT JOIN teams t ON t.id = r.team_id
		LEFT JOIN users u ON u.id = r.user_id
		ORDER BY r.starts_at DESC
		LIMIT 20
	`)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	now := time.Now()
	for rows.Next() {
		var item oncallRotation
		var teamID *int
		if err := rows.Scan(&item.ID, &teamID, &item.TeamName, &item.UserID, &item.Username, &item.StartsAt, &item.EndsAt); err != nil {
			continue
		}
		item.TeamID = teamID
		item.Active = !now.Before(item.StartsAt) && !now.After(item.EndsAt)
		out = append(out, item)
	}
	return out
}

func freezeServiceCoverage(reason string) string {
	trimmed := strings.TrimSpace(reason)
	if !isSLOFreezeReason(trimmed) {
		return "All services"
	}
	identity := sloFreezeIdentityFromReason(trimmed)
	rest := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(identity), sloFreezeReasonPrefix))
	if rest == "" {
		return "All services"
	}
	service := rest
	if i := strings.Index(rest, "/"); i >= 0 {
		service = strings.TrimSpace(rest[:i])
	}
	if service == "" {
		return "All services"
	}
	return service
}

func listDeploymentFreezes() []deploymentFreeze {
	return listDeploymentFreezesFiltered(0, "")
}

func listDeploymentFreezesFiltered(projectID int, environment string) []deploymentFreeze {
	out := []deploymentFreeze{}
	if DB == nil {
		return out
	}
	rows, err := DB.Query(`
		SELECT f.id, f.project_id, COALESCE(p.name, ''), f.environment, f.reason, f.starts_at, f.ends_at,
		       f.created_by, COALESCE(u.username, '')
		FROM deployment_freezes f
		LEFT JOIN projects p ON p.id = f.project_id
		LEFT JOIN users u ON u.id = f.created_by
		ORDER BY f.starts_at DESC
		LIMIT 100
	`)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	now := time.Now()
	envFilter := strings.ToLower(strings.TrimSpace(environment))
	for rows.Next() {
		var item deploymentFreeze
		var projectIDVal *int
		var createdBy *int
		if err := rows.Scan(&item.ID, &projectIDVal, &item.ProjectName, &item.Environment, &item.Reason, &item.StartsAt, &item.EndsAt, &createdBy, &item.CreatedByName); err != nil {
			continue
		}
		item.ProjectID = projectIDVal
		item.CreatedBy = createdBy
		item.Services = freezeServiceCoverage(item.Reason)
		item.Active = !now.Before(item.StartsAt) && !now.After(item.EndsAt)
		item.Upcoming = now.Before(item.StartsAt)
		item.Past = now.After(item.EndsAt)
		if projectID > 0 && item.ProjectID != nil && *item.ProjectID != projectID {
			continue
		}
		if envFilter != "" {
			itemEnv := strings.ToLower(strings.TrimSpace(item.Environment))
			if itemEnv != "" && itemEnv != envFilter && !(strings.HasPrefix(envFilter, "prod") && strings.HasPrefix(itemEnv, "prod")) {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}

func insertOncallRotation(teamID *int, userID int, starts, ends time.Time) error {
	if DB == nil {
		return fmt.Errorf("database not available")
	}
	_, err := DB.Exec(`
		INSERT INTO oncall_rotations (team_id, user_id, starts_at, ends_at)
		VALUES ($1, $2, $3, $4)
	`, teamID, userID, starts, ends)
	return err
}

func insertDeploymentFreeze(projectID *int, env, reason string, starts, ends time.Time, createdBy int) error {
	if DB == nil {
		return fmt.Errorf("database not available")
	}
	var created interface{}
	if createdBy > 0 {
		created = createdBy
	}
	_, err := DB.Exec(`
		INSERT INTO deployment_freezes (project_id, environment, reason, starts_at, ends_at, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, projectID, env, reason, starts, ends, created)
	return err
}

func parseTimeWindow(startRaw, endRaw string, fallback time.Duration) (time.Time, time.Time) {
	starts := time.Now()
	if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(startRaw)); err == nil {
		starts = parsed
	}
	ends := starts.Add(fallback)
	if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(endRaw)); err == nil {
		ends = parsed
	}
	return starts, ends
}
