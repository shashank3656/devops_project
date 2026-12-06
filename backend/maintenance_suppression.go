package main

import (
	"strings"
	"time"
)

// Alerts that arrive while an approved maintenance window covers the service are attached to the
// window as suppressed events instead of opening an incident. SEV1/critical alerts are never
// suppressed. Repeats of the same alert bump occurrence_count on one row.

type maintenanceSuppression struct {
	ID              int       `json:"id"`
	WindowID        int       `json:"window_id"`
	Source          string    `json:"source"`
	Fingerprint     string    `json:"fingerprint"`
	Service         string    `json:"service"`
	Environment     string    `json:"environment"`
	Severity        string    `json:"severity"`
	Title           string    `json:"title"`
	Message         string    `json:"message,omitempty"`
	DashboardURL    string    `json:"dashboard_url,omitempty"`
	OccurrenceCount int       `json:"occurrence_count"`
	FirstSeenAt     time.Time `json:"first_seen_at"`
	LastSeenAt      time.Time `json:"last_seen_at"`
}

func migrateMaintenanceSuppressionSchema() {
	if DB == nil {
		return
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS maintenance_window_suppressions (
			id SERIAL PRIMARY KEY,
			window_id INTEGER NOT NULL,
			source TEXT NOT NULL DEFAULT '',
			fingerprint TEXT NOT NULL DEFAULT '',
			service TEXT NOT NULL DEFAULT '',
			environment TEXT NOT NULL DEFAULT '',
			severity TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL DEFAULT '',
			message TEXT NOT NULL DEFAULT '',
			dashboard_url TEXT NOT NULL DEFAULT '',
			occurrence_count INTEGER NOT NULL DEFAULT 1,
			first_seen_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			last_seen_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (window_id, source, fingerprint)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_maint_suppressions_window ON maintenance_window_suppressions(window_id, last_seen_at DESC)`,
	}
	for _, stmt := range stmts {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("maintenance_suppressions", err)
		}
	}
}

// activeMaintenanceWindowForAlert returns the id of an approved window that is in progress for the
// alert's service and environment, or 0.
func activeMaintenanceWindowForAlert(service, environment string, now time.Time) int {
	service = strings.TrimSpace(service)
	if DB == nil || service == "" {
		return 0
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT id, environment FROM maintenance_windows
		WHERE status IN ('approved','active','in_progress')
		  AND LOWER(service) = LOWER($1) AND starts_at <= $2 AND ends_at >= $2
		ORDER BY ends_at DESC
	`, service, now.UTC())
	if err != nil {
		return 0
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int
		var env string
		if rows.Scan(&id, &env) != nil {
			continue
		}
		if strings.TrimSpace(environment) == "" || changeClashEnvMatches(env, environment) {
			return id
		}
	}
	return 0
}

// maintenanceShouldSuppress reports the window id when the alert must be muted (0 otherwise).
func maintenanceShouldSuppress(event parsedAlertEvent, now time.Time) int {
	if isSEV1Severity(event.Severity) {
		return 0
	}
	switch strings.ToLower(strings.TrimSpace(event.Status)) {
	case "resolved", "ok", "normal":
		return 0 // let resolves flow through to any already-open incident
	}
	return activeMaintenanceWindowForAlert(event.Service, event.Environment, now)
}

func recordMaintenanceSuppression(windowID int, event parsedAlertEvent) error {
	_, err := execContext(`
		INSERT INTO maintenance_window_suppressions
			(window_id, source, fingerprint, service, environment, severity, title, message, dashboard_url)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (window_id, source, fingerprint) DO UPDATE SET
			occurrence_count = maintenance_window_suppressions.occurrence_count + 1,
			last_seen_at = CURRENT_TIMESTAMP,
			title = EXCLUDED.title,
			message = EXCLUDED.message
	`, windowID, event.Source, event.Fingerprint, event.Service, event.Environment, normalizeAlertSeverity(event.Severity),
		event.Title, event.Message, event.DashboardURL)
	return err
}

func listMaintenanceSuppressions(windowID int) []maintenanceSuppression {
	out := []maintenanceSuppression{}
	if DB == nil || windowID <= 0 {
		return out
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT id, window_id, source, fingerprint, service, environment, severity, title, message, dashboard_url,
		       occurrence_count, first_seen_at, last_seen_at
		FROM maintenance_window_suppressions WHERE window_id = $1 ORDER BY last_seen_at DESC LIMIT 200
	`, windowID)
	if err != nil {
		return out
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s maintenanceSuppression
		if rows.Scan(&s.ID, &s.WindowID, &s.Source, &s.Fingerprint, &s.Service, &s.Environment, &s.Severity, &s.Title,
			&s.Message, &s.DashboardURL, &s.OccurrenceCount, &s.FirstSeenAt, &s.LastSeenAt) == nil {
			out = append(out, s)
		}
	}
	return out
}
