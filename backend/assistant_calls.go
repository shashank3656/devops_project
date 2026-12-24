package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// What the assistant was used for, what people thought of the answer, and the two settings portal
// managers control. A question and its answer are never stored. Page summaries are kept without names,
// see assistant_brief_http.go.

const (
	assistantDefaultHourlyLimit = 30
	assistantMaxHourlyLimit     = 500
	assistantUsageWeeks         = 8
)

type assistantSettings struct {
	Enabled     bool `json:"enabled"`
	HourlyLimit int  `json:"hourly_limit"`
	// Briefs lets a model word the summaries on records. Off until the pass marks are met.
	Briefs    bool       `json:"written_briefs"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

func migrateAssistantSchema() {
	if DB == nil {
		return
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS assistant_calls (
			id SERIAL PRIMARY KEY,
			user_id INTEGER NOT NULL,
			task TEXT NOT NULL,
			feature TEXT NOT NULL,
			record_kind TEXT NOT NULL DEFAULT '',
			record_id INTEGER NOT NULL DEFAULT 0,
			evidence_json TEXT NOT NULL DEFAULT '[]',
			model_used BOOLEAN NOT NULL DEFAULT FALSE,
			outcome TEXT NOT NULL,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			feedback TEXT NOT NULL DEFAULT '',
			feedback_reason TEXT NOT NULL DEFAULT '',
			feedback_at TIMESTAMP,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_assistant_calls_user ON assistant_calls(user_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_assistant_calls_created ON assistant_calls(created_at)`,
		`CREATE TABLE IF NOT EXISTS assistant_settings (
			id INTEGER PRIMARY KEY,
			enabled BOOLEAN NOT NULL,
			hourly_limit INTEGER NOT NULL,
			updated_by INTEGER NOT NULL DEFAULT 0,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
	} {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("assistant", err)
		}
	}
	migrateAssistantBriefs()
}

func readAssistantSettings() (assistantSettings, error) {
	settings := assistantSettings{Enabled: true, HourlyLimit: assistantDefaultHourlyLimit}
	if DB == nil {
		return settings, nil
	}
	rows, cancel, err := queryRowsWithTimeout(`SELECT enabled, hourly_limit, briefs_enabled, updated_at FROM assistant_settings WHERE id = 1`)
	if err != nil {
		return settings, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		if err := rows.Scan(&settings.Enabled, &settings.HourlyLimit, &settings.Briefs, &settings.UpdatedAt); err != nil {
			return settings, err
		}
	}
	return settings, rows.Err()
}

// loadAssistantSettings keeps the model off when the switch cannot be read.
func loadAssistantSettings() assistantSettings {
	settings, err := readAssistantSettings()
	if err != nil {
		settings.Enabled = false
	}
	return settings
}

// startAssistantCall records the call before the model is asked. The person is locked while their
// calls are counted, so questions sent together cannot pass the limit.
func startAssistantCall(userID int, ask assistantQuestion, wantsModel bool, limit int) (id int, allowed bool, err error) {
	if DB == nil {
		return 0, false, fmt.Errorf("database not available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if wantsModel {
		if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('assistant_calls'), $1)`, userID); err != nil {
			return 0, false, err
		}
		// Page summaries never use up the questions a person may ask.
		used := 0
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM assistant_calls WHERE user_id = $1 AND model_used AND (task = 'ask') = $2 AND created_at > CURRENT_TIMESTAMP - INTERVAL '1 hour'`, userID, ask.Task == assistantTaskAsk).Scan(&used); err != nil {
			return 0, false, err
		}
		allowed = used < limit
	}
	record := assistantRef{}
	if ask.Record != nil {
		record = *ask.Record
	}
	if err = tx.QueryRowContext(ctx, `
		INSERT INTO assistant_calls (user_id, task, feature, record_kind, record_id, model_used, outcome) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id
	`, userID, ask.Task, ask.feature(), record.Kind, record.ID, allowed, assistantOutcomeStarted).Scan(&id); err != nil {
		return 0, false, err
	}
	if err = tx.Commit(); err != nil {
		return 0, false, err
	}
	return id, allowed, nil
}

func finishAssistantCall(id int, answer assistantAnswer, took time.Duration) {
	if DB == nil || id <= 0 {
		return
	}
	used := []string{}
	for _, cite := range answer.Citations {
		used = append(used, cite.Number)
	}
	raw, _ := json.Marshal(used)
	// A question refused or left without facts never reached the model, so it does not use up the limit.
	asked := answer.Outcome != assistantOutcomeRefused && answer.Outcome != assistantOutcomeNothing
	_, _ = execContext(`UPDATE assistant_calls SET evidence_json = $2, outcome = $3, duration_ms = $4, model_used = model_used AND $5 WHERE id = $1`,
		id, string(raw), answer.Outcome, int(took.Milliseconds()), asked)
}

func saveAssistantFeedback(userID, answerID int, rating, reason string) (bool, error) {
	result, err := execContext(`UPDATE assistant_calls SET feedback = $3, feedback_reason = $4, feedback_at = CURRENT_TIMESTAMP WHERE id = $1 AND user_id = $2`, answerID, userID, rating, reason)
	if err != nil {
		return false, err
	}
	saved, err := result.RowsAffected()
	return saved > 0, err
}

func assistantFeedbackHandler(w http.ResponseWriter, r *http.Request) {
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
		AnswerID int    `json:"answer_id"`
		Rating   string `json:"rating"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil || body.AnswerID <= 0 || (body.Rating != "useful" && body.Rating != "not_right") {
		writeAPIError(w, r, http.StatusBadRequest, "Choose Useful or Not right.", err)
		return
	}
	reason := []rune(redactSensitiveForAI(strings.Join(strings.Fields(body.Reason), " ")))
	saved, err := saveAssistantFeedback(userID, body.AnswerID, body.Rating, string(reason[:min(len(reason), 300)]))
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Your feedback could not be saved. Try again.", err)
		return
	}
	if !saved {
		writeAPIError(w, r, http.StatusNotFound, "answer not found", nil)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}

type assistantWeek struct {
	Week      string `json:"week"`
	Feature   string `json:"feature"`
	Questions int    `json:"questions"`
	Written   int    `json:"written"`
	People    int    `json:"people"`
	Useful    int    `json:"useful"`
	NotRight  int    `json:"not_right"`
	AverageMS int    `json:"average_ms"`
}

type assistantComplaint struct {
	Feature string    `json:"feature"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

func listAssistantWeeks() ([]assistantWeek, error) {
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT to_char(date_trunc('week', created_at), 'YYYY-MM-DD'), feature, COUNT(*), COUNT(*) FILTER (WHERE outcome IN ($1, 'reused')), COUNT(DISTINCT user_id),
		       COUNT(*) FILTER (WHERE feedback = 'useful'), COUNT(*) FILTER (WHERE feedback = 'not_right'), COALESCE(AVG(NULLIF(duration_ms, 0)), 0)::int
		FROM assistant_calls WHERE created_at >= date_trunc('week', CURRENT_TIMESTAMP) - make_interval(weeks => $2)
		GROUP BY 1, 2 ORDER BY 1 DESC, 3 DESC, 2
	`, assistantOutcomeAnswered, assistantUsageWeeks-1)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []assistantWeek{}
	for rows.Next() {
		var week assistantWeek
		if err := rows.Scan(&week.Week, &week.Feature, &week.Questions, &week.Written, &week.People, &week.Useful, &week.NotRight, &week.AverageMS); err != nil {
			return nil, err
		}
		out = append(out, week)
	}
	return out, rows.Err()
}

func listAssistantComplaints() ([]assistantComplaint, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT feature, feedback_reason, feedback_at FROM assistant_calls WHERE feedback = 'not_right' AND feedback_reason <> '' ORDER BY feedback_at DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []assistantComplaint{}
	for rows.Next() {
		var item assistantComplaint
		if err := rows.Scan(&item.Feature, &item.Reason, &item.At); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func saveAssistantSettings(managerID int, settings assistantSettings) error {
	_, err := execContext(`
		INSERT INTO assistant_settings (id, enabled, hourly_limit, updated_by, briefs_enabled) VALUES (1, $1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET enabled = EXCLUDED.enabled, hourly_limit = EXCLUDED.hourly_limit, updated_by = EXCLUDED.updated_by, briefs_enabled = EXCLUDED.briefs_enabled, updated_at = CURRENT_TIMESTAMP
	`, settings.Enabled, settings.HourlyLimit, managerID, settings.Briefs)
	return err
}

// assistantAdminHandler serves GET and PATCH /api/devops/assistant for portal managers.
func assistantAdminHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	managerID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPatch:
		var body struct {
			Enabled     *bool `json:"enabled"`
			HourlyLimit *int  `json:"hourly_limit"`
			Briefs      *bool `json:"written_briefs"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil || body.Enabled == nil || body.HourlyLimit == nil || *body.HourlyLimit < 1 || *body.HourlyLimit > assistantMaxHourlyLimit {
			writeAPIError(w, r, http.StatusBadRequest, fmt.Sprintf("The hourly limit must be a whole number from 1 to %d.", assistantMaxHourlyLimit), err)
			return
		}
		// A page that does not know about written summaries leaves that switch as it is.
		current, err := readAssistantSettings()
		if body.Briefs != nil {
			current.Briefs = *body.Briefs
		} else if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The assistant settings could not be saved. Try again.", err)
			return
		}
		if err := saveAssistantSettings(managerID, assistantSettings{Enabled: *body.Enabled, HourlyLimit: *body.HourlyLimit, Briefs: current.Briefs}); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The assistant settings could not be saved. Try again.", err)
			return
		}
		AppendAuditLog(&managerID, "assistant_settings_update", "assistant_settings", "1", fmt.Sprintf("enabled=%t hourly_limit=%d written_briefs=%t", *body.Enabled, *body.HourlyLimit, current.Briefs))
	default:
		writeMethodNotAllowed(w, r, http.MethodGet, http.MethodPatch, http.MethodOptions)
		return
	}
	var settings assistantSettings
	var weeks []assistantWeek
	var complaints []assistantComplaint
	errs := make([]error, 3)
	runParallel(3,
		func() { settings, errs[0] = readAssistantSettings() },
		func() { weeks, errs[1] = listAssistantWeeks() },
		func() { complaints, errs[2] = listAssistantComplaints() },
	)
	for _, err := range errs {
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The assistant settings could not be loaded.", err)
			return
		}
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "settings": settings, "model_ready": copilotModelReady(), "weeks": weeks, "complaints": complaints})
}
