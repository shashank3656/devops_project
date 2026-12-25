package main

import (
	"context"
	"fmt"
	"log"
	"time"
)

// schemaStep is one numbered table change. Each runs once, in order, in its own transaction.
// Never edit or renumber a step that was released: add a new one.
type schemaStep struct {
	Number int
	Name   string
	SQL    string
}

const schemaLockKey = 744_120_001

var schemaSteps = []schemaStep{
	{1, "sessions end when a password changes, and codes count their tries", `
		ALTER TABLE users ADD COLUMN IF NOT EXISTS sessions_valid_from BIGINT NOT NULL DEFAULT 0;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS verification_tries INTEGER NOT NULL DEFAULT 0`},
	{2, "failed sign-ins", `
		CREATE TABLE IF NOT EXISTS auth_failures (
			id BIGSERIAL PRIMARY KEY,
			failure_key VARCHAR(80) NOT NULL,
			failed_at BIGINT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_auth_failures_key ON auth_failures(failure_key, failed_at)`},
	{3, "single-use company sign-in codes", `
		CREATE TABLE IF NOT EXISTS sso_login_codes (
			code_hash VARCHAR(64) PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			page_challenge VARCHAR(64) NOT NULL,
			expires_at BIGINT NOT NULL
		)`},
	{4, "approvals are claimed, and a request knows its exact pull request", `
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
	{5, "removal of cloud access is followed until it is confirmed", `
		ALTER TABLE iam_grants ADD COLUMN IF NOT EXISTS removal_asked_at TIMESTAMPTZ;
		ALTER TABLE iam_grants ADD COLUMN IF NOT EXISTS removal_notice_at TIMESTAMPTZ;
		ALTER TABLE iam_grants ADD COLUMN IF NOT EXISTS removal_tries INTEGER NOT NULL DEFAULT 0;
		ALTER TABLE iam_grants ADD COLUMN IF NOT EXISTS removal_reported TEXT NOT NULL DEFAULT '';
		UPDATE iam_grants SET provider_revocation = 'pending' WHERE provider_revocation = 'skipped'`},
	{6, "a page keeps its result on each channel", `
		ALTER TABLE incident_page_events ADD COLUMN IF NOT EXISTS app_result TEXT NOT NULL DEFAULT '';
		ALTER TABLE incident_page_events ADD COLUMN IF NOT EXISTS email_result TEXT NOT NULL DEFAULT '';
		ALTER TABLE incident_page_events ADD COLUMN IF NOT EXISTS tries INTEGER NOT NULL DEFAULT 1;
		ALTER TABLE incident_page_events ADD COLUMN IF NOT EXISTS tried_at TIMESTAMP`},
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
	if err := MigrateDatabase(); err != nil {
		log.Printf("Warning: an older table change failed: %v", err)
	}
	return runSchemaSteps(schemaSteps)
}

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
	if _, err := tx.Exec(step.SQL); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Printf("Table change %d applied: %s", step.Number, step.Name)
	return nil
}
