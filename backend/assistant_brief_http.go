package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// Serving the summaries. A model reply is kept under a fingerprint of the exact facts it was given,
// so opening a page again costs nothing, any change to the facts makes a new one, and two people
// share one only when they can see the same facts. Kept replies hold markers instead of names.

const (
	briefsKept = 5
	// Coming back after this long counts as having been away.
	awayAfter = 4 * time.Hour
)

func migrateAssistantBriefs() {
	if DB == nil {
		return
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS assistant_briefs (
			task TEXT NOT NULL,
			record_id INTEGER NOT NULL,
			fingerprint TEXT NOT NULL,
			reply TEXT NOT NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (task, record_id, fingerprint)
		)`,
		`CREATE TABLE IF NOT EXISTS portal_visits (
			user_id INTEGER PRIMARY KEY,
			seen_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			away_since TIMESTAMP,
			dismissed BOOLEAN NOT NULL DEFAULT FALSE
		)`,
		`ALTER TABLE assistant_settings ADD COLUMN IF NOT EXISTS briefs_enabled BOOLEAN NOT NULL DEFAULT FALSE`,
	} {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("assistant_briefs", err)
		}
	}
}

func briefFingerprint(parts ...string) string {
	sum := sha256.New()
	for _, part := range parts {
		_, _ = sum.Write([]byte(part + "\x00"))
	}
	return hex.EncodeToString(sum.Sum(nil))[:32]
}

func loadBriefReply(task string, recordID int, fingerprint string) (string, time.Time) {
	var reply string
	var at time.Time
	if DB == nil {
		return "", at
	}
	err := DB.QueryRow(`SELECT reply, created_at FROM assistant_briefs WHERE task = $1 AND record_id = $2 AND fingerprint = $3`, task, recordID, fingerprint).Scan(&reply, &at)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return "", time.Time{}
	}
	return reply, at.UTC()
}

func saveBriefReply(task string, recordID int, fingerprint, reply string) {
	if DB == nil {
		return
	}
	_, _ = execContext(`INSERT INTO assistant_briefs (task, record_id, fingerprint, reply) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, task, recordID, fingerprint, redactSensitiveForAI(reply))
	_, _ = execContext(`
		DELETE FROM assistant_briefs WHERE task = $1 AND record_id = $2 AND fingerprint NOT IN (
			SELECT fingerprint FROM assistant_briefs WHERE task = $1 AND record_id = $2 ORDER BY created_at DESC LIMIT $3)
	`, task, recordID, briefsKept)
}

var briefTasks = map[string]string{
	"incident": assistantTaskIncident, "request": assistantTaskApproval, "review": assistantTaskReview,
	"handover": assistantTaskHandover, "overview": assistantTaskAway, "alert": assistantTaskAlert,
}

// loadBriefDraft gathers the facts for one record. It returns nil when this person cannot open it.
// changed is false when there is nothing for a model to write about.
func loadBriefDraft(record assistantRef, userID int, since time.Time) (draft *briefDraft, changed bool) {
	switch record.Kind {
	case "handover":
		row, err := getHandover(record.ID, userID)
		if err != nil {
			return nil, false
		}
		return handoverSuggestion(row), len(row.Items)+len(row.Actions) > 0
	case "alert":
		all, err := loadAlertSuggestions(userID, overviewScope{})
		if err != nil {
			return nil, false
		}
		item := findAlertSuggestion(all, record.ID)
		if item == nil {
			return nil, false
		}
		return alertSuggestionDraft(*item), true
	case "overview":
		return awaySuggestion(loadAwayFacts(since), authzSubjectForUser(userID), record.ID)
	}
	return gatherBrief(record, liveAssistantSources(userID)), true
}

// assistantBriefHandler serves POST /api/copilot/brief for an incident, a request, the review of an
// incident, a handover, or what changed on the Overview.
func assistantBriefHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r, http.MethodPost)
		return
	}
	userID, _, ok := requireSignedIn(w, r)
	if !ok {
		return
	}
	var body struct {
		Record  assistantRef `json:"record"`
		Version string       `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil || briefTasks[body.Record.Kind] == "" || body.Record.ID < 0 || body.Record.ID == 0 && body.Record.Kind != "overview" {
		writeAPIError(w, r, http.StatusBadRequest, "Name the record to summarise.", err)
		return
	}
	started := time.Now()
	task := briefTasks[body.Record.Kind]
	since := time.Time{}
	if body.Record.Kind == "overview" {
		away := false
		if since, away = recordPortalVisit(userID); !away {
			_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "hidden": true})
			return
		}
	}
	var draft *briefDraft
	var settings assistantSettings
	changed := false
	runParallel(2,
		func() { draft, changed = loadBriefDraft(body.Record, userID, since) },
		func() { settings = loadAssistantSettings() },
	)
	if draft == nil {
		writeAPIError(w, r, http.StatusNotFound, "record not found", nil)
		return
	}
	blocked := ""
	switch {
	case !changed:
		blocked = assistantOutcomeNothing
	case !settings.Enabled:
		blocked = assistantOutcomeOff
	case !settings.Briefs:
		blocked = assistantOutcomeUnreleased
	case !copilotModelReady():
		blocked = assistantOutcomeNoKey
	}
	fingerprint := briefFingerprint(draft.prompt(), draft.content())
	// Rules also use details the model is not given, so the version covers those too.
	version := briefFingerprint(fingerprint, blocked, mustJSON(draft.byRules()))
	if body.Version == version {
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "unchanged": true})
		return
	}
	saved, updated := "", time.Now().UTC()
	if blocked == "" {
		if reply, at := loadBriefReply(task, body.Record.ID, fingerprint); reply != "" {
			saved, updated = reply, at
		}
	}
	wantsModel := blocked == "" && saved == ""
	callID, allowed, err := startAssistantCall(userID, assistantQuestion{Task: task, Record: &body.Record}, wantsModel, settings.HourlyLimit)
	if wantsModel && !allowed {
		blocked = assistantOutcomeLimit
		if err != nil {
			blocked = assistantOutcomeFailed
		}
	}
	brief, reply := writeBrief(draft, modelFor(aiAssistant, userID, "summary"), blocked, saved, settings.HourlyLimit)
	if brief.Outcome == assistantOutcomeAnswered {
		saveBriefReply(task, body.Record.ID, fingerprint, reply)
	}
	finishAssistantCall(callID, assistantAnswer{Outcome: brief.Outcome, Citations: brief.cited()}, time.Since(started))
	if !brief.Written && blocked != assistantOutcomeOff && blocked != assistantOutcomeUnreleased && blocked != assistantOutcomeNoKey && blocked != assistantOutcomeNothing {
		version = "" // ask again next time, the model may be back
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{
		"status": "ok", "answer_id": callID, "written": brief.Written, "notice": brief.Notice, "sections": brief.Sections, "question": brief.Question,
		"record": draft.Evidence.Open, "updated_at": updated, "version": version, "plan_hash": draft.Plan.PlanHash,
	})
}

// recordPortalVisit notes that somebody opened the Overview. away is true while there is a break to
// report on that the person has not dismissed.
func recordPortalVisit(userID int) (since time.Time, away bool) {
	if DB == nil {
		return since, false
	}
	var from sql.NullTime
	var dismissed bool
	err := queryRowContext(`
		INSERT INTO portal_visits AS v (user_id) VALUES ($1)
		ON CONFLICT (user_id) DO UPDATE SET
			away_since = CASE WHEN v.seen_at < CURRENT_TIMESTAMP - make_interval(secs => $2) THEN v.seen_at ELSE v.away_since END,
			dismissed = v.dismissed AND v.seen_at >= CURRENT_TIMESTAMP - make_interval(secs => $2),
			seen_at = CURRENT_TIMESTAMP
		RETURNING away_since, dismissed
	`, userID, awayAfter.Seconds()).Scan(&from, &dismissed)
	return from.Time.UTC(), err == nil && from.Valid && !dismissed
}

func loadAwayFacts(since time.Time) awayFacts {
	facts := awayFacts{Since: since}
	var incidentErr, changeErr error
	runParallel(2,
		func() { facts.Incidents, incidentErr = listRequestIncidents("") },
		func() { facts.Changes, changeErr = listChangeRequests(0, "", "", "") },
	)
	if incidentErr != nil {
		facts.Failed = append(facts.Failed, "incidents")
	}
	if changeErr != nil {
		facts.Failed = append(facts.Failed, "releases")
	}
	return facts
}

// awayDismissHandler serves DELETE /api/workspace/away: hide the summary until the next time away.
func awayDismissHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodDelete {
		writeMethodNotAllowed(w, r, http.MethodDelete)
		return
	}
	userID, _, ok := requireSignedIn(w, r)
	if !ok {
		return
	}
	if _, err := execContext(`UPDATE portal_visits SET dismissed = TRUE WHERE user_id = $1`, userID); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "This could not be hidden. Try again.", err)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}
