package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// One problem often makes many alerts. Alerts of the same project and environment that start close together join one
// incident when they are about the same service, or about services that need each other. Only fixed rules decide.
// An alert that we can't place, because its service or environment is unknown, always gets its own incident.

const (
	alertGroupMinutes     = 10
	alertGroupLongest     = 60
	alertStartIsFirst     = "It was the first alert."
	incidentAlertsAtMost  = 500
	incidentAlertMovedOut = "A person moved this alert out of "
)

type incidentAlert struct {
	ID          int       `json:"id"`
	IncidentID  int       `json:"-"`
	Source      string    `json:"source"`
	Fingerprint string    `json:"-"`
	Service     string    `json:"service"`
	Environment string    `json:"environment"`
	Severity    string    `json:"severity"`
	Title       string    `json:"title"`
	Firing      bool      `json:"firing"`
	Why         string    `json:"why"`
	StartedAt   time.Time `json:"started_at"`
	LastAt      time.Time `json:"last_at"`
	Times       int       `json:"times"`
	incident    string    // the state of its incident
}

type alertStart struct {
	AlertID int    `json:"alert_id"`
	Why     string `json:"why"`
}

// serviceNeeds holds, for each service in small letters, the services that it needs.
type serviceNeeds map[string][]string

func (n serviceNeeds) needs(one, other string) bool {
	return slices.Contains(n[strings.ToLower(one)], strings.ToLower(other))
}

// alertsBelongTogether says why two alerts of one project and environment belong together. Empty means they don't.
func alertsBelongTogether(a, b incidentAlert, needs serviceNeeds, window time.Duration) string {
	if window <= 0 || a.Service == "" || b.Service == "" || a.Environment == "" || !strings.EqualFold(a.Environment, b.Environment) || a.StartedAt.Sub(b.StartedAt).Abs() > window {
		return ""
	}
	switch {
	case strings.EqualFold(a.Service, b.Service):
		return "Same service"
	case needs.needs(a.Service, b.Service):
		return a.Service + " needs " + b.Service
	case needs.needs(b.Service, a.Service):
		return b.Service + " needs " + a.Service
	}
	return ""
}

// likelyStart picks the alert to look at first. It is a guess with a reason, never a proven cause.
func likelyStart(alerts []incidentAlert, needs serviceNeeds) *alertStart {
	if len(alerts) < 2 {
		return nil
	}
	sorted := slices.Clone(alerts)
	slices.SortStableFunc(sorted, func(a, b incidentAlert) int { return cmp.Or(a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.ID, b.ID)) })
	best, users := -1, []string{}
	for i, a := range sorted {
		waits, users2 := false, []string{}
		for _, b := range sorted {
			if strings.EqualFold(a.Service, b.Service) {
				continue
			}
			waits = waits || needs.needs(a.Service, b.Service)
			if needs.needs(b.Service, a.Service) && !slices.Contains(users2, b.Service) {
				users2 = append(users2, b.Service)
			}
		}
		if !waits && len(users2) > len(users) {
			best, users = i, users2
		}
	}
	if best < 0 {
		return &alertStart{sorted[0].ID, alertStartIsFirst}
	}
	slices.Sort(users)
	why := strings.Join(firstItems(users, 3), ", ") + " " + plural(len(users), "needs", "need") + " " + sorted[best].Service + "."
	if best == 0 {
		why += " " + alertStartIsFirst
	}
	return &alertStart{sorted[best].ID, why}
}

func alertRank(severity string) int {
	return slices.Index([]string{"low", "medium", "high", "critical"}, normalizeAlertSeverity(severity))
}

func alertRecovered(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "resolved", "ok", "normal":
		return true
	}
	return false
}

// alertOf describes an event. An alert without a usable start time counts from now.
func alertOf(event parsedAlertEvent, now time.Time) incidentAlert {
	at := event.StartsAt
	if at.IsZero() || at.After(now) {
		at = now
	}
	return incidentAlert{Source: strings.ToLower(strings.TrimSpace(event.Source)), Fingerprint: strings.TrimSpace(event.Fingerprint), Service: strings.TrimSpace(event.Service),
		Environment: normalizeChangeEnvironment(event.Environment), Severity: event.Severity, Title: event.Title, Firing: !alertRecovered(event.Status), StartedAt: at.UTC()}
}

func readNeeds(project int) (serviceNeeds, error) {
	out := serviceNeeds{}
	err := eachRow(`SELECT LOWER(service), LOWER(n.name) FROM service_map, UNNEST(depends_on) AS n(name) WHERE project_id = $1`, []any{project}, func(scan func(...any) error) error {
		one, other := "", ""
		if err := scan(&one, &other); err != nil {
			return err
		}
		out[one] = append(out[one], other)
		return nil
	})
	return out, err
}

// alertWindow is the time in which alerts of a project may join. Zero means that a manager turned it off.
func alertWindow(project int) (time.Duration, error) {
	minutes := 0
	err := queryRowContext(`SELECT minutes FROM alert_group_settings WHERE project_id = $1`, project).Scan(&minutes)
	if errors.Is(err, sql.ErrNoRows) {
		return alertGroupMinutes * time.Minute, nil
	}
	return time.Duration(minutes) * time.Minute, err
}

func readIncidentAlerts(where string, args ...any) ([]incidentAlert, error) {
	out := []incidentAlert{}
	err := eachRow(fmt.Sprintf(`SELECT a.id, a.incident_id, a.source, a.fingerprint, a.service, a.environment, a.severity, a.title, a.firing, a.why, a.started_at, a.last_at, a.times, LOWER(TRIM(COALESCE(i.status, '')))
		FROM incident_alerts a JOIN request_incidents i ON i.id = a.incident_id WHERE %s ORDER BY a.started_at, a.id LIMIT %d`, where, incidentAlertsAtMost), args, func(scan func(...any) error) error {
		a := incidentAlert{}
		if err := scan(&a.ID, &a.IncidentID, &a.Source, &a.Fingerprint, &a.Service, &a.Environment, &a.Severity, &a.Title, &a.Firing, &a.Why, &a.StartedAt, &a.LastAt, &a.Times, &a.incident); err != nil {
			return err
		}
		out = append(out, a)
		return nil
	})
	return out, err
}

// findAlertIncident finds the open incident that this alert already belongs to.
func findAlertIncident(event parsedAlertEvent) (*requestIncident, error) {
	one := alertOf(event, time.Now())
	id := 0
	err := queryRowContext(`SELECT a.incident_id FROM incident_alerts a JOIN request_incidents i ON i.id = a.incident_id WHERE a.source = $1 AND a.fingerprint = $2 AND LOWER(TRIM(COALESCE(i.status, ''))) NOT IN ('resolved', 'closed', 'cancelled') ORDER BY a.id DESC LIMIT 1`, one.Source, one.Fingerprint).Scan(&id)
	if err == nil {
		return getRequestIncidentByID(id)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	item, err := findOpenAlertIncident(event.Source, event.Fingerprint)
	if err != nil || item == nil {
		return nil, err
	}
	moved := false
	if err := queryRowContext(`SELECT EXISTS (SELECT 1 FROM incident_alert_moves WHERE incident_id = $1 AND source = $2 AND fingerprint = $3)`, item.ID, one.Source, one.Fingerprint).Scan(&moved); err != nil || moved {
		return nil, err
	}
	return item, nil
}

// placeAlert finds the project and the missing facts of an alert.
func placeAlert(event parsedAlertEvent) (parsedAlertEvent, *int) {
	if event.BoundProject > 0 {
		value := event.BoundProject
		return event, &value
	}
	project := lookupProjectID(event.ProjectID, event.ProjectCode)
	if project == nil {
		if mapped := lookupServiceMap(event.Service, "", event.Environment); mapped != nil {
			project = mapped.ProjectID
			event.Service = firstNonEmpty(event.Service, mapped.Service)
			event.DashboardURL = firstNonEmpty(event.DashboardURL, mapped.DashboardURL)
		}
	}
	return event, project
}

// noteIncidentAlert keeps the state of one alert of an incident and says how many others still fire.
func noteIncidentAlert(incident int, event parsedAlertEvent, why string) (others int, err error) {
	a := alertOf(event, time.Now())
	if _, err = execContext(`
		INSERT INTO incident_alerts (incident_id, source, fingerprint, service, environment, severity, title, firing, why, started_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (incident_id, source, fingerprint) DO UPDATE SET firing = EXCLUDED.firing, last_at = NOW(), times = incident_alerts.times + 1,
			severity = CASE WHEN EXCLUDED.firing THEN EXCLUDED.severity ELSE incident_alerts.severity END`,
		incident, a.Source, a.Fingerprint, a.Service, a.Environment, a.Severity, a.Title, a.Firing, why, a.StartedAt); err != nil {
		return 0, err
	}
	err = queryRowContext(`SELECT COUNT(*) FROM incident_alerts WHERE incident_id = $1 AND firing AND NOT (source = $2 AND fingerprint = $3)`, incident, a.Source, a.Fingerprint).Scan(&others)
	return others, err
}

// alertHome is the incident that a new alert should join, and other young incidents that turn out to be the same one.
type alertHome struct {
	Incident int
	Why      string
	Same     []int
}

// chooseAlertHome joins the oldest incident. When the alert connects two incidents, nobody has started on the younger
// one, and nobody has pulled them apart, they become one. So the order in which alerts arrive does not matter.
func chooseAlertHome(one incidentAlert, open []incidentAlert, needs serviceNeeds, window time.Duration, movedOut func(incident int, a incidentAlert) bool) *alertHome {
	why, states := map[int]string{}, map[int]string{}
	for _, a := range open {
		if _, seen := why[a.IncidentID]; seen || movedOut(a.IncidentID, one) {
			continue
		}
		if reason := alertsBelongTogether(one, a, needs, window); reason != "" {
			why[a.IncidentID], states[a.IncidentID] = reason, a.incident
		}
	}
	ids := []int{}
	for id := range why {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	home := &alertHome{Incident: ids[0], Why: why[ids[0]]}
	for _, id := range ids[1:] {
		apart := states[id] != "open"
		for _, a := range open {
			apart = apart || a.IncidentID == id && movedOut(home.Incident, a) || a.IncidentID == home.Incident && movedOut(id, a)
		}
		if !apart {
			home.Same = append(home.Same, id)
		}
	}
	return home
}

func findAlertHome(event parsedAlertEvent, project *int, now time.Time) (*alertHome, error) {
	one := alertOf(event, now)
	if project == nil || one.Service == "" || strings.TrimSpace(event.Environment) == "" {
		return nil, nil
	}
	window, err := alertWindow(*project)
	if err != nil || window <= 0 {
		return nil, err
	}
	// An incident that is silenced or already recovered takes no new alert, because the alert would be hidden there.
	open, err := readIncidentAlerts(`i.project_id = $1 AND LOWER(a.environment) = LOWER($2) AND LOWER(TRIM(COALESCE(i.status, ''))) NOT IN ('resolved','closed','cancelled','monitoring')
		AND (i.silenced_until IS NULL OR i.silenced_until < CURRENT_TIMESTAMP) AND a.started_at BETWEEN $3 AND $4`, *project, one.Environment, one.StartedAt.Add(-window), one.StartedAt.Add(window))
	if err != nil || len(open) == 0 {
		return nil, err
	}
	needs, err := readNeeds(*project)
	if err != nil {
		return nil, err
	}
	moved := map[string]bool{}
	key := func(incident int, source, print string) string {
		return fmt.Sprintf("%d %s %s", incident, source, print)
	}
	err = eachRow(`SELECT m.incident_id, m.source, m.fingerprint FROM incident_alert_moves m JOIN request_incidents i ON i.id = m.incident_id WHERE i.project_id = $1`, []any{*project}, func(scan func(...any) error) error {
		id, source, print := 0, "", ""
		if err := scan(&id, &source, &print); err != nil {
			return err
		}
		moved[key(id, source, print)] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return chooseAlertHome(one, open, needs, window, func(incident int, a incidentAlert) bool { return moved[key(incident, a.Source, a.Fingerprint)] }), nil
}

// joinAlert adds a new alert to an open incident.
func joinAlert(event parsedAlertEvent, home *alertHome) (*requestIncident, error) {
	if _, err := noteIncidentAlert(home.Incident, event, home.Why); err != nil {
		return nil, err
	}
	for _, id := range home.Same {
		if err := joinIncidents(home.Incident, id); err != nil {
			return nil, err
		}
	}
	item, err := getRequestIncidentByID(home.Incident)
	if err != nil || item == nil {
		return nil, errors.Join(err, errors.New("the incident is gone"))
	}
	severity := item.Severity
	alerts, err := readIncidentAlerts(`a.incident_id = $1`, home.Incident)
	if err != nil {
		return nil, err
	}
	for _, a := range alerts {
		if alertRank(a.Severity) > alertRank(severity) {
			severity = a.Severity
		}
	}
	if _, err := execContext(`UPDATE request_incidents SET severity = $2, last_seen_at = CURRENT_TIMESTAMP, occurrence_count = occurrence_count + 1, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, home.Incident, severity); err != nil {
		return nil, err
	}
	if severity != item.Severity {
		_ = upsertIncidentITSM(item.ID, 0, 0, "", "", "", "", severityToITSMPriority(severity), item.CreatedAt, item.Status)
	}
	recordIncidentTimelineEvent(home.Incident, "alert", "Alert joined: "+cutText(event.Title, 200), home.Why+".", "")
	countHelperChoice(helperAlerts, "joined", strconv.Itoa(home.Incident), valueOf(item.ProjectID), 0)
	return getRequestIncidentByID(home.Incident)
}

// joinIncidents moves every alert of a young incident to an older one. The young one is closed with a note.
func joinIncidents(into, from int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	changed, err := tx.ExecContext(ctx, `UPDATE request_incidents SET status = 'closed', status_note = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1 AND LOWER(TRIM(status)) = 'open'`,
		from, "Its alerts belong to "+formatIncidentNumber(into)+" and moved there.")
	if err != nil {
		return err
	}
	if n, err := changed.RowsAffected(); err != nil || n == 0 {
		return err // Somebody started on it, so it stays.
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM incident_alerts y USING incident_alerts o WHERE y.incident_id = $1 AND o.incident_id = $2 AND y.source = o.source AND y.fingerprint = o.fingerprint`, from, into); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE incident_alerts SET incident_id = $2 WHERE incident_id = $1`, from, into); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := upsertIncidentITSM(from, 0, into, "", "", "", "", "", time.Now(), "closed"); err != nil {
		log.Printf("[Alert Webhook] incident %d does not name incident %d as its parent: %v", from, into, err)
	}
	applyIncidentSLATransition(from, "closed")
	recordIncidentTimelineEvent(into, "alert", "Incident joined: "+formatIncidentNumber(from), "A new alert showed that both are about the same services.", "")
	recordIncidentTimelineEvent(from, "state", "Joined to "+formatIncidentNumber(into), "Its alerts are shown there.", "")
	if closed, err := getRequestIncidentByID(from); err == nil && closed != nil {
		go pushIncidentToExternalIRM(*closed)
	}
	return nil
}

func valueOf(id *int) int {
	if id == nil {
		return 0
	}
	return *id
}

// callForJoinedAlert calls the people of a service at its first serious alert, also when somebody already works on
// the incident. More alerts of the same service don't call again.
func callForJoinedAlert(item requestIncident, event parsedAlertEvent) {
	if !isSEV12(event.Severity) {
		return
	}
	one, earlier := alertOf(event, time.Now()), 0
	if err := queryRowContext(`SELECT COUNT(*) FROM incident_alerts WHERE incident_id = $1 AND LOWER(service) = LOWER($2) AND LOWER(severity) IN ('critical','high','sev1','sev2') AND NOT (source = $3 AND fingerprint = $4)`, item.ID, one.Service, one.Source, one.Fingerprint).Scan(&earlier); err != nil {
		log.Printf("[Alert Webhook] earlier alerts of incident %d could not be counted, so people are called: %v", item.ID, err)
	}
	if earlier > 0 {
		return
	}
	item.Service = firstNonEmpty(event.Service, item.Service)
	pageIncidentOwners(item)
	pages, err := paging.Pages(item.ID)
	if err != nil {
		log.Printf("[Alert Webhook] calls of incident %d could not be read: %v", item.ID, err)
	}
	// Nobody was called yet and nobody took it: the regular calling starts within a minute.
	if len(pages) == 0 && normalizeIncidentStatus(item.Status) == "open" {
		return
	}
	now := time.Now().UTC()
	for _, person := range paging.People(&item, "primary") {
		if person <= 0 {
			continue
		}
		page := incidentPage{IncidentID: item.ID, UserID: person, Level: "primary", Reason: "A serious alert of " + item.Service + " joined this incident.", PagedAt: now}
		if _, err := sendIncidentPage(&item, page, now); err != nil {
			log.Printf("[Alert Webhook] incident %d: a person was not called: %v", item.ID, err)
		}
	}
}

// ---- what people see and change ----

func handleIncidentAlerts(w http.ResponseWriter, r *http.Request, userID int, item requestIncident, rest []string) {
	if len(rest) == 0 && r.Method == http.MethodGet {
		writeIncidentAlerts(w, r, userID, item, 0)
		return
	}
	if len(rest) != 2 || rest[1] != "move-out" {
		writeAPIError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r, http.MethodPost)
		return
	}
	id, _ := strconv.Atoi(rest[0])
	made, status, words, err := moveAlertOut(userID, item, id)
	if err != nil {
		writeAPIError(w, r, status, words, err)
		return
	}
	writeIncidentAlerts(w, r, userID, item, made)
}

func writeIncidentAlerts(w http.ResponseWriter, r *http.Request, userID int, item requestIncident, made int) {
	alerts, err := readIncidentAlerts(`a.incident_id = $1`, item.ID)
	project, needs := valueOf(item.ProjectID), serviceNeeds{}
	if err == nil && project > 0 && len(alerts) > 1 {
		needs, err = readNeeds(project)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The alerts of this incident could not be loaded.", err)
		return
	}
	firing := 0
	for _, a := range alerts {
		if a.Firing {
			firing++
		}
	}
	answer := map[string]any{"status": "ok", "alerts": alerts, "firing": firing, "start": likelyStart(alerts, needs), "may_move": incidentIsActive(item.Status), "project_id": project}
	if project > 0 {
		if window, err := alertWindow(project); err == nil {
			answer["minutes"], answer["may_set"] = int(window.Minutes()), devopsUserIsManager(userID)
		}
	}
	if made > 0 {
		answer["new_incident"] = map[string]any{"id": made, "number": formatIncidentNumber(made)}
	}
	_ = writeJSONResponse(w, http.StatusOK, answer)
}

// moveAlertOut gives one alert its own incident. The alert never joins the old one again.
func moveAlertOut(userID int, item requestIncident, alertID int) (int, int, string, error) {
	if !incidentIsActive(item.Status) {
		return 0, http.StatusConflict, "This incident is finished.", errors.New("finished")
	}
	made := 0
	err := withDatabaseLock(alertGroupLock(valueOf(item.ProjectID), item.Environment), func() error {
		alerts, err := readIncidentAlerts(`a.incident_id = $1`, item.ID)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(alerts, func(a incidentAlert) bool { return a.ID == alertID })
		if at < 0 || len(alerts) < 2 {
			return errAlertNotMovable
		}
		a := alerts[at]
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		tx, err := DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO request_incidents (project_id, severity, status, escalation_level, summary, notes, source, fingerprint, alert_source, service, environment, occurrence_count, last_seen_at)
			VALUES ($1,$2,'open','monitoring',$3,$4,'alert',$5,$6,$7,$8,$9,CURRENT_TIMESTAMP) RETURNING id`,
			item.ProjectID, a.Severity, a.Title, incidentAlertMovedOut+firstNonEmpty(item.IncidentNumber, formatIncidentNumber(item.ID))+".", a.Fingerprint, a.Source, a.Service, a.Environment, a.Times).Scan(&made); err != nil {
			return err
		}
		for _, step := range []struct {
			query string
			args  []any
		}{
			{`UPDATE request_incidents SET incident_number = $2 WHERE id = $1`, []any{made, formatIncidentNumber(made)}},
			{`UPDATE incident_alerts SET incident_id = $2, why = '' WHERE id = $1`, []any{a.ID, made}},
			{`INSERT INTO incident_alert_moves (incident_id, source, fingerprint, moved_by) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, []any{item.ID, a.Source, a.Fingerprint, userID}},
		} {
			if _, err := tx.ExecContext(ctx, step.query, step.args...); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		recordIncidentTimelineEvent(item.ID, "alert", "Alert moved out: "+cutText(a.Title, 200), "It is now "+formatIncidentNumber(made)+".", "")
		return nil
	})
	if errors.Is(err, errAlertNotMovable) {
		return 0, http.StatusConflict, "This alert can't be moved out. Refresh to see the latest state.", err
	}
	if err != nil {
		return 0, http.StatusInternalServerError, "The alert could not be moved. Try again.", err
	}
	if fresh, err := getRequestIncidentByID(made); err == nil && fresh != nil {
		_ = upsertIncidentITSM(made, 0, 0, "", "", "", "", severityToITSMPriority(fresh.Severity), fresh.CreatedAt, fresh.Status)
	}
	AppendAuditLog(&userID, "request_incident_alert_moved_out", "request_incident", strconv.Itoa(item.ID), formatIncidentNumber(made))
	countHelperChoice(helperAlerts, "moved_out", strconv.Itoa(item.ID), valueOf(item.ProjectID), userID)
	return made, http.StatusOK, "", nil
}

var errAlertNotMovable = errors.New("not movable")

func alertGroupLock(project int, environment string) string {
	return fmt.Sprintf("alert-group:%d:%s", project, strings.ToLower(normalizeChangeEnvironment(environment)))
}

// alertGroupHandler lets a manager change how long alerts of a project may join, or turn it off with 0.
func alertGroupHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPut {
		writeMethodNotAllowed(w, r, http.MethodPut)
		return
	}
	var body struct {
		ProjectID int  `json:"project_id"`
		Minutes   *int `json:"minutes"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || body.Minutes == nil || *body.Minutes < 0 || *body.Minutes > alertGroupLongest {
		writeAPIError(w, r, http.StatusBadRequest, fmt.Sprintf("Choose 0 to %d minutes.", alertGroupLongest), nil)
		return
	}
	if !slices.Contains(openProjectIDs(userID), body.ProjectID) {
		writeAPIError(w, r, http.StatusNotFound, "This project was not found.", nil)
		return
	}
	if _, err := execContext(`INSERT INTO alert_group_settings (project_id, minutes, updated_by) VALUES ($1,$2,$3) ON CONFLICT (project_id) DO UPDATE SET minutes = $2, updated_by = $3, updated_at = NOW()`, body.ProjectID, *body.Minutes, userID); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The setting could not be saved.", err)
		return
	}
	AppendAuditLog(&userID, "alert_group_setting", "project", strconv.Itoa(body.ProjectID), strconv.Itoa(*body.Minutes)+" minutes")
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "minutes": *body.Minutes})
}
