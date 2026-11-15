package main

import "time"

const (
	k8sFailureCompletenessObserved  = "observed"
	k8sFailureCompletenessEnriching = "enriching"
	k8sFailureCompletenessComplete  = "complete"
	k8sFailureCompletenessPartial   = "partial"

	k8sFailureInvestigationOpen     = "open"
	k8sFailureInvestigationReviewed = "reviewed"
	k8sFailureInvestigationLinked   = "linked"
	k8sFailureInvestigationClosed   = "closed"

	k8sFailureKindRestart     = "container_restart"
	k8sFailureKindReplacement = "pod_replacement"
	k8sFailureKindEviction    = "eviction"
	k8sFailureKindNode        = "node_unavailable"
	k8sFailureKindRollout     = "rollout"

	k8sCollectorCoverageCurrent      = "current"
	k8sCollectorCoverageGap          = "gap"
	k8sCollectorCoverageStale        = "stale"
	k8sCollectorCoverageNotConnected = "not_connected"
	k8sCollectorCoverageUnknown      = "unknown"
)

type k8sFailureNamespaceMapping struct {
	Namespace   string `json:"namespace"`
	ServiceID   *int   `json:"service_id,omitempty"`
	ServiceName string `json:"service_name,omitempty"`
	Environment string `json:"environment,omitempty"`
	Mapped      bool   `json:"mapped"`
	Suggested   bool   `json:"suggested,omitempty"`
}

type k8sFailureCollector struct {
	ID                 int                           `json:"id"`
	ProjectID          int                           `json:"project_id"`
	Environment        string                        `json:"environment"`
	ClusterUID         string                        `json:"cluster_uid"`
	ClusterName        string                        `json:"cluster_name"`
	ConnectionID       *int                          `json:"connection_id,omitempty"`
	Namespaces         []string                      `json:"namespaces"`
	NamespaceMappings  []k8sFailureNamespaceMapping  `json:"namespace_mappings"`
	OwnerTeamID        *int                          `json:"owner_team_id,omitempty"`
	OwnerTeam          string                        `json:"owner_team"`
	PolicyVersion      string                        `json:"policy_version"`
	CaptureLogs        bool                          `json:"capture_logs"`
	RetainDays         int                           `json:"retain_days"`
	HeartbeatAt        *time.Time                    `json:"heartbeat_at,omitempty"`
	CoverageState      string                        `json:"coverage_state"`
	LastError          string                        `json:"last_error"`
	CreatedBy          *int                          `json:"created_by,omitempty"`
	CreatedAt          time.Time                     `json:"created_at"`
	UpdatedAt          time.Time                     `json:"updated_at"`
	Attention          bool                          `json:"attention"`
	PermissionNote     string                        `json:"permission_note"`
	ConnectionTested   bool                          `json:"connection_tested"`
	LifecycleStatus    string                        `json:"lifecycle_status"`
	TokenHint          string                        `json:"token_hint,omitempty"`
	CheckpointRV       string                        `json:"checkpoint_rv,omitempty"`
	SpoolDrops         int                           `json:"spool_drops"`
	LastRetentionAt    *time.Time                    `json:"last_retention_at,omitempty"`
	RetentionHealth    string                        `json:"retention_health,omitempty"`
}

type k8sFailureRecord struct {
	ID                   int                     `json:"id"`
	ProjectID            int                     `json:"project_id"`
	Environment          string                  `json:"environment"`
	CollectorID          *int                    `json:"collector_id,omitempty"`
	ClusterUID           string                  `json:"cluster_uid"`
	ClusterName          string                  `json:"cluster_name"`
	Namespace            string                  `json:"namespace"`
	PodUID               string                  `json:"pod_uid"`
	PodName              string                  `json:"pod_name"`
	ContainerName        string                  `json:"container_name"`
	ExecutionKey         string                  `json:"execution_key"`
	Workload             string                  `json:"workload"`
	OwnerRef             string                  `json:"owner_ref"`
	ExitReason           string                  `json:"exit_reason"`
	ExitCode             *int                    `json:"exit_code,omitempty"`
	Signal               *int                    `json:"signal,omitempty"`
	RestartCount         int                     `json:"restart_count"`
	FailureKind          string                  `json:"failure_kind"`
	Completeness         string                  `json:"completeness"`
	InvestigationStatus  string                  `json:"investigation_status"`
	ResourcesJSON        string                  `json:"resources_json"`
	StatusJSON           string                  `json:"status_json"`
	OccurredAt           string                  `json:"occurred_at"`
	IngestedAt           string                  `json:"ingested_at"`
	StartedAt            string                  `json:"started_at"`
	FinishedAt           string                  `json:"finished_at"`
	ClockSkew            bool                    `json:"clock_skew"`
	Revision             string                  `json:"revision"`
	ImageDigest          string                  `json:"image_digest"`
	LinkedIncidentID     *int                    `json:"linked_incident_id,omitempty"`
	LinkedIncidentNumber string                  `json:"linked_incident_number,omitempty"`
	Evidence             []k8sFailureEvidence    `json:"evidence,omitempty"`
	Correlations         []k8sFailureCorrelation `json:"correlations,omitempty"`
	Timeline             []k8sFailureTimelineItem `json:"timeline,omitempty"`
	Activity             []k8sFailureActivity    `json:"activity,omitempty"`
	WhatWeKnow           []string                `json:"what_we_know,omitempty"`
	WhatIsUnavailable    []string                `json:"what_is_unavailable,omitempty"`
	EvidenceSummary      *k8sFailureEvidenceSummary `json:"evidence_summary,omitempty"`
}

type k8sFailureEvidenceSummary struct {
	Headline     string   `json:"headline"`
	Bullets      []string `json:"bullets"`
	SourceLinks  []k8sFailureSourceLink `json:"source_links"`
	Limitations  []string `json:"limitations"`
	GeneratedAt  string   `json:"generated_at"`
	Note         string   `json:"note"`
}

type k8sFailureSourceLink struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
	Available bool `json:"available"`
	Reason string `json:"reason,omitempty"`
}

type k8sFailureEvidence struct {
	ID                 int    `json:"id"`
	FailureID          int    `json:"failure_id"`
	Kind               string `json:"kind"`
	ObjectRef          string `json:"object_ref"`
	Checksum           string `json:"checksum"`
	RedactionVersion   string `json:"redaction_version"`
	Availability       string `json:"availability"`
	AvailabilityReason string `json:"availability_reason"`
	Snippet            string `json:"snippet"`
}

type k8sFailureCorrelation struct {
	ID               int    `json:"id"`
	FailureID        int    `json:"failure_id"`
	SourceKind       string `json:"source_kind"`
	SourceRef        string `json:"source_ref"`
	Title            string `json:"title"`
	TimeDeltaSeconds int    `json:"time_delta_seconds"`
	ConfidenceBasis  string `json:"confidence_basis"`
	OccurredAt       string `json:"occurred_at"`
}

type k8sFailureActivity struct {
	ID          int    `json:"id"`
	FailureID   int    `json:"failure_id"`
	ActorUserID *int   `json:"actor_user_id,omitempty"`
	Action      string `json:"action"`
	Summary     string `json:"summary"`
	CreatedAt   string `json:"created_at"`
}

type k8sFailureTimelineItem struct {
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	OccurredAt string `json:"occurred_at"`
	Tone       string `json:"tone"`
	Detail     string `json:"detail,omitempty"`
}

type k8sFailureSummary struct {
	FailuresInPeriod       int `json:"failures_in_period"`
	AffectedWorkloads      int `json:"affected_workloads"`
	PartialCaptures        int `json:"partial_captures"`
	CollectorsNeedingAttention int `json:"collectors_needing_attention"`
}

func migrateK8sFailureRecorderSchema() {
	if DB == nil {
		return
	}
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS k8s_failure_collectors (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			cluster_uid VARCHAR(128) NOT NULL,
			cluster_name VARCHAR(256) NOT NULL,
			connection_id INTEGER,
			namespaces_json TEXT NOT NULL DEFAULT '[]',
			owner_team VARCHAR(256) NOT NULL DEFAULT '',
			policy_version VARCHAR(64) NOT NULL DEFAULT 'v1',
			capture_logs BOOLEAN NOT NULL DEFAULT FALSE,
			retain_days INTEGER NOT NULL DEFAULT 30,
			heartbeat_at TIMESTAMP,
			coverage_state VARCHAR(64) NOT NULL DEFAULT 'not_connected',
			last_error TEXT NOT NULL DEFAULT '',
			created_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (project_id, cluster_uid)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_collectors_project ON k8s_failure_collectors(project_id)`)
	_, _ = DB.Exec(`ALTER TABLE k8s_failure_collectors ADD COLUMN IF NOT EXISTS owner_team_id INTEGER`)
	_, _ = DB.Exec(`ALTER TABLE k8s_failure_collectors ADD COLUMN IF NOT EXISTS namespace_mappings_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_collectors_owner_team ON k8s_failure_collectors(owner_team_id)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS k8s_failure_records (
			id SERIAL PRIMARY KEY,
			project_id INTEGER NOT NULL,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			collector_id INTEGER,
			cluster_uid VARCHAR(128) NOT NULL DEFAULT '',
			cluster_name VARCHAR(256) NOT NULL DEFAULT '',
			namespace VARCHAR(64) NOT NULL,
			pod_uid VARCHAR(64) NOT NULL,
			pod_name VARCHAR(256) NOT NULL DEFAULT '',
			container_name VARCHAR(128) NOT NULL DEFAULT '',
			execution_key VARCHAR(256) NOT NULL DEFAULT '',
			workload VARCHAR(128) NOT NULL DEFAULT '',
			owner_ref VARCHAR(256) NOT NULL DEFAULT '',
			exit_reason TEXT NOT NULL,
			exit_code INTEGER,
			signal INTEGER,
			restart_count INTEGER NOT NULL DEFAULT 0,
			failure_kind VARCHAR(64) NOT NULL DEFAULT 'container_restart',
			completeness VARCHAR(32) NOT NULL DEFAULT 'observed',
			investigation_status VARCHAR(32) NOT NULL DEFAULT 'open',
			resources_json TEXT NOT NULL DEFAULT '{}',
			status_json TEXT NOT NULL DEFAULT '',
			occurred_at VARCHAR(64) NOT NULL,
			ingested_at VARCHAR(64) NOT NULL DEFAULT '',
			started_at VARCHAR(64) NOT NULL DEFAULT '',
			finished_at VARCHAR(64) NOT NULL DEFAULT '',
			clock_skew BOOLEAN NOT NULL DEFAULT FALSE,
			revision VARCHAR(128) NOT NULL DEFAULT '',
			image_digest VARCHAR(80) NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (project_id, cluster_uid, namespace, pod_uid, container_name, execution_key)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_records_project_time ON k8s_failure_records(project_id, occurred_at DESC)`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_records_workload ON k8s_failure_records(project_id, workload)`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_records_completeness ON k8s_failure_records(completeness)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS k8s_failure_evidence (
			id SERIAL PRIMARY KEY,
			failure_id INTEGER NOT NULL,
			kind VARCHAR(64) NOT NULL,
			object_ref TEXT NOT NULL DEFAULT '',
			checksum VARCHAR(128) NOT NULL DEFAULT '',
			redaction_version VARCHAR(32) NOT NULL DEFAULT 'v1',
			availability VARCHAR(32) NOT NULL DEFAULT 'unavailable',
			availability_reason TEXT NOT NULL DEFAULT '',
			snippet TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (failure_id, kind, checksum)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_evidence_failure ON k8s_failure_evidence(failure_id)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS k8s_failure_correlations (
			id SERIAL PRIMARY KEY,
			failure_id INTEGER NOT NULL,
			source_kind VARCHAR(64) NOT NULL,
			source_ref TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			time_delta_seconds INTEGER NOT NULL DEFAULT 0,
			confidence_basis TEXT NOT NULL DEFAULT '',
			occurred_at VARCHAR(64) NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_correlations_failure ON k8s_failure_correlations(failure_id)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS k8s_failure_incident_links (
			id SERIAL PRIMARY KEY,
			failure_id INTEGER NOT NULL,
			internal_incident_id INTEGER NOT NULL,
			link_type VARCHAR(32) NOT NULL DEFAULT 'linked',
			created_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (failure_id, internal_incident_id)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_incident_links_failure ON k8s_failure_incident_links(failure_id)`)

	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS k8s_failure_activity (
			id SERIAL PRIMARY KEY,
			failure_id INTEGER NOT NULL,
			actor_user_id INTEGER,
			action VARCHAR(64) NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_activity_failure ON k8s_failure_activity(failure_id)`)

	_, _ = DB.Exec(`ALTER TABLE k8s_failure_collectors ADD COLUMN IF NOT EXISTS token_hash TEXT NOT NULL DEFAULT ''`)
	_, _ = DB.Exec(`ALTER TABLE k8s_failure_collectors ADD COLUMN IF NOT EXISTS checkpoint_rv TEXT NOT NULL DEFAULT ''`)
	_, _ = DB.Exec(`ALTER TABLE k8s_failure_collectors ADD COLUMN IF NOT EXISTS spool_drops INTEGER NOT NULL DEFAULT 0`)
	_, _ = DB.Exec(`ALTER TABLE k8s_failure_collectors ADD COLUMN IF NOT EXISTS last_retention_at TIMESTAMP`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_k8s_failure_collectors_token ON k8s_failure_collectors(token_hash)`)
}
