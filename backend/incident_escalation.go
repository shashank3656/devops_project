package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Escalation: an unacknowledged SEV1/SEV2 incident pages primary on-call right away, the
// secondary (roster backup) after N minutes, then the primary's manager after 2N minutes.
// Every page is stored in incident_page_events, which also powers the on-call load API
// (pages and estimated after-hours hours per person). Time zones come from each roster
// (oncall_team_settings / schedule), defaulting to UTC.

const (
	escalationDefaultMinutes = 15
	afterHoursStart          = 9  // before this hour is after-hours
	afterHoursEnd            = 18 // from this hour on is after-hours
)

func escalationAfterMinutes() int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("INCIDENT_ESCALATION_MINUTES"))); err == nil && v > 0 {
		return v
	}
	return escalationDefaultMinutes
}

func startIncidentEscalationWorker() {
	go func() {
		time.Sleep(45 * time.Second)
		runIncidentEscalationCycle(time.Now().UTC())
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			runIncidentEscalationCycle(time.Now().UTC())
		}
	}()
}

// escalationLevelsDue returns which levels have come due for an incident open for `age`.
func escalationLevelsDue(age time.Duration, afterMinutes int) []string {
	step := time.Duration(afterMinutes) * time.Minute
	levels := []string{"primary"}
	if age >= step {
		levels = append(levels, "secondary")
	}
	if age >= 2*step {
		levels = append(levels, "manager")
	}
	return levels
}

func runIncidentEscalationCycle(now time.Time) {
	if DB == nil {
		return
	}
	items, err := listRequestIncidents("")
	if err != nil {
		log.Printf("[Escalation] list failed: %v", err)
		return
	}
	after := escalationAfterMinutes()
	for i := range items {
		item := items[i]
		if !shouldPageIncidentOwners(item) || normalizeIncidentStatus(item.Status) != "open" {
			continue // acknowledged (or resolved) incidents stop escalating
		}
		if item.SilencedUntil != nil && now.Before(*item.SilencedUntil) {
			continue
		}
		age := now.Sub(item.CreatedAt)
		if age > 24*time.Hour {
			continue
		}
		for _, level := range escalationLevelsDue(age, after) {
			if incidentLevelPaged(item.ID, level) {
				continue
			}
			escalateIncidentLevel(&item, level, now, after)
		}
	}
}

func incidentLevelPaged(incidentID int, level string) bool {
	var n int
	_ = queryRowContext(`SELECT COUNT(*) FROM incident_page_events WHERE incident_id = $1 AND level = $2`, incidentID, level).Scan(&n)
	return n > 0
}

func escalateIncidentLevel(item *requestIncident, level string, now time.Time, afterMinutes int) {
	number := firstNonEmpty(item.IncidentNumber, formatIncidentNumber(item.ID))
	primary := oncallUsersToPage(item)
	var ids []int
	reason := ""
	switch level {
	case "primary":
		ids = primary
		reason = "New unacknowledged " + strings.ToUpper(item.Severity) + " incident."
	case "secondary":
		ids = oncallBackupUsersToPage(item)
		reason = fmt.Sprintf("Primary did not acknowledge within %d minutes.", afterMinutes)
	case "manager":
		ids = managersOf(primary)
		reason = fmt.Sprintf("Still unacknowledged after %d minutes.", 2*afterMinutes)
	}
	// Skip anyone already paged for this incident at an earlier level.
	paged := incidentPagedUsers(item.ID)
	projectID := 0
	if item.ProjectID != nil {
		projectID = *item.ProjectID
	}
	sent := 0
	for _, id := range ids {
		if id <= 0 || paged[id] {
			continue
		}
		notifyOncallUser(id, projectID, "incident_escalation", "Incident "+number+" needs acknowledgement",
			fmt.Sprintf("%s (%s, %s): %s Acknowledge it in the incident view.", number, item.Severity, level, firstNonEmpty(item.Summary, reason)))
		recordIncidentPage(item.ID, id, level, reason, now)
		sent++
	}
	if sent == 0 {
		// Placeholder row so an empty level is not recomputed every cycle.
		recordIncidentPage(item.ID, 0, level, "no one to page at this level", now)
	}
}

func incidentPagedUsers(incidentID int) map[int]bool {
	out := map[int]bool{}
	rows, cancel, err := queryRowsWithTimeout(`SELECT DISTINCT user_id FROM incident_page_events WHERE incident_id = $1 AND user_id > 0`, incidentID)
	if err != nil {
		return out
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

func managersOf(userIDs []int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, id := range userIDs {
		if user, err := GetUserByID(id); err == nil && user != nil && user.ManagerID != nil && *user.ManagerID > 0 && !seen[*user.ManagerID] {
			seen[*user.ManagerID] = true
			out = append(out, *user.ManagerID)
		}
	}
	if len(out) == 0 {
		// No manager recorded: fall back to DevOps managers.
		for _, id := range maintenanceDevopsManagerIDs() {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

// oncallBackupUsersToPage returns today's roster backup for each on-call team of the incident.
func oncallBackupUsersToPage(item *requestIncident) []int {
	projectID := 0
	if item.ProjectID != nil {
		projectID = *item.ProjectID
	}
	teams := []oncallProjectTeam{}
	if projectID > 0 {
		if listed, listErr := listProjectOncallTeams(projectID); listErr == nil {
			teams = listed
		}
	}
	if len(teams) == 0 && item.TeamID != nil && *item.TeamID > 0 {
		teams = []oncallProjectTeam{{ID: *item.TeamID, Name: item.TeamName}}
	}
	seen := map[int]bool{}
	out := []int{}
	add := func(id int) {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, team := range teams {
		timezone := resolveOncallTimezone(projectID, team.ID, "")
		loc, err := time.LoadLocation(timezone)
		if err != nil {
			loc = time.UTC
		}
		now := time.Now().In(loc)
		if projectID > 0 {
			if days, _, today, dayErr := buildOncallDays(projectID, team.ID, now.Format("2006-01"), timezone); dayErr == nil {
				found := false
				for _, day := range days {
					if day.Date == today {
						add(day.BackupUserID)
						found = true
					}
				}
				if found {
					continue
				}
			}
		}
		if roster, rosterErr := listOncallRoster(team.ID); rosterErr == nil {
			add(oncallRosterBackup(roster, oncallRotationDayIndex(now)))
		}
	}
	return out
}

func isAfterHours(at time.Time, loc *time.Location) bool {
	local := at.In(loc)
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return true
	}
	return local.Hour() < afterHoursStart || local.Hour() >= afterHoursEnd
}

func recordIncidentPage(incidentID, userID int, level, reason string, at time.Time) {
	if DB == nil || incidentID <= 0 {
		return
	}
	timezone := "UTC"
	if userID > 0 {
		var teamID int
		_ = DB.QueryRow(`SELECT team_id FROM oncall_roster WHERE user_id = $1 ORDER BY position, team_id LIMIT 1`, userID).Scan(&teamID)
		timezone = resolveOncallTimezone(0, teamID, "")
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		loc = time.UTC
	}
	_, _ = execContext(`
		INSERT INTO incident_page_events (incident_id, user_id, level, reason, after_hours, paged_at)
		VALUES ($1,$2,$3,$4,$5,$6)
	`, incidentID, userID, level, reason, isAfterHours(at, loc), at.UTC())
}

// afterHoursDuration estimates how much of [start,end] fell outside business hours (5-minute steps, capped at 12h).
func afterHoursDuration(start, end time.Time, loc *time.Location) time.Duration {
	if !end.After(start) {
		return 0
	}
	if end.Sub(start) > 12*time.Hour {
		end = start.Add(12 * time.Hour)
	}
	const step = 5 * time.Minute
	var total time.Duration
	for t := start; t.Before(end); t = t.Add(step) {
		if isAfterHours(t, loc) {
			total += step
		}
	}
	return total
}

type oncallPageLoad struct {
	UserID          int     `json:"user_id"`
	Name            string  `json:"name"`
	Pages           int     `json:"pages"`
	AfterHoursPages int     `json:"after_hours_pages"`
	AfterHoursHours float64 `json:"after_hours_hours"`
	Escalations     int     `json:"escalations"` // pages received as secondary/manager
}

// buildOncallPageLoad aggregates page counters per person for the last `days` days. After-hours
// hours are estimated from each after-hours page until the incident left the open state (or now).
func buildOncallPageLoad(days int, now time.Time) []oncallPageLoad {
	if DB == nil {
		return []oncallPageLoad{}
	}
	if days <= 0 || days > 365 {
		days = 30
	}
	loc := time.UTC
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT p.user_id, COALESCE(u.username,''), p.level, p.after_hours, p.paged_at, i.status, i.updated_at
		FROM incident_page_events p
		LEFT JOIN users u ON u.id = p.user_id
		LEFT JOIN request_incidents i ON i.id = p.incident_id
		WHERE p.user_id > 0 AND p.paged_at >= $1
	`, now.UTC().AddDate(0, 0, -days))
	if err != nil {
		return []oncallPageLoad{}
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	byUser := map[int]*oncallPageLoad{}
	for rows.Next() {
		var uid int
		var name, level string
		var after bool
		var pagedAt time.Time
		var status *string
		var updated *time.Time
		if rows.Scan(&uid, &name, &level, &after, &pagedAt, &status, &updated) != nil {
			continue
		}
		row := byUser[uid]
		if row == nil {
			row = &oncallPageLoad{UserID: uid, Name: name}
			byUser[uid] = row
		}
		row.Pages++
		if level != "primary" {
			row.Escalations++
		}
		if after {
			row.AfterHoursPages++
			end := now
			if status != nil && updated != nil && !incidentIsActive(*status) {
				end = updated.UTC()
			}
			row.AfterHoursHours += afterHoursDuration(pagedAt.UTC(), end, loc).Hours()
		}
	}
	out := make([]oncallPageLoad, 0, len(byUser))
	for _, row := range byUser {
		row.AfterHoursHours = float64(int(row.AfterHoursHours*10+0.5)) / 10
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AfterHoursHours != out[j].AfterHoursHours {
			return out[i].AfterHoursHours > out[j].AfterHoursHours
		}
		return out[i].Pages > out[j].Pages
	})
	return out
}

// oncallPageLoadHandler serves GET /api/oncall/page-load?days=30.
func oncallPageLoadHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	if _, ok := requireDevopsUser(w, r); !ok {
		return
	}
	days, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("days")))
	if days <= 0 {
		days = 30
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"days":               days,
		"people":             buildOncallPageLoad(days, time.Now().UTC()),
		"escalation_minutes": escalationAfterMinutes(),
		"note":               "After-hours is outside 09:00-18:00 or on weekends in each person's roster time zone (UTC when unset). Hours run from the page until the incident leaves the open state, capped at 12 hours per page.",
		"status":             "ok",
	})
}
