package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"time"
)

type cleanupSchedule struct {
	ID                 int        `json:"id"`
	ProjectID          int        `json:"project_id"`
	Environment        string     `json:"environment"`
	Enabled            bool       `json:"enabled"`
	CloudAccountIDs    []int      `json:"cloud_account_ids"`
	Regions            []string   `json:"regions"`
	Rules              []string   `json:"rules"`
	EvidenceWindowDays int        `json:"evidence_window_days"`
	CronNote           string     `json:"cron_note"`
	Timezone           string     `json:"timezone"`
	WorkerEnabled      bool       `json:"worker_enabled"`
	NextRunAt          *time.Time `json:"next_run_at,omitempty"`
	LastRunAt          *time.Time `json:"last_run_at,omitempty"`
	CreatedBy          *int       `json:"created_by,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

func cleanupScheduleEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CLEANUP_AUTO_SCHEDULE_ENABLED")))
	return v == "1" || v == "true" || v == "yes"
}

func upsertCleanupSchedule(projectID int, environment string, enabled bool, accountIDs []int, regions, rules []string, windowDays int, cronNote string, userID int) (*cleanupSchedule, error) {
	if DB == nil || projectID <= 0 {
		return nil, errCleanupInvalid
	}
	if windowDays <= 0 {
		windowDays = cleanupInactivityDays()
	}
	if strings.TrimSpace(cronNote) == "" {
		cronNote = "daily"
	}
	acctJSON, _ := json.Marshal(accountIDs)
	regJSON, _ := json.Marshal(regions)
	rulesJSON, _ := json.Marshal(rules)
	env := environment
	if !isConcreteCleanupEnvironment(env) {
		env = ""
	}
	var id int
	err := DB.QueryRow(`
		INSERT INTO cleanup_schedules (
			project_id, environment, enabled, cloud_account_ids_json, regions_json, rules_json,
			evidence_window_days, cron_note, created_by, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,CURRENT_TIMESTAMP)
		ON CONFLICT (project_id, environment) DO UPDATE SET
			enabled=EXCLUDED.enabled,
			cloud_account_ids_json=EXCLUDED.cloud_account_ids_json,
			regions_json=EXCLUDED.regions_json,
			rules_json=EXCLUDED.rules_json,
			evidence_window_days=EXCLUDED.evidence_window_days,
			cron_note=EXCLUDED.cron_note,
			updated_at=CURRENT_TIMESTAMP
		RETURNING id`,
		projectID, env, enabled, string(acctJSON), string(regJSON), string(rulesJSON), windowDays, cronNote, cleanupNullInt(userID),
	).Scan(&id)
	if err != nil {
		return nil, err
	}
	return getCleanupScheduleByID(id)
}

func getCleanupSchedule(projectID int, environment string) (*cleanupSchedule, error) {
	if DB == nil || projectID <= 0 {
		return nil, errCleanupInvalid
	}
	env := environment
	if !isConcreteCleanupEnvironment(env) {
		env = ""
	}
	var id int
	err := DB.QueryRow(`SELECT id FROM cleanup_schedules WHERE project_id=$1 AND environment=$2`, projectID, env).Scan(&id)
	if err != nil {
		return nil, errCleanupNotFound
	}
	return getCleanupScheduleByID(id)
}

func getCleanupScheduleByID(id int) (*cleanupSchedule, error) {
	if DB == nil || id <= 0 {
		return nil, errCleanupNotFound
	}
	var item cleanupSchedule
	var acctJSON, regJSON, rulesJSON string
	var createdBy sql.NullInt64
	var lastRun sql.NullTime
	err := DB.QueryRow(`
		SELECT id, project_id, environment, enabled, cloud_account_ids_json, regions_json, rules_json,
			evidence_window_days, cron_note, last_run_at, created_by, created_at, updated_at
		FROM cleanup_schedules WHERE id=$1`, id,
	).Scan(
		&item.ID, &item.ProjectID, &item.Environment, &item.Enabled, &acctJSON, &regJSON, &rulesJSON,
		&item.EvidenceWindowDays, &item.CronNote, &lastRun, &createdBy, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(acctJSON), &item.CloudAccountIDs)
	_ = json.Unmarshal([]byte(regJSON), &item.Regions)
	_ = json.Unmarshal([]byte(rulesJSON), &item.Rules)
	if lastRun.Valid {
		t := lastRun.Time
		item.LastRunAt = &t
	}
	if createdBy.Valid {
		n := int(createdBy.Int64)
		item.CreatedBy = &n
	}
	item.Timezone = "UTC"
	item.WorkerEnabled = cleanupScheduleEnabled()
	if item.Enabled && item.WorkerEnabled {
		next := time.Now().UTC().Add(24 * time.Hour)
		if item.LastRunAt != nil {
			candidate := item.LastRunAt.UTC().Add(20 * time.Hour)
			if candidate.After(time.Now().UTC()) {
				next = candidate
			}
		}
		item.NextRunAt = &next
	}
	return &item, nil
}

func runDueCleanupSchedules() {
	if DB == nil || !cleanupScheduleEnabled() || !cleanupDiscoveryEnabled() {
		return
	}
	rows, err := DB.Query(`
		SELECT id FROM cleanup_schedules
		WHERE enabled = TRUE
		  AND (last_run_at IS NULL OR last_run_at < CURRENT_TIMESTAMP - INTERVAL '20 hours')
		ORDER BY id LIMIT 25`)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			continue
		}
		sched, err := getCleanupScheduleByID(id)
		if err != nil || sched == nil || len(sched.CloudAccountIDs) == 0 || len(sched.Regions) == 0 {
			continue
		}
		_, runErr := createAndExecuteCleanupRun(
			sched.ProjectID, sched.Environment, sched.CloudAccountIDs, sched.Regions, sched.Rules,
			sched.EvidenceWindowDays, 0,
		)
		if runErr == nil {
			_, _ = DB.Exec(`UPDATE cleanup_schedules SET last_run_at=CURRENT_TIMESTAMP, updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id)
		}
	}
}
