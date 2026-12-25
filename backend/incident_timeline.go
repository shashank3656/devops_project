package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// One merged incident timeline: alert signal, suspected CHG, IRM events, ack/resolve audit,
// on-call pages, ITSM journal notes, plus the linked request timeline. It feeds the incident
// detail API ("timeline") and pre-fills the /incidents/:id/review draft when fields are empty.

type incidentTimelineEntry struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"` // alert | change | irm | ack | resolve | page | note | audit | request
	Title  string    `json:"title"`
	Detail string    `json:"detail,omitempty"`
	Actor  string    `json:"actor,omitempty"`
}

func migrateIncidentTimelineSchema() {
	if DB == nil {
		return
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS incident_timeline_events (
			id SERIAL PRIMARY KEY,
			incident_id INTEGER NOT NULL,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			actor TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_incident_timeline_events_incident ON incident_timeline_events(incident_id, created_at)`,
		`CREATE TABLE IF NOT EXISTS incident_page_events (
			id SERIAL PRIMARY KEY,
			incident_id INTEGER NOT NULL,
			user_id INTEGER NOT NULL DEFAULT 0,
			level TEXT NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			after_hours BOOLEAN NOT NULL DEFAULT FALSE,
			paged_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_incident_page_events_incident ON incident_page_events(incident_id, level)`,
		`CREATE INDEX IF NOT EXISTS idx_incident_page_events_user ON incident_page_events(user_id, paged_at)`,
	}
	for _, stmt := range stmts {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("incident_timeline", err)
		}
	}
}

// recordIncidentTimelineEvent stores an event that has no other durable home (e.g. inbound IRM status).
func recordIncidentTimelineEvent(incidentID int, kind, title, detail, actor string) {
	if DB == nil || incidentID <= 0 {
		return
	}
	_, _ = execContext(`
		INSERT INTO incident_timeline_events (incident_id, kind, title, detail, actor) VALUES ($1,$2,$3,$4,$5)
	`, incidentID, kind, title, detail, actor)
}

func buildIncidentTimeline(incident requestIncident, request *PRRequest) []incidentTimelineEntry {
	out := []incidentTimelineEntry{}
	finishedAt := -1
	utc := func(t time.Time) time.Time { return t.UTC() }
	service := firstNonEmpty(incident.Service, incident.RequestService)

	// 1. Alert / opening signal.
	if strings.EqualFold(incident.Source, "alert") || strings.TrimSpace(incident.Fingerprint) != "" {
		detail := firstNonEmpty(incident.Summary, incident.Fingerprint)
		if src := firstNonEmpty(incident.AlertSource, incident.Source); src != "" {
			detail = src + ": " + detail
		}
		out = append(out, incidentTimelineEntry{At: utc(incident.CreatedAt), Kind: "alert", Title: "Alert fired", Detail: detail})
		if incident.OccurrenceCount > 1 && incident.LastSeenAt != nil {
			out = append(out, incidentTimelineEntry{At: utc(*incident.LastSeenAt), Kind: "alert",
				Title: "Alert repeated", Detail: fmt.Sprintf("Seen %d times in total.", incident.OccurrenceCount)})
		}
	} else {
		out = append(out, incidentTimelineEntry{At: utc(incident.CreatedAt), Kind: "alert", Title: "Incident opened", Detail: incident.Summary, Actor: incidentOpenedBy(incident)})
	}

	// 2. Suspected change.
	if incident.SuspectedChangeID != nil && *incident.SuspectedChangeID > 0 {
		if change, err := getChangeRequestByID(*incident.SuspectedChangeID); err == nil && change != nil {
			at := change.CreatedAt
			if change.WatchStartedAt != nil {
				at = *change.WatchStartedAt
			}
			out = append(out, incidentTimelineEntry{At: utc(at), Kind: "change", Title: "Suspected change " + firstNonEmpty(change.ChangeNumber, formatChangeNumber(change.ID)),
				Detail: fmt.Sprintf("%s %s (%s) @ %s", firstNonEmpty(change.Title, "change"), service, change.Environment, change.SHA), Actor: change.Author})
		}
	}
	if strings.TrimSpace(incident.ExternalID) != "" {
		out = append(out, incidentTimelineEntry{At: utc(incident.CreatedAt), Kind: "irm", Title: "Linked to " + firstNonEmpty(incident.ExternalProvider, "IRM"), Detail: incident.ExternalID})
	}

	if DB != nil && incident.ID > 0 {
		// 3. IRM events recorded from inbound sync.
		if rows, cancel, err := queryRowsWithTimeout(`
			SELECT kind, title, detail, actor, created_at FROM incident_timeline_events WHERE incident_id = $1 ORDER BY created_at`, incident.ID); err == nil {
			for rows.Next() {
				var e incidentTimelineEntry
				if rows.Scan(&e.Kind, &e.Title, &e.Detail, &e.Actor, &e.At) == nil {
					e.At = e.At.UTC()
					out = append(out, e)
				}
			}
			_ = rows.Close()
			cancel()
		}
		// 4. Ack / resolve / rollback style actions from the audit log.
		if rows, cancel, err := queryRowsWithTimeout(`
			SELECT a.action, COALESCE(a.details,''), a.created_at, COALESCE(u.username,'')
			FROM admin_audit_log a LEFT JOIN users u ON u.id = a.admin_user_id
			WHERE a.resource_type = 'request_incident' AND a.resource_id = $1 ORDER BY a.created_at`, strconv.Itoa(incident.ID)); err == nil {
			for rows.Next() {
				var action, details, actor string
				var at time.Time
				if rows.Scan(&action, &details, &at, &actor) != nil {
					continue
				}
				kind := "audit"
				switch {
				case strings.HasSuffix(action, "_acknowledge"):
					kind = "ack"
				case strings.HasSuffix(action, "_resolve"), strings.HasSuffix(action, "_resolved"):
					kind = "resolve"
				}
				title, detail := incidentAuditWording(action, details)
				if title == "" {
					continue
				}
				if action == "request_incident_state" {
					kind = "state"
				}
				if incidentActionFinishes(action) {
					finishedAt = len(out)
				}
				out = append(out, incidentTimelineEntry{At: at.UTC(), Kind: kind, Title: title, Detail: detail, Actor: actor})
			}
			_ = rows.Close()
			cancel()
		}
		// 5. On-call pages.
		if rows, cancel, err := queryRowsWithTimeout(`
			SELECT p.user_id, p.level, p.reason, p.paged_at, COALESCE(u.username,''), p.app_result, p.email_result FROM incident_page_events p
			LEFT JOIN users u ON u.id = p.user_id WHERE p.incident_id = $1 ORDER BY p.paged_at`, incident.ID); err == nil {
			for rows.Next() {
				var page incidentPage
				var who string
				if rows.Scan(&page.UserID, &page.Level, &page.Reason, &page.PagedAt, &who, &page.App, &page.Email) == nil {
					title := "Paged " + page.Level + " on-call"
					if page.UserID <= 0 {
						title = "Nobody to page as " + page.Level + " on-call"
						page.Reason = ""
					} else if !page.reached() {
						title = "Tried to page " + page.Level + " on-call"
					}
					detail := strings.TrimSpace(page.Reason + " " + pageResultWords(page))
					out = append(out, incidentTimelineEntry{At: page.PagedAt.UTC(), Kind: "page", Title: title, Detail: detail, Actor: who})
				}
			}
			_ = rows.Close()
			cancel()
		}
		// 6. Notes.
		if notes, err := listITSMJournal("incident", incident.ID); err == nil {
			for _, n := range notes {
				out = append(out, incidentTimelineEntry{At: n.CreatedAt.UTC(), Kind: "note", Title: incidentNoteTitle(n.Kind), Detail: n.Body, Actor: n.AuthorUsername})
			}
		}
	}
	if note := strings.TrimSpace(incident.StatusNote); note != "" {
		// The recovery note belongs to whoever finished the incident. Otherwise its author is not recorded.
		if finishedAt >= 0 && !incidentIsActive(incident.Status) {
			out[finishedAt].Detail = note
		} else {
			out = append(out, incidentTimelineEntry{At: utc(incident.UpdatedAt), Kind: "note", Title: "Status update", Detail: note})
		}
	}
	if request != nil {
		for _, e := range buildIncidentWorkspaceTimeline(incident, request, nil, nil) {
			if strings.HasPrefix(e.Key, "incident-created-") || strings.HasPrefix(e.Key, "incident-updated-") {
				continue
			}
			out = append(out, incidentTimelineEntry{At: e.Timestamp.UTC(), Kind: "request", Title: e.Title, Detail: e.Detail, Actor: e.Actor})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

func incidentTimelineSummary(entries []incidentTimelineEntry) (pages int, ackAfter, resolveAfter time.Duration, ackedBy string) {
	if len(entries) == 0 {
		return
	}
	start := entries[0].At
	for _, e := range entries {
		switch e.Kind {
		case "page":
			pages++
		case "ack":
			if ackAfter == 0 {
				ackAfter = e.At.Sub(start)
				ackedBy = e.Actor
			}
		case "resolve":
			if resolveAfter == 0 {
				resolveAfter = e.At.Sub(start)
			}
		}
	}
	return
}

func formatIncidentTimelineNotes(entries []incidentTimelineEntry) string {
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e.At.Format(time.RFC3339))
		b.WriteString(" · ")
		b.WriteString(e.Title)
		if d := strings.TrimSpace(e.Detail); d != "" {
			b.WriteString(": ")
			b.WriteString(d)
		}
		if e.Actor != "" {
			b.WriteString(" (" + e.Actor + ")")
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

var incidentAuditTitles = map[string]string{
	"request_incident_acknowledge": "Acknowledged",
	"request_incident_resolve":     "Resolved",
	"request_incident_close":       "Closed",
	"request_incident_cancel":      "Cancelled",
	"request_incident_page":        "Paged the owners",
	"request_incident_silence":     "Alert silenced",
	"request_incident_link_change": "Change linked as suspected cause",
	"request_incident_fields":      "Details changed",
	"request_incident_not_cause":   "Change marked as not the cause",
	"request_incident_state":       "State changed",
	"incident_review_generate":     "Review draft generated",
	"incident_improvement_create":  "Improvement action added",
	"incident_improvement_update":  "Improvement action updated",
}

// incidentAuditWording turns a stored action into words. An empty title leaves the entry out.
func incidentAuditWording(action, details string) (title, detail string) {
	switch action {
	case "request_incident_similar_dismiss", "request_incident_similar_restore", "request_incident_not_cause_undo":
		return "", ""
	case "request_incident_acknowledge", "request_incident_resolve", "request_incident_close", "request_incident_cancel", "request_incident_page", "incident_review_generate":
		// The stored detail only repeats the state or number.
		return incidentAuditTitles[action], ""
	}
	if title = incidentAuditTitles[action]; title != "" {
		return title, details
	}
	title = strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(action, "request_incident_"), "_", " "))
	if title == "" {
		return "", ""
	}
	return strings.ToUpper(title[:1]) + title[1:], details
}

func incidentActionFinishes(action string) bool {
	return action == "request_incident_resolve" || action == "request_incident_close" || action == "request_incident_cancel"
}

func incidentNoteTitle(kind string) string {
	if kind == "comment" {
		return "Customer comment"
	}
	return "Work note"
}

func incidentOpenedBy(incident requestIncident) string {
	if incident.CreatedBy == nil || *incident.CreatedBy <= 0 {
		return ""
	}
	return oncallUserNames([]int{*incident.CreatedBy})[*incident.CreatedBy]
}
