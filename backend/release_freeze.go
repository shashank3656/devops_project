package main

import (
	"database/sql"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/lib/pq"
)

const freezeUnreadable = "The release freezes could not be read, so releases are held. Try again in a minute."

type releaseFreeze struct {
	Active bool
	Reason string
	EndsAt time.Time
}

// readReleaseFreeze finds the freeze that covers one project and environment.
// A freeze without a project covers every project. A failed read is an error, never "no freeze".
var readReleaseFreeze = func(projectID *int, env string) (releaseFreeze, error) {
	if DB == nil {
		return releaseFreeze{}, nil
	}
	var pid any
	if projectID != nil && *projectID > 0 {
		pid = *projectID
	}
	item := releaseFreeze{Active: true}
	err := DB.QueryRow(`
		SELECT COALESCE(reason, ''), ends_at FROM deployment_freezes
		WHERE starts_at <= NOW() AND ends_at >= NOW()
		  AND LOWER(TRIM(COALESCE(environment, ''))) = ANY($1)
		  AND (project_id IS NULL OR project_id = $2)
		ORDER BY CASE WHEN project_id IS NULL THEN 1 ELSE 0 END, starts_at DESC
		LIMIT 1
	`, pq.Array(append([]string{"", "all", "*"}, environmentNames(env)...)), pid).Scan(&item.Reason, &item.EndsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return releaseFreeze{}, nil
	}
	if err != nil {
		return releaseFreeze{}, err
	}
	item.Reason = firstNonEmpty(strings.TrimSpace(item.Reason), "a release freeze is active")
	return item, nil
}

// activeFreezeReason says why releases to this project and environment are held, or "".
// When the freezes cannot be read it says so, which holds the release too.
func activeFreezeReason(projectID *int, env string) string {
	item, err := readReleaseFreeze(projectID, env)
	if err != nil {
		log.Printf("release freeze: read failed: %v", err)
		return freezeUnreadable
	}
	return item.Reason
}

// releaseHeldReason is the check before a pull request is opened or a release moves on.
// An open emergency change or a serious open incident for the same project lets it through.
func releaseHeldReason(projectID *int, env, service string) string {
	reason := activeFreezeReason(projectID, env)
	if reason == "" || reason == freezeUnreadable {
		return reason
	}
	if emergencyBypassesFreeze(projectID, service, env) {
		return ""
	}
	return reason
}

func sameProject(wanted, found *int) bool {
	if wanted == nil || *wanted <= 0 {
		return true
	}
	return found != nil && *found == *wanted
}

func requestHeldByFreeze(req *PRRequest) string {
	if reason := releaseHeldReason(req.ProjectID, req.Env, req.Service); reason != "" {
		if reason == freezeUnreadable {
			return reason
		}
		return "A release freeze is active for " + req.Env + ": " + reason
	}
	return ""
}
