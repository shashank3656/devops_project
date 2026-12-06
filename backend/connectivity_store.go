package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

var (
	errConnectivityMissing = errors.New("connectivity resource not found")
	errConnectivityInvalid = errors.New("connectivity request is invalid")
	errConnectivityDenied  = errors.New("connectivity action is not permitted")
	errConnectivityConflict = errors.New("connectivity request conflicts")
)

func encodeConnectivityStringList(items []string) string {
	if items == nil {
		items = []string{}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func decodeConnectivityStringList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err != nil || items == nil {
		return []string{}
	}
	return items
}

func newConnectivityToken() (plain, hash, hint string, err error) {
	buf := make([]byte, 24)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	plain = "cnet_" + hex.EncodeToString(buf)
	sum := sha256.Sum256([]byte(plain))
	hash = hex.EncodeToString(sum[:])
	hint = plain[:12] + "…"
	return plain, hash, hint, nil
}

func hashConnectivityToken(plain string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(plain)))
	return hex.EncodeToString(sum[:])
}

func presentConnectivityAgent(item connectivityAgent) connectivityAgent {
	if item.Capabilities == nil {
		item.Capabilities = []string{}
	}
	if item.Status == "" {
		item.Status = connAgentMissing
	}
	if item.LastSeenAt != nil && time.Since(item.LastSeenAt.UTC()) > 10*time.Minute && item.Status == connAgentHealthy {
		item.Status = connAgentStale
	}
	if item.LastSeenAt == nil {
		item.Status = connAgentMissing
	}
	return item
}

func scanConnectivityAgent(scanner interface{ Scan(dest ...any) error }) (connectivityAgent, error) {
	var item connectivityAgent
	var caps string
	var ownerTeamID sql.NullInt64
	var lastSeen sql.NullTime
	var createdBy sql.NullInt64
	err := scanner.Scan(
		&item.ID, &item.ProjectID, &item.Environment, &item.Name, &item.SourceKind, &item.SourceRef, &item.Region,
		&ownerTeamID, &item.OwnerTeam, &item.Status, &lastSeen, &item.LastError, &caps, &item.TokenHint, &item.IsFixture,
		&createdBy, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return item, err
	}
	if ownerTeamID.Valid {
		v := int(ownerTeamID.Int64)
		item.OwnerTeamID = &v
	}
	if lastSeen.Valid {
		t := lastSeen.Time.UTC()
		item.LastSeenAt = &t
	}
	if createdBy.Valid {
		v := int(createdBy.Int64)
		item.CreatedBy = &v
	}
	item.Capabilities = decodeConnectivityStringList(caps)
	return presentConnectivityAgent(item), nil
}

func listConnectivityAgents(projectID int, environment string) ([]connectivityAgent, error) {
	if DB == nil {
		return nil, errConnectivityInvalid
	}
	q := `
		SELECT id, project_id, environment, name, source_kind, source_ref, region, owner_team_id, owner_team,
		       status, last_seen_at, last_error, capabilities_json, token_hint, COALESCE(is_fixture, FALSE), created_by, created_at, updated_at
		FROM connectivity_agents WHERE project_id = $1`
	args := []any{projectID}
	if strings.TrimSpace(environment) != "" {
		q += ` AND LOWER(environment) = LOWER($2)`
		args = append(args, strings.TrimSpace(environment))
	}
	q += ` ORDER BY name ASC, id ASC`
	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []connectivityAgent{}
	for rows.Next() {
		item, err := scanConnectivityAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func getConnectivityAgent(id int) (connectivityAgent, error) {
	if DB == nil || id <= 0 {
		return connectivityAgent{}, errConnectivityMissing
	}
	row := DB.QueryRow(`
		SELECT id, project_id, environment, name, source_kind, source_ref, region, owner_team_id, owner_team,
		       status, last_seen_at, last_error, capabilities_json, token_hint, COALESCE(is_fixture, FALSE), created_by, created_at, updated_at
		FROM connectivity_agents WHERE id = $1`, id)
	item, err := scanConnectivityAgent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return connectivityAgent{}, errConnectivityMissing
	}
	return item, err
}

func getConnectivityAgentByToken(plain string) (connectivityAgent, error) {
	if DB == nil || strings.TrimSpace(plain) == "" {
		return connectivityAgent{}, errConnectivityDenied
	}
	hash := hashConnectivityToken(plain)
	row := DB.QueryRow(`
		SELECT id, project_id, environment, name, source_kind, source_ref, region, owner_team_id, owner_team,
		       status, last_seen_at, last_error, capabilities_json, token_hint, COALESCE(is_fixture, FALSE), created_by, created_at, updated_at
		FROM connectivity_agents WHERE token_hash = $1`, hash)
	item, err := scanConnectivityAgent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return connectivityAgent{}, errConnectivityDenied
	}
	return item, err
}

func createConnectivityAgent(item connectivityAgent, createdBy int) (connectivityAgent, string, error) {
	if DB == nil {
		return connectivityAgent{}, "", errConnectivityInvalid
	}
	plain, hash, hint, err := newConnectivityToken()
	if err != nil {
		return connectivityAgent{}, "", err
	}
	caps := encodeConnectivityStringList(item.Capabilities)
	if caps == "[]" {
		caps = encodeConnectivityStringList([]string{connProtocolDNS, connProtocolTCP, connProtocolTLS})
	}
	var ownerTeamID any
	if item.OwnerTeamID != nil {
		ownerTeamID = *item.OwnerTeamID
	}
	err = DB.QueryRow(`
		INSERT INTO connectivity_agents (
			project_id, environment, name, source_kind, source_ref, region, owner_team_id, owner_team,
			status, last_error, capabilities_json, token_hash, token_hint, is_fixture, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'unavailable','',$9,$10,$11,$12,$13)
		RETURNING id, created_at, updated_at
	`, item.ProjectID, item.Environment, item.Name, item.SourceKind, item.SourceRef, item.Region,
		ownerTeamID, item.OwnerTeam, caps, hash, hint, item.IsFixture, createdBy).Scan(&item.ID, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return connectivityAgent{}, "", err
	}
	item.TokenHint = hint
	item.Capabilities = decodeConnectivityStringList(caps)
	item.Status = connAgentMissing
	item.CreatedBy = &createdBy
	return presentConnectivityAgent(item), plain, nil
}

func touchConnectivityAgent(id int, lastError string) error {
	if DB == nil || id <= 0 {
		return errConnectivityInvalid
	}
	status := connAgentHealthy
	if strings.TrimSpace(lastError) != "" {
		status = connAgentStale
	}
	_, err := DB.Exec(`
		UPDATE connectivity_agents
		SET last_seen_at = CURRENT_TIMESTAMP, status = $2, last_error = $3, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, id, status, strings.TrimSpace(lastError))
	return err
}

func createConnectivityPreview(item connectivityPreview, createdBy int) (connectivityPreview, error) {
	if DB == nil {
		return connectivityPreview{}, errConnectivityInvalid
	}
	gaps := encodeConnectivityStringList(item.CapabilityGaps)
	expires := time.Now().UTC().Add(15 * time.Minute)
	if item.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339, item.ExpiresAt); err == nil {
			expires = t.UTC()
		}
	}
	err := DB.QueryRow(`
		INSERT INTO connectivity_previews (
			project_id, environment, source_agent_id, source_label, destination_host, destination_port,
			protocol, mode, provider, resolved_target, plan_hash, probe_count, connect_timeout_sec,
			overall_timeout_sec, estimated_charge, capability_gaps_json, approval_required, expires_at, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
		RETURNING id, created_at
	`, item.ProjectID, item.Environment, item.SourceAgentID, item.SourceLabel, item.DestinationHost, item.DestinationPort,
		item.Protocol, item.Mode, item.Provider, item.ResolvedTarget, item.PlanHash, item.ProbeCount, item.ConnectTimeoutSec,
		item.OverallTimeoutSec, item.EstimatedCharge, gaps, item.ApprovalRequired, expires, createdBy,
	).Scan(&item.ID, &item.CreatedAt)
	if err != nil {
		return connectivityPreview{}, err
	}
	item.ExpiresAt = expires.Format(time.RFC3339)
	item.CapabilityGaps = decodeConnectivityStringList(gaps)
	item.CreatedBy = &createdBy
	return item, nil
}

func getConnectivityPreview(id int) (connectivityPreview, error) {
	if DB == nil || id <= 0 {
		return connectivityPreview{}, errConnectivityMissing
	}
	var item connectivityPreview
	var gaps string
	var createdBy sql.NullInt64
	var expires time.Time
	err := DB.QueryRow(`
		SELECT id, project_id, environment, source_agent_id, source_label, destination_host, destination_port,
		       protocol, mode, provider, resolved_target, plan_hash, probe_count, connect_timeout_sec,
		       overall_timeout_sec, estimated_charge, capability_gaps_json, approval_required, expires_at, created_by, created_at
		FROM connectivity_previews WHERE id = $1`, id,
	).Scan(
		&item.ID, &item.ProjectID, &item.Environment, &item.SourceAgentID, &item.SourceLabel, &item.DestinationHost, &item.DestinationPort,
		&item.Protocol, &item.Mode, &item.Provider, &item.ResolvedTarget, &item.PlanHash, &item.ProbeCount, &item.ConnectTimeoutSec,
		&item.OverallTimeoutSec, &item.EstimatedCharge, &gaps, &item.ApprovalRequired, &expires, &createdBy, &item.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return connectivityPreview{}, errConnectivityMissing
	}
	if err != nil {
		return connectivityPreview{}, err
	}
	item.ExpiresAt = expires.UTC().Format(time.RFC3339)
	item.CapabilityGaps = decodeConnectivityStringList(gaps)
	if createdBy.Valid {
		v := int(createdBy.Int64)
		item.CreatedBy = &v
	}
	return item, nil
}

func createConnectivityRun(item connectivityRun, createdBy int, idempotencyKey string) (connectivityRun, bool, error) {
	if DB == nil {
		return connectivityRun{}, false, errConnectivityInvalid
	}
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		existing, err := getConnectivityRunByIdempotency(item.ProjectID, idempotencyKey)
		if err == nil {
			same := existing.PreviewID == item.PreviewID && existing.PlanHash == item.PlanHash
			if !same {
				return connectivityRun{}, false, errConnectivityConflict
			}
			return existing, true, nil
		}
		if !errors.Is(err, errConnectivityMissing) {
			return connectivityRun{}, false, err
		}
	}
	limitations := encodeConnectivityStringList(item.Limitations)
	err := DB.QueryRow(`
		INSERT INTO connectivity_runs (
			project_id, environment, preview_id, plan_hash, source_agent_id, source_label, destination_host,
			destination_port, protocol, mode, provider, status, verdict, headline, explanation, limitations_json,
			idempotency_key, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'queued','inconclusive','','',$12,$13,$14)
		RETURNING id, created_at, updated_at
	`, item.ProjectID, item.Environment, item.PreviewID, item.PlanHash, item.SourceAgentID, item.SourceLabel, item.DestinationHost,
		item.DestinationPort, item.Protocol, item.Mode, item.Provider, limitations, idempotencyKey, createdBy,
	).Scan(&item.ID, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		// Concurrent duplicate key → replay the existing run (paid analyses must not duplicate).
		if idempotencyKey != "" {
			existing, replayErr := getConnectivityRunByIdempotency(item.ProjectID, idempotencyKey)
			if replayErr == nil {
				same := existing.PreviewID == item.PreviewID && existing.PlanHash == item.PlanHash
				if !same {
					return connectivityRun{}, false, errConnectivityConflict
				}
				return existing, true, nil
			}
		}
		return connectivityRun{}, false, err
	}
	item.Status = connRunQueued
	item.Verdict = connVerdictInconclusive
	item.Limitations = decodeConnectivityStringList(limitations)
	item.CreatedBy = &createdBy
	_ = appendConnectivityActivity(item.ID, &createdBy, "created", "Diagnostic run queued.")
	return item, false, nil
}

func getConnectivityRunByIdempotency(projectID int, key string) (connectivityRun, error) {
	if DB == nil || projectID <= 0 || strings.TrimSpace(key) == "" {
		return connectivityRun{}, errConnectivityMissing
	}
	var id int
	err := DB.QueryRow(`SELECT id FROM connectivity_runs WHERE project_id = $1 AND idempotency_key = $2`, projectID, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return connectivityRun{}, errConnectivityMissing
	}
	if err != nil {
		return connectivityRun{}, err
	}
	return getConnectivityRun(id)
}

func scanConnectivityRun(scanner interface{ Scan(dest ...any) error }) (connectivityRun, error) {
	var item connectivityRun
	var limitations string
	var lease, started, finished sql.NullTime
	var linkedID, createdBy sql.NullInt64
	err := scanner.Scan(
		&item.ID, &item.ProjectID, &item.Environment, &item.PreviewID, &item.PlanHash, &item.SourceAgentID, &item.SourceLabel,
		&item.DestinationHost, &item.DestinationPort, &item.Protocol, &item.Mode, &item.Provider, &item.Status, &item.Verdict,
		&item.Headline, &item.Explanation, &limitations, &item.ProviderOpID, &lease, &started, &finished, &item.CancelRequested,
		&linkedID, &item.LinkedIncidentNumber, &createdBy, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return item, err
	}
	item.Limitations = decodeConnectivityStringList(limitations)
	if lease.Valid {
		t := lease.Time.UTC()
		item.LeaseUntil = &t
	}
	if started.Valid {
		t := started.Time.UTC()
		item.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time.UTC()
		item.FinishedAt = &t
	}
	if linkedID.Valid {
		v := int(linkedID.Int64)
		item.LinkedIncidentID = &v
	}
	if createdBy.Valid {
		v := int(createdBy.Int64)
		item.CreatedBy = &v
	}
	return item, nil
}

func getConnectivityRun(id int) (connectivityRun, error) {
	if DB == nil || id <= 0 {
		return connectivityRun{}, errConnectivityMissing
	}
	row := DB.QueryRow(`
		SELECT id, project_id, environment, preview_id, plan_hash, source_agent_id, source_label, destination_host,
		       destination_port, protocol, mode, provider, status, verdict, headline, explanation, limitations_json,
		       provider_operation_id, lease_until, started_at, finished_at, cancel_requested, linked_incident_id,
		       linked_incident_number, created_by, created_at, updated_at
		FROM connectivity_runs WHERE id = $1`, id)
	item, err := scanConnectivityRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return connectivityRun{}, errConnectivityMissing
	}
	if err != nil {
		return item, err
	}
	item.Phases, _ = listConnectivityPhases(id)
	item.ConfigSnapshots, _ = listConnectivityConfigSnapshots(id)
	item.Activity, _ = listConnectivityActivity(id)
	return item, nil
}

func listConnectivityRuns(projectID int, environment string, limit int) ([]connectivityRun, error) {
	if DB == nil {
		return nil, errConnectivityInvalid
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `
		SELECT id, project_id, environment, preview_id, plan_hash, source_agent_id, source_label, destination_host,
		       destination_port, protocol, mode, provider, status, verdict, headline, explanation, limitations_json,
		       provider_operation_id, lease_until, started_at, finished_at, cancel_requested, linked_incident_id,
		       linked_incident_number, created_by, created_at, updated_at
		FROM connectivity_runs WHERE project_id = $1`
	args := []any{projectID}
	if strings.TrimSpace(environment) != "" {
		q += ` AND LOWER(environment) = LOWER($2)`
		args = append(args, strings.TrimSpace(environment))
		q += fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d`, len(args)+1)
		args = append(args, limit)
	} else {
		q += ` ORDER BY created_at DESC LIMIT $2`
		args = append(args, limit)
	}
	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []connectivityRun{}
	for rows.Next() {
		item, err := scanConnectivityRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func listConnectivityPhases(runID int) ([]connectivityPhaseObservation, error) {
	if DB == nil || runID <= 0 {
		return []connectivityPhaseObservation{}, nil
	}
	rows, err := DB.Query(`
		SELECT id, run_id, phase, mode, state, latency_ms, detail, evidence, error_category, occurred_at
		FROM connectivity_phase_observations WHERE run_id = $1 ORDER BY id ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []connectivityPhaseObservation{}
	for rows.Next() {
		var item connectivityPhaseObservation
		var latency sql.NullInt64
		var occurred time.Time
		if err := rows.Scan(&item.ID, &item.RunID, &item.Phase, &item.Mode, &item.State, &latency, &item.Detail, &item.Evidence, &item.ErrorCategory, &occurred); err != nil {
			return nil, err
		}
		if latency.Valid {
			v := int(latency.Int64)
			item.LatencyMS = &v
		}
		item.OccurredAt = occurred.UTC().Format(time.RFC3339)
		out = append(out, item)
	}
	return out, rows.Err()
}

func replaceConnectivityPhases(runID int, phases []connectivityPhaseObservation) error {
	if DB == nil || runID <= 0 {
		return errConnectivityInvalid
	}
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM connectivity_phase_observations WHERE run_id = $1`, runID); err != nil {
		return err
	}
	for _, phase := range phases {
		var latency any
		if phase.LatencyMS != nil {
			latency = *phase.LatencyMS
		}
		occurred := time.Now().UTC()
		if phase.OccurredAt != "" {
			if t, err := time.Parse(time.RFC3339, phase.OccurredAt); err == nil {
				occurred = t.UTC()
			}
		}
		if _, err := tx.Exec(`
			INSERT INTO connectivity_phase_observations (run_id, phase, mode, state, latency_ms, detail, evidence, error_category, occurred_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			runID, phase.Phase, phase.Mode, phase.State, latency, phase.Detail, phase.Evidence, phase.ErrorCategory, occurred,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func listConnectivityConfigSnapshots(runID int) ([]connectivityConfigSnapshot, error) {
	if DB == nil || runID <= 0 {
		return []connectivityConfigSnapshot{}, nil
	}
	rows, err := DB.Query(`
		SELECT id, run_id, provider, operation_id, summary, raw_json, freshness_at, stale
		FROM connectivity_config_snapshots WHERE run_id = $1 ORDER BY id ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []connectivityConfigSnapshot{}
	for rows.Next() {
		var item connectivityConfigSnapshot
		var freshness time.Time
		if err := rows.Scan(&item.ID, &item.RunID, &item.Provider, &item.OperationID, &item.Summary, &item.RawJSON, &freshness, &item.Stale); err != nil {
			return nil, err
		}
		item.FreshnessAt = freshness.UTC().Format(time.RFC3339)
		out = append(out, item)
	}
	return out, rows.Err()
}

func saveConnectivityConfigSnapshot(runID int, snap connectivityConfigSnapshot) error {
	if DB == nil || runID <= 0 {
		return errConnectivityInvalid
	}
	freshness := time.Now().UTC()
	if snap.FreshnessAt != "" {
		if t, err := time.Parse(time.RFC3339, snap.FreshnessAt); err == nil {
			freshness = t.UTC()
		}
	}
	_, err := DB.Exec(`
		INSERT INTO connectivity_config_snapshots (run_id, provider, operation_id, summary, raw_json, freshness_at, stale)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		runID, snap.Provider, snap.OperationID, snap.Summary, snap.RawJSON, freshness, snap.Stale,
	)
	return err
}

func listConnectivityActivity(runID int) ([]connectivityActivity, error) {
	if DB == nil || runID <= 0 {
		return []connectivityActivity{}, nil
	}
	rows, err := DB.Query(`
		SELECT id, run_id, actor_user_id, action, summary, created_at
		FROM connectivity_activity WHERE run_id = $1 ORDER BY id ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []connectivityActivity{}
	for rows.Next() {
		var item connectivityActivity
		var actor sql.NullInt64
		var created time.Time
		if err := rows.Scan(&item.ID, &item.RunID, &actor, &item.Action, &item.Summary, &created); err != nil {
			return nil, err
		}
		if actor.Valid {
			v := int(actor.Int64)
			item.ActorUserID = &v
		}
		item.CreatedAt = created.UTC().Format(time.RFC3339)
		out = append(out, item)
	}
	return out, rows.Err()
}

func appendConnectivityActivity(runID int, actor *int, action, summary string) error {
	if DB == nil || runID <= 0 {
		return errConnectivityInvalid
	}
	var actorID any
	if actor != nil {
		actorID = *actor
	}
	_, err := DB.Exec(`
		INSERT INTO connectivity_activity (run_id, actor_user_id, action, summary)
		VALUES ($1,$2,$3,$4)`, runID, actorID, action, summary)
	return err
}

func updateConnectivityRunResult(run connectivityRun) error {
	if DB == nil || run.ID <= 0 {
		return errConnectivityInvalid
	}
	limitations := encodeConnectivityStringList(run.Limitations)
	_, err := DB.Exec(`
		UPDATE connectivity_runs SET
			status = $2, verdict = $3, headline = $4, explanation = $5, limitations_json = $6,
			provider_operation_id = $7, started_at = COALESCE(started_at, CURRENT_TIMESTAMP),
			finished_at = CASE WHEN $2 IN ('completed','partial','failed','timed_out','cancelled') THEN CURRENT_TIMESTAMP ELSE finished_at END,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`,
		run.ID, run.Status, run.Verdict, run.Headline, run.Explanation, limitations, run.ProviderOpID,
	)
	return err
}

func markConnectivityRunRunning(runID int, leaseSeconds int) error {
	if DB == nil || runID <= 0 {
		return errConnectivityInvalid
	}
	if leaseSeconds <= 0 {
		leaseSeconds = 90
	}
	_, err := DB.Exec(`
		UPDATE connectivity_runs
		SET status = 'running', started_at = COALESCE(started_at, CURRENT_TIMESTAMP),
		    lease_until = CURRENT_TIMESTAMP + ($2 || ' seconds')::interval, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND status IN ('queued','running') AND cancel_requested = FALSE`,
		runID, leaseSeconds,
	)
	return err
}

func requestConnectivityRunCancel(runID int, actor *int) error {
	if DB == nil || runID <= 0 {
		return errConnectivityInvalid
	}
	var priorStatus string
	_ = DB.QueryRow(`SELECT status FROM connectivity_runs WHERE id = $1`, runID).Scan(&priorStatus)
	res, err := DB.Exec(`
		UPDATE connectivity_runs
		SET cancel_requested = TRUE,
		    status = CASE WHEN status = 'queued' THEN 'cancelled' ELSE status END,
		    finished_at = CASE WHEN status = 'queued' THEN CURRENT_TIMESTAMP ELSE finished_at END,
		    headline = CASE
		      WHEN status = 'queued' THEN 'Analysis cancelled'
		      WHEN status = 'running' THEN 'Cancel requested'
		      ELSE headline
		    END,
		    explanation = CASE
		      WHEN status = 'queued' THEN 'Queued diagnostic cancelled before probes started. No destination verdict was recorded.'
		      WHEN status = 'running' THEN 'Cancel requested. New probes stop; completed evidence is preserved until the run finalises as Cancelled.'
		      ELSE explanation
		    END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND status IN ('queued','running')`, runID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errConnectivityInvalid
	}
	note := "Cancel requested. New probes stop; completed evidence is preserved."
	if priorStatus == connRunQueued {
		note = "Queued diagnostic cancelled before probes started."
	}
	_ = appendConnectivityActivity(runID, actor, "cancel_requested", note)
	return nil
}

func connectivityRunCancelRequested(runID int) bool {
	if DB == nil || runID <= 0 {
		return false
	}
	var cancel bool
	_ = DB.QueryRow(`SELECT cancel_requested FROM connectivity_runs WHERE id = $1`, runID).Scan(&cancel)
	return cancel
}

func listQueuedConnectivityRuns(limit int) ([]connectivityRun, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := DB.Query(`
		SELECT id, project_id, environment, preview_id, plan_hash, source_agent_id, source_label, destination_host,
		       destination_port, protocol, mode, provider, status, verdict, headline, explanation, limitations_json,
		       provider_operation_id, lease_until, started_at, finished_at, cancel_requested, linked_incident_id,
		       linked_incident_number, created_by, created_at, updated_at
		FROM connectivity_runs
		WHERE status = 'queued' AND cancel_requested = FALSE
		ORDER BY id ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []connectivityRun{}
	for rows.Next() {
		item, err := scanConnectivityRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func summarizeConnectivity(projectID int, environment string, periodHours int) (connectivitySummary, error) {
	summary := connectivitySummary{PeriodHours: periodHours}
	if DB == nil || projectID <= 0 {
		return summary, nil
	}
	if periodHours <= 0 {
		periodHours = 24
		summary.PeriodHours = 24
	}
	envFilter := ""
	args := []any{projectID, periodHours}
	if strings.TrimSpace(environment) != "" {
		envFilter = ` AND LOWER(environment) = LOWER($3)`
		args = append(args, strings.TrimSpace(environment))
	}
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM connectivity_runs
		WHERE project_id = $1 AND created_at >= CURRENT_TIMESTAMP - ($2 || ' hours')::interval
		  AND verdict = 'blocked' AND status IN ('completed','partial')`+envFilter, args...).Scan(&summary.RecentFailedProbes)
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM connectivity_runs
		WHERE project_id = $1 AND created_at >= CURRENT_TIMESTAMP - ($2 || ' hours')::interval
		  AND (verdict = 'inconclusive' OR status = 'partial')`+envFilter, args...).Scan(&summary.InconclusiveAnalyses)
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM connectivity_runs
		WHERE project_id = $1 AND status IN ('queued','running')`+ternaryEnv(environment, ` AND LOWER(environment) = LOWER($2)`, ""),
		connectivityArgs(projectID, environment)...).Scan(&summary.ActiveRuns)

	agents, err := listConnectivityAgents(projectID, environment)
	if err != nil {
		return summary, err
	}
	for _, agent := range agents {
		if agent.Status != connAgentHealthy {
			summary.AgentsUnavailable++
		}
	}
	return summary, nil
}

func ternaryEnv(environment, a, b string) string {
	if strings.TrimSpace(environment) != "" {
		return a
	}
	return b
}

func connectivityArgs(projectID int, environment string) []any {
	if strings.TrimSpace(environment) != "" {
		return []any{projectID, strings.TrimSpace(environment)}
	}
	return []any{projectID}
}

func listConnectivitySavedPairs(projectID int, environment string) ([]connectivitySavedPair, error) {
	if DB == nil {
		return []connectivitySavedPair{}, nil
	}
	q := `SELECT id, project_id, environment, label, source_agent_id, destination_host, destination_port, protocol, mode, created_at
	      FROM connectivity_saved_pairs WHERE project_id = $1`
	args := []any{projectID}
	if strings.TrimSpace(environment) != "" {
		q += ` AND LOWER(environment) = LOWER($2)`
		args = append(args, strings.TrimSpace(environment))
	}
	q += ` ORDER BY created_at DESC LIMIT 50`
	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []connectivitySavedPair{}
	for rows.Next() {
		var item connectivitySavedPair
		if err := rows.Scan(&item.ID, &item.ProjectID, &item.Environment, &item.Label, &item.SourceAgentID, &item.DestinationHost, &item.DestinationPort, &item.Protocol, &item.Mode, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func saveConnectivityPair(item connectivitySavedPair) (connectivitySavedPair, error) {
	if DB == nil {
		return connectivitySavedPair{}, errConnectivityInvalid
	}
	err := DB.QueryRow(`
		INSERT INTO connectivity_saved_pairs (project_id, environment, label, source_agent_id, destination_host, destination_port, protocol, mode)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id, created_at`,
		item.ProjectID, item.Environment, item.Label, item.SourceAgentID, item.DestinationHost, item.DestinationPort, item.Protocol, item.Mode,
	).Scan(&item.ID, &item.CreatedAt)
	return item, err
}

func listConnectivityEndpoints(projectID int, environment string) ([]connectivityEndpoint, error) {
	if DB == nil {
		return []connectivityEndpoint{}, nil
	}
	q := `SELECT id, project_id, environment, kind, label, hostname, port, protocol, resource_ref, allowlisted, created_by, created_at
	      FROM connectivity_endpoints WHERE project_id = $1`
	args := []any{projectID}
	if strings.TrimSpace(environment) != "" {
		q += ` AND LOWER(environment) = LOWER($2)`
		args = append(args, strings.TrimSpace(environment))
	}
	q += ` ORDER BY label ASC, id ASC`
	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []connectivityEndpoint{}
	for rows.Next() {
		var item connectivityEndpoint
		var createdBy sql.NullInt64
		if err := rows.Scan(&item.ID, &item.ProjectID, &item.Environment, &item.Kind, &item.Label, &item.Hostname, &item.Port, &item.Protocol, &item.ResourceRef, &item.Allowlisted, &createdBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		if createdBy.Valid {
			v := int(createdBy.Int64)
			item.CreatedBy = &v
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func upsertConnectivityEndpoint(item connectivityEndpoint, createdBy int) (connectivityEndpoint, error) {
	if DB == nil {
		return connectivityEndpoint{}, errConnectivityInvalid
	}
	err := DB.QueryRow(`
		INSERT INTO connectivity_endpoints (project_id, environment, kind, label, hostname, port, protocol, resource_ref, allowlisted, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id, created_at`,
		item.ProjectID, item.Environment, item.Kind, item.Label, item.Hostname, item.Port, item.Protocol, item.ResourceRef, item.Allowlisted, createdBy,
	).Scan(&item.ID, &item.CreatedAt)
	item.CreatedBy = &createdBy
	return item, err
}

func deleteConnectivityEndpoint(id, userID int) error {
	if DB == nil || id <= 0 {
		return errConnectivityInvalid
	}
	res, err := DB.Exec(`DELETE FROM connectivity_endpoints WHERE id = $1`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errConnectivityMissing
	}
	_ = userID
	return nil
}

func getConnectivityEndpoint(id int) (connectivityEndpoint, error) {
	var item connectivityEndpoint
	var createdBy sql.NullInt64
	err := DB.QueryRow(`
		SELECT id, project_id, environment, kind, label, hostname, port, protocol, resource_ref, allowlisted, created_by, created_at
		FROM connectivity_endpoints WHERE id = $1`, id,
	).Scan(&item.ID, &item.ProjectID, &item.Environment, &item.Kind, &item.Label, &item.Hostname, &item.Port, &item.Protocol, &item.ResourceRef, &item.Allowlisted, &createdBy, &item.CreatedAt)
	if err != nil {
		return connectivityEndpoint{}, err
	}
	if createdBy.Valid {
		v := int(createdBy.Int64)
		item.CreatedBy = &v
	}
	return item, nil
}

func hostnameAllowlisted(projectID int, environment, host string) bool {
	if DB == nil || projectID <= 0 || strings.TrimSpace(host) == "" {
		return false
	}
	var ok bool
	_ = DB.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM connectivity_endpoints
			WHERE project_id = $1 AND allowlisted = TRUE AND LOWER(hostname) = LOWER($2)
			  AND ($3 = '' OR LOWER(environment) = LOWER($3) OR environment = '')
		)`, projectID, strings.TrimSpace(host), strings.TrimSpace(environment)).Scan(&ok)
	return ok
}

func createConnectivityAgentJob(runID, agentID int, payload string, expires time.Time) (int, string, error) {
	if DB == nil {
		return 0, "", errConnectivityInvalid
	}
	nonceBuf := make([]byte, 16)
	if _, err := rand.Read(nonceBuf); err != nil {
		return 0, "", err
	}
	nonce := hex.EncodeToString(nonceBuf)
	sigSum := sha256.Sum256([]byte(fmt.Sprintf("%d|%d|%s|%s", agentID, runID, nonce, payload)))
	sig := hex.EncodeToString(sigSum[:])
	var id int
	err := DB.QueryRow(`
		INSERT INTO connectivity_agent_jobs (run_id, agent_id, nonce, payload_json, signature, expires_at, status)
		VALUES ($1,$2,$3,$4,$5,$6,'pending') RETURNING id`,
		runID, agentID, nonce, payload, sig, expires,
	).Scan(&id)
	return id, nonce, err
}

func claimConnectivityAgentJob(agentID int) (map[string]any, error) {
	if DB == nil || agentID <= 0 {
		return nil, errConnectivityMissing
	}
	tx, err := DB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var id, runID int
	var nonce, payload, sig string
	var expires time.Time
	err = tx.QueryRow(`
		SELECT id, run_id, nonce, payload_json, signature, expires_at
		FROM connectivity_agent_jobs
		WHERE agent_id = $1 AND status = 'pending' AND expires_at > CURRENT_TIMESTAMP
		ORDER BY id ASC LIMIT 1 FOR UPDATE SKIP LOCKED`, agentID,
	).Scan(&id, &runID, &nonce, &payload, &sig, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errConnectivityMissing
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE connectivity_agent_jobs SET status = 'claimed', claimed_at = CURRENT_TIMESTAMP WHERE id = $1`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	var decoded any
	_ = json.Unmarshal([]byte(payload), &decoded)
	return map[string]any{
		"job_id":    id,
		"run_id":    runID,
		"nonce":     nonce,
		"signature": sig,
		"expires_at": expires.UTC().Format(time.RFC3339),
		"task":      decoded,
	}, nil
}

func completeConnectivityAgentJob(jobID int, resultJSON string) (int, error) {
	if DB == nil || jobID <= 0 {
		return 0, errConnectivityInvalid
	}
	var runID int
	err := DB.QueryRow(`
		UPDATE connectivity_agent_jobs
		SET status = 'completed', completed_at = CURRENT_TIMESTAMP, result_json = $2
		WHERE id = $1 AND status = 'claimed'
		RETURNING run_id`, jobID, resultJSON).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errConnectivityMissing
	}
	return runID, err
}

func linkConnectivityIncident(runID, incidentID int, incidentNumber string, actor *int) error {
	if DB == nil || runID <= 0 || incidentID <= 0 {
		return errConnectivityInvalid
	}
	_, err := DB.Exec(`
		UPDATE connectivity_runs
		SET linked_incident_id = $2, linked_incident_number = $3, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, runID, incidentID, incidentNumber)
	if err != nil {
		return err
	}
	return appendConnectivityActivity(runID, actor, "incident_linked", "Linked diagnostic report to incident "+incidentNumber)
}

func connectivityRateLimited(projectID int, destinationHost string) (bool, int) {
	if DB == nil || projectID <= 0 || strings.TrimSpace(destinationHost) == "" {
		return false, 0
	}
	windowSec := 60
	maxPerWindow := 5
	if v := strings.TrimSpace(os.Getenv("CONNECTIVITY_RATE_WINDOW_SEC")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			windowSec = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("CONNECTIVITY_RATE_MAX")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxPerWindow = n
		}
	}
	var count int
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM connectivity_runs
		WHERE project_id = $1 AND LOWER(destination_host) = LOWER($2)
		  AND created_at >= CURRENT_TIMESTAMP - ($3 || ' seconds')::interval`,
		projectID, strings.TrimSpace(destinationHost), windowSec,
	).Scan(&count)
	if count >= maxPerWindow {
		return true, windowSec
	}
	return false, 0
}

func retainConnectivityReports() (int, error) {
	if DB == nil {
		return 0, nil
	}
	days := 90
	if v := strings.TrimSpace(os.Getenv("CONNECTIVITY_RETAIN_DAYS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			days = n
		}
	}
	res, err := DB.Exec(`
		DELETE FROM connectivity_runs
		WHERE created_at < CURRENT_TIMESTAMP - ($1 || ' days')::interval
		  AND status NOT IN ('queued','running')`, days)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func findComparableConnectivityRun(projectID, sourceAgentID, port int, host, protocol, mode string, excludeID int) (connectivityRun, error) {
	if DB == nil {
		return connectivityRun{}, errConnectivityMissing
	}
	var id int
	err := DB.QueryRow(`
		SELECT id FROM connectivity_runs
		WHERE project_id = $1 AND source_agent_id = $2 AND LOWER(destination_host) = LOWER($3)
		  AND destination_port = $4 AND LOWER(protocol) = LOWER($5) AND LOWER(mode) = LOWER($6)
		  AND id <> $7 AND status IN ('completed','partial','failed','timed_out')
		ORDER BY created_at DESC LIMIT 1`,
		projectID, sourceAgentID, host, port, protocol, mode, excludeID,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return connectivityRun{}, errConnectivityMissing
	}
	if err != nil {
		return connectivityRun{}, err
	}
	return getConnectivityRun(id)
}
