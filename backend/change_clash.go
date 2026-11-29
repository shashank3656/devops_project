package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Calendar clash checks for scheduled changes. A planned window is compared against approved
// maintenance windows, active deployment freezes, and other open changes on the same
// service + environment. Non-production environments get a warning; production and other
// high-control environments (see isHighControlEnvironment) are rejected with HTTP 409.

type changeClash struct {
	Kind     string    `json:"kind"` // maintenance | freeze | change
	Ref      string    `json:"ref"`
	Detail   string    `json:"detail"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

const defaultChangeClashWindow = time.Hour

// changeClashWindow normalizes an optional start/end pair; a missing end defaults to one hour.
func changeClashWindow(start, end *time.Time) (time.Time, time.Time, bool) {
	if start == nil && end == nil {
		return time.Time{}, time.Time{}, false
	}
	var s, e time.Time
	switch {
	case start != nil && end != nil:
		s, e = start.UTC(), end.UTC()
	case start != nil:
		s = start.UTC()
		e = s.Add(defaultChangeClashWindow)
	default:
		e = end.UTC()
		s = e.Add(-defaultChangeClashWindow)
	}
	if !e.After(s) {
		e = s.Add(defaultChangeClashWindow)
	}
	return s, e, true
}

func changeClashOverlaps(aStart, aEnd, bStart, bEnd time.Time) bool {
	return aStart.Before(bEnd) && bStart.Before(aEnd)
}

func changeClashEnvMatches(a, b string) bool {
	ka, kb := canonicalEnvironmentKey(a), canonicalEnvironmentKey(b)
	return ka == "" || kb == "" || ka == kb
}

// findChangeClashes returns every conflict for the planned window. excludeChangeID skips the change itself on edit.
func findChangeClashes(projectID int, service, environment string, start, end *time.Time, excludeChangeID int) []changeClash {
	out := []changeClash{}
	s, e, ok := changeClashWindow(start, end)
	if !ok || DB == nil {
		return out
	}
	service = strings.TrimSpace(service)

	// Approved maintenance windows on the same service (or project when the change has no service).
	if rows, cancel, err := queryRowsWithTimeout(`
		SELECT id, project_id, environment, service, starts_at, ends_at
		FROM maintenance_windows
		WHERE status IN ('approved','active','in_progress') AND starts_at < $2 AND ends_at > $1
	`, s, e); err == nil {
		for rows.Next() {
			var id, pid int
			var env, svc string
			var ws, we time.Time
			if rows.Scan(&id, &pid, &env, &svc, &ws, &we) != nil {
				continue
			}
			if !changeClashEnvMatches(env, environment) {
				continue
			}
			if service != "" && !strings.EqualFold(strings.TrimSpace(svc), service) {
				continue
			}
			if service == "" && (projectID <= 0 || pid != projectID) {
				continue
			}
			out = append(out, changeClash{Kind: "maintenance", Ref: maintenanceWindowNumber(id), StartsAt: ws.UTC(), EndsAt: we.UTC(),
				Detail: fmt.Sprintf("Approved maintenance %s overlaps this window.", maintenanceWindowNumber(id))})
		}
		_ = rows.Close()
		cancel()
	}

	// Deployment freezes (project-scoped or global).
	if rows, cancel, err := queryRowsWithTimeout(`
		SELECT id, project_id, environment, reason, starts_at, ends_at
		FROM deployment_freezes
		WHERE starts_at < $2 AND ends_at > $1
	`, s, e); err == nil {
		for rows.Next() {
			var id int
			var pid *int
			var env, reason string
			var fs, fe time.Time
			if rows.Scan(&id, &pid, &env, &reason, &fs, &fe) != nil {
				continue
			}
			if pid != nil && *pid > 0 && projectID > 0 && *pid != projectID {
				continue
			}
			if !changeClashEnvMatches(env, environment) {
				continue
			}
			detail := "A deployment freeze covers this window."
			if strings.TrimSpace(reason) != "" {
				detail = "Deployment freeze: " + strings.TrimSpace(reason)
			}
			out = append(out, changeClash{Kind: "freeze", Ref: fmt.Sprintf("FRZ-%d", id), StartsAt: fs.UTC(), EndsAt: fe.UTC(), Detail: detail})
		}
		_ = rows.Close()
		cancel()
	}

	// Other open changes on the same service + environment.
	if service != "" {
		if rows, cancel, err := queryRowsWithTimeout(`
			SELECT id, COALESCE(environment,''), cab_window_start, cab_window_end
			FROM change_requests
			WHERE id <> $1 AND LOWER(service) = LOWER($2)
			  AND cab_window_start IS NOT NULL
			  AND LOWER(COALESCE(status,'')) NOT IN ('closed','cancelled','failed','resolved')
			  AND cab_window_start < $4 AND COALESCE(cab_window_end, cab_window_start + INTERVAL '1 hour') > $3
		`, excludeChangeID, service, s, e); err == nil {
			for rows.Next() {
				var id int
				var env string
				var cs time.Time
				var ce *time.Time
				if rows.Scan(&id, &env, &cs, &ce) != nil {
					continue
				}
				if !changeClashEnvMatches(env, environment) {
					continue
				}
				end := cs.Add(defaultChangeClashWindow)
				if ce != nil {
					end = *ce
				}
				if !changeClashOverlaps(s, e, cs.UTC(), end.UTC()) {
					continue
				}
				out = append(out, changeClash{Kind: "change", Ref: formatChangeNumber(id), StartsAt: cs.UTC(), EndsAt: end.UTC(),
					Detail: fmt.Sprintf("%s is already scheduled for %s in this window.", formatChangeNumber(id), service)})
			}
			_ = rows.Close()
			cancel()
		}
	}
	return out
}

// changeClashBlocks reports whether clashes must be rejected (409) for the environment.
func changeClashBlocks(environment, changeType string) bool {
	if normalizeChangeType(changeType) == "emergency" {
		return false // emergency changes bypass blocking but still surface warnings
	}
	return isHighControlEnvironment(environment)
}

func changeClashWarnings(clashes []changeClash) []string {
	out := make([]string, 0, len(clashes))
	for _, c := range clashes {
		out = append(out, c.Detail)
	}
	return out
}

// writeChangeClashConflict writes the HTTP 409 payload.
func writeChangeClashConflict(w http.ResponseWriter, clashes []changeClash) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":   "error",
		"error":    "This change window clashes with a maintenance window, freeze, or another change. Pick another window.",
		"clashes":  clashes,
		"warnings": changeClashWarnings(clashes),
	})
}
