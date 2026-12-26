package main

import (
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type flowStepView struct {
	ID      int        `json:"id"`
	Action  string     `json:"action"`
	Label   string     `json:"label"`
	Risk    string     `json:"risk"`
	Undo    string     `json:"undo"`
	CanUndo bool       `json:"can_undo"`
	Preview string     `json:"preview"`
	State   string     `json:"state"`
	Result  string     `json:"result"`
	DoneAt  *time.Time `json:"done_at"`
	undoID  int
}

type flowRunView struct {
	ID         int            `json:"id"`
	FlowID     int            `json:"flow_id"`
	Title      string         `json:"title"`
	State      string         `json:"state"`
	Automatic  bool           `json:"automatic"`
	Runbook    bool           `json:"runbook"`
	IncidentID int            `json:"incident_id"`
	AskedBy    string         `json:"asked_by"`
	DecidedBy  string         `json:"decided_by"`
	CreatedAt  time.Time      `json:"created_at"`
	FinishedAt *time.Time     `json:"finished_at"`
	Link       string         `json:"link"`
	Steps      []flowStepView `json:"steps"`
	CanDecide  bool           `json:"can_decide"`
	projectID  int
	askedID    int
	eventID    int64
}

func listFlowRuns(projects []int, id int) ([]flowRunView, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT r.id, COALESCE(r.flow_id,0), r.title, r.state, r.automatic, r.runbook_id IS NOT NULL, COALESCE(r.incident_id,0), COALESCE(a.username,''), COALESCE(d.username,''), r.created_at, r.finished_at, COALESCE(e.link,''), r.project_id, COALESCE(r.asked_by,0), COALESCE(r.event_id,0)
		FROM flow_runs r LEFT JOIN users a ON a.id = r.asked_by LEFT JOIN users d ON d.id = r.decided_by LEFT JOIN platform_events e ON e.id = r.event_id
		WHERE r.project_id = ANY(string_to_array($1, ',')::int[]) AND ($2 = 0 OR r.id = $2) ORDER BY (r.state = 'waiting') DESC, r.id DESC LIMIT 50`, joinNumbers(projects), id)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out, ids := []flowRunView{}, []int{}
	for rows.Next() {
		r := flowRunView{Steps: []flowStepView{}}
		if err := rows.Scan(&r.ID, &r.FlowID, &r.Title, &r.State, &r.Automatic, &r.Runbook, &r.IncidentID, &r.AskedBy, &r.DecidedBy, &r.CreatedAt, &r.FinishedAt, &r.Link, &r.projectID, &r.askedID, &r.eventID); err != nil {
			return nil, err
		}
		out, ids = append(out, r), append(ids, r.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	steps, stop, err := queryRowsWithTimeout(`SELECT id, run_id, action, preview, state, result, undo_id, done_at FROM flow_run_steps WHERE run_id = ANY(string_to_array($1, ',')::int[]) ORDER BY run_id, position`, joinNumbers(ids))
	if err != nil {
		return nil, err
	}
	defer stop()
	defer func() { _ = steps.Close() }()
	for steps.Next() {
		var s flowStepView
		run := 0
		if err := steps.Scan(&s.ID, &run, &s.Action, &s.Preview, &s.State, &s.Result, &s.undoID, &s.DoneAt); err != nil {
			return nil, err
		}
		s.Label = "Step for a person"
		if action, ok := flowAction(s.Action); ok {
			s.Label, s.Risk, s.Undo = action.Label, action.Risk, action.Undo
			s.CanUndo = s.State == "done" && s.undoID > 0 && action.takeBack != nil
		}
		at := slices.Index(ids, run)
		out[at].Steps = append(out[at].Steps, s)
	}
	return out, steps.Err()
}

// openProjectIDs are the projects that a person may open. An administrator may open all, also without a team.
func openProjectIDs(userID int) []int {
	if !callerSeesEveryProject(userID) {
		return visibleProjectIDsForUser(userID)
	}
	rows, stop, err := queryRowsWithTimeout(`SELECT id FROM projects WHERE COALESCE(status, 'active') = 'active' ORDER BY id`)
	if err != nil {
		log.Printf("the projects could not be read: %v", err)
		return nil
	}
	defer stop()
	defer func() { _ = rows.Close() }()
	out := []int{}
	for rows.Next() {
		id := 0
		if err := rows.Scan(&id); err != nil {
			return nil
		}
		out = append(out, id)
	}
	return out
}

// flowsHandler: /api/devops/flows, /test, /runbook, /{id}, /runs/{id}/{step}.
func flowsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	projects := openProjectIDs(userID)
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/flows"), "/"), "/")
	if parts[0] == "" && r.Method == http.MethodGet {
		writeFlows(w, r, userID, projects)
		return
	}
	if parts[0] == "runbook" && r.Method == http.MethodPost {
		askForRunbook(w, r, userID, projects)
		return
	}
	if parts[0] == "runs" && len(parts) >= 2 {
		flowRunHandler(w, r, userID, projects, parts[1:])
		return
	}
	if !devopsUserIsManager(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only a manager can change workflows.", nil)
		return
	}
	if r.Method == http.MethodDelete {
		deleteFlow(w, r, userID, projects, parts[0])
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body flow
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	if !slices.Contains(projects, body.ProjectID) {
		writeAPIError(w, r, http.StatusNotFound, "This project was not found.", nil)
		return
	}
	if err := checkFlow(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if parts[0] == "test" {
		testFlow(w, r, body)
		return
	}
	saveFlow(w, r, userID, body)
}

func writeFlows(w http.ResponseWriter, r *http.Request, userID int, projects []int) {
	flows, err := listFlows(`f.project_id = ANY(string_to_array($1, ',')::int[])`, joinNumbers(projects))
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The workflows could not be loaded.", err)
		return
	}
	runs, err := listFlowRuns(projects, 0)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The runs could not be loaded.", err)
		return
	}
	names, err := listCheckProjects(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The projects could not be loaded.", err)
		return
	}
	manager := devopsUserIsManager(userID)
	for i := range runs {
		runs[i].CanDecide = manager && runs[i].askedID != userID
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "flows": flows, "runs": runs, "events": eventKinds, "actions": flowActions(), "ready": readyFlows, "projects": names, "manager": manager, "clean_runs_needed": flowCleanRuns})
}

func testFlow(w http.ResponseWriter, r *http.Request, f flow) {
	events, err := listPlatformEvents(`project_id = $1 AND kind = $2 ORDER BY id DESC LIMIT 200`, f.ProjectID, f.Kind)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Past events could not be loaded.", err)
		return
	}
	type match struct {
		Event platformEvent `json:"event"`
		Would []string      `json:"would"`
	}
	matches := []match{}
	for _, e := range events {
		if !f.matches(e) || len(matches) == 20 {
			continue
		}
		m := match{Event: e, Would: []string{}}
		for _, id := range f.Actions {
			if action, ok := flowAction(id); ok {
				m.Would = append(m.Would, action.preview(e))
			}
		}
		matches = append(matches, m)
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "looked_at": len(events), "matches": matches})
}

func saveFlow(w http.ResponseWriter, r *http.Request, userID int, f flow) {
	if !slices.Contains([]string{flowOff, flowAsk, flowAuto}, f.Mode) {
		writeAPIError(w, r, http.StatusBadRequest, "Choose off, ask first, or automatic.", nil)
		return
	}
	old := flow{}
	if f.ID > 0 {
		found, err := listFlows(`f.id = $1 AND f.project_id = $2`, f.ID, f.ProjectID)
		if err != nil || len(found) != 1 {
			writeAPIError(w, r, http.StatusNotFound, "This workflow was not found.", err)
			return
		}
		old = found[0]
	}
	same := old.ID > 0 && old.Kind == f.Kind && old.Service == f.Service && old.Environment == f.Environment && slices.Equal(old.Actions, f.Actions)
	if f.Mode == flowAuto && (!same || !old.CanAuto) {
		writeAPIError(w, r, http.StatusConflict, "A workflow can run alone only with low-risk actions, and after "+strconv.Itoa(flowCleanRuns)+" clean runs that people approved.", nil)
		return
	}
	actions, err := json.Marshal(f.Actions)
	if err == nil {
		if f.ID == 0 {
			err = queryRowContext(`INSERT INTO flows (project_id, name, kind, service, environment, actions_json, mode, updated_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, f.ProjectID, f.Name, f.Kind, f.Service, f.Environment, string(actions), f.Mode, userID).Scan(&f.ID)
		} else { // A changed workflow earns its clean runs again.
			_, err = execContext(`UPDATE flows SET name=$2, kind=$3, service=$4, environment=$5, actions_json=$6, mode=$7, mode_note='', updated_by=$8, updated_at=CURRENT_TIMESTAMP, count_from = CASE WHEN $9 THEN count_from ELSE CURRENT_TIMESTAMP END WHERE id=$1`, f.ID, f.Name, f.Kind, f.Service, f.Environment, string(actions), f.Mode, userID, same)
		}
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The workflow could not be saved.", err)
		return
	}
	AppendAuditLog(&userID, "workflow_saved", "workflow", strconv.Itoa(f.ID), f.Name+" mode="+f.Mode+" actions="+strings.Join(f.Actions, ","))
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "id": f.ID})
}

func deleteFlow(w http.ResponseWriter, r *http.Request, userID int, projects []int, raw string) {
	id, _ := strconv.Atoi(raw)
	result, err := execContext(`DELETE FROM flows WHERE id = $1 AND project_id = ANY(string_to_array($2, ',')::int[])`, id, joinNumbers(projects))
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The workflow could not be deleted.", err)
		return
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		writeAPIError(w, r, http.StatusNotFound, "This workflow was not found.", err)
		return
	}
	AppendAuditLog(&userID, "workflow_deleted", "workflow", raw, "")
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}

func askForRunbook(w http.ResponseWriter, r *http.Request, userID int, projects []int) {
	var body struct {
		RunbookID  int `json:"runbook_id"`
		IncidentID int `json:"incident_id"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	book := projectRunbook{ID: body.RunbookID}
	err := queryRowContext(`SELECT project_id, title, content FROM project_runbooks WHERE id = $1`, body.RunbookID).Scan(&book.ProjectID, &book.Title, &book.Content)
	if err != nil || !slices.Contains(projects, book.ProjectID) {
		writeAPIError(w, r, http.StatusNotFound, "This runbook was not found.", nil)
		return
	}
	if body.IncidentID > 0 {
		in := 0
		if queryRowContext(`SELECT COALESCE(project_id, 0) FROM request_incidents WHERE id = $1`, body.IncidentID).Scan(&in) != nil || in != book.ProjectID {
			writeAPIError(w, r, http.StatusBadRequest, "The incident and the runbook are in different projects.", nil)
			return
		}
	}
	id, err := startRunbook(userID, book, body.IncidentID)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	AppendAuditLog(&userID, "runbook_run_asked", "workflow_run", strconv.Itoa(id), book.Title)
	_ = writeJSONResponse(w, http.StatusCreated, map[string]any{"status": "ok", "id": id})
}

func flowRunHandler(w http.ResponseWriter, r *http.Request, userID int, projects []int, parts []string) {
	id, _ := strconv.Atoi(parts[0])
	runs, err := listFlowRuns(projects, id)
	if err != nil || id <= 0 || len(runs) != 1 {
		writeAPIError(w, r, http.StatusNotFound, "This run was not found.", err)
		return
	}
	run := runs[0]
	if r.Method != http.MethodPost || len(parts) != 2 {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		StepID int    `json:"step_id"`
		Worked bool   `json:"worked"`
		Note   string `json:"note"`
	}
	if r.ContentLength != 0 && json.NewDecoder(r.Body).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	at := slices.IndexFunc(run.Steps, func(s flowStepView) bool { return s.ID == body.StepID })
	switch parts[1] {
	case "approve", "refuse":
		if !devopsUserIsManager(userID) || run.askedID == userID {
			AppendAuditLog(&userID, "workflow_decision_refused", "workflow_run", parts[0], parts[1])
			writeAPIError(w, r, http.StatusForbidden, "A manager who did not ask for this run must decide.", nil)
			return
		}
		state := map[string]string{"approve": runApproved, "refuse": runRefused}[parts[1]]
		result, err := execContext(`UPDATE flow_runs SET state = $2, decided_by = $3, decided_at = CURRENT_TIMESTAMP, finished_at = CASE WHEN $2 = 'refused' THEN CURRENT_TIMESTAMP END WHERE id = $1 AND state = 'waiting'`, id, state, userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The answer could not be saved.", err)
			return
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			writeAPIError(w, r, http.StatusConflict, "Someone already decided on this run.", err)
			return
		}
		AppendAuditLog(&userID, "workflow_run_"+state, "workflow_run", parts[0], run.Title)
		if state == runApproved && !run.Runbook {
			events, err := listPlatformEvents(`id = $1`, run.eventID)
			if err != nil || len(events) != 1 {
				writeAPIError(w, r, http.StatusInternalServerError, "The event of this run could not be read.", err)
				return
			}
			runFlowSteps(id, events[0], userID)
		}
	case "step":
		if at < 0 || run.Steps[at].Action != actionManual {
			writeAPIError(w, r, http.StatusNotFound, "This step was not found.", nil)
			return
		}
		doneState := map[bool]string{true: "done", false: "failed"}[body.Worked]
		// Only the first waiting step of an approved run can be marked.
		result, err := execContext(`UPDATE flow_run_steps s SET state = $3, result = $4, done_by = $5, done_at = CURRENT_TIMESTAMP FROM flow_runs r
			WHERE s.id = $1 AND r.id = $2 AND s.run_id = r.id AND r.state = 'approved' AND s.id = (SELECT id FROM flow_run_steps WHERE run_id = $2 AND state = 'waiting' ORDER BY position LIMIT 1)`, body.StepID, id, doneState, cutText(strings.TrimSpace(body.Note), 1000), userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The step could not be saved.", err)
			return
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			AppendAuditLog(&userID, "workflow_step_refused", "workflow_run", parts[0], "the run is not approved, or an earlier step is open")
			writeAPIError(w, r, http.StatusConflict, "This step can't be done yet. The run needs approval, and the steps go in order.", err)
			return
		}
		AppendAuditLog(&userID, "runbook_step_"+doneState, "workflow_run", parts[0], cutText(run.Steps[at].Preview, 200))
		if !body.Worked || at == len(run.Steps)-1 {
			endFlowRun(id, !body.Worked)
		}
	case "undo":
		if !devopsUserIsManager(userID) {
			writeAPIError(w, r, http.StatusForbidden, "Only a manager can take a step back.", nil)
			return
		}
		if at < 0 || !run.Steps[at].CanUndo {
			writeAPIError(w, r, http.StatusConflict, "This step can't be taken back.", nil)
			return
		}
		action, _ := flowAction(run.Steps[at].Action)
		if err := action.takeBack(run.Steps[at].undoID, userID); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The step could not be taken back.", err)
			return
		}
		saveOrLog("A step that was taken back", `UPDATE flow_run_steps SET state = 'undone' WHERE id = $1`, body.StepID)
		AppendAuditLog(&userID, "workflow_step_undone", "workflow_run", parts[0], run.Steps[at].Action)
	default:
		writeAPIError(w, r, http.StatusNotFound, "This page was not found.", nil)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}
