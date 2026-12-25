package main

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The Overview draws the last day: when releases went out, and when incidents were open.
const (
	overviewDay      = 24 * time.Hour
	overviewDayLimit = 200
)

type dayIncident struct {
	ID          int        `json:"id"`
	Number      string     `json:"number"`
	Title       string     `json:"title"`
	Service     string     `json:"service"`
	Environment string     `json:"environment"`
	Severity    string     `json:"severity"`
	Open        bool       `json:"open"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at"` // nil while open, and when the end was not recorded
}

type dayRelease struct {
	ID          int       `json:"id"`
	Number      string    `json:"number"`
	Title       string    `json:"title"`
	Service     string    `json:"service"`
	Environment string    `json:"environment"`
	At          time.Time `json:"at"`
}

// readDayIncidents returns the incidents that were open at some time since then. A finished one with
// no recorded end counts only when it also started since then.
func readDayIncidents(scope overviewScope, since time.Time) ([]requestIncident, map[int]*time.Time, error) {
	where, args := scope.where("i.project_id", "COALESCE(NULLIF(i.environment,''), r.env)")
	args = append(args, since)
	mark := "$" + strconv.Itoa(len(args))
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT i.id, COALESCE(i.incident_number,''), i.summary, COALESCE(NULLIF(i.service,''), r.service, ''),
		       COALESCE(i.environment,''), COALESCE(r.env,''), i.severity, i.status, i.project_id, i.owner_user_id, i.created_at, m.sla_resolved_at
		FROM request_incidents i
		LEFT JOIN pr_requests r ON r.id = i.request_id
		LEFT JOIN incident_itsm m ON m.incident_id = i.id
		WHERE i.status <> 'draft' AND (i.created_at >= `+mark+` OR m.sla_resolved_at >= `+mark+` OR i.status NOT IN ('resolved', 'closed', 'cancelled'))
		  AND `+where+`
		ORDER BY i.created_at DESC LIMIT `+strconv.Itoa(overviewDayLimit), args...)
	if err != nil {
		return nil, nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	items, ended := []requestIncident{}, map[int]*time.Time{}
	for rows.Next() {
		var item requestIncident
		var end *time.Time
		if err := rows.Scan(&item.ID, &item.IncidentNumber, &item.Summary, &item.Service, &item.Environment, &item.RequestEnv, &item.Severity, &item.Status, &item.ProjectID, &item.OwnerUserID, &item.CreatedAt, &end); err != nil {
			return nil, nil, err
		}
		items, ended[item.ID] = append(items, item), end
	}
	return items, ended, rows.Err()
}

func readDayReleases(scope overviewScope, since time.Time) ([]changeRequestRecord, error) {
	where, args := scope.where("c.project_id", "c.environment")
	args = append(args, since)
	mark := "$" + strconv.Itoa(len(args))
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT c.id, COALESCE(c.change_number,''), COALESCE(c.title,''), COALESCE(c.service,''), COALESCE(c.environment,''), c.status, c.project_id, c.created_at, c.watch_started_at
		FROM change_requests c
		WHERE (c.watch_started_at >= `+mark+` OR (c.watch_started_at IS NULL AND c.created_at >= `+mark+` AND c.status IN ('implemented', 'monitoring', 'resolved', 'closed', 'failed')))
		  AND `+where+`
		ORDER BY COALESCE(c.watch_started_at, c.created_at) DESC LIMIT `+strconv.Itoa(overviewDayLimit), args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	items := []changeRequestRecord{}
	for rows.Next() {
		var item changeRequestRecord
		if err := rows.Scan(&item.ID, &item.ChangeNumber, &item.Title, &item.Service, &item.Environment, &item.Status, &item.ProjectID, &item.CreatedAt, &item.WatchStartedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// dayRecords keeps what the viewer may read, by the same rules as the incident and change lists.
func dayRecords(incidents []requestIncident, ended map[int]*time.Time, changes []changeRequestRecord, subject authzSubject) ([]dayIncident, []dayRelease) {
	bars, lines := []dayIncident{}, []dayRelease{}
	for _, item := range filterIncidentsInScope(incidents, subject) {
		bar := dayIncident{ID: item.ID, Number: incidentCitation(item).Number, Title: item.Summary, Service: strings.TrimSpace(item.Service),
			Environment: firstNonEmpty(item.Environment, item.RequestEnv), Severity: item.Severity, Open: incidentIsActive(item.Status), StartedAt: item.CreatedAt.UTC()}
		if !bar.Open {
			bar.EndedAt = ended[item.ID]
		}
		bars = append(bars, bar)
	}
	for _, item := range filterChangesInScope(changes, subject) {
		lines = append(lines, dayRelease{ID: item.ID, Number: changeCitation(item).Number, Title: item.Title, Service: strings.TrimSpace(item.Service), Environment: item.Environment, At: changeDeployedAt(item)})
	}
	return bars, lines
}

// overviewDayHandler serves GET /api/devops/workspace/day.
func overviewDayHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r, http.MethodGet)
		return
	}
	projectID, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("project_id")))
	if projectID > 0 && !ensureProjectVisible(w, r, userID, projectID) {
		return
	}
	now := time.Now().UTC()
	since := now.Add(-overviewDay)
	scope := overviewScope{ProjectID: projectID, Environment: r.URL.Query().Get("environment")}
	var (
		subject                  authzSubject
		incidents                []requestIncident
		ended                    map[int]*time.Time
		changes                  []changeRequestRecord
		incidentErr, releasesErr error
	)
	runParallel(3,
		func() { subject = authzSubjectForUser(userID) },
		func() { incidents, ended, incidentErr = readDayIncidents(scope, since) },
		func() { changes, releasesErr = readDayReleases(scope, since) },
	)
	if incidentErr != nil && releasesErr != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The last 24 hours could not be loaded.", incidentErr)
		return
	}
	failed := []string{}
	for name, err := range map[string]error{"incidents": incidentErr, "releases": releasesErr} {
		if err != nil {
			log.Printf("[overview] %s of the last day could not be read: %v", name, err)
			failed = append(failed, name)
		}
	}
	bars, lines := dayRecords(incidents, ended, changes, subject)
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "since": since, "now": now, "incidents": bars, "releases": lines,
		"unavailable": failed, "partial": len(incidents) == overviewDayLimit || len(changes) == overviewDayLimit})
}
