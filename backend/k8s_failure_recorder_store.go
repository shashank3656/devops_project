package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	errK8sFailureMissing = errors.New("kubernetes failure not found")
	errK8sFailureInvalid = errors.New("kubernetes failure is invalid")
	errK8sFailureDenied  = errors.New("kubernetes failure is not permitted")
)

func collectorNeedsAttention(item k8sFailureCollector) bool {
	state := strings.ToLower(strings.TrimSpace(item.CoverageState))
	if state == k8sCollectorCoverageGap || state == k8sCollectorCoverageStale || state == k8sCollectorCoverageNotConnected {
		return true
	}
	if item.HeartbeatAt == nil {
		return true
	}
	return time.Since(item.HeartbeatAt.UTC()) > 15*time.Minute
}

func presentCollector(item k8sFailureCollector) k8sFailureCollector {
	if item.Namespaces == nil {
		item.Namespaces = []string{}
	}
	if item.NamespaceMappings == nil {
		item.NamespaceMappings = []k8sFailureNamespaceMapping{}
	}
	if item.CoverageState == "" {
		item.CoverageState = k8sCollectorCoverageUnknown
	}
	if item.HeartbeatAt != nil && time.Since(item.HeartbeatAt.UTC()) > 15*time.Minute && item.CoverageState == k8sCollectorCoverageCurrent {
		item.CoverageState = k8sCollectorCoverageStale
	}
	if strings.TrimSpace(item.LastError) != "" && item.CoverageState == k8sCollectorCoverageCurrent {
		item.CoverageState = k8sCollectorCoverageGap
	}
	item.Attention = collectorNeedsAttention(item)
	// connection_tested is derived from heartbeat evidence — never from policy save.
	item.ConnectionTested = item.HeartbeatAt != nil && item.CoverageState == k8sCollectorCoverageCurrent
	item.LifecycleStatus = collectorLifecycleStatus(item)
	if item.PermissionNote == "" {
		item.PermissionNote = "Collector needs namespace-scoped get/list/watch for pods and events. Pods/log read is optional. No secrets, exec, or mutation permissions."
	}
	if item.LastRetentionAt == nil {
		item.RetentionHealth = "not_run"
	} else if time.Since(item.LastRetentionAt.UTC()) > 36*time.Hour {
		item.RetentionHealth = "overdue"
	} else {
		item.RetentionHealth = "current"
	}
	if item.TokenHint == "" {
		item.TokenHint = "Revocable collector token is issued once on create. Rotate by recreating the collector registration."
	}
	return item
}

// collectorLifecycleStatus maps coverage to the operator-facing lifecycle.
// Policy save is never "connected".
func collectorLifecycleStatus(item k8sFailureCollector) string {
	state := strings.ToLower(strings.TrimSpace(item.CoverageState))
	switch state {
	case k8sCollectorCoverageNotConnected:
		return "awaiting_collector"
	case k8sCollectorCoverageCurrent:
		return "connected"
	case k8sCollectorCoverageStale:
		return "stale"
	case k8sCollectorCoverageGap:
		return "failed"
	default:
		if strings.TrimSpace(item.LastError) != "" {
			return "failed"
		}
		if item.HeartbeatAt == nil {
			return "policy_saved"
		}
		return "unknown"
	}
}

func encodeK8sFailureNamespaceMappings(items []k8sFailureNamespaceMapping) string {
	if items == nil {
		items = []k8sFailureNamespaceMapping{}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func decodeK8sFailureNamespaceMappings(raw string) []k8sFailureNamespaceMapping {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []k8sFailureNamespaceMapping{}
	}
	var items []k8sFailureNamespaceMapping
	if err := json.Unmarshal([]byte(raw), &items); err != nil || items == nil {
		return []k8sFailureNamespaceMapping{}
	}
	out := make([]k8sFailureNamespaceMapping, 0, len(items))
	for _, item := range items {
		item.Namespace = strings.TrimSpace(item.Namespace)
		item.ServiceName = strings.TrimSpace(item.ServiceName)
		item.Environment = strings.TrimSpace(item.Environment)
		if item.Namespace == "" {
			continue
		}
		item.Mapped = item.ServiceID != nil || item.ServiceName != ""
		item.Suggested = false
		out = append(out, item)
	}
	return out
}

func normalizeK8sFailureNamespaceMappings(namespaces []string, mappings []k8sFailureNamespaceMapping, environment string) []k8sFailureNamespaceMapping {
	byNS := map[string]k8sFailureNamespaceMapping{}
	for _, item := range mappings {
		ns := strings.TrimSpace(item.Namespace)
		if ns == "" {
			continue
		}
		item.Namespace = ns
		item.Environment = firstNonEmpty(strings.TrimSpace(item.Environment), environment)
		item.Mapped = item.ServiceID != nil || strings.TrimSpace(item.ServiceName) != ""
		byNS[strings.ToLower(ns)] = item
	}
	out := make([]k8sFailureNamespaceMapping, 0, len(namespaces))
	for _, ns := range namespaces {
		ns = strings.TrimSpace(ns)
		if ns == "" {
			continue
		}
		if item, ok := byNS[strings.ToLower(ns)]; ok {
			out = append(out, item)
			continue
		}
		out = append(out, k8sFailureNamespaceMapping{
			Namespace:   ns,
			Environment: environment,
			Mapped:      false,
		})
	}
	return out
}

func scanK8sFailureCollector(scanner interface {
	Scan(dest ...any) error
}) (k8sFailureCollector, error) {
	var item k8sFailureCollector
	var namespacesJSON, mappingsJSON string
	var connectionID, ownerTeamID, createdBy sql.NullInt64
	var heartbeat, retention sql.NullTime
	if err := scanner.Scan(
		&item.ID, &item.ProjectID, &item.Environment, &item.ClusterUID, &item.ClusterName, &connectionID, &namespacesJSON,
		&item.OwnerTeam, &ownerTeamID, &mappingsJSON, &item.PolicyVersion, &item.CaptureLogs, &item.RetainDays, &heartbeat, &item.CoverageState,
		&item.LastError, &createdBy, &item.CreatedAt, &item.UpdatedAt, &item.CheckpointRV, &item.SpoolDrops, &retention,
	); err != nil {
		return k8sFailureCollector{}, err
	}
	if connectionID.Valid {
		id := int(connectionID.Int64)
		item.ConnectionID = &id
	}
	if ownerTeamID.Valid {
		id := int(ownerTeamID.Int64)
		item.OwnerTeamID = &id
	}
	if heartbeat.Valid {
		t := heartbeat.Time.UTC()
		item.HeartbeatAt = &t
	}
	if retention.Valid {
		t := retention.Time.UTC()
		item.LastRetentionAt = &t
	}
	if createdBy.Valid {
		id := int(createdBy.Int64)
		item.CreatedBy = &id
	}
	item.Namespaces = decodeJSONList(namespacesJSON)
	item.NamespaceMappings = decodeK8sFailureNamespaceMappings(mappingsJSON)
	return presentCollector(item), nil
}

const k8sFailureCollectorSelectCols = `
	id, project_id, environment, cluster_uid, cluster_name, connection_id, namespaces_json, owner_team,
	owner_team_id, COALESCE(namespace_mappings_json,'[]'),
	policy_version, capture_logs, retain_days, heartbeat_at, coverage_state, last_error, created_by, created_at, updated_at,
	COALESCE(checkpoint_rv,''), COALESCE(spool_drops,0), last_retention_at
`

func saveK8sFailureCollector(item k8sFailureCollector) (k8sFailureCollector, error) {
	if DB == nil {
		return k8sFailureCollector{}, errInboxStored
	}
	item.ClusterUID = strings.TrimSpace(item.ClusterUID)
	item.ClusterName = strings.TrimSpace(item.ClusterName)
	item.Environment = strings.ToLower(strings.TrimSpace(item.Environment))
	item.OwnerTeam = strings.TrimSpace(item.OwnerTeam)
	item.PolicyVersion = firstNonEmpty(strings.TrimSpace(item.PolicyVersion), "v1")
	if item.OwnerTeamID != nil && *item.OwnerTeamID > 0 {
		if team, err := GetTeamByID(*item.OwnerTeamID); err == nil && team != nil {
			item.OwnerTeam = firstNonEmpty(item.OwnerTeam, team.Name)
		}
	}
	if item.ProjectID <= 0 || item.ClusterUID == "" || item.ClusterName == "" || (item.OwnerTeam == "" && (item.OwnerTeamID == nil || *item.OwnerTeamID <= 0)) {
		return k8sFailureCollector{}, errK8sFailureInvalid
	}
	if item.RetainDays < 1 || item.RetainDays > 90 {
		item.RetainDays = 30
	}
	if item.CoverageState == "" {
		item.CoverageState = k8sCollectorCoverageNotConnected
	}
	item.NamespaceMappings = normalizeK8sFailureNamespaceMappings(item.Namespaces, item.NamespaceMappings, item.Environment)
	namespacesJSON := encodeJSONList(item.Namespaces)
	mappingsJSON := encodeK8sFailureNamespaceMappings(item.NamespaceMappings)
	err := DB.QueryRow(`
		INSERT INTO k8s_failure_collectors (
			project_id, environment, cluster_uid, cluster_name, connection_id, namespaces_json, owner_team, owner_team_id,
			namespace_mappings_json, policy_version, capture_logs, retain_days, coverage_state, last_error, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (project_id, cluster_uid) DO UPDATE SET
			environment = EXCLUDED.environment,
			cluster_name = EXCLUDED.cluster_name,
			connection_id = EXCLUDED.connection_id,
			namespaces_json = EXCLUDED.namespaces_json,
			owner_team = EXCLUDED.owner_team,
			owner_team_id = EXCLUDED.owner_team_id,
			namespace_mappings_json = EXCLUDED.namespace_mappings_json,
			policy_version = EXCLUDED.policy_version,
			capture_logs = EXCLUDED.capture_logs,
			retain_days = EXCLUDED.retain_days,
			updated_at = CURRENT_TIMESTAMP
		RETURNING id, created_at, updated_at
	`, item.ProjectID, item.Environment, item.ClusterUID, item.ClusterName, item.ConnectionID, namespacesJSON,
		item.OwnerTeam, item.OwnerTeamID, mappingsJSON, item.PolicyVersion, item.CaptureLogs, item.RetainDays, item.CoverageState, item.LastError, item.CreatedBy,
	).Scan(&item.ID, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return k8sFailureCollector{}, err
	}
	item.Namespaces = decodeJSONList(namespacesJSON)
	item.NamespaceMappings = decodeK8sFailureNamespaceMappings(mappingsJSON)
	return presentCollector(item), nil
}

func listK8sFailureCollectors(projectID int, environment string) ([]k8sFailureCollector, error) {
	if DB == nil {
		return []k8sFailureCollector{}, nil
	}
	query := `SELECT ` + k8sFailureCollectorSelectCols + ` FROM k8s_failure_collectors WHERE project_id = $1`
	args := []interface{}{projectID}
	if strings.TrimSpace(environment) != "" {
		query += ` AND environment = $2`
		args = append(args, strings.ToLower(strings.TrimSpace(environment)))
	}
	query += ` ORDER BY updated_at DESC, id DESC`
	rows, err := DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []k8sFailureCollector{}
	for rows.Next() {
		item, err := scanK8sFailureCollector(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func getK8sFailureCollector(id int) (k8sFailureCollector, error) {
	if DB == nil || id <= 0 {
		return k8sFailureCollector{}, errK8sFailureMissing
	}
	item, err := scanK8sFailureCollector(DB.QueryRow(`SELECT `+k8sFailureCollectorSelectCols+` FROM k8s_failure_collectors WHERE id = $1`, id))
	if err != nil {
		return k8sFailureCollector{}, errK8sFailureMissing
	}
	return item, nil
}

func touchK8sFailureCollector(id int, coverageState, lastError string) error {
	if DB == nil || id <= 0 {
		return errK8sFailureMissing
	}
	coverageState = firstNonEmpty(strings.TrimSpace(coverageState), k8sCollectorCoverageCurrent)
	_, err := DB.Exec(`
		UPDATE k8s_failure_collectors
		SET heartbeat_at = CURRENT_TIMESTAMP, coverage_state = $2, last_error = $3, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, id, coverageState, strings.TrimSpace(lastError))
	return err
}

func normalizeK8sFailureRecord(item k8sFailureRecord) (k8sFailureRecord, error) {
	item.ClusterUID = strings.TrimSpace(item.ClusterUID)
	item.ClusterName = strings.TrimSpace(item.ClusterName)
	item.Namespace = strings.ToLower(strings.TrimSpace(item.Namespace))
	item.PodUID = strings.ToLower(strings.TrimSpace(item.PodUID))
	item.PodName = strings.TrimSpace(item.PodName)
	item.ContainerName = strings.TrimSpace(item.ContainerName)
	item.ExecutionKey = strings.TrimSpace(item.ExecutionKey)
	item.Workload = strings.TrimSpace(item.Workload)
	item.OwnerRef = strings.TrimSpace(item.OwnerRef)
	item.ExitReason = strings.TrimSpace(item.ExitReason)
	item.FailureKind = firstNonEmpty(strings.TrimSpace(item.FailureKind), k8sFailureKindRestart)
	item.Completeness = firstNonEmpty(strings.TrimSpace(item.Completeness), k8sFailureCompletenessObserved)
	item.InvestigationStatus = firstNonEmpty(strings.TrimSpace(item.InvestigationStatus), k8sFailureInvestigationOpen)
	item.ResourcesJSON = firstNonEmpty(strings.TrimSpace(item.ResourcesJSON), "{}")
	item.StatusJSON = strings.TrimSpace(item.StatusJSON)
	item.OccurredAt = strings.TrimSpace(item.OccurredAt)
	item.IngestedAt = firstNonEmpty(strings.TrimSpace(item.IngestedAt), time.Now().UTC().Format(time.RFC3339))
	item.StartedAt = strings.TrimSpace(item.StartedAt)
	item.FinishedAt = strings.TrimSpace(item.FinishedAt)
	item.Revision = strings.TrimSpace(item.Revision)
	item.ImageDigest = strings.TrimSpace(item.ImageDigest)
	item.Environment = strings.ToLower(strings.TrimSpace(item.Environment))

	if item.ProjectID <= 0 || item.Namespace == "" || !podUIDPattern.MatchString(item.PodUID) {
		return k8sFailureRecord{}, errK8sFailureInvalid
	}
	if item.ExitReason == "" || strings.EqualFold(item.ExitReason, "healthy") {
		return k8sFailureRecord{}, errK8sFailureInvalid
	}
	if item.ContainerName == "" {
		item.ContainerName = "main"
	}
	if item.ExecutionKey == "" {
		item.ExecutionKey = item.PodUID + ":" + item.ContainerName + ":" + firstNonEmpty(item.FinishedAt, item.OccurredAt)
	}
	if item.Workload == "" {
		item.Workload = firstNonEmpty(item.PodName, "unknown-workload")
	}
	if item.OccurredAt == "" {
		item.OccurredAt = firstNonEmpty(item.FinishedAt, item.StartedAt, item.IngestedAt)
	}
	if _, err := time.Parse(time.RFC3339, item.OccurredAt); err != nil {
		return k8sFailureRecord{}, errK8sFailureInvalid
	}
	switch item.FailureKind {
	case k8sFailureKindRestart, k8sFailureKindReplacement, k8sFailureKindEviction, k8sFailureKindNode, k8sFailureKindRollout:
	default:
		return k8sFailureRecord{}, errK8sFailureInvalid
	}
	switch item.Completeness {
	case k8sFailureCompletenessObserved, k8sFailureCompletenessEnriching, k8sFailureCompletenessComplete, k8sFailureCompletenessPartial:
	default:
		item.Completeness = k8sFailureCompletenessObserved
	}
	return item, nil
}

func upsertK8sFailureRecord(item k8sFailureRecord) (k8sFailureRecord, error) {
	if DB == nil {
		return k8sFailureRecord{}, errInboxStored
	}
	normalized, err := normalizeK8sFailureRecord(item)
	if err != nil {
		return k8sFailureRecord{}, err
	}
	err = DB.QueryRow(`
		INSERT INTO k8s_failure_records (
			project_id, environment, collector_id, cluster_uid, cluster_name, namespace, pod_uid, pod_name, container_name,
			execution_key, workload, owner_ref, exit_reason, exit_code, signal, restart_count, failure_kind, completeness,
			investigation_status, resources_json, status_json, occurred_at, ingested_at, started_at, finished_at, clock_skew,
			revision, image_digest
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28
		)
		ON CONFLICT (project_id, cluster_uid, namespace, pod_uid, container_name, execution_key) DO UPDATE SET
			exit_reason = EXCLUDED.exit_reason,
			exit_code = COALESCE(EXCLUDED.exit_code, k8s_failure_records.exit_code),
			signal = COALESCE(EXCLUDED.signal, k8s_failure_records.signal),
			restart_count = GREATEST(k8s_failure_records.restart_count, EXCLUDED.restart_count),
			failure_kind = EXCLUDED.failure_kind,
			completeness = EXCLUDED.completeness,
			resources_json = EXCLUDED.resources_json,
			status_json = CASE WHEN EXCLUDED.status_json = '' THEN k8s_failure_records.status_json ELSE EXCLUDED.status_json END,
			owner_ref = CASE WHEN EXCLUDED.owner_ref = '' THEN k8s_failure_records.owner_ref ELSE EXCLUDED.owner_ref END,
			updated_at = CURRENT_TIMESTAMP
		RETURNING id
	`, normalized.ProjectID, normalized.Environment, normalized.CollectorID, normalized.ClusterUID, normalized.ClusterName,
		normalized.Namespace, normalized.PodUID, normalized.PodName, normalized.ContainerName, normalized.ExecutionKey,
		normalized.Workload, normalized.OwnerRef, normalized.ExitReason, normalized.ExitCode, normalized.Signal,
		normalized.RestartCount, normalized.FailureKind, normalized.Completeness, normalized.InvestigationStatus,
		normalized.ResourcesJSON, normalized.StatusJSON, normalized.OccurredAt, normalized.IngestedAt, normalized.StartedAt,
		normalized.FinishedAt, normalized.ClockSkew, normalized.Revision, normalized.ImageDigest,
	).Scan(&normalized.ID)
	if err != nil {
		return k8sFailureRecord{}, err
	}
	return getK8sFailureRecord(normalized.ID)
}

const k8sFailureSelect = `
	SELECT id, project_id, environment, collector_id, cluster_uid, cluster_name, namespace, pod_uid, pod_name, container_name,
		execution_key, workload, owner_ref, exit_reason, exit_code, signal, restart_count, failure_kind, completeness,
		investigation_status, resources_json, status_json, occurred_at, ingested_at, started_at, finished_at, clock_skew,
		revision, image_digest
	FROM k8s_failure_records
`

func scanK8sFailureRecord(scanner interface {
	Scan(dest ...interface{}) error
}) (k8sFailureRecord, error) {
	var item k8sFailureRecord
	var collectorID sql.NullInt64
	var exitCode, signal sql.NullInt64
	err := scanner.Scan(
		&item.ID, &item.ProjectID, &item.Environment, &collectorID, &item.ClusterUID, &item.ClusterName, &item.Namespace,
		&item.PodUID, &item.PodName, &item.ContainerName, &item.ExecutionKey, &item.Workload, &item.OwnerRef, &item.ExitReason,
		&exitCode, &signal, &item.RestartCount, &item.FailureKind, &item.Completeness, &item.InvestigationStatus,
		&item.ResourcesJSON, &item.StatusJSON, &item.OccurredAt, &item.IngestedAt, &item.StartedAt, &item.FinishedAt,
		&item.ClockSkew, &item.Revision, &item.ImageDigest,
	)
	if err != nil {
		return k8sFailureRecord{}, err
	}
	if collectorID.Valid {
		id := int(collectorID.Int64)
		item.CollectorID = &id
	}
	if exitCode.Valid {
		v := int(exitCode.Int64)
		item.ExitCode = &v
	}
	if signal.Valid {
		v := int(signal.Int64)
		item.Signal = &v
	}
	return item, nil
}

func listK8sFailureRecords(filters map[string]string) ([]k8sFailureRecord, error) {
	if DB == nil {
		return []k8sFailureRecord{}, nil
	}
	query := k8sFailureSelect + ` WHERE 1=1`
	args := []interface{}{}
	add := func(clause string, value interface{}) {
		args = append(args, value)
		query += fmt.Sprintf(clause, len(args))
	}
	if v := strings.TrimSpace(filters["project_id"]); v != "" {
		add(" AND project_id = $%d", atoiDefault(v, 0))
	}
	if v := strings.TrimSpace(filters["environment"]); v != "" {
		add(" AND environment = $%d", strings.ToLower(v))
	}
	if v := strings.TrimSpace(filters["namespace"]); v != "" {
		add(" AND namespace = $%d", strings.ToLower(v))
	}
	if v := strings.TrimSpace(filters["service"]); v != "" {
		add(" AND workload ILIKE $%d", "%"+v+"%")
	}
	if v := strings.TrimSpace(filters["reason"]); v != "" {
		add(" AND exit_reason ILIKE $%d", "%"+v+"%")
	}
	if v := strings.TrimSpace(filters["completeness"]); v != "" {
		add(" AND completeness = $%d", strings.ToLower(v))
	}
	if v := strings.TrimSpace(filters["cluster_uid"]); v != "" {
		add(" AND cluster_uid = $%d", v)
	}
	if v := strings.TrimSpace(filters["since"]); v != "" {
		add(" AND occurred_at >= $%d", v)
	}
	query += ` ORDER BY occurred_at DESC, id DESC LIMIT 200`
	rows, err := DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []k8sFailureRecord{}
	for rows.Next() {
		item, err := scanK8sFailureRecord(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, summarizeK8sFailure(item))
	}
	return list, rows.Err()
}

func getK8sFailureRecord(id int) (k8sFailureRecord, error) {
	if DB == nil || id <= 0 {
		return k8sFailureRecord{}, errK8sFailureMissing
	}
	row := DB.QueryRow(k8sFailureSelect+` WHERE id = $1`, id)
	item, err := scanK8sFailureRecord(row)
	if err != nil {
		return k8sFailureRecord{}, errK8sFailureMissing
	}
	item.Evidence, _ = listK8sFailureEvidence(id)
	item.Correlations, _ = listK8sFailureCorrelations(id)
	item.Activity, _ = listK8sFailureActivity(id)
	if linkID, number, err := getK8sFailureLinkedIncident(id); err == nil && linkID > 0 {
		item.LinkedIncidentID = &linkID
		item.LinkedIncidentNumber = number
		if item.InvestigationStatus == k8sFailureInvestigationOpen || item.InvestigationStatus == k8sFailureInvestigationReviewed {
			item.InvestigationStatus = k8sFailureInvestigationLinked
		}
	}
	item = enrichK8sFailurePresentation(item)
	summary := buildK8sFailureEvidenceSummary(item)
	item.EvidenceSummary = &summary
	return item, nil
}

func summarizeK8sFailure(item k8sFailureRecord) k8sFailureRecord {
	item.Evidence = nil
	item.Correlations = nil
	item.Activity = nil
	item.Timeline = nil
	item.WhatWeKnow = nil
	item.WhatIsUnavailable = nil
	return item
}

func enrichK8sFailurePresentation(item k8sFailureRecord) k8sFailureRecord {
	know := []string{
		fmt.Sprintf("Reported termination: %s", item.ExitReason),
		fmt.Sprintf("Failure type: %s", failureKindLabel(item.FailureKind)),
		fmt.Sprintf("Identity: cluster %s / ns %s / pod %s / container %s", firstNonEmpty(item.ClusterUID, "unknown"), item.Namespace, item.PodUID, item.ContainerName),
	}
	if item.ExitCode != nil {
		know = append(know, fmt.Sprintf("Exit code: %d", *item.ExitCode))
	}
	if item.RestartCount > 0 {
		know = append(know, fmt.Sprintf("Restart count: %d", item.RestartCount))
	}
	if item.OwnerRef != "" {
		know = append(know, "Workload owner: "+item.OwnerRef)
	}
	unavailable := []string{}
	hasLogs := false
	for _, ev := range item.Evidence {
		if ev.Kind == "logs" && ev.Availability == "available" {
			hasLogs = true
		}
		if ev.Availability != "available" && strings.TrimSpace(ev.AvailabilityReason) != "" {
			unavailable = append(unavailable, ev.AvailabilityReason)
		}
	}
	if !hasLogs {
		unavailable = append(unavailable, "Previous container logs unavailable after replacement")
	}
	if item.Completeness == k8sFailureCompletenessPartial || item.Completeness == k8sFailureCompletenessObserved {
		unavailable = append(unavailable, "Capture is incomplete; enrichment may still be running")
	}
	if item.ClockSkew {
		unavailable = append(unavailable, "Source clock skew flagged; compare timestamps carefully")
	}
	item.WhatWeKnow = uniqueStrings(know)
	item.WhatIsUnavailable = uniqueStrings(unavailable)
	item.Timeline = buildK8sFailureTimeline(item)
	return item
}

func failureKindLabel(kind string) string {
	switch kind {
	case k8sFailureKindRestart:
		return "Container restart"
	case k8sFailureKindReplacement:
		return "Pod replacement"
	case k8sFailureKindEviction:
		return "Eviction"
	case k8sFailureKindNode:
		return "Node unavailability"
	case k8sFailureKindRollout:
		return "Rollout"
	default:
		return kind
	}
}

func buildK8sFailureTimeline(item k8sFailureRecord) []k8sFailureTimelineItem {
	timeline := []k8sFailureTimelineItem{}
	if item.StartedAt != "" {
		timeline = append(timeline, k8sFailureTimelineItem{Kind: "start", Label: "Container started", OccurredAt: item.StartedAt, Tone: "neutral"})
	}
	timeline = append(timeline, k8sFailureTimelineItem{
		Kind: "termination", Label: "Termination observed", OccurredAt: item.OccurredAt, Tone: "critical", Detail: item.ExitReason,
	})
	if item.FinishedAt != "" && item.FinishedAt != item.OccurredAt {
		timeline = append(timeline, k8sFailureTimelineItem{Kind: "stop", Label: "Container stopped", OccurredAt: item.FinishedAt, Tone: "neutral"})
	}
	for _, corr := range item.Correlations {
		timeline = append(timeline, k8sFailureTimelineItem{
			Kind: "deploy", Label: firstNonEmpty(corr.Title, "Correlated change"), OccurredAt: corr.OccurredAt, Tone: "info", Detail: corr.ConfidenceBasis,
		})
	}
	if item.Completeness == k8sFailureCompletenessPartial {
		timeline = append(timeline, k8sFailureTimelineItem{
			Kind: "gap", Label: "Evidence gap", OccurredAt: item.IngestedAt, Tone: "warning", Detail: "Partial capture",
		})
	}
	return timeline
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func upsertK8sFailureEvidence(item k8sFailureEvidence) (k8sFailureEvidence, error) {
	if DB == nil {
		return k8sFailureEvidence{}, errInboxStored
	}
	item.Kind = strings.TrimSpace(item.Kind)
	item.Checksum = firstNonEmpty(strings.TrimSpace(item.Checksum), item.Kind)
	item.Availability = firstNonEmpty(strings.TrimSpace(item.Availability), "unavailable")
	item.RedactionVersion = firstNonEmpty(strings.TrimSpace(item.RedactionVersion), "v1")
	if item.FailureID <= 0 || item.Kind == "" {
		return k8sFailureEvidence{}, errK8sFailureInvalid
	}
	err := DB.QueryRow(`
		INSERT INTO k8s_failure_evidence (
			failure_id, kind, object_ref, checksum, redaction_version, availability, availability_reason, snippet
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (failure_id, kind, checksum) DO UPDATE SET
			object_ref = EXCLUDED.object_ref,
			availability = EXCLUDED.availability,
			availability_reason = EXCLUDED.availability_reason,
			snippet = EXCLUDED.snippet,
			redaction_version = EXCLUDED.redaction_version
		RETURNING id
	`, item.FailureID, item.Kind, item.ObjectRef, item.Checksum, item.RedactionVersion, item.Availability, item.AvailabilityReason, item.Snippet,
	).Scan(&item.ID)
	return item, err
}

func listK8sFailureEvidence(failureID int) ([]k8sFailureEvidence, error) {
	if DB == nil || failureID <= 0 {
		return []k8sFailureEvidence{}, nil
	}
	rows, err := DB.Query(`
		SELECT id, failure_id, kind, object_ref, checksum, redaction_version, availability, availability_reason, snippet
		FROM k8s_failure_evidence WHERE failure_id = $1 ORDER BY id
	`, failureID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []k8sFailureEvidence{}
	for rows.Next() {
		var item k8sFailureEvidence
		if err := rows.Scan(&item.ID, &item.FailureID, &item.Kind, &item.ObjectRef, &item.Checksum, &item.RedactionVersion, &item.Availability, &item.AvailabilityReason, &item.Snippet); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func saveK8sFailureCorrelation(item k8sFailureCorrelation) (k8sFailureCorrelation, error) {
	if DB == nil {
		return k8sFailureCorrelation{}, errInboxStored
	}
	if item.FailureID <= 0 || strings.TrimSpace(item.SourceRef) == "" {
		return k8sFailureCorrelation{}, errK8sFailureInvalid
	}
	var existingID int
	_ = DB.QueryRow(`
		SELECT id FROM k8s_failure_correlations WHERE failure_id = $1 AND source_ref = $2 LIMIT 1
	`, item.FailureID, item.SourceRef).Scan(&existingID)
	if existingID > 0 {
		item.ID = existingID
		return item, nil
	}
	err := DB.QueryRow(`
		INSERT INTO k8s_failure_correlations (
			failure_id, source_kind, source_ref, title, time_delta_seconds, confidence_basis, occurred_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id
	`, item.FailureID, item.SourceKind, item.SourceRef, item.Title, item.TimeDeltaSeconds, item.ConfidenceBasis, item.OccurredAt).Scan(&item.ID)
	return item, err
}

func listK8sFailureCorrelations(failureID int) ([]k8sFailureCorrelation, error) {
	if DB == nil || failureID <= 0 {
		return []k8sFailureCorrelation{}, nil
	}
	rows, err := DB.Query(`
		SELECT id, failure_id, source_kind, source_ref, title, time_delta_seconds, confidence_basis, occurred_at
		FROM k8s_failure_correlations WHERE failure_id = $1 ORDER BY id
	`, failureID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []k8sFailureCorrelation{}
	for rows.Next() {
		var item k8sFailureCorrelation
		if err := rows.Scan(&item.ID, &item.FailureID, &item.SourceKind, &item.SourceRef, &item.Title, &item.TimeDeltaSeconds, &item.ConfidenceBasis, &item.OccurredAt); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func appendK8sFailureActivity(failureID int, actorUserID *int, action, summary string) error {
	if DB == nil || failureID <= 0 {
		return errK8sFailureMissing
	}
	_, err := DB.Exec(`
		INSERT INTO k8s_failure_activity (failure_id, actor_user_id, action, summary) VALUES ($1,$2,$3,$4)
	`, failureID, actorUserID, action, summary)
	return err
}

func listK8sFailureActivity(failureID int) ([]k8sFailureActivity, error) {
	if DB == nil || failureID <= 0 {
		return []k8sFailureActivity{}, nil
	}
	rows, err := DB.Query(`
		SELECT id, failure_id, actor_user_id, action, summary, created_at
		FROM k8s_failure_activity WHERE failure_id = $1 ORDER BY id DESC
	`, failureID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []k8sFailureActivity{}
	for rows.Next() {
		var item k8sFailureActivity
		var actor sql.NullInt64
		var created time.Time
		if err := rows.Scan(&item.ID, &item.FailureID, &actor, &item.Action, &item.Summary, &created); err != nil {
			return nil, err
		}
		if actor.Valid {
			id := int(actor.Int64)
			item.ActorUserID = &id
		}
		item.CreatedAt = created.UTC().Format(time.RFC3339)
		list = append(list, item)
	}
	return list, rows.Err()
}

func linkK8sFailureIncident(failureID, incidentID, userID int) error {
	if DB == nil || failureID <= 0 || incidentID <= 0 {
		return errK8sFailureInvalid
	}
	_, err := DB.Exec(`
		INSERT INTO k8s_failure_incident_links (failure_id, internal_incident_id, link_type, created_by)
		VALUES ($1,$2,'linked',$3)
		ON CONFLICT (failure_id, internal_incident_id) DO NOTHING
	`, failureID, incidentID, userID)
	if err != nil {
		return err
	}
	_, _ = DB.Exec(`UPDATE k8s_failure_records SET investigation_status = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, failureID, k8sFailureInvestigationLinked)
	uid := userID
	_ = appendK8sFailureActivity(failureID, &uid, "linked_incident", fmt.Sprintf("Linked internal incident #%d", incidentID))
	return nil
}

func getK8sFailureLinkedIncident(failureID int) (int, string, error) {
	if DB == nil || failureID <= 0 {
		return 0, "", errK8sFailureMissing
	}
	var incidentID int
	var number sql.NullString
	err := DB.QueryRow(`
		SELECT l.internal_incident_id, COALESCE(i.incident_number, '')
		FROM k8s_failure_incident_links l
		LEFT JOIN request_incidents i ON i.id = l.internal_incident_id
		WHERE l.failure_id = $1
		ORDER BY l.id DESC LIMIT 1
	`, failureID).Scan(&incidentID, &number)
	if err != nil {
		return 0, "", err
	}
	return incidentID, number.String, nil
}

func updateK8sFailureInvestigation(failureID int, status string, userID int) error {
	status = strings.TrimSpace(status)
	switch status {
	case k8sFailureInvestigationOpen, k8sFailureInvestigationReviewed, k8sFailureInvestigationLinked, k8sFailureInvestigationClosed:
	default:
		return errK8sFailureInvalid
	}
	_, err := DB.Exec(`UPDATE k8s_failure_records SET investigation_status = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, failureID, status)
	if err != nil {
		return err
	}
	uid := userID
	return appendK8sFailureActivity(failureID, &uid, "investigation_updated", "Investigation marked "+status)
}

func summarizeK8sFailures(failures []k8sFailureRecord, collectors []k8sFailureCollector) k8sFailureSummary {
	workloads := map[string]bool{}
	partial := 0
	attention := 0
	for _, item := range failures {
		workloads[item.Workload] = true
		if item.Completeness == k8sFailureCompletenessPartial || item.Completeness == k8sFailureCompletenessObserved {
			partial++
		}
	}
	for _, collector := range collectors {
		if collector.Attention {
			attention++
		}
	}
	return k8sFailureSummary{
		FailuresInPeriod:           len(failures),
		AffectedWorkloads:          len(workloads),
		PartialCaptures:            partial,
		CollectorsNeedingAttention: attention,
	}
}

func setK8sFailureCollectorToken(id int, tokenHash string) error {
	if DB == nil || id <= 0 || strings.TrimSpace(tokenHash) == "" {
		return errK8sFailureInvalid
	}
	_, err := DB.Exec(`UPDATE k8s_failure_collectors SET token_hash = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, id, tokenHash)
	return err
}

func lookupK8sFailureCollectorByToken(raw string) (k8sFailureCollector, bool) {
	hash := hashVulnToken(strings.TrimSpace(raw))
	if DB == nil || hash == "" {
		return k8sFailureCollector{}, false
	}
	var id int
	if err := DB.QueryRow(`SELECT id FROM k8s_failure_collectors WHERE token_hash = $1`, hash).Scan(&id); err != nil || id <= 0 {
		return k8sFailureCollector{}, false
	}
	item, err := getK8sFailureCollector(id)
	if err != nil {
		return k8sFailureCollector{}, false
	}
	return item, true
}

func updateK8sFailureCollectorCheckpoint(id int, checkpointRV string, spoolDropped bool) error {
	if DB == nil || id <= 0 {
		return errK8sFailureMissing
	}
	if spoolDropped {
		_, err := DB.Exec(`
			UPDATE k8s_failure_collectors
			SET checkpoint_rv = CASE WHEN $2 = '' THEN checkpoint_rv ELSE $2 END,
				spool_drops = spool_drops + 1,
				updated_at = CURRENT_TIMESTAMP
			WHERE id = $1
		`, id, strings.TrimSpace(checkpointRV))
		return err
	}
	_, err := DB.Exec(`
		UPDATE k8s_failure_collectors
		SET checkpoint_rv = $2, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, id, strings.TrimSpace(checkpointRV))
	return err
}

func listAllK8sFailureCollectors() ([]k8sFailureCollector, error) {
	if DB == nil {
		return []k8sFailureCollector{}, nil
	}
	rows, err := DB.Query(`SELECT ` + k8sFailureCollectorSelectCols + ` FROM k8s_failure_collectors ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []k8sFailureCollector{}
	for rows.Next() {
		item, err := scanK8sFailureCollector(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func markStaleK8sFailureCollectors() (int, error) {
	if DB == nil {
		return 0, nil
	}
	result, err := DB.Exec(`
		UPDATE k8s_failure_collectors
		SET coverage_state = $1, updated_at = CURRENT_TIMESTAMP
		WHERE heartbeat_at IS NOT NULL
		  AND heartbeat_at < CURRENT_TIMESTAMP - INTERVAL '15 minutes'
		  AND coverage_state = $2
	`, k8sCollectorCoverageStale, k8sCollectorCoverageCurrent)
	if err != nil {
		return 0, err
	}
	n, _ := result.RowsAffected()
	return int(n), nil
}

func expireK8sFailureRecordsForCollector(collector k8sFailureCollector) (int, error) {
	if DB == nil || collector.ID <= 0 {
		return 0, nil
	}
	days := collector.RetainDays
	if days < 1 {
		days = 30
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour).Format(time.RFC3339)
	n, err := deleteK8sFailureRecordsByQuery(`collector_id = $1 AND occurred_at < $2`, collector.ID, cutoff)
	if err != nil {
		return 0, err
	}
	_, _ = DB.Exec(`UPDATE k8s_failure_collectors SET last_retention_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, collector.ID)
	return n, nil
}

func expireOrphanK8sFailureRecords(defaultDays int) (int, error) {
	if DB == nil {
		return 0, nil
	}
	if defaultDays < 1 {
		defaultDays = 30
	}
	cutoff := time.Now().UTC().Add(-time.Duration(defaultDays) * 24 * time.Hour).Format(time.RFC3339)
	return deleteK8sFailureRecordsByQuery(`collector_id IS NULL AND occurred_at < $1`, cutoff)
}

func deleteK8sFailureRecordsByQuery(where string, args ...interface{}) (int, error) {
	rows, err := DB.Query(`SELECT id FROM k8s_failure_records WHERE `+where, args...)
	if err != nil {
		return 0, err
	}
	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	for _, id := range ids {
		_, _ = DB.Exec(`DELETE FROM k8s_failure_evidence WHERE failure_id = $1`, id)
		_, _ = DB.Exec(`DELETE FROM k8s_failure_correlations WHERE failure_id = $1`, id)
		_, _ = DB.Exec(`DELETE FROM k8s_failure_activity WHERE failure_id = $1`, id)
		_, _ = DB.Exec(`DELETE FROM k8s_failure_incident_links WHERE failure_id = $1`, id)
		_, _ = DB.Exec(`DELETE FROM k8s_failure_records WHERE id = $1`, id)
	}
	return len(ids), nil
}

func enrichCollectorExtras(item *k8sFailureCollector) {
	if DB == nil || item == nil || item.ID <= 0 {
		return
	}
	var checkpoint string
	var drops int
	var retention sql.NullTime
	_ = DB.QueryRow(`
		SELECT COALESCE(checkpoint_rv,''), COALESCE(spool_drops,0), last_retention_at
		FROM k8s_failure_collectors WHERE id = $1
	`, item.ID).Scan(&checkpoint, &drops, &retention)
	item.CheckpointRV = checkpoint
	item.SpoolDrops = drops
	if retention.Valid {
		t := retention.Time.UTC()
		item.LastRetentionAt = &t
	}
	*item = presentCollector(*item)
}
