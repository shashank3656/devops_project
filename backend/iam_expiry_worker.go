package main

import (
	"database/sql"
	"log"
	"strings"
	"time"
)

// IAM expiry worker: time-limited grants are marked expired once expires_at passes and the
// iam-access.yaml workflow is dispatched in revoke mode. provider_revocation records the outcome:
//   requested - revoke workflow dispatched
//   pending   - could not dispatch yet (no GITHUB_TOKEN); retried next cycle
//   failed    - dispatch error; retried next cycle
//   skipped   - request or access file no longer resolvable

const iamExpiryInterval = 5 * time.Minute

func startIAMExpiryWorker() {
	go func() {
		time.Sleep(30 * time.Second)
		runIAMExpiryCycle(time.Now().UTC())
		ticker := time.NewTicker(iamExpiryInterval)
		defer ticker.Stop()
		for range ticker.C {
			runIAMExpiryCycle(time.Now().UTC())
		}
	}()
}

// runIAMExpiryCycle expires due grants then retries revokes that have not been dispatched yet.
// Returns the grants newly marked expired.
func runIAMExpiryCycle(now time.Time) []iamGrant {
	expired, err := iamExpireDueGrants(now)
	if err != nil {
		log.Printf("[IAM Expiry] expire failed: %v", err)
	}
	retry, err := iamGrantsAwaitingRevoke()
	if err != nil {
		log.Printf("[IAM Expiry] retry list failed: %v", err)
	}
	seen := map[string]bool{}
	for _, grant := range append(append([]iamGrant{}, expired...), retry...) {
		if seen[grant.ID] {
			continue
		}
		seen[grant.ID] = true
		iamRevokeExpiredGrant(grant)
	}
	return expired
}

// iamExpireDueGrants flips active grants with expires_at <= now to expired and returns them.
func iamExpireDueGrants(now time.Time) ([]iamGrant, error) {
	out := []iamGrant{}
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		for i := range cloudAccess.grants {
			g := &cloudAccess.grants[i]
			if g.Status == "active" && !g.ExpiresAt.IsZero() && !now.Before(g.ExpiresAt) {
				g.Status = "expired"
				*g = classifyIAMGrant(*g, now)
				out = append(out, *g)
				cloudAccess.audit = append(cloudAccess.audit, newIAMAuditEvent(0, "grant_expired", g.RequestID, g.RoleName))
			}
		}
		return out, nil
	}
	rows, cancel, err := queryRowsWithTimeout(`
		UPDATE iam_grants SET status = 'expired', scheduled_status = 'expired'
		WHERE status = 'active' AND expires_at IS NOT NULL AND expires_at <= $1
		RETURNING `+iamGrantColumns, now.UTC())
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		grant, scanErr := scanIAMGrantRow(rows)
		if scanErr != nil {
			return out, scanErr
		}
		out = append(out, classifyIAMGrant(grant, now))
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, grant := range out {
		iamRecordAudit(0, "grant_expired", grant.RequestID, grant.RoleName)
	}
	return out, nil
}

func iamGrantsAwaitingRevoke() ([]iamGrant, error) {
	out := []iamGrant{}
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		for _, g := range cloudAccess.grants {
			if g.Status == "expired" && (g.ProviderRevocation == "pending" || g.ProviderRevocation == "failed") {
				out = append(out, g)
			}
		}
		return out, nil
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT ` + iamGrantColumns + ` FROM iam_grants
		WHERE status = 'expired' AND provider_revocation IN ('pending', 'failed')
		ORDER BY expires_at LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		grant, scanErr := scanIAMGrantRow(rows)
		if scanErr != nil {
			return out, scanErr
		}
		out = append(out, grant)
	}
	return out, rows.Err()
}

func scanIAMGrantRow(rows *sql.Rows) (iamGrant, error) {
	var grant iamGrant
	var expires sql.NullTime
	if err := rows.Scan(&grant.ID, &grant.RequestID, &grant.RequesterID, &grant.PrincipalID, &grant.RoleName, &grant.RoleID,
		&grant.Scope, &grant.Status, &grant.AccessNumber, &grant.IncidentNumber, &grant.GrantedAt, &expires,
		&grant.ScheduledStatus, &grant.ProviderRevocation); err != nil {
		return grant, err
	}
	if expires.Valid {
		grant.ExpiresAt = expires.Time
	}
	return grant, nil
}

func iamRevokeExpiredGrant(grant iamGrant) {
	outcome := "requested"
	item, err := iamFetchRequest(grant.RequestID)
	switch {
	case err != nil || item == nil:
		outcome = "skipped"
	case strings.TrimSpace(GitHubToken) == "" && DB != nil:
		outcome = "pending"
	default:
		dispatches, buildErr := buildIAMRevokeDispatches(item)
		if buildErr != nil {
			log.Printf("[IAM Expiry] grant=%s revoke inputs: %v", grant.ID, buildErr)
			outcome = "skipped"
		} else if dispatchErr := dispatchIAMAccessWorkflows(dispatches); dispatchErr != nil {
			log.Printf("[IAM Expiry] grant=%s revoke dispatch: %v", grant.ID, dispatchErr)
			outcome = "failed"
		}
	}
	iamSetGrantRevocation(grant.ID, outcome)
	iamRecordAudit(0, "grant_revoke_"+outcome, grant.RequestID, grant.RoleName)
}

func iamSetGrantRevocation(grantID, outcome string) {
	if DB == nil {
		cloudAccess.mu.Lock()
		for i := range cloudAccess.grants {
			if cloudAccess.grants[i].ID == grantID {
				cloudAccess.grants[i].ProviderRevocation = outcome
			}
		}
		cloudAccess.mu.Unlock()
		return
	}
	if _, err := execContext(`UPDATE iam_grants SET provider_revocation = $2 WHERE id = $1`, grantID, outcome); err != nil {
		log.Printf("[IAM Expiry] set revocation grant=%s: %v", grantID, err)
	}
}

// iamFilterGrants applies the optional ?scheduledStatus= / ?status= filters on access-grants.
func iamFilterGrants(grants []iamGrant, scheduledStatus, status string) []iamGrant {
	scheduledStatus = strings.ToLower(strings.TrimSpace(scheduledStatus))
	status = strings.ToLower(strings.TrimSpace(status))
	if scheduledStatus == "" && status == "" {
		return grants
	}
	out := make([]iamGrant, 0, len(grants))
	for _, g := range grants {
		if scheduledStatus != "" && g.ScheduledStatus != scheduledStatus {
			continue
		}
		if status != "" && strings.ToLower(g.Status) != status {
			continue
		}
		out = append(out, g)
	}
	return out
}
