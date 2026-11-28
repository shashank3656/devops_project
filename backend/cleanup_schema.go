package main

import "time"

const (
	cleanupCandDetected       = "detected"
	cleanupCandInvestigating  = "investigating"
	cleanupCandOwnerReview    = "owner_review"
	cleanupCandKept           = "kept"
	cleanupCandRetireProposed = "retirement_proposed"
	cleanupCandRetired        = "retired"
	cleanupCandIneligible     = "ineligible"

	cleanupAttemptQueued     = "queued"
	cleanupAttemptRechecking = "rechecking"
	cleanupAttemptExecuting  = "executing"
	cleanupAttemptSucceeded  = "succeeded"
	cleanupAttemptSimulated  = "simulation_completed"
	cleanupAttemptFailed     = "failed"
	cleanupAttemptSkipped    = "skipped"
	cleanupAttemptUnknown    = "unknown" // timeout / inconclusive until rechecked

	cleanupDepPassed  = "passed"
	cleanupDepBlocked = "blocked"
	cleanupDepUnknown = "unknown"

	cleanupDecisionKeep        = "keep"
	cleanupDecisionInvestigate = "investigate"
	cleanupDecisionRetire      = "retire"
	cleanupDecisionAssign      = "assign"

	cleanupPlanAwaitingApproval = "awaiting_approval"
	cleanupPlanApproved         = "approved"
	cleanupPlanScheduled        = "scheduled"
	cleanupPlanRechecking       = "rechecking"
	cleanupPlanExecuting        = "executing"
	cleanupPlanCompleted        = "completed"
	cleanupPlanPartial          = "partial"
	cleanupPlanFailed           = "failed"
	cleanupPlanCancelled        = "cancelled"
	cleanupPlanInvalidated      = "invalidated"

	cleanupSavingsPending      = "pending_evidence"
	cleanupSavingsEstimated    = "estimated"
	cleanupSavingsNotEstimated = "not_estimated"
	cleanupSavingsVerified     = "verified"

	cleanupRuleUnattachedVolume = "unattached_volume"
	cleanupRuleUnassociatedIP   = "unassociated_static_address"
)

type cleanupCandidate struct {
	ID                   int        `json:"id"`
	ProjectID            int        `json:"project_id"`
	Environment          string     `json:"environment"`
	Provider             string     `json:"provider"`
	AccountID            string     `json:"account_id"`
	CloudAccountID       *int       `json:"cloud_account_id,omitempty"`
	CleanupRunID         *int       `json:"cleanup_run_id,omitempty"`
	Region               string     `json:"region"`
	ResourceType         string     `json:"resource_type"`
	ResourceID           string     `json:"resource_id"`
	DisplayName          string     `json:"display_name"`
	RuleID               string     `json:"rule_id"`
	RuleVersion          string     `json:"rule_version"`
	Reason               string     `json:"reason"`
	EvidenceWindowDays   int        `json:"evidence_window_days"`
	EvidenceComplete     bool       `json:"evidence_complete"`
	EvidenceSummary      string     `json:"evidence_summary"`
	DependencyCoverage   string     `json:"dependency_coverage"` // passed | blocked | unknown (rollup)
	OwnerName            string     `json:"owner_name"`
	OwnerUserID          *int       `json:"owner_user_id,omitempty"`
	EstimatedCostMonthly *float64   `json:"estimated_cost_monthly,omitempty"`
	CostCurrency         string     `json:"cost_currency"`
	CostConfidence       string     `json:"cost_confidence"` // high | medium | low | unknown
	ReviewState          string     `json:"review_state"`
	KeepUntil            *time.Time `json:"keep_until,omitempty"`
	InventoryResourceID  *int       `json:"inventory_resource_id,omitempty"`
	SnapshotJSON         string     `json:"snapshot_json,omitempty"`
	IsFixture            bool       `json:"is_fixture"`
	Provenance           string     `json:"provenance"` // linked | demo | legacy_unlinked
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
	Dependencies         []cleanupDependencyCheck `json:"dependencies,omitempty"`
	Decisions            []cleanupOwnershipDecision `json:"decisions,omitempty"`
}

type cleanupRun struct {
	ID                 int        `json:"id"`
	ProjectID          int        `json:"project_id"`
	Environment        string     `json:"environment"`
	Status             string     `json:"status"` // queued | running | completed | partial | failed
	EvidenceWindowDays int        `json:"evidence_window_days"`
	CloudAccountIDs    []int      `json:"cloud_account_ids"`
	Regions            []string   `json:"regions"`
	Rules              []string   `json:"rules"`
	CoverageJSON       string     `json:"coverage_json,omitempty"`
	CandidatesCreated  int        `json:"candidates_created"`
	AccountsScanned    int        `json:"accounts_scanned"`
	AccountsSkipped    int        `json:"accounts_skipped"`
	Note               string     `json:"note"`
	CreatedBy          *int       `json:"created_by,omitempty"`
	StartedAt          *time.Time `json:"started_at,omitempty"`
	FinishedAt         *time.Time `json:"finished_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	AccountResults     []cleanupRunAccountResult `json:"account_results,omitempty"`
}

type cleanupRunAccountResult struct {
	ID             int       `json:"id"`
	RunID          int       `json:"run_id"`
	CloudAccountID int       `json:"cloud_account_id"`
	AccountLabel   string    `json:"account_label"`
	Provider       string    `json:"provider"`
	AccountRef     string    `json:"account_ref"`
	Region         string    `json:"region"`
	Complete       bool      `json:"complete"`
	ResourceCount  int       `json:"resource_count"`
	Candidates     int       `json:"candidates"`
	Error          string    `json:"error"`
	ScannedAt      time.Time `json:"scanned_at"`
}

type cleanupChartSeries struct {
	ByType []cleanupNamedCount `json:"by_type"`
	Trend  []cleanupTrendPoint `json:"trend"`
	Funnel []cleanupNamedCount `json:"funnel"`
}

type cleanupNamedCount struct {
	Name  string  `json:"name"`
	Count int     `json:"count"`
	Value float64 `json:"value,omitempty"`
}

type cleanupTrendPoint struct {
	Day       string `json:"day"`
	Detected  int    `json:"detected"`
	Kept      int    `json:"kept"`
	Proposed  int    `json:"proposed"`
}

type cleanupAccountOption struct {
	ID          int      `json:"id"`
	Provider    string   `json:"provider"`
	AccountID   string   `json:"account_id"`
	DisplayName string   `json:"display_name"`
	Status      string   `json:"status"`
	ProjectID   int      `json:"project_id,omitempty"`
	Environments []string `json:"environments"`
	Regions     []string `json:"regions"`
}

type cleanupDependencyCheck struct {
	ID            int       `json:"id"`
	CandidateID   int       `json:"candidate_id"`
	CheckKey      string    `json:"check_key"`
	Label         string    `json:"label"`
	Status        string    `json:"status"` // passed | blocked | unknown
	Detail        string    `json:"detail"`
	Source        string    `json:"source"`
	CheckedAt     time.Time `json:"checked_at"`
}

type cleanupOwnershipDecision struct {
	ID          int       `json:"id"`
	CandidateID int       `json:"candidate_id"`
	Decision    string    `json:"decision"`
	Reason      string    `json:"reason"`
	ReviewUntil *time.Time `json:"review_until,omitempty"`
	ActorUserID *int      `json:"actor_user_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type cleanupRetirementPlan struct {
	ID                    int        `json:"id"`
	ProjectID             int        `json:"project_id"`
	Environment           string     `json:"environment"`
	Title                 string     `json:"title"`
	Rationale             string     `json:"rationale"`
	Status                string     `json:"status"`
	PlanHash              string     `json:"plan_hash"`
	CandidateIDs          []int      `json:"candidate_ids"`
	TargetsJSON           string     `json:"targets_json"`
	DependencyEvidence    string     `json:"dependency_evidence"`
	BackupRefs            string     `json:"backup_refs"`
	IrreversibilityAck    bool       `json:"irreversibility_ack"`
	ExecutionWindowStart  *time.Time `json:"execution_window_start,omitempty"`
	ExecutionWindowEnd    *time.Time `json:"execution_window_end,omitempty"`
	OwnerUserID           *int       `json:"owner_user_id,omitempty"`
	ApproverUserID        *int       `json:"approver_user_id,omitempty"`
	ApprovedAt            *time.Time `json:"approved_at,omitempty"`
	ExpiresAt             *time.Time `json:"expires_at,omitempty"`
	ChangeID              *int       `json:"change_id,omitempty"`
	ChangeNumber          string     `json:"change_number"`
	SavingsState          string     `json:"savings_state"`
	EstimatedMonthly      *float64   `json:"estimated_monthly,omitempty"`
	VerifiedMonthly       *float64   `json:"verified_monthly,omitempty"`
	CostCurrency          string     `json:"cost_currency"`
	PreflightJSON         string     `json:"preflight_json,omitempty"`
	ExecutionDisabled     bool       `json:"execution_disabled"`
	CreatedBy             *int       `json:"created_by,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
	Candidates            []cleanupCandidate `json:"candidates,omitempty"`
	ExecutionAttempts     []cleanupExecutionAttempt `json:"execution_attempts,omitempty"`
	RecoveryLimits        string     `json:"recovery_limits,omitempty"`
	ExecutionMode         string     `json:"execution_mode,omitempty"`
}

type cleanupExecutionAttempt struct {
	ID              int        `json:"id"`
	PlanID          int        `json:"plan_id"`
	CandidateID     int        `json:"candidate_id"`
	ResourceID      string     `json:"resource_id"`
	ResourceType    string     `json:"resource_type"`
	Status          string     `json:"status"`
	Mode            string     `json:"mode"` // simulate | live
	ProviderOpID    string     `json:"provider_op_id"`
	IntentJSON      string     `json:"intent_json,omitempty"`
	ResultJSON      string     `json:"result_json,omitempty"`
	Error           string     `json:"error"`
	RecoveryNote    string     `json:"recovery_note"`
	VerifiedAbsent  bool       `json:"verified_absent"`
	ActorUserID     *int       `json:"actor_user_id,omitempty"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

type cleanupSummary struct {
	AwaitingReview    int     `json:"awaiting_review"`
	BlockedEvidence   int     `json:"blocked_evidence"`
	ApprovedPlans     int     `json:"approved_plans"`
	VerifiedSavings   int     `json:"verified_savings"`
	PotentialMonthly  float64 `json:"potential_monthly"`
	Currency          string  `json:"currency"`
	InventoryCoverage string  `json:"inventory_coverage"` // complete | partial | missing | no_accounts
	InventoryNote     string  `json:"inventory_note"`
	AccountsAvailable int     `json:"accounts_available"`
	AccountsHealthy   int     `json:"accounts_healthy"`
	RunsCompleted     int     `json:"runs_completed"`
	PlansAwaiting     int     `json:"plans_awaiting_approval"`
	DemoExcluded      int     `json:"demo_excluded"`
	DemoMode          bool    `json:"demo_mode"`
	PeriodHours       int     `json:"period_hours"`
}

type cleanupActivityItem struct {
	ID          int       `json:"id"`
	ProjectID   int       `json:"project_id"`
	CandidateID *int      `json:"candidate_id,omitempty"`
	PlanID      *int      `json:"plan_id,omitempty"`
	ActorUserID *int      `json:"actor_user_id,omitempty"`
	Action      string    `json:"action"`
	Summary     string    `json:"summary"`
	CreatedAt   time.Time `json:"created_at"`
}

type cleanupInventorySnapshot struct {
	ID           int       `json:"id"`
	ProjectID    int       `json:"project_id"`
	Provider     string    `json:"provider"`
	AccountID    string    `json:"account_id"`
	Region       string    `json:"region"`
	Complete     bool      `json:"complete"`
	ResourceCount int      `json:"resource_count"`
	Version      string    `json:"version"`
	ScannedAt    time.Time `json:"scanned_at"`
	Note         string    `json:"note"`
}

func migrateCleanupSchema() {
	if DB == nil {
		return
	}

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_inventory_snapshots (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			provider VARCHAR(32) NOT NULL DEFAULT 'aws',
			account_id VARCHAR(128) NOT NULL DEFAULT '',
			region VARCHAR(64) NOT NULL DEFAULT '',
			complete BOOLEAN NOT NULL DEFAULT FALSE,
			resource_count INTEGER NOT NULL DEFAULT 0,
			version VARCHAR(64) NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT '',
			scanned_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_snapshots_project ON cleanup_inventory_snapshots(project_id, scanned_at DESC)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_candidates (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			provider VARCHAR(32) NOT NULL DEFAULT 'aws',
			account_id VARCHAR(128) NOT NULL DEFAULT '',
			region VARCHAR(64) NOT NULL DEFAULT '',
			resource_type VARCHAR(64) NOT NULL,
			resource_id VARCHAR(256) NOT NULL,
			display_name VARCHAR(256) NOT NULL DEFAULT '',
			rule_id VARCHAR(64) NOT NULL,
			rule_version VARCHAR(32) NOT NULL DEFAULT '1',
			reason TEXT NOT NULL DEFAULT '',
			evidence_window_days INTEGER NOT NULL DEFAULT 14,
			evidence_complete BOOLEAN NOT NULL DEFAULT FALSE,
			evidence_summary TEXT NOT NULL DEFAULT '',
			dependency_coverage VARCHAR(32) NOT NULL DEFAULT 'unknown',
			owner_name VARCHAR(256) NOT NULL DEFAULT '',
			owner_user_id INTEGER,
			estimated_cost_monthly DOUBLE PRECISION,
			cost_currency VARCHAR(8) NOT NULL DEFAULT 'USD',
			cost_confidence VARCHAR(32) NOT NULL DEFAULT 'unknown',
			review_state VARCHAR(64) NOT NULL DEFAULT 'detected',
			keep_until TIMESTAMP,
			inventory_resource_id INTEGER,
			snapshot_json TEXT NOT NULL DEFAULT '{}',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`ALTER TABLE cleanup_candidates ADD COLUMN IF NOT EXISTS cloud_account_id INTEGER`)
	_, _ = DB.Exec(`ALTER TABLE cleanup_candidates ADD COLUMN IF NOT EXISTS cleanup_run_id INTEGER`)
	_, _ = DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_cleanup_candidates_dedupe
		ON cleanup_candidates(provider, account_id, region, resource_id, rule_id)
		WHERE review_state NOT IN ('kept', 'ineligible')`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_candidates_project ON cleanup_candidates(project_id, review_state, updated_at DESC)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_runs (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			status VARCHAR(64) NOT NULL DEFAULT 'queued',
			evidence_window_days INTEGER NOT NULL DEFAULT 14,
			cloud_account_ids_json TEXT NOT NULL DEFAULT '[]',
			regions_json TEXT NOT NULL DEFAULT '[]',
			rules_json TEXT NOT NULL DEFAULT '[]',
			coverage_json TEXT NOT NULL DEFAULT '{}',
			candidates_created INTEGER NOT NULL DEFAULT 0,
			accounts_scanned INTEGER NOT NULL DEFAULT 0,
			accounts_skipped INTEGER NOT NULL DEFAULT 0,
			note TEXT NOT NULL DEFAULT '',
			created_by INTEGER,
			started_at TIMESTAMP,
			finished_at TIMESTAMP,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_runs_project ON cleanup_runs(project_id, created_at DESC)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_run_account_results (
			id SERIAL PRIMARY KEY,
			run_id INTEGER NOT NULL REFERENCES cleanup_runs(id) ON DELETE CASCADE,
			cloud_account_id INTEGER NOT NULL,
			account_label VARCHAR(256) NOT NULL DEFAULT '',
			provider VARCHAR(32) NOT NULL DEFAULT '',
			account_ref VARCHAR(128) NOT NULL DEFAULT '',
			region VARCHAR(64) NOT NULL DEFAULT '',
			complete BOOLEAN NOT NULL DEFAULT FALSE,
			resource_count INTEGER NOT NULL DEFAULT 0,
			candidates INTEGER NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			scanned_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_run_results_run ON cleanup_run_account_results(run_id)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_dependency_checks (
			id SERIAL PRIMARY KEY,
			candidate_id INTEGER NOT NULL REFERENCES cleanup_candidates(id) ON DELETE CASCADE,
			check_key VARCHAR(64) NOT NULL,
			label VARCHAR(256) NOT NULL DEFAULT '',
			status VARCHAR(32) NOT NULL DEFAULT 'unknown',
			detail TEXT NOT NULL DEFAULT '',
			source VARCHAR(128) NOT NULL DEFAULT '',
			checked_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_deps_candidate ON cleanup_dependency_checks(candidate_id)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_ownership_decisions (
			id SERIAL PRIMARY KEY,
			candidate_id INTEGER NOT NULL REFERENCES cleanup_candidates(id) ON DELETE CASCADE,
			decision VARCHAR(32) NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			review_until TIMESTAMP,
			actor_user_id INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_decisions_candidate ON cleanup_ownership_decisions(candidate_id, created_at DESC)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_retirement_plans (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			title VARCHAR(256) NOT NULL DEFAULT '',
			rationale TEXT NOT NULL DEFAULT '',
			status VARCHAR(64) NOT NULL DEFAULT 'awaiting_approval',
			plan_hash VARCHAR(128) NOT NULL DEFAULT '',
			candidate_ids_json TEXT NOT NULL DEFAULT '[]',
			targets_json TEXT NOT NULL DEFAULT '[]',
			dependency_evidence TEXT NOT NULL DEFAULT '',
			backup_refs TEXT NOT NULL DEFAULT '',
			irreversibility_ack BOOLEAN NOT NULL DEFAULT FALSE,
			execution_window_start TIMESTAMP,
			execution_window_end TIMESTAMP,
			owner_user_id INTEGER,
			approver_user_id INTEGER,
			approved_at TIMESTAMP,
			expires_at TIMESTAMP,
			change_id INTEGER,
			change_number VARCHAR(64) NOT NULL DEFAULT '',
			savings_state VARCHAR(32) NOT NULL DEFAULT 'estimated',
			estimated_monthly DOUBLE PRECISION,
			verified_monthly DOUBLE PRECISION,
			cost_currency VARCHAR(8) NOT NULL DEFAULT 'USD',
			preflight_json TEXT NOT NULL DEFAULT '{}',
			created_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_plans_project ON cleanup_retirement_plans(project_id, status, updated_at DESC)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_execution_attempts (
			id SERIAL PRIMARY KEY,
			plan_id INTEGER NOT NULL REFERENCES cleanup_retirement_plans(id) ON DELETE CASCADE,
			candidate_id INTEGER NOT NULL,
			resource_id VARCHAR(256) NOT NULL DEFAULT '',
			resource_type VARCHAR(64) NOT NULL DEFAULT '',
			status VARCHAR(64) NOT NULL DEFAULT 'queued',
			mode VARCHAR(32) NOT NULL DEFAULT 'simulate',
			provider_op_id VARCHAR(256) NOT NULL DEFAULT '',
			intent_json TEXT NOT NULL DEFAULT '{}',
			result_json TEXT NOT NULL DEFAULT '{}',
			error TEXT NOT NULL DEFAULT '',
			recovery_note TEXT NOT NULL DEFAULT '',
			verified_absent BOOLEAN NOT NULL DEFAULT FALSE,
			actor_user_id INTEGER,
			started_at TIMESTAMP,
			finished_at TIMESTAMP,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_attempts_plan ON cleanup_execution_attempts(plan_id, created_at DESC)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_schedules (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			enabled BOOLEAN NOT NULL DEFAULT FALSE,
			cloud_account_ids_json TEXT NOT NULL DEFAULT '[]',
			regions_json TEXT NOT NULL DEFAULT '[]',
			rules_json TEXT NOT NULL DEFAULT '[]',
			evidence_window_days INTEGER NOT NULL DEFAULT 14,
			cron_note VARCHAR(128) NOT NULL DEFAULT 'daily',
			last_run_at TIMESTAMP,
			created_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_cleanup_schedules_project_env ON cleanup_schedules(project_id, environment)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_activity (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			candidate_id INTEGER,
			plan_id INTEGER,
			actor_user_id INTEGER,
			action VARCHAR(64) NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_activity_project ON cleanup_activity(project_id, created_at DESC)`)

	// Existing demo fixtures must not claim complete evidence or inflate trust signals.
	_, _ = DB.Exec(`
		UPDATE cleanup_candidates
		SET evidence_complete = FALSE,
		    evidence_summary = CASE
		      WHEN evidence_summary ILIKE '%incomplete%' THEN evidence_summary
		      ELSE 'Incomplete evidence (demo fixture): continuous attachment/activity telemetry is not available.'
		    END,
		    reason = CASE
		      WHEN resource_type = 'static_address' THEN
		        'Unassociated when last observed. Continuous inactivity over ' || COALESCE(evidence_window_days, 14)::text || ' days has not been verified.'
		      ELSE
		        'Unattached when last observed. Continuous inactivity over ' || COALESCE(evidence_window_days, 14)::text || ' days has not been verified.'
		    END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE display_name LIKE '%[FIXTURE]%'
		   OR LOWER(resource_id) LIKE '%demo%'
		   OR COALESCE(snapshot_json,'') ILIKE '%"fixture":true%'
		   OR COALESCE(snapshot_json,'') ILIKE '%"fixture": true%'
	`)
	// Non-fixture rows with incomplete evidence must not claim continuous inactivity in the reason.
	_, _ = DB.Exec(`
		UPDATE cleanup_candidates
		SET reason = CASE
		      WHEN resource_type = 'static_address' THEN
		        'Unassociated when last observed. Continuous inactivity over ' || COALESCE(evidence_window_days, 14)::text || ' days has not been verified.'
		      WHEN resource_type = 'block_volume' THEN
		        'Unattached when last observed. Continuous inactivity over ' || COALESCE(evidence_window_days, 14)::text || ' days has not been verified.'
		      ELSE
		        'Idle when last observed. Continuous inactivity over ' || COALESCE(evidence_window_days, 14)::text || ' days has not been verified.'
		    END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE evidence_complete = FALSE
		  AND (
		    reason ILIKE '%continuously unattached%'
		    OR reason ILIKE '%unassociated for evidence window%'
		    OR (reason ILIKE '%for % days%' AND reason NOT ILIKE '%has not been verified%')
		  )
		  AND display_name NOT LIKE '%[FIXTURE]%'
		  AND LOWER(resource_id) NOT LIKE '%demo%'
		  AND COALESCE(snapshot_json,'') NOT ILIKE '%"fixture":true%'
		  AND COALESCE(snapshot_json,'') NOT ILIKE '%"fixture": true%'
	`)
	_, _ = DB.Exec(`
		UPDATE cleanup_dependency_checks
		SET status = 'unknown',
		    detail = CASE
		      WHEN check_key = 'retention' THEN 'No hold tag found in inventory purpose/lifecycle fields. Retention constraints are not independently verified.'
		      WHEN check_key = 'attachment' THEN 'Inventory status shows no attachment record, but continuous attachment telemetry was not verified for the full evidence window.'
		      WHEN check_key = 'activity' THEN 'Incomplete evidence: continuous activity telemetry for the full evidence window is unavailable.'
		      ELSE detail
		    END,
		    checked_at = CURRENT_TIMESTAMP
		WHERE candidate_id IN (
		  SELECT id FROM cleanup_candidates
		  WHERE display_name LIKE '%[FIXTURE]%'
		     OR LOWER(resource_id) LIKE '%demo%'
		     OR COALESCE(snapshot_json,'') ILIKE '%"fixture":true%'
		     OR COALESCE(snapshot_json,'') ILIKE '%"fixture": true%'
		)
		AND check_key IN ('retention','attachment','activity')
		AND status = 'passed'
	`)
}
