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

const briefsKept = 5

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

// assistantBriefHandler serves POST /api/copilot/brief for an incident or a request.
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
	tasks := map[string]string{"incident": assistantTaskIncident, "request": assistantTaskApproval}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil || tasks[body.Record.Kind] == "" || body.Record.ID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "Name an incident or a request.", err)
		return
	}
	started := time.Now()
	task := tasks[body.Record.Kind]
	var draft *briefDraft
	var settings assistantSettings
	runParallel(2,
		func() { draft = gatherBrief(body.Record, liveAssistantSources(userID)) },
		func() { settings = loadAssistantSettings() },
	)
	if draft == nil {
		writeAPIError(w, r, http.StatusNotFound, "record not found", nil)
		return
	}
	blocked := ""
	switch {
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
	brief, reply := writeBrief(draft, callCopilotModel, blocked, saved, settings.HourlyLimit)
	if brief.Outcome == assistantOutcomeAnswered {
		saveBriefReply(task, body.Record.ID, fingerprint, reply)
	}
	finishAssistantCall(callID, assistantAnswer{Outcome: brief.Outcome, Citations: brief.cited()}, time.Since(started))
	if !brief.Written && blocked != assistantOutcomeOff && blocked != assistantOutcomeUnreleased && blocked != assistantOutcomeNoKey {
		version = "" // ask again next time, the model may be back
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{
		"status": "ok", "answer_id": callID, "written": brief.Written, "notice": brief.Notice, "sections": brief.Sections, "question": brief.Question,
		"record": draft.Evidence.Open, "updated_at": updated, "version": version, "plan_hash": draft.Plan.PlanHash,
	})
}
