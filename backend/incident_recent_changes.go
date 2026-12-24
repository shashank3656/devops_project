package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	incidentRecentChangesLookback   = 24 * time.Hour
	incidentLikelyCauseFinishWindow = 90 * time.Minute
)

// incidentRecentChange is a change that landed on the same service/environment
// in the hours before an incident started.
type incidentRecentChange struct {
	ID                int                 `json:"id"`
	ChangeNumber      string              `json:"change_number"`
	Title             string              `json:"title"`
	Status            string              `json:"status"`
	Author            string              `json:"author,omitempty"`
	Service           string              `json:"service,omitempty"`
	Environment       string              `json:"environment,omitempty"`
	DeployedAt        time.Time           `json:"deployed_at"`
	CreatedAt         time.Time           `json:"created_at"`
	MinutesBefore     int                 `json:"minutes_before"`
	RelativeBefore    string              `json:"relative_before"`
	LikelyCause       bool                `json:"likely_cause"`
	LikelyCauseReason string              `json:"likely_cause_reason,omitempty"`
	WatchOpen         bool                `json:"watch_open"`
	PreviousSHA       string              `json:"previous_sha,omitempty"`
	RollbackHint      string              `json:"rollback_hint,omitempty"`
	CanRollback       bool                `json:"can_rollback"`
	RollbackPlan      *changeRollbackPlan `json:"rollback_plan,omitempty"`
	RequestID         *int                `json:"request_id,omitempty"`
	LinkedAsCause     bool                `json:"linked_as_cause"`
	RuledOut          bool                `json:"ruled_out"`
}

func incidentStartTime(item requestIncident) time.Time {
	if !item.CreatedAt.IsZero() {
		return item.CreatedAt
	}
	return time.Now().UTC()
}

func incidentServiceKey(item requestIncident) string {
	return strings.TrimSpace(firstNonEmpty(item.Service, item.RequestService))
}

func changeDeployedAt(item changeRequestRecord) time.Time {
	if item.WatchStartedAt != nil && !item.WatchStartedAt.IsZero() {
		return item.WatchStartedAt.UTC()
	}
	return item.CreatedAt.UTC()
}

func formatRelativeBefore(minutes int) string {
	if minutes <= 0 {
		return "just before"
	}
	if minutes < 60 {
		if minutes == 1 {
			return "1 min before"
		}
		return fmt.Sprintf("%d min before", minutes)
	}
	hours := minutes / 60
	rem := minutes % 60
	if hours < 24 {
		if rem == 0 {
			if hours == 1 {
				return "1 hr before"
			}
			return fmt.Sprintf("%d hr before", hours)
		}
		if hours == 1 {
			return fmt.Sprintf("1 hr %d min before", rem)
		}
		return fmt.Sprintf("%d hr %d min before", hours, rem)
	}
	days := hours / 24
	if days == 1 {
		return "1 day before"
	}
	return fmt.Sprintf("%d days before", days)
}

func changeMatchesIncidentScope(change changeRequestRecord, service, environment string) bool {
	if service == "" {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(change.Service), service) {
		return false
	}
	env := strings.TrimSpace(environment)
	if env == "" || strings.EqualFold(env, "unspecified") || strings.EqualFold(env, "unknown") {
		return true
	}
	changeEnv := strings.TrimSpace(change.Environment)
	if changeEnv == "" || strings.EqualFold(changeEnv, "unspecified") || strings.EqualFold(changeEnv, "unknown") {
		return true
	}
	return strings.EqualFold(changeEnv, env)
}

func changeFinishedShortlyBefore(change changeRequestRecord, incidentStart time.Time) bool {
	status := normalizeChangeStatus(change.Status)
	switch status {
	case "implemented", "monitoring", "resolved", "closed", "failed":
		// finished / post-deploy states
	default:
		return false
	}
	deployed := changeDeployedAt(change)
	if deployed.After(incidentStart) {
		return false
	}
	return incidentStart.Sub(deployed) <= incidentLikelyCauseFinishWindow
}

func scoreIncidentRecentChange(change changeRequestRecord, incidentStart time.Time) (score int, reason string, watchOpen bool) {
	watchOpen = changeIsInWatchWindow(change, incidentStart)
	finishedShortly := changeFinishedShortlyBefore(change, incidentStart)
	deployed := changeDeployedAt(change)
	minutesBefore := int(incidentStart.Sub(deployed) / time.Minute)
	if minutesBefore < 0 {
		minutesBefore = 0
	}

	switch {
	case watchOpen && finishedShortly:
		score = 100
		reason = "Watch window still open and change finished shortly before the incident"
	case watchOpen:
		score = 90
		reason = "Watch window was still open when the incident started"
	case finishedShortly:
		score = 80
		reason = "Change finished shortly before the incident started"
	default:
		score = 10
	}
	// Prefer the closest deploy when scores tie.
	if minutesBefore < 24*60 {
		score += max(0, 40-minutesBefore/3)
	}
	return score, reason, watchOpen
}

func buildIncidentRecentChanges(incident requestIncident, candidates []changeRequestRecord, now time.Time) []incidentRecentChange {
	_ = now
	return rankIncidentRecentChanges(incident, candidates, nil)
}

// rankIncidentRecentChanges puts the likeliest cause first. A change people marked as not the cause
// stays in the list, but is never suggested again.
func rankIncidentRecentChanges(incident requestIncident, candidates []changeRequestRecord, ruledOut map[int]bool) []incidentRecentChange {
	service := incidentServiceKey(incident)
	environment := incidentEnvironmentKey(incident)
	start := incidentStartTime(incident)
	windowStart := start.Add(-incidentRecentChangesLookback)

	type ranked struct {
		item  incidentRecentChange
		score int
	}
	rankedItems := make([]ranked, 0)
	linkedID := 0
	if incident.SuspectedChangeID != nil {
		linkedID = *incident.SuspectedChangeID
	}

	for _, change := range candidates {
		if !changeMatchesIncidentScope(change, service, environment) {
			continue
		}
		deployed := changeDeployedAt(change)
		if deployed.After(start) || deployed.Before(windowStart) {
			continue
		}
		minutesBefore := int(start.Sub(deployed) / time.Minute)
		if minutesBefore < 0 {
			minutesBefore = 0
		}
		score, reason, watchOpen := scoreIncidentRecentChange(change, start)
		plan := lightweightChangeRollbackPlan(incident.ID, change)
		row := incidentRecentChange{
			ID:                change.ID,
			ChangeNumber:      firstNonEmpty(change.ChangeNumber, formatChangeNumber(change.ID)),
			Title:             firstNonEmpty(change.Title, change.Summary),
			Status:            change.Status,
			Author:            change.Author,
			Service:           change.Service,
			Environment:       change.Environment,
			DeployedAt:        deployed,
			CreatedAt:         deployed,
			MinutesBefore:     minutesBefore,
			RelativeBefore:    formatRelativeBefore(minutesBefore),
			LikelyCauseReason: reason,
			WatchOpen:         watchOpen,
			PreviousSHA:       strings.TrimSpace(change.PreviousSHA),
			RollbackHint:      changeRollbackHint(change),
			CanRollback:       plan != nil && strings.TrimSpace(plan.PreviousSHA) != "",
			RequestID:         change.RequestID,
			LinkedAsCause:     linkedID > 0 && change.ID == linkedID,
			RollbackPlan:      plan,
			RuledOut:          ruledOut[change.ID],
		}
		rankedItems = append(rankedItems, ranked{item: row, score: score})
	}

	sort.SliceStable(rankedItems, func(i, j int) bool {
		if rankedItems[i].score != rankedItems[j].score {
			return rankedItems[i].score > rankedItems[j].score
		}
		if rankedItems[i].item.MinutesBefore != rankedItems[j].item.MinutesBefore {
			return rankedItems[i].item.MinutesBefore < rankedItems[j].item.MinutesBefore
		}
		return rankedItems[i].item.ID > rankedItems[j].item.ID
	})

	out := make([]incidentRecentChange, 0, len(rankedItems))
	first := slices.IndexFunc(rankedItems, func(entry ranked) bool { return !entry.item.RuledOut })
	for i, entry := range rankedItems {
		item := entry.item
		// Flag only the top-ranked candidate not ruled out, when watch-open or finished-shortly applies.
		if i == first && (entry.item.WatchOpen || entry.score >= 80) {
			item.LikelyCause = true
		} else {
			item.LikelyCause = false
			item.LikelyCauseReason = ""
		}
		out = append(out, item)
	}
	return out
}

func lightweightChangeRollbackPlan(incidentID int, change changeRequestRecord) *changeRollbackPlan {
	previous := strings.TrimSpace(change.PreviousSHA)
	if previous == "" {
		return nil
	}
	plan := &changeRollbackPlan{
		IncidentID:   incidentID,
		ChangeID:     change.ID,
		ChangeNumber: firstNonEmpty(change.ChangeNumber, formatChangeNumber(change.ID)),
		Repo:         change.Repo,
		Environment:  change.Environment,
		Service:      change.Service,
		CurrentSHA:   change.SHA,
		PreviousSHA:  previous,
		Allowed:      true,
	}
	if isHighControlEnvironment(change.Environment) {
		if reason := activeFreezeReason(); reason != "" && !emergencyBypassesFreeze(change.Service, change.Environment) {
			plan.Allowed = false
			plan.FreezeReason = reason
			plan.BlockReason = "production freeze is active: " + reason
		}
	}
	return plan
}

func listIncidentRecentChanges(incident requestIncident) ([]incidentRecentChange, error) {
	var items []changeRequestRecord
	var ruledOut map[int]bool
	var listErr, ruledErr error
	runParallel(2,
		func() { items, listErr = listChangeRequests(0, "", "", "") },
		func() { ruledOut, ruledErr = loadRuledOutChanges(incident.ID) },
	)
	if err := errors.Join(listErr, ruledErr); err != nil {
		return nil, err
	}
	return rankIncidentRecentChanges(incident, items, ruledOut), nil
}

func linkIncidentSuspectedChange(incidentID, changeID, actorID int) (*requestIncident, error) {
	if incidentID <= 0 || changeID <= 0 {
		return nil, fmt.Errorf("incident id and change id are required")
	}
	incident, err := getRequestIncidentByID(incidentID)
	if err != nil || incident == nil {
		return nil, fmt.Errorf("incident not found")
	}
	change, err := getChangeRequestByID(changeID)
	if err != nil || change == nil {
		return nil, fmt.Errorf("change not found")
	}
	if _, err := execContext(`
		UPDATE request_incidents
		SET suspected_change_id = $2, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, incidentID, changeID); err != nil {
		return nil, err
	}
	// Keep the change's primary linked incident pointer in sync when empty or already this incident.
	if change.LinkedIncidentID == nil || *change.LinkedIncidentID == 0 || *change.LinkedIncidentID == incidentID {
		_, _ = execContext(`
			UPDATE change_requests
			SET linked_incident_id = $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1
		`, changeID, incidentID)
	}
	// Linking a change takes back an earlier "Not the cause".
	_, _ = execContext(`DELETE FROM incident_ruled_out_changes WHERE incident_id = $1 AND change_id = $2`, incidentID, changeID)
	AppendAuditLog(&actorID, "request_incident_link_change", "request_incident", fmt.Sprintf("%d", incidentID), formatChangeNumber(changeID))
	item, err := getRequestIncidentByID(incidentID)
	if err != nil || item == nil {
		return nil, fmt.Errorf("incident not found after link")
	}
	attachRollbackPlan(item)
	return hydrateOneIncidentITSM(item), nil
}

func handleIncidentRecentChanges(w http.ResponseWriter, r *http.Request, incident requestIncident) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	changes, err := listIncidentRecentChanges(incident)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to load recent changes", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"changes":     changes,
		"service":     incidentServiceKey(incident),
		"environment": incidentEnvironmentKey(incident),
		"started_at":  incidentStartTime(incident),
		"status":      "ok",
	})
}

func handleIncidentLinkChange(w http.ResponseWriter, r *http.Request, managerID, incidentID int) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		ChangeID int `json:"change_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ChangeID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "change_id is required", err)
		return
	}
	item, err := linkIncidentSuspectedChange(incidentID, body.ChangeID, managerID)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"incident": item, "status": "ok"})
}

func migrateIncidentRuledOutSchema() {
	if DB == nil {
		return
	}
	if _, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS incident_ruled_out_changes (
			incident_id INTEGER NOT NULL REFERENCES request_incidents(id) ON DELETE CASCADE,
			change_id INTEGER NOT NULL REFERENCES change_requests(id) ON DELETE CASCADE,
			ruled_out_by INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (incident_id, change_id)
		)
	`); err != nil {
		logSchemaMigrationWarning("incident_ruled_out_changes", err)
	}
}

func loadRuledOutChanges(incidentID int) (map[int]bool, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT change_id FROM incident_ruled_out_changes WHERE incident_id = $1`, incidentID)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := map[int]bool{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// ruleOutIncidentChange remembers that a change is not the cause, and removes it as the suspected
// cause if it was linked. Both happen, or neither.
func ruleOutIncidentChange(incidentID, changeID, userID int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO incident_ruled_out_changes (incident_id, change_id, ruled_out_by) VALUES ($1, $2, $3)
		ON CONFLICT (incident_id, change_id) DO NOTHING
	`, incidentID, changeID, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE request_incidents SET suspected_change_id = NULL, updated_at = CURRENT_TIMESTAMP WHERE id = $1 AND suspected_change_id = $2`, incidentID, changeID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE change_requests SET linked_incident_id = NULL, updated_at = CURRENT_TIMESTAMP WHERE id = $1 AND linked_incident_id = $2`, changeID, incidentID); err != nil {
		return err
	}
	return tx.Commit()
}

// handleIncidentNotCause serves POST and DELETE /recent-changes/{id}/not-cause.
func handleIncidentNotCause(w http.ResponseWriter, r *http.Request, subject authzSubject, incident requestIncident, rest []string) {
	changeID, err := strconv.Atoi(rest[0])
	if err != nil || changeID <= 0 || len(rest) != 2 || rest[1] != "not-cause" {
		writeAPIError(w, r, http.StatusNotFound, "not found", err)
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeMethodNotAllowed(w, r, http.MethodPost, http.MethodDelete)
		return
	}
	change, err := getChangeRequestByID(changeID)
	if err != nil || change == nil || !changeInScope(subject, *change, authzRead) {
		writeAPIError(w, r, http.StatusNotFound, "change not found", err)
		return
	}
	action := "request_incident_not_cause"
	if r.Method == http.MethodPost {
		err = ruleOutIncidentChange(incident.ID, changeID, subject.UserID)
	} else {
		action = "request_incident_not_cause_undo"
		_, err = execContext(`DELETE FROM incident_ruled_out_changes WHERE incident_id = $1 AND change_id = $2`, incident.ID, changeID)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The change could not be updated. Try again.", err)
		return
	}
	AppendAuditLog(&subject.UserID, action, "request_incident", strconv.Itoa(incident.ID), formatChangeNumber(changeID))
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}
