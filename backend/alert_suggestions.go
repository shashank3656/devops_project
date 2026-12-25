package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Suggested alert rule changes (SHA-85). Rules count what happened after each alert and pick a
// change only when it would not have hidden an alert that mattered. A person makes the change in the
// monitoring tool; the portal never edits it.

const (
	alertHistoryDays   = 90
	alertHistoryLimit  = 5000
	alertMinCount      = 5
	alertMinSpan       = 7 * 24 * time.Hour
	alertReasonLimit   = 500
	alertChangeWait    = "wait"
	alertChangeNotice  = "notice"
	alertNoticeMin     = 10
	alertPastShown     = 50
	assistantTaskAlert = "alert_suggestion"
)

// alertWaits are the extra minutes tried, shortest first, so an alert is never delayed more than it needs to be.
var alertWaits = []int{5, 10, 15, 30}

type alertPast struct {
	EpisodeID   int
	ServiceID   int
	Service     string
	ProjectID   *int
	Environment string
	Fingerprint string
	Title       string
	Status      string
	StartedAt   time.Time
	RecoveredAt *time.Time
	IncidentID  int
	Incident    *requestIncident // nil when no incident was opened, or it is gone
	Acted       bool             // a person did or wrote something on the incident
	Major       bool
}

// length is how long the alert lasted, or false when that was not recorded.
func (p alertPast) length() (time.Duration, bool) {
	if p.RecoveredAt == nil || !p.RecoveredAt.After(p.StartedAt) {
		return 0, false
	}
	return p.RecoveredAt.Sub(p.StartedAt), true
}

// mattered is true whenever hiding the alert could have hidden a real incident. When in doubt it is true.
func (p alertPast) mattered() bool {
	if p.IncidentID == 0 {
		return false
	}
	return p.Acted || p.Major || p.Incident == nil || incidentIsActive(p.Incident.Status)
}

func (p alertPast) recoveredAlone() bool {
	return p.Status == "resolved" && !p.mattered()
}

type alertDecision struct {
	ServiceID   int
	Fingerprint string
	Change      string
	Reason      string
	By          string
	At          time.Time
}

type alertPastView struct {
	StartedAt      time.Time `json:"started_at"`
	Minutes        *int      `json:"minutes"` // nil when the end was not recorded
	Outcome        string    `json:"outcome"` // acted | alone | open | unknown
	Quiet          bool      `json:"quiet"`   // the new rule would not have alerted, or opened no incident
	IncidentID     int       `json:"incident_id,omitempty"`
	IncidentNumber string    `json:"incident_number,omitempty"`
}

type alertSuggestion struct {
	ID             int             `json:"id"` // the first alert counted, which stays the same as more arrive
	Title          string          `json:"title"`
	Service        string          `json:"service"`
	ServiceID      int             `json:"service_id"`
	Environment    string          `json:"environment"`
	Change         string          `json:"change"`
	WaitMinutes    int             `json:"wait_minutes,omitempty"`
	Text           string          `json:"text"`
	Fired          int             `json:"fired"`
	Days           int             `json:"days"`
	RecoveredAlone int             `json:"recovered_alone"`
	Incidents      int             `json:"incidents"`
	Acted          int             `json:"acted"`
	Unknown        int             `json:"unknown"`
	Quieted        int             `json:"quieted"`
	Missed         int             `json:"missed"` // always 0: a change that would miss one is not offered
	Past           []alertPastView `json:"past"`
	CanDecide      bool            `json:"can_decide"`
	Rejected       *alertRejection `json:"rejected,omitempty"`
	fingerprint    string
	projectID      *int
}

type alertRejection struct {
	Reason string    `json:"reason"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
}

type alertSuggestions struct {
	Items      []alertSuggestion `json:"suggestions"`
	Rejected   []alertSuggestion `json:"rejected"`
	Alerts     int               `json:"alerts"`     // different alerts seen in the period
	TooLittle  int               `json:"too_little"` // left out: not enough history yet
	KeptAsIs   int               `json:"kept_as_is"` // enough history, and no safe change found
	PeriodDays int               `json:"period_days"`
}

func distinctIncidents(items []alertPast, keep func(alertPast) bool) int {
	seen := map[int]bool{}
	for _, item := range items {
		if item.IncidentID > 0 && keep(item) {
			seen[item.IncidentID] = true
		}
	}
	return len(seen)
}

// alertChange picks the smallest safe change for one alert, or nothing.
func alertChange(items []alertPast) (change string, wait int, quiet func(alertPast) bool) {
	mattered := slices.ContainsFunc(items, alertPast.mattered)
	for _, minutes := range alertWaits {
		short := func(p alertPast) bool {
			lasted, known := p.length()
			return known && lasted < time.Duration(minutes)*time.Minute
		}
		quieted, missed := 0, 0
		for _, item := range items {
			if short(item) {
				quieted++
				if item.mattered() {
					missed++
				}
			}
		}
		if missed > 0 {
			break // a longer wait hides at least as much
		}
		if quieted*2 >= len(items) {
			return alertChangeWait, minutes, short
		}
	}
	allDone := !slices.ContainsFunc(items, func(p alertPast) bool { return p.Status != "resolved" })
	if !mattered && allDone && len(items) >= alertNoticeMin && distinctIncidents(items, func(alertPast) bool { return true }) > 0 {
		return alertChangeNotice, 0, func(p alertPast) bool { return p.IncidentID > 0 }
	}
	return "", 0, nil
}

func alertSentence(item alertSuggestion) string {
	if item.Change == alertChangeWait {
		return fmt.Sprintf("Make this alert wait %d more minutes before it fires. %d of the last %d alerts would not have fired, and no alert that somebody acted on would have been missed. A real problem would be reported %d minutes later.",
			item.WaitMinutes, item.Quieted, item.Fired, item.WaitMinutes)
	}
	return fmt.Sprintf("Keep this alert as a notice, without opening an incident. It fired %d times and nobody needed to act.", item.Fired)
}

func alertOutcome(item alertPast) string {
	switch {
	case item.Acted || item.Major:
		return "acted"
	case item.IncidentID > 0 && item.Incident == nil:
		return "unknown"
	case item.Status != "resolved" || item.Incident != nil && incidentIsActive(item.Incident.Status):
		return "open"
	}
	return "alone"
}

// suggestAlertChanges groups the history by alert. history must already be limited to what subject may read.
func suggestAlertChanges(history []alertPast, decisions []alertDecision, subject authzSubject) alertSuggestions {
	out := alertSuggestions{Items: []alertSuggestion{}, Rejected: []alertSuggestion{}, PeriodDays: alertHistoryDays}
	groups, order := map[string][]alertPast{}, []string{}
	for _, item := range history {
		key := strconv.Itoa(item.ServiceID) + "\x00" + item.Fingerprint
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], item)
	}
	out.Alerts = len(order)
	for _, key := range order {
		items := groups[key]
		slices.SortFunc(items, func(a, b alertPast) int { return a.StartedAt.Compare(b.StartedAt) })
		first, last := items[0], items[len(items)-1]
		if len(items) < alertMinCount || last.StartedAt.Sub(first.StartedAt) < alertMinSpan {
			out.TooLittle++
			continue
		}
		change, wait, quiet := alertChange(items)
		if change == "" {
			out.KeptAsIs++
			continue
		}
		suggestion := alertSuggestion{ID: items[0].EpisodeID, Title: firstNonEmpty(assistantText(last.Title), "Alert"), Service: last.Service, ServiceID: last.ServiceID,
			Environment: last.Environment, Change: change, WaitMinutes: wait, Fired: len(items), Days: int(last.StartedAt.Sub(first.StartedAt)/(24*time.Hour)) + 1,
			Incidents: distinctIncidents(items, func(alertPast) bool { return true }), Acted: distinctIncidents(items, alertPast.mattered),
			Past: []alertPastView{}, CanDecide: alertInScope(subject, last, authzWrite), fingerprint: last.Fingerprint, projectID: last.ProjectID}
		for _, item := range items {
			suggestion.ID = min(suggestion.ID, item.EpisodeID)
			view := alertPastView{StartedAt: item.StartedAt.UTC(), Outcome: alertOutcome(item), Quiet: quiet(item)}
			if lasted, known := item.length(); known {
				minutes := int(lasted / time.Minute)
				view.Minutes = &minutes
			} else {
				suggestion.Unknown++
			}
			if item.recoveredAlone() {
				suggestion.RecoveredAlone++
			}
			if view.Quiet {
				suggestion.Quieted++
				if item.mattered() {
					suggestion.Missed++
				}
			}
			if item.Incident != nil && incidentInScope(subject, *item.Incident, authzRead) {
				view.IncidentID, view.IncidentNumber = item.IncidentID, incidentCitation(*item.Incident).Number
			}
			suggestion.Past = append(suggestion.Past, view)
		}
		slices.Reverse(suggestion.Past)
		suggestion.Past = suggestion.Past[:min(len(suggestion.Past), alertPastShown)]
		suggestion.Text = alertSentence(suggestion)
		for _, decision := range decisions {
			if decision.ServiceID == suggestion.ServiceID && decision.Fingerprint == suggestion.fingerprint && decision.Change == change {
				suggestion.Rejected = &alertRejection{Reason: decision.Reason, By: decision.By, At: decision.At.UTC()}
			}
		}
		if suggestion.Rejected != nil {
			out.Rejected = append(out.Rejected, suggestion)
		} else {
			out.Items = append(out.Items, suggestion)
		}
	}
	most := func(a, b alertSuggestion) int { return b.Quieted - a.Quieted }
	slices.SortStableFunc(out.Items, most)
	slices.SortStableFunc(out.Rejected, func(a, b alertSuggestion) int { return b.Rejected.At.Compare(a.Rejected.At) })
	return out
}

func alertInScope(subject authzSubject, item alertPast, action authzAction) bool {
	if action == authzRead && subject.readsEveryRecord() {
		return true
	}
	return incidentInScope(subject, requestIncident{ID: item.EpisodeID, ProjectID: item.ProjectID, Environment: item.Environment}, action)
}

// alertSuggestionDraft is the wording of one suggestion. Every number comes from alertSuggestion.
func alertSuggestionDraft(item alertSuggestion) *briefDraft {
	evidence := &assistantEvidence{}
	home := groundedCitation{Kind: "alert", ID: item.ID, Number: "Alert history", Title: item.Title, Service: item.Service, Href: fmt.Sprintf("/alert-suggestions?alert=%d", item.ID)}
	evidence.Open = &home
	rules := []assistantStatement{}
	say := func(text string) {
		evidence.add(home, "", text)
		rules = append(rules, cited(text, home))
	}
	say(item.Text)
	say(fmt.Sprintf("%s fired %d times in %s. %d recovered with nobody acting.", item.Title, item.Fired, countLabel(item.Days, "day", "days"), item.RecoveredAlone))
	say(fmt.Sprintf("It opened %s, and somebody acted on %d.", countLabel(item.Incidents, "incident", "incidents"), item.Acted))
	if item.Unknown > 0 {
		say(fmt.Sprintf("How long %s lasted was not recorded, so those are counted as still firing under the new rule.", countLabel(item.Unknown, "alert", "alerts")))
	}
	return &briefDraft{Task: assistantTaskAlert, Evidence: evidence,
		Intro: "You explain one suggested change to an alert rule to the engineer who owns it. The change is already chosen. Never suggest another one, and never say why the alert fired.",
		Parts: []briefPart{{Key: "why", Title: "The change", Ask: "what to change, what it would have done to past alerts, and what it costs.", Rules: rules}}}
}

// ---- storage

func migrateAlertSuggestions() {
	if DB == nil {
		return
	}
	if _, err := DB.Exec(`CREATE TABLE IF NOT EXISTS alert_suggestion_rejections (
		service_id INTEGER NOT NULL REFERENCES service_map(id) ON DELETE CASCADE,
		fingerprint VARCHAR(240) NOT NULL,
		change TEXT NOT NULL,
		reason TEXT NOT NULL,
		user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (service_id, fingerprint, change)
	)`); err != nil {
		logSchemaMigrationWarning("alert_suggestions", err)
	}
}

func readAlertHistory(scope overviewScope) ([]alertPast, error) {
	where, args := scope.where("s.project_id", "e.environment")
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT e.id, e.service_id, s.service, s.project_id, e.environment, e.fingerprint, e.title, e.status, e.started_at, e.recovered_at, e.incident_id,
		       i.id, COALESCE(i.incident_number,''), COALESCE(i.status,''), COALESCE(i.major, FALSE), i.project_id, COALESCE(i.environment,''), i.owner_user_id,
		       COALESCE(i.id::text IN (SELECT a.resource_id FROM admin_audit_log a WHERE a.resource_type = 'request_incident' AND a.admin_user_id IS NOT NULL AND a.resource_id IS NOT NULL)
		         OR i.id IN (SELECT j.record_id FROM itsm_journal j WHERE j.record_type = 'incident' AND j.author_id IS NOT NULL), FALSE)
		FROM monitor_alert_episodes e
		JOIN service_map s ON s.id = e.service_id
		LEFT JOIN request_incidents i ON i.id = e.incident_id AND e.incident_id > 0
		WHERE e.started_at >= CURRENT_TIMESTAMP - INTERVAL '`+strconv.Itoa(alertHistoryDays)+` days' AND `+where+`
		ORDER BY e.started_at DESC LIMIT `+strconv.Itoa(alertHistoryLimit), args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []alertPast{}
	for rows.Next() {
		var item alertPast
		var incident requestIncident
		var incidentID sql.NullInt64
		if err := rows.Scan(&item.EpisodeID, &item.ServiceID, &item.Service, &item.ProjectID, &item.Environment, &item.Fingerprint, &item.Title, &item.Status, &item.StartedAt, &item.RecoveredAt, &item.IncidentID,
			&incidentID, &incident.IncidentNumber, &incident.Status, &item.Major, &incident.ProjectID, &incident.Environment, &incident.OwnerUserID, &item.Acted); err != nil {
			return nil, err
		}
		if incidentID.Valid {
			incident.ID = int(incidentID.Int64)
			item.Incident = &incident
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func readAlertDecisions() ([]alertDecision, error) {
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT d.service_id, d.fingerprint, d.change, d.reason, COALESCE(u.username,''), d.created_at
		FROM alert_suggestion_rejections d LEFT JOIN users u ON u.id = d.user_id`)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []alertDecision{}
	for rows.Next() {
		var item alertDecision
		if err := rows.Scan(&item.ServiceID, &item.Fingerprint, &item.Change, &item.Reason, &item.By, &item.At); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadAlertSuggestions(userID int, scope overviewScope) (alertSuggestions, error) {
	var (
		subject      authzSubject
		history      []alertPast
		decisions    []alertDecision
		errPast, err error
	)
	runParallel(3,
		func() { subject = authzSubjectForUser(userID) },
		func() { history, errPast = readAlertHistory(scope) },
		func() { decisions, err = readAlertDecisions() },
	)
	if err = errors.Join(errPast, err); err != nil {
		return alertSuggestions{}, err
	}
	history = slices.DeleteFunc(history, func(item alertPast) bool { return !alertInScope(subject, item, authzRead) })
	return suggestAlertChanges(history, decisions, subject), nil
}

func findAlertSuggestion(all alertSuggestions, id int) *alertSuggestion {
	for _, list := range [][]alertSuggestion{all.Items, all.Rejected} {
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
	}
	return nil
}

// ---- API

// alertSuggestionsHandler serves GET /api/devops/alert-suggestions, and POST to turn one down or take that back.
func alertSuggestionsHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r, http.MethodGet, http.MethodPost)
		return
	}
	scope := overviewScope{}
	if r.Method == http.MethodGet {
		scope.ProjectID, _ = strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("project_id")))
		scope.Environment = r.URL.Query().Get("environment")
		if scope.ProjectID > 0 && !ensureProjectVisible(w, r, userID, scope.ProjectID) {
			return
		}
	}
	all, err := loadAlertSuggestions(userID, scope)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The alert history could not be loaded.", err)
		return
	}
	if r.Method == http.MethodGet {
		_ = writeJSONResponse(w, http.StatusOK, struct {
			Status string `json:"status"`
			alertSuggestions
		}{"ok", all})
		return
	}
	var body struct {
		ID     int    `json:"id"`
		Reject bool   `json:"reject"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Name the suggestion.", err)
		return
	}
	item := findAlertSuggestion(all, body.ID)
	if item == nil {
		writeAPIError(w, r, http.StatusNotFound, "This suggestion is no longer offered.", nil)
		return
	}
	if !item.CanDecide {
		writeAPIError(w, r, http.StatusForbidden, "You can read this service but not change it.", nil)
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if body.Reject && (reason == "" || utf8.RuneCountInString(reason) > alertReasonLimit) {
		writeAPIError(w, r, http.StatusBadRequest, fmt.Sprintf("Give a reason of up to %d characters.", alertReasonLimit), nil)
		return
	}
	action := "alert_suggestion_restore"
	if body.Reject {
		action = "alert_suggestion_reject"
		_, err = execContext(`
			INSERT INTO alert_suggestion_rejections (service_id, fingerprint, change, reason, user_id) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (service_id, fingerprint, change) DO UPDATE SET reason = EXCLUDED.reason, user_id = EXCLUDED.user_id, created_at = CURRENT_TIMESTAMP
		`, item.ServiceID, item.fingerprint, item.Change, reason, userID)
	} else {
		_, err = execContext(`DELETE FROM alert_suggestion_rejections WHERE service_id = $1 AND fingerprint = $2 AND change = $3`, item.ServiceID, item.fingerprint, item.Change)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The decision could not be saved.", err)
		return
	}
	AppendAuditLog(&userID, action, "service", strconv.Itoa(item.ServiceID), firstNonEmpty(reason, item.Title))
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}
