package main

import "time"

const (
	cleanupCandDetected       = "detected"
	cleanupCandInvestigating  = "investigating"
	cleanupCandOwnerReview    = "owner_review"
	cleanupCandKept           = "kept"
	cleanupCandRetireProposed = "retirement_proposed"
	cleanupCandIneligible     = "ineligible"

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

	cleanupSavingsPending   = "pending_evidence"
	cleanupSavingsEstimated = "estimated"
	cleanupSavingsVerified  = "verified"

	cleanupRuleUnattachedVolume = "unattached_volume"
	cleanupRuleUnassociatedIP   = "unassociated_static_address"
)

type cleanupCandidate struct {
	ID                   int        `json:"id"`
	ProjectID            int        `json:"project_id"`
	Environment          string     `json:"environment"`
	Provider             string     `json:"provider"`
	AccountID            string     `json:"account_id"`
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
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
	Dependencies         []cleanupDependencyCheck `json:"dependencies,omitempty"`
	Decisions            []cleanupOwnershipDecision `json:"decisions,omitempty"`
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
}

type cleanupSummary struct {
	AwaitingReview   int     `json:"awaiting_review"`
	BlockedEvidence  int     `json:"blocked_evidence"`
	ApprovedPlans    int     `json:"approved_plans"`
	VerifiedSavings  int     `json:"verified_savings"`
	PotentialMonthly float64 `json:"potential_monthly"`
	Currency         string  `json:"currency"`
	InventoryCoverage string `json:"inventory_coverage"` // complete | partial | missing
	InventoryNote    string  `json:"inventory_note"`
	PeriodHours      int     `json:"period_hours"`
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
	_, _ = DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_cleanup_candidates_dedupe
		ON cleanup_candidates(provider, account_id, region, resource_id, rule_id)
		WHERE review_state NOT IN ('kept', 'ineligible')`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_cleanup_candidates_project ON cleanup_candidates(project_id, review_state, updated_at DESC)`)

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
}
