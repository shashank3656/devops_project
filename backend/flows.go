package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// A workflow waits for one kind of event and then does a few actions. A person approves each run first. Only a
// workflow with low-risk actions can run by itself, after 20 clean approved runs, and one failure ends that.

const (
	flowOff  = "off"
	flowAsk  = "ask"
	flowAuto = "auto"

	flowCleanRuns     = 20
	flowLongestPause  = 4 * time.Hour
	eventRelease      = "release_failed"
	eventWeakness     = "weakness_found"
	eventSpending     = "spending_jump"
	eventInfra        = "infrastructure_unhealthy"
	eventReliability  = "slo_at_risk"
	actionManual      = "manual"
	runWaiting        = "waiting"
	runApproved       = "approved"
	runDone           = "done"
	runFailed         = "failed"
	runRefused        = "refused"
	flowEventsAtOnce  = 100
	flowLookBackHours = 48
)

type namedChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

var eventKinds = []namedChoice{
	{eventRelease, "A release fails"}, {eventWeakness, "A serious weakness is found"}, {eventSpending, "Spending jumps"}, {eventInfra, "Kubernetes reports a failure"}, {eventReliability, "A service level goal is at risk"},
}

type platformEvent struct {
	ID          int64     `json:"id"`
	Key         string    `json:"-"`
	Kind        string    `json:"kind"`
	ProjectID   int       `json:"project_id"`
	Service     string    `json:"service"`
	Environment string    `json:"environment"`
	Title       string    `json:"title"`
	Link        string    `json:"link"`
	RecordID    int       `json:"record_id"`
	At          time.Time `json:"at"`
}

type flowActionKind struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Risk     string   `json:"risk"`
	Undo     string   `json:"undo"`
	Kinds    []string `json:"kinds"` // empty means every kind of event
	preview  func(platformEvent) string
	run      func(platformEvent, int) (string, int, error) // the words for people, and what undo needs
	takeBack func(int, int) error
}

// flowActions is the whole catalog. Nothing outside of it can run.
func flowActions() []flowActionKind {
	return []flowActionKind{
		{ID: "tell_team", Label: "Tell the managers", Risk: "low", Undo: "A sent message can't be taken back.",
			preview: func(e platformEvent) string { return "Send the managers this message: " + e.Title }, run: tellTeam},
		{ID: "find_runbook", Label: "Find the runbook", Risk: "low", Undo: "Nothing is changed.",
			preview: func(e platformEvent) string {
				return "Look for a runbook of " + firstNonEmpty(e.Service, "this project")
			}, run: findRunbook},
		{ID: "way_back", Label: "Write down the way back", Risk: "low", Undo: "Nothing is changed.", Kinds: []string{eventRelease},
			preview: func(platformEvent) string { return "Show the last version that worked, and how to go back to it" }, run: writeWayBack},
		{ID: "open_incident", Label: "Open an incident", Risk: "medium", Undo: "The incident is closed with a note.",
			preview: func(e platformEvent) string { return "Open an incident: " + e.Title }, run: openFlowIncident, takeBack: closeFlowIncident},
		{ID: "pause_releases", Label: "Pause releases for 4 hours", Risk: "high", Undo: "The pause ends at once.",
			preview: func(e platformEvent) string {
				return "No release to " + firstNonEmpty(e.Environment, "prod") + " in this project for 4 hours"
			}, run: pauseReleases, takeBack: endPause},
		{ID: "make_ticket", Label: "Make a ticket", Risk: "medium", Undo: "A Linear ticket is archived. A Jira ticket must be closed in Jira.",
			preview: func(e platformEvent) string {
				return "Make a ticket in Jira or Linear, unless there is one: " + maskSecrets(e.Title)
			}, run: makeFlowTicket, takeBack: takeBackTicket},
	}
}

func flowAction(id string) (flowActionKind, bool) {
	for _, action := range flowActions() {
		if action.ID == id {
			return action, true
		}
	}
	return flowActionKind{}, false
}

type flow struct {
	ID          int      `json:"id"`
	ProjectID   int      `json:"project_id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Service     string   `json:"service"`
	Environment string   `json:"environment"`
	Actions     []string `json:"actions"`
	Mode        string   `json:"mode"`
	ModeNote    string   `json:"mode_note"`
	CleanRuns   int      `json:"clean_runs"`
	CanAuto     bool     `json:"can_run_alone"`
}

// readyFlows are the five workflows everyone needs. Each one is off until a manager turns it on.
var readyFlows = []flow{
	{Name: "When a release fails", Kind: eventRelease, Actions: []string{"way_back", "tell_team", "open_incident"}},
	{Name: "When a serious weakness is found", Kind: eventWeakness, Actions: []string{"tell_team", "find_runbook"}},
	{Name: "When spending jumps", Kind: eventSpending, Actions: []string{"tell_team"}},
	{Name: "When Kubernetes reports a failure", Kind: eventInfra, Actions: []string{"find_runbook", "tell_team", "open_incident"}},
	{Name: "When a service level goal is at risk", Kind: eventReliability, Actions: []string{"tell_team", "pause_releases"}},
}

func checkFlow(f *flow) error {
	f.Name, f.Service, f.Environment = cutText(strings.TrimSpace(f.Name), 120), strings.TrimSpace(f.Service), strings.ToLower(strings.TrimSpace(f.Environment))
	if f.Name == "" {
		return errors.New("Give the workflow a name.")
	}
	if !slices.ContainsFunc(eventKinds, func(k namedChoice) bool { return k.ID == f.Kind }) {
		return errors.New("Choose what starts the workflow.")
	}
	if len(f.Actions) == 0 || len(f.Actions) > 5 {
		return errors.New("Choose one to five actions.")
	}
	for i, id := range f.Actions {
		action, ok := flowAction(id)
		if !ok || slices.Contains(f.Actions[:i], id) {
			return errors.New("An action is unknown or chosen twice.")
		}
		if len(action.Kinds) > 0 && !slices.Contains(action.Kinds, f.Kind) {
			return errors.New("\"" + action.Label + "\" does not fit this kind of event.")
		}
	}
	return nil
}

func (f flow) lowRisk() bool {
	for _, id := range f.Actions {
		if action, ok := flowAction(id); !ok || action.Risk != "low" {
			return false
		}
	}
	return len(f.Actions) > 0
}

func (f flow) matches(e platformEvent) bool {
	return f.ProjectID == e.ProjectID && f.Kind == e.Kind && (f.Service == "" || strings.EqualFold(f.Service, e.Service)) && (f.Environment == "" || strings.EqualFold(f.Environment, e.Environment))
}

// ---- events ----

func recordPlatformEvent(e platformEvent) {
	if e.ProjectID <= 0 {
		return
	}
	saveOrLog("An event", `INSERT INTO platform_events (event_key, kind, project_id, service, environment, title, link, record_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (event_key) DO NOTHING`,
		e.Key, e.Kind, e.ProjectID, e.Service, strings.ToLower(e.Environment), cutText(e.Title, 300), e.Link, e.RecordID)
}

// collectPlatformEvents copies what happened in the last two days. The key keeps each event single.
func collectPlatformEvents(now time.Time) {
	for _, source := range []struct{ kind, query string }{
		{eventRelease, `INSERT INTO platform_events (event_key, kind, project_id, service, environment, title, link, record_id, at)
			SELECT 'release|' || id || '|' || sha, $1, project_id, service, LOWER(environment), 'Release failed: ' || LEFT(COALESCE(NULLIF(title, ''), change_number), 200), '/changes/' || id, id, updated_at
			FROM change_requests WHERE status = 'failed' AND project_id IS NOT NULL AND updated_at > CURRENT_TIMESTAMP - $2 * INTERVAL '1 hour' ON CONFLICT (event_key) DO NOTHING`},
		{eventWeakness, `INSERT INTO platform_events (event_key, kind, project_id, service, environment, title, link, record_id, at)
			SELECT 'weakness|' || f.id || '|' || f.episode, $1, f.project_id, COALESCE(s.service, ''), COALESCE(LOWER(s.environment), ''), 'Weakness found: ' || LEFT(f.package_name || ' ' || f.canonical_id, 200), '/security/vulnerabilities/findings/' || f.id, f.id, f.first_seen_at
			FROM vuln_findings f LEFT JOIN service_map s ON s.id = f.service_id JOIN projects p ON p.id = f.project_id
			WHERE f.lifecycle = 'open' AND f.priority IN ('urgent', 'high') AND f.first_seen_at > CURRENT_TIMESTAMP - $2 * INTERVAL '1 hour' ORDER BY f.id LIMIT 200 ON CONFLICT (event_key) DO NOTHING`},
		{eventInfra, `INSERT INTO platform_events (event_key, kind, project_id, service, environment, title, link, record_id, at)
			SELECT DISTINCT ON (k.project_id, k.cluster_uid, k.namespace, k.workload, k.created_at::date) 'k8s|' || k.project_id || '|' || k.cluster_uid || '|' || k.namespace || '|' || k.workload || '|' || k.created_at::date, $1, k.project_id, k.workload, LOWER(k.environment),
				'Kubernetes failure: ' || LEFT(COALESCE(NULLIF(k.workload, ''), k.pod_name) || ' ' || k.exit_reason, 200), '/k8s-failures/' || k.id, k.id, k.created_at
			FROM k8s_failure_records k JOIN projects p ON p.id = k.project_id WHERE k.created_at > CURRENT_TIMESTAMP - $2 * INTERVAL '1 hour' ORDER BY k.project_id, k.cluster_uid, k.namespace, k.workload, k.created_at::date, k.id ON CONFLICT (event_key) DO NOTHING`},
	} {
		saveOrLog("New events", source.query, source.kind, flowLookBackHours)
	}
	if now.Sub(goalsReadAt) < 10*time.Minute {
		return // Service level goals read many samples, so every ten minutes is enough.
	}
	goalsReadAt = now
	budgets, err := listServiceSLOBudgets(0, "")
	if err != nil {
		log.Printf("[Workflows] service level goals could not be read: %v", err)
		return
	}
	for _, b := range budgets {
		if b.ProjectID != nil && b.Samples >= 3 && b.BudgetRemaining < .25 {
			recordPlatformEvent(platformEvent{Key: fmt.Sprintf("slo|%d|%s", b.ID, now.Format(time.DateOnly)), Kind: eventReliability, ProjectID: *b.ProjectID, Service: b.Service, Environment: b.Environment,
				Title: fmt.Sprintf("Service level goal at risk: %s has %.0f%% of its error budget left", b.Service, b.BudgetRemaining*100), Link: "/slos", RecordID: b.ID})
		}
	}
}

var goalsReadAt time.Time // only the workflow worker uses it

func recordSpendingJumps(account cloudAccountRecord, bill billSummary) {
	for _, rise := range bill.Rises {
		recordPlatformEvent(platformEvent{Key: fmt.Sprintf("spending|%d|%s|%s", account.ID, rise.Service, rise.Day), Kind: eventSpending, ProjectID: account.ProjectID,
			Title: fmt.Sprintf("Spending jumped: %s cost %.2f %s on %s, usually about %.2f", rise.Service, rise.Amount, bill.Currency, rise.Day, rise.Usual), Link: "/cost/cut", RecordID: account.ID})
	}
}

// projectManagers are the managers who may see the project. Nobody else gets its messages.
func projectManagers(project int) []int {
	return slices.DeleteFunc(maintenanceDevopsManagerIDs(), func(id int) bool {
		return !callerSeesEveryProject(id) && !slices.Contains(visibleProjectIDsForUser(id), project)
	})
}

func startFlows() {
	go func() {
		for !apiStopping.Load() {
			time.Sleep(time.Minute)
			onOneInstance("workflows", func() { runFlows(time.Now().UTC()) })
		}
	}()
}

func runFlows(now time.Time) {
	// A step that was running when the server stopped counts as failed, so nothing is done twice.
	saveOrLog("Runs that were cut off", `WITH cut AS (UPDATE flow_run_steps s SET state = 'failed', result = 'The server stopped during this step. Check by hand whether it was done.' FROM flow_runs r
		WHERE r.id = s.run_id AND s.state = 'running' AND r.decided_at < CURRENT_TIMESTAMP - INTERVAL '15 minutes' RETURNING s.run_id, r.flow_id),
		ended AS (UPDATE flow_runs SET state = 'failed', finished_at = CURRENT_TIMESTAMP WHERE id IN (SELECT run_id FROM cut))
		UPDATE flows SET mode = CASE WHEN mode = 'auto' THEN 'ask' ELSE mode END, count_from = CURRENT_TIMESTAMP WHERE id IN (SELECT flow_id FROM cut)`)
	collectPlatformEvents(now)
	sendWeeklyBrief(now)
	events, err := listPlatformEvents(`matched_at IS NULL ORDER BY id LIMIT $1`, flowEventsAtOnce)
	if err != nil {
		log.Printf("[Workflows] events could not be read: %v", err)
		return
	}
	if len(events) == 0 {
		return
	}
	flows, err := listFlows(`f.mode <> 'off'`)
	if err != nil {
		log.Printf("[Workflows] workflows could not be read: %v", err)
		return
	}
	for _, e := range events {
		for _, f := range flows {
			if !f.matches(e) {
				continue
			}
			id, err := createFlowRun(f, e)
			if err != nil {
				log.Printf("[Workflows] a run was not created: %v", err)
				continue
			}
			if id > 0 && f.Mode == flowAuto && f.CanAuto {
				saveOrLog("The start of a run", `UPDATE flow_runs SET state = 'approved', automatic = TRUE, decided_at = CURRENT_TIMESTAMP WHERE id = $1 AND state = 'waiting'`, id)
				runFlowSteps(id, e, 0)
			}
		}
		saveOrLog("A handled event", `UPDATE platform_events SET matched_at = CURRENT_TIMESTAMP WHERE id = $1`, e.ID)
	}
}

func listPlatformEvents(where string, args ...any) ([]platformEvent, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT id, kind, project_id, service, environment, title, link, record_id, at FROM platform_events WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []platformEvent{}
	for rows.Next() {
		var e platformEvent
		if err := rows.Scan(&e.ID, &e.Kind, &e.ProjectID, &e.Service, &e.Environment, &e.Title, &e.Link, &e.RecordID, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func listFlows(where string, args ...any) ([]flow, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT f.id, f.project_id, f.name, f.kind, f.service, f.environment, f.actions_json, f.mode, f.mode_note,
			(SELECT COUNT(*) FROM flow_runs r WHERE r.flow_id = f.id AND r.state = 'done' AND r.decided_by IS NOT NULL AND r.created_at >= f.count_from)
		FROM flows f WHERE `+where+` ORDER BY f.name, f.id`, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []flow{}
	for rows.Next() {
		var f flow
		var actions string
		if err := rows.Scan(&f.ID, &f.ProjectID, &f.Name, &f.Kind, &f.Service, &f.Environment, &actions, &f.Mode, &f.ModeNote, &f.CleanRuns); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(actions), &f.Actions); err != nil {
			return nil, err
		}
		f.CanAuto = f.lowRisk() && f.CleanRuns >= flowCleanRuns
		out = append(out, f)
	}
	return out, rows.Err()
}

// createFlowRun gives 0 when this event already started this workflow.
func createFlowRun(f flow, e platformEvent) (int, error) {
	id := 0
	err := queryRowContext(`WITH made AS (INSERT INTO flow_runs (flow_id, event_id, project_id, title) VALUES ($1,$2,$3,$4) ON CONFLICT (flow_id, event_id) DO NOTHING RETURNING id) SELECT COALESCE((SELECT id FROM made), 0)`, f.ID, e.ID, e.ProjectID, f.Name+": "+e.Title).Scan(&id)
	if err != nil || id == 0 {
		return 0, err
	}
	for i, name := range f.Actions {
		action, ok := flowAction(name)
		if !ok {
			return 0, errors.New("unknown action " + name)
		}
		if _, err := execContext(`INSERT INTO flow_run_steps (run_id, position, action, preview) VALUES ($1,$2,$3,$4)`, id, i+1, name, cutText(action.preview(e), 500)); err != nil {
			return 0, err
		}
	}
	if f.Mode == flowAsk || !f.CanAuto {
		if err := dispatchOpsNotification(fmt.Sprintf("flow-run|%d", id), "workflow_approval", "A workflow waits for you", f.Name+": "+e.Title+". Open Workflows to look at each step and approve it.", nil, &e.ProjectID, projectManagers(e.ProjectID), nil); err != nil {
			log.Printf("[Workflows] the message for run %d: %v", id, err)
		}
	}
	return id, nil
}

var errNotApproved = errors.New("This run is not approved, so nothing was done.")

// runFlowSteps does the steps in order and stops at the first one that fails. Every step first takes itself in the
// database, and that works only while the run is approved.
func runFlowSteps(runID int, e platformEvent, person int) {
	failed := false
	for !failed {
		step, name := 0, ""
		err := queryRowContext(`SELECT id, action FROM flow_run_steps WHERE run_id = $1 AND state = 'waiting' ORDER BY position LIMIT 1`, runID).Scan(&step, &name)
		if err != nil {
			break
		}
		words, undo, err := runFlowStep(runID, step, name, e, person)
		state := "done"
		if err != nil {
			state, words, failed = "failed", err.Error(), true
		}
		saveOrLog("The result of a step", `UPDATE flow_run_steps SET state = $2, result = $3, undo_id = $4, done_at = CURRENT_TIMESTAMP, done_by = $5 WHERE id = $1`, step, state, cutText(words, 1000), undo, nullIfZero(person))
		if errors.Is(err, errNotApproved) {
			return
		}
	}
	endFlowRun(runID, failed)
}

func endFlowRun(runID int, failed bool) {
	state := runDone
	if failed {
		state = runFailed
	}
	saveOrLog("The end of a run", `UPDATE flow_runs SET state = $2, finished_at = CURRENT_TIMESTAMP WHERE id = $1 AND state = 'approved'`, runID, state)
	if failed {
		saveOrLog("The mode of a workflow", `UPDATE flows SET mode = 'ask', mode_note = 'The last run failed, so each run needs approval again.', count_from = CURRENT_TIMESTAMP WHERE id = (SELECT flow_id FROM flow_runs WHERE id = $1) AND mode = 'auto'`, runID)
		saveOrLog("The count of clean runs", `UPDATE flows SET count_from = CURRENT_TIMESTAMP WHERE id = (SELECT flow_id FROM flow_runs WHERE id = $1)`, runID)
	}
}

func runFlowStep(runID, step int, name string, e platformEvent, person int) (string, int, error) {
	result, err := execContext(`UPDATE flow_run_steps s SET state = 'running' FROM flow_runs r WHERE s.id = $1 AND s.run_id = $2 AND s.state = 'waiting' AND r.id = s.run_id AND r.state = 'approved' AND (r.automatic OR r.decided_by IS NOT NULL)`, step, runID)
	if err != nil {
		return "", 0, errors.New("The step could not be started.")
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		AppendAuditLog(auditActor(person), "workflow_step_refused", "workflow_run", fmt.Sprint(runID), name+": the run is not approved")
		return "", 0, errNotApproved
	}
	action, ok := flowAction(name)
	if !ok {
		return "", 0, errors.New("This action is not in the catalog.")
	}
	words, undo, err := action.run(e, person)
	outcome := "done"
	if err != nil {
		outcome = "failed"
	}
	AppendAuditLog(auditActor(person), "workflow_step_"+outcome, "workflow_run", fmt.Sprint(runID), name+": "+e.Title)
	return words, undo, err
}

// ---- actions ----

func tellTeam(e platformEvent, _ int) (string, int, error) {
	people := projectManagers(e.ProjectID)
	if len(people) == 0 {
		return "", 0, errors.New("There is no manager to tell.")
	}
	if err := dispatchOpsNotification(fmt.Sprintf("flow-event|%d", e.ID), "workflow_message", "OpsTrellis workflow", e.Title, nil, &e.ProjectID, people, map[string]any{"link": e.Link}); err != nil {
		return "", 0, errors.New("The message could not be sent.")
	}
	return "Told " + countOf(len(people), "manager", "managers") + ".", 0, nil
}

func findRunbook(e platformEvent, _ int) (string, int, error) {
	found := matchRunbooksForService(&e.ProjectID, e.Service)
	if len(found) == 0 {
		return "There is no runbook for this service. Write one, so the next time is faster.", 0, nil
	}
	return "Runbook: " + found[0].Title, 0, nil
}

func writeWayBack(e platformEvent, _ int) (string, int, error) {
	change, err := getChangeRequestByID(e.RecordID)
	if err != nil || change == nil {
		return "", 0, errors.New("The release was not found.")
	}
	if change.PreviousSHA == "" {
		return "The version before this release is unknown. Look at your delivery tool.", 0, nil
	}
	text := "The version before was " + shortCommitSHA(change.PreviousSHA) + "."
	if change.BackoutPlan != "" {
		text += " Plan from the change: " + change.BackoutPlan
	}
	return text, 0, nil
}

func openFlowIncident(e platformEvent, person int) (string, int, error) {
	open := 0
	if err := queryRowContext(`SELECT COALESCE(MAX(id), 0) FROM request_incidents WHERE project_id = $1 AND summary = $2 AND status NOT IN ('resolved','closed')`, e.ProjectID, e.Title).Scan(&open); err != nil {
		return "", 0, errors.New("Open incidents could not be read.")
	}
	if open > 0 {
		return "The same incident is already open.", 0, nil
	}
	item, err := createStandaloneIncident(nil, "high", "open", "", nil, e.Title, "Opened by a workflow. "+e.Link, auditActor(person), e.ProjectID, e.Service, e.Environment)
	if err != nil || item == nil {
		return "", 0, errors.New("The incident could not be opened.")
	}
	return "Opened " + firstNonEmpty(item.IncidentNumber, "an incident") + ".", item.ID, nil
}

func closeFlowIncident(id, person int) error {
	_, err := execContext(`UPDATE request_incidents SET status = 'resolved', status_note = 'A person took back the workflow that opened this.', updated_at = CURRENT_TIMESTAMP WHERE id = $1 AND status NOT IN ('resolved','closed')`, id)
	return err
}

func pauseReleases(e platformEvent, person int) (string, int, error) {
	id, now := 0, time.Now().UTC()
	err := queryRowContext(`INSERT INTO deployment_freezes (project_id, environment, reason, starts_at, ends_at, created_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		e.ProjectID, firstNonEmpty(e.Environment, "prod"), cutText("Workflow: "+e.Title, 400), now, now.Add(flowLongestPause), nullIfZero(person)).Scan(&id)
	if err != nil {
		return "", 0, errors.New("Releases could not be paused.")
	}
	return "Releases to " + firstNonEmpty(e.Environment, "prod") + " are paused until " + now.Add(flowLongestPause).Format("15:04") + " UTC.", id, nil
}

func endPause(id, _ int) error {
	_, err := execContext(`UPDATE deployment_freezes SET ends_at = CURRENT_TIMESTAMP WHERE id = $1 AND ends_at > CURRENT_TIMESTAMP`, id)
	return err
}

// ---- runbooks ----

// runbookSteps takes the numbered or bulleted lines of a runbook. A runbook without a list is one step.
func runbookSteps(content string) []string {
	out := []string{}
	for _, line := range strings.Split(content, "\n") {
		text := strings.TrimSpace(line)
		cut := strings.TrimLeft(text, "0123456789")
		switch {
		case cut != text && (strings.HasPrefix(cut, ". ") || strings.HasPrefix(cut, ") ")):
			text = cut[2:]
		case strings.HasPrefix(text, "- [ ] "):
			text = text[6:]
		case strings.HasPrefix(text, "- "), strings.HasPrefix(text, "* "):
			text = text[2:]
		default:
			continue
		}
		if text = strings.TrimSpace(text); text != "" && len(out) < 50 {
			out = append(out, cutText(text, 500))
		}
	}
	if len(out) == 0 && strings.TrimSpace(content) != "" {
		out = append(out, cutText(strings.TrimSpace(content), 500))
	}
	return out
}

func startRunbook(person int, book projectRunbook, incidentID int) (int, error) {
	steps := runbookSteps(book.Content)
	if len(steps) == 0 {
		return 0, errors.New("This runbook has no steps yet. Write them as a list.")
	}
	id := 0
	if err := queryRowContext(`INSERT INTO flow_runs (runbook_id, incident_id, project_id, title, asked_by) VALUES ($1,$2,$3,$4,$5) RETURNING id`, book.ID, nullIfZero(incidentID), book.ProjectID, "Runbook: "+cutText(book.Title, 200), person).Scan(&id); err != nil {
		return 0, err
	}
	for i, text := range steps {
		if _, err := execContext(`INSERT INTO flow_run_steps (run_id, position, action, preview) VALUES ($1,$2,'manual',$3)`, id, i+1, text); err != nil {
			return 0, err
		}
	}
	return id, nil
}
