package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

// IAM persistence. Requests, grants, audit events and short-lived evaluations live in Postgres.
// When DB is nil (unit tests, local runs without a database) the helpers fall back to the
// in-memory cloudAccess store so the same code paths keep working.

var errIAMRequestNotFound = errors.New("request not found")

// iamHTTPError lets mutation callbacks pick the HTTP status returned to the caller.
type iamHTTPError struct {
	Status  int
	Message string
}

func (e *iamHTTPError) Error() string { return e.Message }

func newIAMHTTPError(status int, message string) error {
	return &iamHTTPError{Status: status, Message: message}
}

// iamMutation carries side effects that must commit together with the request update.
type iamMutation struct {
	Grant *iamGrant
}

const iamRequestColumns = `id, requester_id, requester_name, status, evaluation, version_hash, access_number,
	provision_file, provision_url, COALESCE(incident_id, 0), incident_number, idempotency_key, created_at, updated_at, timeline`

const iamGrantColumns = `id, request_id, requester_id, principal_id, role_name, role_id, scope, status,
	access_number, incident_number, granted_at, expires_at, scheduled_status, provider_revocation`

const iamEvaluationRetention = 24 * time.Hour

func migrateIAMSchema() {
	if DB == nil {
		return
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS iam_access_requests (
			id TEXT PRIMARY KEY,
			requester_id INTEGER NOT NULL DEFAULT 0,
			requester_name TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'PENDING_DEVOPS_APPROVAL',
			evaluation JSONB NOT NULL DEFAULT '{}'::jsonb,
			version_hash TEXT NOT NULL DEFAULT '',
			access_number TEXT NOT NULL DEFAULT '',
			provision_file TEXT NOT NULL DEFAULT '',
			provision_url TEXT NOT NULL DEFAULT '',
			incident_id INTEGER,
			incident_number TEXT NOT NULL DEFAULT '',
			idempotency_key TEXT NOT NULL UNIQUE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			timeline JSONB NOT NULL DEFAULT '[]'::jsonb
		)`,
		`ALTER TABLE iam_access_requests DROP CONSTRAINT IF EXISTS iam_access_requests_status_check`,
		`ALTER TABLE iam_access_requests ADD CONSTRAINT iam_access_requests_status_check CHECK (status IN (
			'PENDING_DEVOPS_APPROVAL','PROVISIONING','ACTIVE','PROVISION_FAILED','REJECTED','CANCELED','AWAITING_PIM_ACTIVATION'))`,
		`CREATE INDEX IF NOT EXISTS idx_iam_access_requests_requester ON iam_access_requests(requester_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_iam_access_requests_status ON iam_access_requests(status)`,
		`CREATE INDEX IF NOT EXISTS idx_iam_access_requests_access_number ON iam_access_requests(access_number)`,
		`CREATE TABLE IF NOT EXISTS iam_grants (
			id TEXT PRIMARY KEY,
			request_id TEXT NOT NULL,
			requester_id INTEGER NOT NULL DEFAULT 0,
			principal_id TEXT NOT NULL DEFAULT '',
			role_name TEXT NOT NULL DEFAULT '',
			role_id TEXT NOT NULL DEFAULT '',
			scope TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			access_number TEXT NOT NULL DEFAULT '',
			incident_number TEXT NOT NULL DEFAULT '',
			granted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			expires_at TIMESTAMPTZ,
			scheduled_status TEXT NOT NULL DEFAULT 'review',
			provider_revocation TEXT NOT NULL DEFAULT 'unknown'
		)`,
		// One grant per request keeps webhook retries from double-inserting.
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_iam_grants_request ON iam_grants(request_id)`,
		`CREATE INDEX IF NOT EXISTS idx_iam_grants_requester ON iam_grants(requester_id, granted_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_iam_grants_expires ON iam_grants(expires_at) WHERE expires_at IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS iam_audit_events (
			id TEXT PRIMARY KEY,
			at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			actor_id INTEGER NOT NULL DEFAULT 0,
			action TEXT NOT NULL,
			request_id TEXT NOT NULL DEFAULT '',
			detail TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_iam_audit_events_request ON iam_audit_events(request_id)`,
		`CREATE INDEX IF NOT EXISTS idx_iam_audit_events_at ON iam_audit_events(at)`,
		`CREATE TABLE IF NOT EXISTS iam_evaluations (
			evaluation_id TEXT PRIMARY KEY,
			payload JSONB NOT NULL,
			expires_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_iam_evaluations_expires ON iam_evaluations(expires_at)`,
	}
	for _, stmt := range stmts {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("iam", err)
		}
	}
}

func newIAMAuditEvent(actor int, action, requestID, detail string) iamAuditEvent {
	return iamAuditEvent{ID: newIAMID(), At: time.Now().UTC(), ActorID: actor, Action: action, RequestID: requestID, Detail: detail}
}

// newIAMGrantForRequest builds the grant recorded when an access request becomes ACTIVE.
func newIAMGrantForRequest(item *iamRequest, now time.Time) iamGrant {
	grant := iamGrant{
		ID: newIAMID(), RequestID: item.ID, RequesterID: item.RequesterID,
		PrincipalID: item.Evaluation.Input.PrincipalID, RoleName: item.Evaluation.RoleName, RoleID: item.Evaluation.RoleID,
		Scope: item.Evaluation.NormalizedScope, Status: "active", AccessNumber: item.AccessNumber,
		IncidentNumber: item.IncidentNumber, GrantedAt: now, ProviderRevocation: "unknown",
	}
	if item.Evaluation.Input.DurationMinutes > 0 {
		grant.ExpiresAt = now.Add(time.Duration(item.Evaluation.Input.DurationMinutes) * time.Minute)
	}
	return classifyIAMGrant(grant, now)
}

// ---- evaluations ----

func iamStoreEvaluation(eval iamEvaluation) error {
	if DB == nil {
		cloudAccess.mu.Lock()
		cloudAccess.evals[eval.EvaluationID] = eval
		cloudAccess.mu.Unlock()
		return nil
	}
	payload, err := json.Marshal(eval)
	if err != nil {
		return err
	}
	if _, err := execContext(`
		INSERT INTO iam_evaluations (evaluation_id, payload, expires_at)
		VALUES ($1, $2::jsonb, $3)
		ON CONFLICT (evaluation_id) DO UPDATE SET payload = EXCLUDED.payload, expires_at = EXCLUDED.expires_at
	`, eval.EvaluationID, string(payload), eval.ExpiresAt.UTC()); err != nil {
		return err
	}
	// Opportunistic cleanup of long-expired evaluations.
	_, _ = execContext(`DELETE FROM iam_evaluations WHERE expires_at < $1`, time.Now().UTC().Add(-iamEvaluationRetention))
	return nil
}

func iamLoadEvaluation(id string) (iamEvaluation, bool, error) {
	return iamLoadEvaluationWith(nil, id)
}

type iamQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func iamLoadEvaluationWith(q iamQuerier, id string) (iamEvaluation, bool, error) {
	if DB == nil {
		cloudAccess.mu.Lock()
		eval, ok := cloudAccess.evals[id]
		cloudAccess.mu.Unlock()
		return eval, ok, nil
	}
	ctx, cancel := dbTimeoutContext()
	defer cancel()
	if q == nil {
		q = DB
	}
	var payload []byte
	err := q.QueryRowContext(ctx, `SELECT payload FROM iam_evaluations WHERE evaluation_id = $1`, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return iamEvaluation{}, false, nil
	}
	if err != nil {
		return iamEvaluation{}, false, err
	}
	var eval iamEvaluation
	if err := json.Unmarshal(payload, &eval); err != nil {
		return iamEvaluation{}, false, err
	}
	return eval, true, nil
}

// ---- audit ----

func iamInsertAudit(ctx context.Context, exec interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, event iamAuditEvent) error {
	_, err := exec.ExecContext(ctx, `
		INSERT INTO iam_audit_events (id, at, actor_id, action, request_id, detail)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (id) DO NOTHING
	`, event.ID, event.At.UTC(), event.ActorID, event.Action, event.RequestID, event.Detail)
	return err
}

// iamRecordAudit stores a standalone audit event (not attached to a request timeline).
func iamRecordAudit(actor int, action, requestID, detail string) iamAuditEvent {
	event := newIAMAuditEvent(actor, action, requestID, detail)
	if DB == nil {
		cloudAccess.mu.Lock()
		cloudAccess.audit = append(cloudAccess.audit, event)
		cloudAccess.mu.Unlock()
		return event
	}
	ctx, cancel := dbTimeoutContext()
	defer cancel()
	if err := iamInsertAudit(ctx, DB, event); err != nil {
		log.Printf("[IAM] audit insert failed action=%s: %v", action, err)
	}
	return event
}

func iamListAuditEvents() ([]iamAuditEvent, error) {
	events := []iamAuditEvent{}
	if DB == nil {
		cloudAccess.mu.Lock()
		events = append(events, cloudAccess.audit...)
		cloudAccess.mu.Unlock()
		return events, nil
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT id, at, actor_id, action, request_id, detail FROM (
			SELECT id, at, actor_id, action, request_id, detail FROM iam_audit_events ORDER BY at DESC, id DESC LIMIT 1000
		) latest ORDER BY at ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var event iamAuditEvent
		if err := rows.Scan(&event.ID, &event.At, &event.ActorID, &event.Action, &event.RequestID, &event.Detail); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

// ---- requests ----

type iamRowScanner interface {
	Scan(dest ...any) error
}

func scanIAMRequest(row iamRowScanner) (*iamRequest, error) {
	var item iamRequest
	var evaluation, timeline []byte
	if err := row.Scan(&item.ID, &item.RequesterID, &item.RequesterName, &item.Status, &evaluation, &item.VersionHash,
		&item.AccessNumber, &item.ProvisionFile, &item.ProvisionURL, &item.IncidentID, &item.IncidentNumber,
		&item.IdempotencyKey, &item.CreatedAt, &item.UpdatedAt, &timeline); err != nil {
		return nil, err
	}
	if len(evaluation) > 0 {
		if err := json.Unmarshal(evaluation, &item.Evaluation); err != nil {
			return nil, err
		}
	}
	item.Timeline = []iamAuditEvent{}
	if len(timeline) > 0 {
		if err := json.Unmarshal(timeline, &item.Timeline); err != nil {
			return nil, err
		}
		if item.Timeline == nil {
			item.Timeline = []iamAuditEvent{}
		}
	}
	return &item, nil
}

func iamFetchRequest(id string) (*iamRequest, error) {
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		return cloudAccess.byID[id], nil
	}
	ctx, cancel := dbTimeoutContext()
	defer cancel()
	item, err := scanIAMRequest(DB.QueryRowContext(ctx, `SELECT `+iamRequestColumns+` FROM iam_access_requests WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func iamFetchRequestByKey(q iamQuerier, key string) (*iamRequest, error) {
	ctx, cancel := dbTimeoutContext()
	defer cancel()
	item, err := scanIAMRequest(q.QueryRowContext(ctx, `SELECT `+iamRequestColumns+` FROM iam_access_requests WHERE idempotency_key = $1`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

// iamListRequests returns requests ordered newest first. When all is false only requesters in visible are returned.
func iamListRequests(all bool, visible map[int]bool, onlyStatus string, excludeRequester int) ([]*iamRequest, error) {
	items := []*iamRequest{}
	if DB == nil {
		cloudAccess.mu.Lock()
		for _, item := range cloudAccess.byID {
			if !all && !visible[item.RequesterID] {
				continue
			}
			if onlyStatus != "" && item.Status != onlyStatus {
				continue
			}
			if excludeRequester != 0 && item.RequesterID == excludeRequester {
				continue
			}
			items = append(items, item)
		}
		cloudAccess.mu.Unlock()
		sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
		return items, nil
	}
	query := `SELECT ` + iamRequestColumns + ` FROM iam_access_requests WHERE TRUE`
	args := []any{}
	if !all {
		ids := make([]int64, 0, len(visible))
		for id, ok := range visible {
			if ok {
				ids = append(ids, int64(id))
			}
		}
		args = append(args, pq.Array(ids))
		query += ` AND requester_id = ANY($` + strconv.Itoa(len(args)) + `)`
	}
	if onlyStatus != "" {
		args = append(args, onlyStatus)
		query += ` AND status = $` + strconv.Itoa(len(args))
	}
	if excludeRequester != 0 {
		args = append(args, excludeRequester)
		query += ` AND requester_id <> $` + strconv.Itoa(len(args))
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT 500`
	rows, cancel, err := queryRowsWithTimeout(query, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		item, err := scanIAMRequest(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// iamCreateRequest inserts a request from a stored evaluation. It is idempotent on key.
func iamCreateRequest(userID int, evalID, key, requesterName string) (*iamRequest, int, string) {
	if DB == nil {
		return iamCreateRequestMemory(userID, evalID, key, requesterName)
	}
	ctx, cancel := dbTransactionTimeoutContext()
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not open the access request"
	}
	defer func() { _ = tx.Rollback() }()
	if existing, err := iamFetchRequestByKey(tx, key); err != nil {
		return nil, http.StatusInternalServerError, "could not open the access request"
	} else if existing != nil {
		return existing, http.StatusOK, ""
	}
	eval, ok, err := iamLoadEvaluationWith(tx, evalID)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not open the access request"
	}
	if !ok || time.Now().UTC().After(eval.ExpiresAt) {
		return nil, http.StatusConflict, "evaluation is missing or stale"
	}
	if eval.Decision != "ALLOW_WITH_APPROVAL" && eval.Decision != "REQUIRE_ELIGIBILITY" {
		return nil, http.StatusConflict, "this evaluation cannot be submitted"
	}
	item := buildIAMRequest(userID, requesterName, eval, key)
	event := newIAMAuditEvent(userID, "access_request_opened", item.ID, item.AccessNumber)
	item.Timeline = []iamAuditEvent{event}
	evalJSON, err := json.Marshal(item.Evaluation)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not open the access request"
	}
	timelineJSON, err := json.Marshal(item.Timeline)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not open the access request"
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO iam_access_requests
			(id, requester_id, requester_name, status, evaluation, version_hash, access_number, idempotency_key, created_at, updated_at, timeline)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9, $9, $10::jsonb)
		ON CONFLICT (idempotency_key) DO NOTHING
	`, item.ID, item.RequesterID, item.RequesterName, item.Status, string(evalJSON), item.VersionHash, item.AccessNumber, key, item.CreatedAt, string(timelineJSON))
	if err != nil {
		return nil, http.StatusInternalServerError, "could not open the access request"
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Lost a race with a concurrent retry; return the winner.
		if existing, err := iamFetchRequestByKey(tx, key); err == nil && existing != nil {
			return existing, http.StatusOK, ""
		}
		return nil, http.StatusInternalServerError, "could not open the access request"
	}
	if err := iamInsertAudit(ctx, tx, event); err != nil {
		return nil, http.StatusInternalServerError, "could not open the access request"
	}
	if err := tx.Commit(); err != nil {
		return nil, http.StatusInternalServerError, "could not open the access request"
	}
	return item, http.StatusCreated, ""
}

func buildIAMRequest(userID int, requesterName string, eval iamEvaluation, key string) *iamRequest {
	now := time.Now().UTC()
	item := &iamRequest{
		ID: newIAMID(), RequesterID: userID, RequesterName: requesterName, Status: "PENDING_DEVOPS_APPROVAL", Evaluation: eval,
		VersionHash:    iamVersionHash(eval.Input.PrincipalID, eval.NormalizedScope, eval.RoleID, eval.Input.DurationMinutes, eval.Input.Justification),
		IdempotencyKey: key, CreatedAt: now, UpdatedAt: now,
	}
	item.AccessNumber = strings.TrimSpace(eval.Input.TicketRef)
	if !strings.HasPrefix(item.AccessNumber, "AR-") {
		item.AccessNumber = "AR-" + item.ID
	}
	return item
}

func iamCreateRequestMemory(userID int, evalID, key, requesterName string) (*iamRequest, int, string) {
	cloudAccess.mu.Lock()
	defer cloudAccess.mu.Unlock()
	if existingID := cloudAccess.byKey[key]; existingID != "" {
		return cloudAccess.byID[existingID], http.StatusOK, ""
	}
	eval, ok := cloudAccess.evals[evalID]
	if !ok || time.Now().UTC().After(eval.ExpiresAt) {
		return nil, http.StatusConflict, "evaluation is missing or stale"
	}
	if eval.Decision != "ALLOW_WITH_APPROVAL" && eval.Decision != "REQUIRE_ELIGIBILITY" {
		return nil, http.StatusConflict, "this evaluation cannot be submitted"
	}
	item := buildIAMRequest(userID, requesterName, eval, key)
	event := cloudAccess.addAudit(userID, "access_request_opened", item.ID, item.AccessNumber)
	item.Timeline = []iamAuditEvent{event}
	cloudAccess.byID[item.ID] = item
	cloudAccess.byKey[key] = item.ID
	return item, http.StatusCreated, ""
}

// iamMutateRequest loads a request under a row lock, applies fn, and persists the request,
// any timeline events appended by fn (mirrored into iam_audit_events), and an optional grant atomically.
// If fn returns an error nothing is written.
func iamMutateRequest(id string, fn func(item *iamRequest, m *iamMutation) error) (*iamRequest, error) {
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		item := cloudAccess.byID[id]
		if item == nil {
			return nil, errIAMRequestNotFound
		}
		before := len(item.Timeline)
		m := &iamMutation{}
		if err := fn(item, m); err != nil {
			return nil, err
		}
		if before > len(item.Timeline) {
			before = len(item.Timeline)
		}
		cloudAccess.audit = append(cloudAccess.audit, item.Timeline[before:]...)
		if m.Grant != nil {
			dup := false
			for _, existing := range cloudAccess.grants {
				if existing.RequestID == m.Grant.RequestID {
					dup = true
					break
				}
			}
			if !dup {
				cloudAccess.grants = append(cloudAccess.grants, *m.Grant)
			}
		}
		return item, nil
	}
	ctx, cancel := dbTransactionTimeoutContext()
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := scanIAMRequest(tx.QueryRowContext(ctx, `SELECT `+iamRequestColumns+` FROM iam_access_requests WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errIAMRequestNotFound
	}
	if err != nil {
		return nil, err
	}
	before := len(item.Timeline)
	m := &iamMutation{}
	if err := fn(item, m); err != nil {
		return nil, err
	}
	if item.Timeline == nil {
		item.Timeline = []iamAuditEvent{}
	}
	timelineJSON, err := json.Marshal(item.Timeline)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE iam_access_requests
		SET status = $2, provision_file = $3, provision_url = $4, incident_id = NULLIF($5, 0),
		    incident_number = $6, timeline = $7::jsonb, updated_at = $8
		WHERE id = $1
	`, item.ID, item.Status, item.ProvisionFile, item.ProvisionURL, item.IncidentID, item.IncidentNumber, string(timelineJSON), item.UpdatedAt.UTC()); err != nil {
		return nil, err
	}
	if before > len(item.Timeline) {
		before = len(item.Timeline)
	}
	for _, event := range item.Timeline[before:] {
		if err := iamInsertAudit(ctx, tx, event); err != nil {
			return nil, err
		}
	}
	if m.Grant != nil {
		if err := iamInsertGrant(ctx, tx, *m.Grant); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return item, nil
}

// iamFindRequestID resolves an access number to a request id, preferring PROVISIONING then newest.
func iamFindRequestID(accessNumber string) (string, bool, error) {
	accessNumber = strings.TrimSpace(accessNumber)
	if accessNumber == "" {
		return "", false, nil
	}
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		var best *iamRequest
		for _, candidate := range cloudAccess.byID {
			if candidate.AccessNumber != accessNumber {
				continue
			}
			if best == nil || (candidate.Status == "PROVISIONING" && best.Status != "PROVISIONING") ||
				(candidate.Status == best.Status && candidate.CreatedAt.After(best.CreatedAt)) {
				best = candidate
			}
		}
		if best == nil {
			return "", false, nil
		}
		return best.ID, true, nil
	}
	var id string
	err := queryRowContext(`
		SELECT id FROM iam_access_requests
		WHERE access_number = $1
		ORDER BY (status = 'PROVISIONING') DESC, created_at DESC
		LIMIT 1
	`, accessNumber).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

// ---- grants ----

func iamInsertGrant(ctx context.Context, exec interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, grant iamGrant) error {
	var expires sql.NullTime
	if !grant.ExpiresAt.IsZero() {
		expires = sql.NullTime{Time: grant.ExpiresAt.UTC(), Valid: true}
	}
	revocation := grant.ProviderRevocation
	if revocation == "" {
		revocation = "unknown"
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO iam_grants (`+iamGrantColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (request_id) DO NOTHING
	`, grant.ID, grant.RequestID, grant.RequesterID, grant.PrincipalID, grant.RoleName, grant.RoleID, grant.Scope,
		grant.Status, grant.AccessNumber, grant.IncidentNumber, grant.GrantedAt.UTC(), expires, grant.ScheduledStatus, revocation)
	return err
}

// iamListGrants returns grants with scheduledStatus recomputed (including expired) at read time.
func iamListGrants(userID int, all bool, now time.Time) ([]iamGrant, error) {
	grants := []iamGrant{}
	if DB == nil {
		cloudAccess.mu.Lock()
		for _, grant := range cloudAccess.grants {
			if all || grant.RequesterID == userID {
				grants = append(grants, classifyIAMGrant(grant, now))
			}
		}
		cloudAccess.mu.Unlock()
		return grants, nil
	}
	query := `SELECT ` + iamGrantColumns + ` FROM iam_grants`
	args := []any{}
	if !all {
		query += ` WHERE requester_id = $1`
		args = append(args, userID)
	}
	query += ` ORDER BY granted_at DESC, id DESC LIMIT 1000`
	rows, cancel, err := queryRowsWithTimeout(query, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var grant iamGrant
		var expires sql.NullTime
		if err := rows.Scan(&grant.ID, &grant.RequestID, &grant.RequesterID, &grant.PrincipalID, &grant.RoleName, &grant.RoleID,
			&grant.Scope, &grant.Status, &grant.AccessNumber, &grant.IncidentNumber, &grant.GrantedAt, &expires,
			&grant.ScheduledStatus, &grant.ProviderRevocation); err != nil {
			return nil, err
		}
		if expires.Valid {
			grant.ExpiresAt = expires.Time
		}
		grants = append(grants, classifyIAMGrant(grant, now))
	}
	return grants, rows.Err()
}

func iamSummaryCounts(userID int) (pending, approvals, active int, err error) {
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		for _, item := range cloudAccess.byID {
			if strings.HasPrefix(item.Status, "PENDING") || item.Status == "PROVISIONING" || item.Status == "AWAITING_PIM_ACTIVATION" {
				pending++
			}
			if item.RequesterID != userID && item.Status == "PENDING_DEVOPS_APPROVAL" {
				approvals++
			}
		}
		for _, grant := range cloudAccess.grants {
			if grant.Status == "active" {
				active++
			}
		}
		return pending, approvals, active, nil
	}
	err = queryRowContext(`
		SELECT
			COUNT(*) FILTER (WHERE status LIKE 'PENDING%' OR status IN ('PROVISIONING', 'AWAITING_PIM_ACTIVATION')),
			COUNT(*) FILTER (WHERE requester_id <> $1 AND status = 'PENDING_DEVOPS_APPROVAL')
		FROM iam_access_requests
	`, userID).Scan(&pending, &approvals)
	if err != nil {
		return 0, 0, 0, err
	}
	err = queryRowContext(`SELECT COUNT(*) FROM iam_grants WHERE status = 'active'`).Scan(&active)
	return pending, approvals, active, err
}
