package main

import "time"

const (
	connModeLive   = "live"
	connModeStatic = "static"

	connProtocolTCP = "tcp"
	connProtocolTLS = "tls"
	connProtocolDNS = "dns"

	connRunQueued    = "queued"
	connRunRunning   = "running"
	connRunCompleted = "completed"
	connRunPartial   = "partial"
	connRunFailed    = "failed"
	connRunTimedOut  = "timed_out"
	connRunCancelled = "cancelled"

	connVerdictReachable   = "reachable"
	connVerdictBlocked     = "blocked"
	connVerdictInconclusive = "inconclusive"

	connPhaseChecked     = "checked"
	connPhaseFailed      = "failed"
	connPhaseNotChecked  = "not_checked"
	connPhaseUnsupported = "unsupported"

	connPhaseDNS     = "dns"
	connPhaseRouting = "routing"
	connPhaseTCP     = "tcp"
	connPhaseTLS     = "tls"

	connAgentHealthy   = "healthy"
	connAgentStale     = "stale"
	connAgentMissing   = "unavailable"
)

type connectivityAgent struct {
	ID            int        `json:"id"`
	ProjectID     int        `json:"project_id"`
	Environment   string     `json:"environment"`
	Name          string     `json:"name"`
	SourceKind    string     `json:"source_kind"`
	SourceRef     string     `json:"source_ref"`
	Region        string     `json:"region"`
	OwnerTeamID   *int       `json:"owner_team_id,omitempty"`
	OwnerTeam     string     `json:"owner_team"`
	Status        string     `json:"status"`
	LastSeenAt    *time.Time `json:"last_seen_at,omitempty"`
	LastError     string     `json:"last_error"`
	Capabilities  []string   `json:"capabilities"`
	TokenHint     string     `json:"token_hint,omitempty"`
	IsFixture     bool       `json:"is_fixture"`
	CreatedBy     *int       `json:"created_by,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type connectivityEndpoint struct {
	ID          int       `json:"id"`
	ProjectID   int       `json:"project_id"`
	Environment string    `json:"environment"`
	Kind        string    `json:"kind"` // catalogue | hostname | resource
	Label       string    `json:"label"`
	Hostname    string    `json:"hostname"`
	Port        int       `json:"port"`
	Protocol    string    `json:"protocol"`
	ResourceRef string    `json:"resource_ref"`
	Allowlisted bool      `json:"allowlisted"`
	CreatedBy   *int      `json:"created_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type connectivitySavedPair struct {
	ID              int       `json:"id"`
	ProjectID       int       `json:"project_id"`
	Environment     string    `json:"environment"`
	Label           string    `json:"label"`
	SourceAgentID   int       `json:"source_agent_id"`
	DestinationHost string    `json:"destination_host"`
	DestinationPort int       `json:"destination_port"`
	Protocol        string    `json:"protocol"`
	Mode            string    `json:"mode"`
	CreatedAt       time.Time `json:"created_at"`
}

type connectivityPreview struct {
	ID                int      `json:"id"`
	ProjectID         int      `json:"project_id"`
	Environment       string   `json:"environment"`
	SourceAgentID     int      `json:"source_agent_id"`
	SourceLabel       string   `json:"source_label"`
	DestinationHost   string   `json:"destination_host"`
	DestinationPort   int      `json:"destination_port"`
	Protocol          string   `json:"protocol"`
	Mode              string   `json:"mode"`
	Provider          string   `json:"provider"`
	ResolvedTarget    string   `json:"resolved_target"`
	PlanHash          string   `json:"plan_hash"`
	ProbeCount        int      `json:"probe_count"`
	ConnectTimeoutSec int      `json:"connect_timeout_sec"`
	OverallTimeoutSec int      `json:"overall_timeout_sec"`
	EstimatedCharge   string   `json:"estimated_charge"`
	CapabilityGaps    []string `json:"capability_gaps"`
	ApprovalRequired  bool     `json:"approval_required"`
	ExpiresAt         string   `json:"expires_at"`
	CreatedBy         *int     `json:"created_by,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

type connectivityPhaseObservation struct {
	ID          int    `json:"id"`
	RunID       int    `json:"run_id"`
	Phase       string `json:"phase"`
	Mode        string `json:"mode"` // live | static
	State       string `json:"state"`
	LatencyMS   *int   `json:"latency_ms,omitempty"`
	Detail      string `json:"detail"`
	Evidence    string `json:"evidence"`
	ErrorCategory string `json:"error_category,omitempty"`
	OccurredAt  string `json:"occurred_at"`
}

type connectivityConfigSnapshot struct {
	ID          int    `json:"id"`
	RunID       int    `json:"run_id"`
	Provider    string `json:"provider"`
	OperationID string `json:"operation_id"`
	Summary     string `json:"summary"`
	RawJSON     string `json:"raw_json,omitempty"`
	FreshnessAt string `json:"freshness_at"`
	Stale       bool   `json:"stale"`
}

type connectivityActivity struct {
	ID          int    `json:"id"`
	RunID       int    `json:"run_id"`
	ActorUserID *int   `json:"actor_user_id,omitempty"`
	Action      string `json:"action"`
	Summary     string `json:"summary"`
	CreatedAt   string `json:"created_at"`
}

type connectivityRun struct {
	ID                 int                           `json:"id"`
	ProjectID          int                           `json:"project_id"`
	Environment        string                        `json:"environment"`
	PreviewID          int                           `json:"preview_id"`
	PlanHash           string                        `json:"plan_hash"`
	SourceAgentID      int                           `json:"source_agent_id"`
	SourceLabel        string                        `json:"source_label"`
	DestinationHost    string                        `json:"destination_host"`
	DestinationPort    int                           `json:"destination_port"`
	Protocol           string                        `json:"protocol"`
	Mode               string                        `json:"mode"`
	Provider           string                        `json:"provider"`
	Status             string                        `json:"status"`
	Verdict            string                        `json:"verdict"`
	Headline           string                        `json:"headline"`
	Explanation        string                        `json:"explanation"`
	Limitations        []string                      `json:"limitations"`
	ProviderOpID       string                        `json:"provider_operation_id,omitempty"`
	LeaseUntil         *time.Time                    `json:"lease_until,omitempty"`
	StartedAt          *time.Time                    `json:"started_at,omitempty"`
	FinishedAt         *time.Time                    `json:"finished_at,omitempty"`
	CancelRequested    bool                          `json:"cancel_requested"`
	LinkedIncidentID   *int                          `json:"linked_incident_id,omitempty"`
	LinkedIncidentNumber string                      `json:"linked_incident_number,omitempty"`
	Phases             []connectivityPhaseObservation `json:"phases,omitempty"`
	ConfigSnapshots    []connectivityConfigSnapshot  `json:"config_snapshots,omitempty"`
	Activity           []connectivityActivity        `json:"activity,omitempty"`
	CreatedBy          *int                          `json:"created_by,omitempty"`
	CreatedAt          time.Time                     `json:"created_at"`
	UpdatedAt          time.Time                     `json:"updated_at"`
}

type connectivitySummary struct {
	RecentFailedProbes   int `json:"recent_failed_probes"`
	InconclusiveAnalyses int `json:"inconclusive_analyses"`
	ActiveRuns           int `json:"active_runs"`
	AgentsUnavailable    int `json:"agents_unavailable"`
	PeriodHours          int `json:"period_hours"`
}

type connectivityProviderCapability struct {
	Provider          string   `json:"provider"`
	DisplayName       string   `json:"display_name"`
	SourceTypes       []string `json:"source_types"`
	DestinationTypes  []string `json:"destination_types"`
	Protocols         []string `json:"protocols"`
	Regions           []string `json:"regions"`
	IdentityNotes     string   `json:"identity_notes"`
	SupportsStatic    bool     `json:"supports_static"`
	SupportsLive      bool     `json:"supports_live"`
	CostBasis         string   `json:"cost_basis"`
	PathLimits        string   `json:"path_limits"`
	Enabled           bool     `json:"enabled"`
	DisabledReason    string   `json:"disabled_reason,omitempty"`
}

func migrateConnectivitySchema() {
	if DB == nil {
		return
	}
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_agents (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			name VARCHAR(256) NOT NULL,
			source_kind VARCHAR(64) NOT NULL DEFAULT 'registered_agent',
			source_ref VARCHAR(512) NOT NULL DEFAULT '',
			region VARCHAR(128) NOT NULL DEFAULT '',
			owner_team_id INTEGER,
			owner_team VARCHAR(256) NOT NULL DEFAULT '',
			status VARCHAR(64) NOT NULL DEFAULT 'unavailable',
			last_seen_at TIMESTAMP,
			last_error TEXT NOT NULL DEFAULT '',
			capabilities_json TEXT NOT NULL DEFAULT '[]',
			token_hash VARCHAR(128) NOT NULL DEFAULT '',
			token_hint VARCHAR(64) NOT NULL DEFAULT '',
			created_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_connectivity_agents_project ON connectivity_agents(project_id)`)
	_, _ = DB.Exec(`ALTER TABLE connectivity_agents ADD COLUMN IF NOT EXISTS is_fixture BOOLEAN NOT NULL DEFAULT FALSE`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_endpoints (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			kind VARCHAR(64) NOT NULL DEFAULT 'hostname',
			label VARCHAR(256) NOT NULL DEFAULT '',
			hostname VARCHAR(512) NOT NULL,
			port INTEGER NOT NULL DEFAULT 443,
			protocol VARCHAR(32) NOT NULL DEFAULT 'tls',
			resource_ref VARCHAR(512) NOT NULL DEFAULT '',
			allowlisted BOOLEAN NOT NULL DEFAULT FALSE,
			created_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_connectivity_endpoints_project ON connectivity_endpoints(project_id)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_saved_pairs (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			label VARCHAR(256) NOT NULL DEFAULT '',
			source_agent_id INTEGER NOT NULL,
			destination_host VARCHAR(512) NOT NULL,
			destination_port INTEGER NOT NULL,
			protocol VARCHAR(32) NOT NULL,
			mode VARCHAR(32) NOT NULL DEFAULT 'live',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_previews (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			source_agent_id INTEGER NOT NULL,
			source_label VARCHAR(256) NOT NULL DEFAULT '',
			destination_host VARCHAR(512) NOT NULL,
			destination_port INTEGER NOT NULL,
			protocol VARCHAR(32) NOT NULL,
			mode VARCHAR(32) NOT NULL,
			provider VARCHAR(64) NOT NULL DEFAULT 'agent',
			resolved_target VARCHAR(512) NOT NULL DEFAULT '',
			plan_hash VARCHAR(128) NOT NULL,
			probe_count INTEGER NOT NULL DEFAULT 1,
			connect_timeout_sec INTEGER NOT NULL DEFAULT 5,
			overall_timeout_sec INTEGER NOT NULL DEFAULT 60,
			estimated_charge VARCHAR(128) NOT NULL DEFAULT '',
			capability_gaps_json TEXT NOT NULL DEFAULT '[]',
			approval_required BOOLEAN NOT NULL DEFAULT FALSE,
			expires_at TIMESTAMP NOT NULL,
			created_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_runs (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			preview_id INTEGER NOT NULL,
			plan_hash VARCHAR(128) NOT NULL,
			source_agent_id INTEGER NOT NULL,
			source_label VARCHAR(256) NOT NULL DEFAULT '',
			destination_host VARCHAR(512) NOT NULL,
			destination_port INTEGER NOT NULL,
			protocol VARCHAR(32) NOT NULL,
			mode VARCHAR(32) NOT NULL,
			provider VARCHAR(64) NOT NULL DEFAULT 'agent',
			status VARCHAR(64) NOT NULL DEFAULT 'queued',
			verdict VARCHAR(64) NOT NULL DEFAULT 'inconclusive',
			headline VARCHAR(512) NOT NULL DEFAULT '',
			explanation TEXT NOT NULL DEFAULT '',
			limitations_json TEXT NOT NULL DEFAULT '[]',
			provider_operation_id VARCHAR(256) NOT NULL DEFAULT '',
			lease_until TIMESTAMP,
			started_at TIMESTAMP,
			finished_at TIMESTAMP,
			cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
			linked_incident_id INTEGER,
			linked_incident_number VARCHAR(64) NOT NULL DEFAULT '',
			idempotency_key VARCHAR(128) NOT NULL DEFAULT '',
			created_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_connectivity_runs_project ON connectivity_runs(project_id, created_at DESC)`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_connectivity_runs_status ON connectivity_runs(status)`)
	_, _ = DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_connectivity_runs_idem ON connectivity_runs(project_id, idempotency_key) WHERE idempotency_key <> ''`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_phase_observations (
			id SERIAL PRIMARY KEY,
			run_id INTEGER NOT NULL REFERENCES connectivity_runs(id) ON DELETE CASCADE,
			phase VARCHAR(64) NOT NULL,
			mode VARCHAR(32) NOT NULL DEFAULT 'live',
			state VARCHAR(64) NOT NULL,
			latency_ms INTEGER,
			detail TEXT NOT NULL DEFAULT '',
			evidence TEXT NOT NULL DEFAULT '',
			error_category VARCHAR(128) NOT NULL DEFAULT '',
			occurred_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_connectivity_phases_run ON connectivity_phase_observations(run_id)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_config_snapshots (
			id SERIAL PRIMARY KEY,
			run_id INTEGER NOT NULL REFERENCES connectivity_runs(id) ON DELETE CASCADE,
			provider VARCHAR(64) NOT NULL,
			operation_id VARCHAR(256) NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			raw_json TEXT NOT NULL DEFAULT '',
			freshness_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			stale BOOLEAN NOT NULL DEFAULT FALSE
		)
	`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_activity (
			id SERIAL PRIMARY KEY,
			run_id INTEGER NOT NULL REFERENCES connectivity_runs(id) ON DELETE CASCADE,
			actor_user_id INTEGER,
			action VARCHAR(64) NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS connectivity_agent_jobs (
			id SERIAL PRIMARY KEY,
			run_id INTEGER NOT NULL,
			agent_id INTEGER NOT NULL,
			nonce VARCHAR(128) NOT NULL,
			payload_json TEXT NOT NULL,
			signature VARCHAR(256) NOT NULL DEFAULT '',
			expires_at TIMESTAMP NOT NULL,
			claimed_at TIMESTAMP,
			completed_at TIMESTAMP,
			result_json TEXT NOT NULL DEFAULT '',
			status VARCHAR(64) NOT NULL DEFAULT 'pending'
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_connectivity_agent_jobs_agent ON connectivity_agent_jobs(agent_id, status)`)
}
