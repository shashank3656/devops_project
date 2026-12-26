package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// IAM expiry worker: time-limited grants are marked expired once expires_at passes and the
// iam-access.yaml workflow is dispatched in revoke mode. provider_revocation records the outcome:
//   requested - the workflow was started and has not reported back yet
//   confirmed - the workflow reported the removal, or a person checked it by hand
//   pending   - could not be asked yet (no GITHUB_TOKEN, or the request could not be read)
//   failed    - the workflow could not start, or reported a failure
// Pending and failed are asked again with growing waits. Nothing but confirmed means removed, and after
// iamRemovalNoticeAfter the security owners are told.

const (
	iamExpiryInterval     = 5 * time.Minute
	iamRemovalNoticeAfter = 30 * time.Minute
	iamRemovalLongestWait = 6 * time.Hour
)

const (
	removalRequested = "requested"
	removalConfirmed = "confirmed"
	removalPending   = "pending"
	removalFailed    = "failed"
)

// Replaceable in tests.
var (
	iamStartRemoval      = dispatchIAMAccessWorkflows
	iamReadRemovalSource = iamFetchRequest
	iamTellOwners        = tellAccessOwners
)

func startIAMExpiryWorker() {
	go func() {
		time.Sleep(30 * time.Second)
		onOneInstance("access that ends", func() { runIAMExpiryCycle(time.Now().UTC()) })
		ticker := time.NewTicker(iamExpiryInterval)
		defer ticker.Stop()
		for range ticker.C {
			onOneInstance("access that ends", func() { runIAMExpiryCycle(time.Now().UTC()) })
		}
	}()
}

// runIAMExpiryCycle expires due grants, asks for their removal, and tells the owners about removals that
// nobody confirmed. Returns the grants newly marked expired.
func runIAMExpiryCycle(now time.Time) []iamGrant {
	expired, err := iamExpireDueGrants(now)
	if err != nil {
		log.Printf("[IAM Expiry] expire failed: %v", err)
	}
	waiting, err := iamUnconfirmedRemovals()
	if err != nil {
		log.Printf("[IAM Expiry] list of removals failed: %v", err)
		return expired
	}
	for i := range waiting {
		if iamRemovalDue(waiting[i], now) {
			waiting[i] = iamAskForRemoval(waiting[i], now)
		}
	}
	iamReportLateRemovals(waiting, now)
	return expired
}

// iamRemovalDue says whether to ask for this removal now. A started workflow is not started twice.
func iamRemovalDue(grant iamGrant, now time.Time) bool {
	if grant.ProviderRevocation == removalRequested || grant.ProviderRevocation == removalConfirmed {
		return false
	}
	if grant.removalAskedAt.IsZero() || grant.removalTries <= 0 {
		return true
	}
	wait := iamRemovalLongestWait
	if grant.removalTries < 8 {
		wait = min(iamExpiryInterval<<(grant.removalTries-1), iamRemovalLongestWait)
	}
	return !now.Before(grant.removalAskedAt.Add(wait))
}

// iamReportLateRemovals tells the owners once about each removal that is still not confirmed.
func iamReportLateRemovals(waiting []iamGrant, now time.Time) {
	late := []iamGrant{}
	for _, grant := range waiting {
		if iamRemovalLate(grant, now) && grant.removalNoticeAt.IsZero() {
			late = append(late, grant)
		}
	}
	if len(late) == 0 {
		return
	}
	names := []string{}
	for _, grant := range late[:min(len(late), 5)] {
		names = append(names, firstNonEmpty(grant.AccessNumber, grant.RoleName, grant.ID))
	}
	list := strings.Join(names, ", ")
	if len(late) > 5 {
		list += fmt.Sprintf(" and %d more", len(late)-5)
	}
	message := "Cloud access ended, but its removal is not confirmed: " + list + ". Check the cloud account. The person may still have the access."
	if !iamTellOwners(message) {
		return // Nobody was told, so try again on the next run.
	}
	for _, grant := range late {
		if err := iamMarkRemovalNotice(grant.ID, now); err != nil {
			log.Printf("[IAM Expiry] save notice grant=%s: %v", grant.ID, err)
		}
		iamRecordAudit(0, "grant_removal_not_confirmed", grant.RequestID, grant.RoleName)
	}
}

func iamRemovalLate(grant iamGrant, now time.Time) bool {
	return grant.Status == "expired" && grant.ProviderRevocation != removalConfirmed &&
		!grant.ExpiresAt.IsZero() && now.Sub(grant.ExpiresAt) >= iamRemovalNoticeAfter
}

// tellAccessOwners sends the notice to admins and DevOps managers. It says whether anyone was told.
func tellAccessOwners(message string) bool {
	owners := accessOwnerIDs()
	told := false
	for _, id := range owners {
		if err := InsertUserNotification(id, nil, nil, "access_removal", message); err != nil {
			log.Printf("[IAM Expiry] notice user=%d: %v", id, err)
			continue
		}
		told = true
		sendNotificationEmailIfConfigured(id, "access_removal", "Cloud access may still be active", message)
	}
	return told
}

func accessOwnerIDs() []int {
	if DB == nil {
		return nil
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT id FROM users WHERE role = 'admin'
		UNION SELECT user_id FROM devops_profiles WHERE is_manager = TRUE`)
	if err != nil {
		log.Printf("[IAM Expiry] owners: %v", err)
		return nil
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			log.Printf("[IAM Expiry] owners: %v", err)
			return ids
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		log.Printf("[IAM Expiry] owners: %v", err)
	}
	return ids
}

func isAccessOwner(userID int) bool {
	return slices.Contains(accessOwnerIDs(), userID)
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
		RETURNING `+iamGrantReadColumns, now.UTC())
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

// iamUnconfirmedRemovals lists ended grants whose removal nobody confirmed.
func iamUnconfirmedRemovals() ([]iamGrant, error) {
	out := []iamGrant{}
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		for _, g := range cloudAccess.grants {
			if g.Status == "expired" && g.ProviderRevocation != removalConfirmed {
				out = append(out, g)
			}
		}
		return out, nil
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT ` + iamGrantReadColumns + ` FROM iam_grants
		WHERE status = 'expired' AND provider_revocation <> 'confirmed'
		ORDER BY expires_at LIMIT 500`)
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
	var expires, askedAt, noticeAt sql.NullTime
	if err := rows.Scan(&grant.ID, &grant.RequestID, &grant.RequesterID, &grant.PrincipalID, &grant.RoleName, &grant.RoleID,
		&grant.Scope, &grant.Status, &grant.AccessNumber, &grant.IncidentNumber, &grant.GrantedAt, &expires,
		&grant.ScheduledStatus, &grant.ProviderRevocation, &askedAt, &grant.removalTries, &noticeAt, &grant.removalReported); err != nil {
		return grant, err
	}
	if expires.Valid {
		grant.ExpiresAt = expires.Time
	}
	grant.removalAskedAt, grant.removalNoticeAt = askedAt.Time, noticeAt.Time
	return grant, nil
}

// iamAskForRemoval starts the removal workflow and returns the grant as saved.
func iamAskForRemoval(grant iamGrant, now time.Time) iamGrant {
	outcome := removalRequested
	item, err := iamReadRemovalSource(grant.RequestID)
	switch {
	case err != nil:
		log.Printf("[IAM Expiry] grant=%s request could not be read: %v", grant.ID, err)
		outcome = removalPending
	case item == nil:
		outcome = removalFailed
	case strings.TrimSpace(GitHubToken) == "" && DB != nil:
		outcome = removalPending
	default:
		dispatches, buildErr := buildIAMRevokeDispatches(item)
		if buildErr != nil {
			log.Printf("[IAM Expiry] grant=%s revoke inputs: %v", grant.ID, buildErr)
			outcome = removalFailed
		} else if dispatchErr := iamStartRemoval(dispatches); dispatchErr != nil {
			log.Printf("[IAM Expiry] grant=%s revoke dispatch: %v", grant.ID, dispatchErr)
			outcome = removalFailed
		}
	}
	changed := grant.ProviderRevocation != outcome
	grant.ProviderRevocation = outcome
	grant.removalAskedAt = now
	grant.removalTries++
	grant.removalReported = ""
	if err := iamSaveRemoval(grant); err != nil {
		log.Printf("[IAM Expiry] save removal grant=%s: %v", grant.ID, err)
	}
	if changed {
		iamRecordAudit(0, "grant_revoke_"+outcome, grant.RequestID, grant.RoleName)
	}
	return grant
}

// iamSaveRemoval never moves a confirmed removal back.
func iamSaveRemoval(grant iamGrant) error {
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		for i := range cloudAccess.grants {
			if saved := &cloudAccess.grants[i]; saved.ID == grant.ID && saved.ProviderRevocation != removalConfirmed {
				saved.ProviderRevocation = grant.ProviderRevocation
				saved.removalAskedAt, saved.removalTries, saved.removalReported = grant.removalAskedAt, grant.removalTries, grant.removalReported
			}
		}
		return nil
	}
	_, err := execContext(`
		UPDATE iam_grants SET provider_revocation = $2, removal_asked_at = $3, removal_tries = $4, removal_reported = $5
		WHERE id = $1 AND provider_revocation <> 'confirmed'`,
		grant.ID, grant.ProviderRevocation, sql.NullTime{Time: grant.removalAskedAt.UTC(), Valid: !grant.removalAskedAt.IsZero()}, grant.removalTries, grant.removalReported)
	return err
}

func iamMarkRemovalNotice(grantID string, now time.Time) error {
	if DB == nil {
		cloudAccess.mu.Lock()
		defer cloudAccess.mu.Unlock()
		for i := range cloudAccess.grants {
			if cloudAccess.grants[i].ID == grantID {
				cloudAccess.grants[i].removalNoticeAt = now
			}
		}
		return nil
	}
	_, err := execContext(`UPDATE iam_grants SET removal_notice_at = $2 WHERE id = $1`, grantID, now.UTC())
	return err
}

// iamReportRemoval saves what the removal workflow said. A request with several roles starts one workflow for
// each, so it is confirmed only when all of them reported.
func iamReportRemoval(accessNumber string, removed bool) error {
	accessNumber = strings.TrimSpace(accessNumber)
	iamRemovalReports.Lock()
	defer iamRemovalReports.Unlock()
	waiting, err := iamUnconfirmedRemovals()
	if err != nil {
		return err
	}
	for _, grant := range waiting {
		item, err := iamReadRemovalSource(grant.RequestID)
		if err != nil {
			return err
		}
		if item == nil {
			continue
		}
		dispatches, err := buildIAMRevokeDispatches(item)
		if err != nil {
			continue
		}
		numbers := []string{}
		for _, dispatch := range dispatches {
			numbers = append(numbers, dispatch.Inputs["access_number"])
		}
		if !slices.Contains(numbers, accessNumber) {
			continue
		}
		reported := strings.Fields(grant.removalReported)
		if removed && !slices.Contains(reported, accessNumber) {
			reported = append(reported, accessNumber)
		}
		grant.removalReported = strings.Join(reported, " ")
		switch {
		case !removed:
			grant.ProviderRevocation = removalFailed
		case len(reported) >= len(numbers):
			grant.ProviderRevocation = removalConfirmed
		}
		if err := iamSaveRemoval(grant); err != nil {
			return err
		}
		if grant.ProviderRevocation != removalRequested {
			iamRecordAudit(0, "grant_revoke_"+grant.ProviderRevocation, grant.RequestID, grant.RoleName)
		}
		return nil
	}
	return errIAMRequestNotFound
}

// iamRemovalReports keeps two reports for one grant from overwriting each other.
var iamRemovalReports sync.Mutex

// iamConfirmRemovalByHand is for a person who checked the cloud account.
func iamConfirmRemovalByHand(grantID string, actor int) (string, int) {
	waiting, err := iamUnconfirmedRemovals()
	if err != nil {
		log.Printf("[IAM Expiry] confirm grant=%s: %v", grantID, err)
		return "The removal could not be saved. Try again.", http.StatusInternalServerError
	}
	for _, grant := range waiting {
		if grant.ID != grantID {
			continue
		}
		if grant.RequesterID == actor {
			return "Someone else must confirm that your own access was removed.", http.StatusForbidden
		}
		grant.ProviderRevocation = removalConfirmed
		if err := iamSaveRemoval(grant); err != nil {
			log.Printf("[IAM Expiry] confirm grant=%s: %v", grantID, err)
			return "The removal could not be saved. Try again.", http.StatusInternalServerError
		}
		iamRecordAudit(actor, "grant_removal_confirmed_by_hand", grant.RequestID, grant.RoleName)
		return "", http.StatusOK
	}
	return "No ended access is waiting for this.", http.StatusNotFound
}

// workspaceAccessRemovalQueue shows the owners the removals that are late.
func workspaceAccessRemovalQueue(portal string, viewerID int) ([]workspaceQueueItem, error) {
	if portal != "devops" || !isAccessOwner(viewerID) {
		return nil, nil
	}
	waiting, err := iamUnconfirmedRemovals()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	late := 0
	for _, grant := range waiting {
		if iamRemovalLate(grant, now) {
			late++
		}
	}
	if late == 0 {
		return nil, nil
	}
	title := "Removal of cloud access is not confirmed"
	return []workspaceQueueItem{{
		ID: "access-removal", Kind: "access", Title: title,
		Meta: fmt.Sprintf("%d ended %s", late, map[bool]string{true: "grant", false: "grants"}[late == 1]),
		Href: "/iam?grants=expired", Action: "Check", Tone: "danger", Rank: workspaceRankHigh,
		Reason: "The person may still have the access.",
	}}, nil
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
