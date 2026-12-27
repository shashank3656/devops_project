package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"
)

// schemaStep is one numbered table change. Each runs once, in order, in its own transaction.
// Never edit or renumber a step that was released: add a new one.
type schemaStep struct {
	Number int
	Name   string
	SQL    string
	Run    func(*sql.Tx) error // for a change that SQL alone cannot do. It runs after SQL.
}

const schemaLockKey = 744_120_001

var schemaSteps = []schemaStep{
	{Number: 1, Name: "sessions end when a password changes, and codes count their tries", SQL: `
		ALTER TABLE users ADD COLUMN IF NOT EXISTS sessions_valid_from BIGINT NOT NULL DEFAULT 0;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS verification_tries INTEGER NOT NULL DEFAULT 0`},
	{Number: 2, Name: "failed sign-ins", SQL: `
		CREATE TABLE IF NOT EXISTS auth_failures (
			id BIGSERIAL PRIMARY KEY,
			failure_key VARCHAR(80) NOT NULL,
			failed_at BIGINT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_auth_failures_key ON auth_failures(failure_key, failed_at)`},
	{Number: 3, Name: "single-use company sign-in codes", SQL: `
		CREATE TABLE IF NOT EXISTS sso_login_codes (
			code_hash VARCHAR(64) PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			page_challenge VARCHAR(64) NOT NULL,
			expires_at BIGINT NOT NULL
		)`},
	{Number: 4, Name: "approvals are claimed, and a request knows its exact pull request", SQL: `
		ALTER TABLE pr_requests ADD COLUMN IF NOT EXISTS approval_from_status VARCHAR(50);
		ALTER TABLE pr_requests ADD COLUMN IF NOT EXISTS pr_repo_owner VARCHAR(200);
		ALTER TABLE pr_requests ADD COLUMN IF NOT EXISTS pr_repo_name VARCHAR(200);
		ALTER TABLE pr_requests ADD COLUMN IF NOT EXISTS pr_number INTEGER;
		UPDATE pr_requests
		   SET pr_repo_owner = LOWER(SUBSTRING(pr_url FROM 'github\.com/([^/]+)/')),
		       pr_repo_name = LOWER(REGEXP_REPLACE(SUBSTRING(pr_url FROM 'github\.com/[^/]+/([^/]+)/pull/'), '\.git$', '')),
		       pr_number = SUBSTRING(pr_url FROM '/pull/([0-9]{1,9})')::INTEGER
		 WHERE pr_number IS NULL AND pr_url ~ 'github\.com/[^/]+/[^/]+/pull/[0-9]{1,9}([^0-9]|$)';
		CREATE INDEX IF NOT EXISTS idx_pr_requests_pull_request ON pr_requests(pr_repo_owner, pr_repo_name, pr_number)`},
	{Number: 5, Name: "removal of cloud access is followed until it is confirmed", SQL: `
		ALTER TABLE iam_grants ADD COLUMN IF NOT EXISTS removal_asked_at TIMESTAMPTZ;
		ALTER TABLE iam_grants ADD COLUMN IF NOT EXISTS removal_notice_at TIMESTAMPTZ;
		ALTER TABLE iam_grants ADD COLUMN IF NOT EXISTS removal_tries INTEGER NOT NULL DEFAULT 0;
		ALTER TABLE iam_grants ADD COLUMN IF NOT EXISTS removal_reported TEXT NOT NULL DEFAULT '';
		UPDATE iam_grants SET provider_revocation = 'pending' WHERE provider_revocation = 'skipped'`},
	{Number: 6, Name: "a page keeps its result on each channel", SQL: `
		ALTER TABLE incident_page_events ADD COLUMN IF NOT EXISTS app_result TEXT NOT NULL DEFAULT '';
		ALTER TABLE incident_page_events ADD COLUMN IF NOT EXISTS email_result TEXT NOT NULL DEFAULT '';
		ALTER TABLE incident_page_events ADD COLUMN IF NOT EXISTS tries INTEGER NOT NULL DEFAULT 1;
		ALTER TABLE incident_page_events ADD COLUMN IF NOT EXISTS tried_at TIMESTAMP`},
	{Number: 7, Name: "background work survives a restart", SQL: `
		CREATE TABLE IF NOT EXISTS outbound_messages (
			id BIGSERIAL PRIMARY KEY,
			kind TEXT NOT NULL,
			payload TEXT NOT NULL,
			state TEXT NOT NULL DEFAULT 'waiting',
			tries INTEGER NOT NULL DEFAULT 0,
			next_try_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			sending_until TIMESTAMPTZ,
			sender TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			finished_at TIMESTAMPTZ
		);
		CREATE INDEX IF NOT EXISTS idx_outbound_messages_open ON outbound_messages(id) WHERE state IN ('waiting', 'sending');
		ALTER TABLE vuln_scan_jobs ADD COLUMN IF NOT EXISTS heartbeat_at TIMESTAMPTZ;
		ALTER TABLE vuln_scan_jobs ADD COLUMN IF NOT EXISTS stops INTEGER NOT NULL DEFAULT 0;
		ALTER TABLE expiry_check_jobs ADD COLUMN IF NOT EXISTS heartbeat_at TIMESTAMPTZ;
		ALTER TABLE expiry_check_jobs ADD COLUMN IF NOT EXISTS stops INTEGER NOT NULL DEFAULT 0;
		ALTER TABLE monitor_evaluation_batches ADD COLUMN IF NOT EXISTS heartbeat_at TIMESTAMPTZ;
		ALTER TABLE monitor_evaluation_batches ADD COLUMN IF NOT EXISTS stops INTEGER NOT NULL DEFAULT 0`},
	{Number: 8, Name: "webhook secrets are saved encrypted", Run: sealSavedWebhookSecrets},
	{Number: 9, Name: "one open incident for each alert", SQL: `
		UPDATE request_incidents i
		   SET status = 'closed', status_note = 'Closed as a copy of ' || COALESCE(NULLIF(k.incident_number, ''), 'incident ' || k.id), updated_at = CURRENT_TIMESTAMP
		  FROM (
			SELECT id, FIRST_VALUE(id) OVER (
				PARTITION BY LOWER(TRIM(alert_source)), TRIM(fingerprint)
				ORDER BY LOWER(TRIM(status)) IN ('cancelled', 'canceled', 'draft'), COALESCE(last_seen_at, created_at) DESC, id DESC) AS kept
			  FROM request_incidents
			 WHERE TRIM(COALESCE(fingerprint, '')) <> '' AND TRIM(COALESCE(alert_source, '')) <> '' AND LOWER(TRIM(status)) NOT IN ('resolved', 'closed')
		  ) copies
		  JOIN request_incidents k ON k.id = copies.kept
		 WHERE i.id = copies.id AND copies.id <> copies.kept;
		CREATE UNIQUE INDEX IF NOT EXISTS idx_request_incidents_one_open ON request_incidents (LOWER(TRIM(alert_source)), TRIM(fingerprint))
		 WHERE TRIM(COALESCE(fingerprint, '')) <> '' AND TRIM(COALESCE(alert_source, '')) <> '' AND LOWER(TRIM(status)) NOT IN ('resolved', 'closed')`},
	{Number: 10, Name: "lists and cleaning stay fast", SQL: `
		CREATE INDEX IF NOT EXISTS idx_request_incidents_updated ON request_incidents (updated_at DESC, id DESC);
		CREATE INDEX IF NOT EXISTS idx_request_incidents_project ON request_incidents (project_id);
		CREATE INDEX IF NOT EXISTS idx_request_incidents_change ON request_incidents (suspected_change_id) WHERE suspected_change_id IS NOT NULL;
		CREATE INDEX IF NOT EXISTS idx_request_incidents_print ON request_incidents ((TRIM(COALESCE(fingerprint, ''))));
		CREATE INDEX IF NOT EXISTS idx_request_incidents_number ON request_incidents (LOWER(incident_number));
		CREATE INDEX IF NOT EXISTS idx_change_requests_state ON change_requests (LOWER(status), created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_github_logs_created ON github_logs (created_at);
		CREATE INDEX IF NOT EXISTS idx_user_notifications_created ON user_notifications (created_at);
		CREATE INDEX IF NOT EXISTS idx_github_deliveries_received ON github_webhook_deliveries (received_at);
		CREATE INDEX IF NOT EXISTS idx_jira_events_processed ON jira_processed_events (processed_at);
		CREATE INDEX IF NOT EXISTS idx_outbound_messages_finished ON outbound_messages (finished_at)`},
	{Number: 11, Name: "secret store and AI settings", SQL: secretAndAITables},
	{Number: 12, Name: "check my app", SQL: checkTables},
	{Number: 13, Name: "cloud bill and savings", SQL: cloudCostTables},
	{Number: 14, Name: "events and workflows", SQL: flowTables},
	{Number: 15, Name: "tickets from workflows and unused accounts", SQL: ticketTables},
	{Number: 16, Name: "forecast, restore tests, log addresses, timers and last days", SQL: moreCloudTables},
	{Number: 17, Name: "joined alerts, code changes and what people chose", SQL: helperTables},
	{Number: 18, Name: "approved restarts, and where the logs are read", SQL: moreSafetyTables},
}

// withSchemaLock lets one instance change tables at a time. The others wait.
func withSchemaLock(run func() error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	conn, err := DB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("table changes: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, schemaLockKey); err != nil {
		return fmt.Errorf("table changes: wait for the lock: %w", err)
	}
	defer func() {
		if _, err := conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, schemaLockKey); err != nil {
			log.Printf("table changes: release the lock: %v", err)
		}
	}()
	return run()
}

// prepareSchema runs the older changes, which are safe to repeat, then the numbered ones.
func prepareSchema() error {
	// Some older changes need a table that a later one creates, so an empty database needs a second run.
	for run := 0; run < 2; run++ {
		oldTableFailures = nil
		if err := MigrateDatabase(); err != nil {
			oldTableFailures = append(oldTableFailures, err.Error())
		}
		if len(oldTableFailures) == 0 {
			break
		}
	}
	for _, failure := range oldTableFailures {
		log.Printf("Warning: an older table change failed: %s", failure)
	}
	return runSchemaSteps(schemaSteps)
}

// tableChange runs one older table change. A failure does not stop the start, but it is always reported.
func tableChange(query string, args ...any) {
	if _, err := DB.Exec(query, args...); err != nil {
		text := strings.Join(strings.Fields(query), " ")
		if len(text) > 120 {
			text = text[:120]
		}
		oldTableFailures = append(oldTableFailures, fmt.Sprintf("%v (%s)", err, text))
	}
}

// oldTableFailures lists what failed in the last run of the older changes. Only the start of the API writes it.
var oldTableFailures []string

// runSchemaSteps applies the steps that have not run yet and stops at the first failure.
func runSchemaSteps(steps []schemaStep) error {
	if _, err := DB.Exec(`CREATE TABLE IF NOT EXISTS schema_steps (number INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`); err != nil {
		return fmt.Errorf("table change list: %w", err)
	}
	for _, step := range steps {
		if err := runSchemaStep(step); err != nil {
			return fmt.Errorf("table change %d (%s): %w", step.Number, step.Name, err)
		}
	}
	return nil
}

func runSchemaStep(step schemaStep) error {
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.Exec(`INSERT INTO schema_steps (number, name) VALUES ($1, $2) ON CONFLICT (number) DO NOTHING`, step.Number, step.Name)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if step.SQL != "" {
		if _, err := tx.Exec(step.SQL); err != nil {
			return err
		}
	}
	if step.Run != nil {
		if err := step.Run(tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Printf("Table change %d applied: %s", step.Number, step.Name)
	return nil
}
