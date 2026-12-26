package main

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunbookStepsAreRead(t *testing.T) {
	got := runbookSteps("# Restart\nRead this first.\n1. Check the disk\n2) Restart it\n- [ ] Tell the team\n* Look again\n10 people know this")
	if strings.Join(got, "|") != "Check the disk|Restart it|Tell the team|Look again" {
		t.Error(got)
	}
	if got := runbookSteps("Call Ana."); len(got) != 1 || len(runbookSteps("  ")) != 0 {
		t.Error(got)
	}
}

func TestReadyWorkflowsAreAllowedAndRiskIsKnown(t *testing.T) {
	alone := 0
	for _, f := range readyFlows {
		if err := checkFlow(&f); err != nil {
			t.Errorf("%s: %v", f.Name, err)
		}
		if f.lowRisk() {
			alone++
		}
	}
	if len(readyFlows) != 5 || alone != 2 {
		t.Errorf("%d ready, %d with low risk only", len(readyFlows), alone)
	}
	for _, a := range flowActions() {
		if a.Undo == "" || a.Risk != "low" && a.takeBack == nil {
			t.Errorf("%s has no way back", a.ID)
		}
	}
	for _, bad := range []flow{{Name: "x", Kind: eventSpending, Actions: []string{"way_back"}}, {Name: "x", Kind: "other", Actions: []string{"tell_team"}}, {Name: "x", Kind: eventSpending}, {Name: "x", Kind: eventSpending, Actions: []string{"tell_team", "tell_team"}}} {
		if checkFlow(&bad) == nil {
			t.Errorf("accepted: %+v", bad)
		}
	}
}

func TestLikelyCausesNeverSoundCertain(t *testing.T) {
	changes := []incidentRecentChange{
		{ID: 1, ChangeNumber: "CHG1", MinutesBefore: 10, RelativeBefore: "10 minutes before", LikelyCause: true}, {ID: 2, MinutesBefore: 700},
		{ID: 3, MinutesBefore: 5, RuledOut: true}, {ID: 4, MinutesBefore: 60}, {ID: 5, MinutesBefore: 20},
	}
	got := bestCauses(changeCauses(changes))
	if len(got) != 3 || got[0].Link != "/changes/1" || got[0].Fit != "strong" || got[1].Link != "/changes/5" || got[2].Link != "/changes/4" {
		t.Errorf("%+v", got)
	}
	for text, ok := range map[string]bool{"The release may be related.": true, "This was caused by the release.": false, "The root cause is the disk.": false} {
		if (checkCauseWords(&causeWords{Summary: text, First: "Look at the log."}) == nil) != ok {
			t.Error(text)
		}
	}
}

func TestServiceRisksAreHonest(t *testing.T) {
	none := 0
	got := strings.Join(serviceRisks(mappedService{Team: "Shop", Runbook: true, Goal: true, Resources: []mappedResource{
		{Name: "db", Kind: "database", backupDays: &none}, {Name: "web", Kind: "server"}, {Name: "try", Kind: "server", Environment: "staging"}}}), " ")
	if !strings.Contains(got, "db has no automatic backup") || !strings.Contains(got, "one server") || strings.Contains(got, "owner") {
		t.Error(got)
	}
	if got := serviceRisks(mappedService{Team: "Shop", Runbook: true, Goal: true}); len(got) != 0 {
		t.Error(got)
	}
}

func TestLocalAddressIsReportedOnALiveSite(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("NEXT_PUBLIC_API_URL", "")
	t.Setenv("RAILWAY_PUBLIC_DOMAIN", "")
	t.Setenv("JIRA_OAUTH_REDIRECT_URL", "")
	useFakeDB(t)
	before := DevOpsFrontendURL
	t.Cleanup(func() { DevOpsFrontendURL = before })
	DevOpsFrontendURL = "http://localhost:3002"
	if got := liveAddressProblem(); !strings.Contains(got, "NEXT_PUBLIC_API_URL") || !strings.Contains(got, "DEVOPS_FRONTEND_URL") {
		t.Error(got)
	}
	t.Setenv("RAILWAY_PUBLIC_DOMAIN", "api.example.test")
	DevOpsFrontendURL = "https://portal.example.test"
	if got := liveAddressProblem(); got != "" {
		t.Error(got)
	}
	t.Setenv("APP_ENV", "")
	DevOpsFrontendURL = "http://localhost:3002"
	if got := liveAddressProblem(); got != "" {
		t.Error("a developer machine may use a local address")
	}
}

func TestWeeklyBrief(t *testing.T) {
	view := roleView{Numbers: []roleNumber{{Label: "Failed releases this week", Value: ptr(2), Before: ptr(1)}, {Label: "Bill"}, {Label: "Saved", Value: ptr(40), Money: true, Unit: "USD"}}}
	view.Next = nextRoleSteps(view.Numbers)
	if got := weeklyBrief(view); got != "Failed releases this week: 2 (the week before: 1). Saved: 40 USD. Find out why 2 releases failed." {
		t.Error(got)
	}
	if weeklyBrief(roleView{Numbers: []roleNumber{{Label: "Bill"}}}) != "" {
		t.Error("a brief without numbers was made")
	}
}

func TestWorkflowsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "flows")
	first, second := addPerson(t, "flow.one", "flow-one-pass-1", "devops"), addPerson(t, "flow.two", "flow-two-pass-1", "devops")
	outsider := addPerson(t, "flow.out", "flow-out-pass-1", "devops")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Flow shop', 'FLOWSHOP') RETURNING id`)
	// One team opens the DevOps pages, and the other one opens the project.
	staff := readOne[int](t, `INSERT INTO teams (name, slug, team_type) VALUES ('Flow team', 'flow-team', 'devops') RETURNING id`)
	team := readOne[int](t, `INSERT INTO teams (name, slug) VALUES ('Flow people', 'flow-people') RETURNING id`)
	mustExec(t, `INSERT INTO team_members (team_id, user_id) VALUES ($1,$3), ($1,$4), ($2,$3), ($2,$4)`, team, staff, first, second)
	mustExec(t, `INSERT INTO project_team_access (project_id, team_id) VALUES ($1,$2)`, project, team)
	mustExec(t, `INSERT INTO devops_profiles (user_id, is_manager) VALUES ($1,TRUE), ($2,TRUE), ($3,TRUE) ON CONFLICT (user_id) DO UPDATE SET is_manager = TRUE`, first, second, outsider)
	call := func(person int, method, path string, body any) (int, map[string]any) {
		t.Helper()
		token, err := signSessionToken(person)
		if err != nil {
			t.Fatal(err)
		}
		return postJSON(flowsHandler, method, "/api/devops/flows"+path, token, "192.0.2.9", body)
	}
	for _, f := range readyFlows {
		f.ProjectID, f.Mode = project, flowAsk
		if status, body := call(first, http.MethodPost, "", f); status != http.StatusOK {
			t.Fatalf("%s: %d %v", f.Name, status, body)
		}
	}
	alone := readyFlows[2]
	alone.ProjectID, alone.Mode = project, flowAuto
	if status, _ := call(first, http.MethodPost, "", alone); status != http.StatusConflict {
		t.Errorf("a new workflow may run alone: %d", status)
	}
	if boss := addPerson(t, "flow.boss", "flow-boss-pass-1", "admin"); !slices.Contains(openProjectIDs(boss), project) {
		t.Error("an administrator without a team can't open the workflows")
	}
	if status, _ := call(outsider, http.MethodPost, "", alone); status != http.StatusNotFound {
		t.Errorf("an outsider made a workflow: %d", status)
	}

	// One event of each kind. Three come from the tables, two are recorded by their readers.
	change := readOne[int](t, `INSERT INTO change_requests (change_number, project_id, service, environment, repo, sha, previous_sha, title, status) VALUES ('CHG1', $1, 'shop', 'prod', 'a/shop', 'bbbbbbb', 'aaaaaaa', 'New prices', 'failed') RETURNING id`, project)
	repo := readOne[int](t, `INSERT INTO vuln_repositories (provider, owner, name, project_id) VALUES ('github', 'a', 'shop', $1) RETURNING id`, project)
	advisory := readOne[int](t, `INSERT INTO vuln_advisories (canonical_id) VALUES ('CVE-2026-1') RETURNING id`)
	mustExec(t, `INSERT INTO vuln_findings (repo_id, project_id, advisory_id, canonical_id, ecosystem, package_name, priority) VALUES ($1,$2,$3,'CVE-2026-1','npm','left','high')`, repo, project, advisory)
	// A package problem has no details of the newer checks, and still belongs in the list.
	if items, err := listProblems(first, problemFilter{ProjectID: project}); err != nil || len(items) != 1 || items[0].Internet != "unknown" {
		t.Errorf("the package problem is missing: %+v %v", items, err)
	}
	mustExec(t, `INSERT INTO k8s_failure_records (project_id, environment, namespace, pod_uid, workload, exit_reason, occurred_at) VALUES ($1,'prod','shop','u1','shop','OOMKilled','now')`, project)
	now := time.Now().UTC()
	recordPlatformEvent(platformEvent{Key: "slo|1", Kind: eventReliability, ProjectID: project, Service: "shop", Environment: "prod", Title: "Goal at risk"})
	recordPlatformEvent(platformEvent{Key: "spend|1", Kind: eventSpending, ProjectID: project, Title: "Spending jumped"})
	runFlows(now)
	runFlows(now)
	if n := readOne[int](t, `SELECT COUNT(*) FROM flow_runs WHERE state = 'waiting'`); n != 5 {
		t.Fatalf("%d runs, want 5; events: %d", n, readOne[int](t, `SELECT COUNT(*) FROM platform_events`))
	}

	// Nothing runs without approval, and the refusal is recorded.
	pause := readOne[int](t, `SELECT r.id FROM flow_runs r JOIN platform_events e ON e.id = r.event_id WHERE e.kind = 'slo_at_risk'`)
	event := platformEvent{ID: 1, Kind: eventReliability, ProjectID: project, Title: "Goal at risk", Environment: "prod"}
	step := readOne[int](t, `SELECT id FROM flow_run_steps WHERE run_id = $1 AND action = 'pause_releases'`, pause)
	if _, _, err := runFlowStep(pause, step, "pause_releases", event, first); err != errNotApproved {
		t.Fatalf("a step ran without approval: %v", err)
	}
	if readOne[int](t, `SELECT COUNT(*) FROM deployment_freezes`) != 0 || readOne[int](t, `SELECT COUNT(*) FROM admin_audit_log WHERE action = 'workflow_step_refused'`) != 1 {
		t.Fatal("the refused step did something, or was not recorded")
	}
	if status, _ := call(outsider, http.MethodPost, "/runs/"+strconv.Itoa(pause)+"/approve", nil); status != http.StatusNotFound {
		t.Errorf("an outsider approved: %d", status)
	}

	// All five run after approval.
	status, page := call(first, http.MethodGet, "", nil)
	if status != http.StatusOK {
		t.Fatal(page)
	}
	for _, raw := range page["runs"].([]any) {
		run := raw.(map[string]any)
		path := "/runs/" + strconv.Itoa(int(run["id"].(float64)))
		if status, body := call(first, http.MethodPost, path+"/approve", nil); status != http.StatusOK {
			t.Fatalf("%v: %d %v", run["title"], status, body)
		}
		if status, _ := call(second, http.MethodPost, path+"/approve", nil); status != http.StatusConflict {
			t.Error("a run was approved twice")
		}
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM flow_runs WHERE state = 'done'`); n != 5 {
		t.Fatalf("%d of 5 finished: %s", n, readOne[string](t, `SELECT COALESCE(string_agg(action || ': ' || result, '; '), '') FROM flow_run_steps WHERE state <> 'done'`))
	}
	if result := readOne[string](t, `SELECT result FROM flow_run_steps WHERE action = 'way_back'`); !strings.Contains(result, "aaaaaaa") {
		t.Error(result)
	}

	// The pause can be taken back.
	freeze := func() int {
		return readOne[int](t, `SELECT COUNT(*) FROM deployment_freezes WHERE project_id = $1 AND ends_at > CURRENT_TIMESTAMP + INTERVAL '3 hours'`, project)
	}
	if freeze() != 1 {
		t.Fatal("releases are not paused")
	}
	if status, body := call(second, http.MethodPost, "/runs/"+strconv.Itoa(pause)+"/undo", map[string]any{"step_id": step}); status != http.StatusOK || freeze() != 0 {
		t.Errorf("undo: %d %v", status, body)
	}

	// Twenty clean runs allow a low-risk workflow to run alone. One failure ends that.
	id := readOne[int](t, `SELECT id FROM flows WHERE kind = 'spending_jump'`)
	mustExec(t, `INSERT INTO flow_runs (flow_id, project_id, title, state, decided_by) SELECT $1, $2, 'old', 'done', $3 FROM generate_series(1, 19)`, id, project, first)
	alone.ID = id
	if status, body := call(first, http.MethodPost, "", alone); status != http.StatusOK {
		t.Fatalf("20 clean runs: %d %v", status, body)
	}
	recordPlatformEvent(platformEvent{Key: "spend|2", Kind: eventSpending, ProjectID: project, Title: "Spending jumped again"})
	runFlows(now)
	if readOne[int](t, `SELECT COUNT(*) FROM flow_runs WHERE automatic AND state = 'done'`) != 1 {
		t.Error("the workflow did not run alone")
	}
	mustExec(t, `INSERT INTO flow_runs (flow_id, project_id, title, state, automatic) VALUES ($1, $2, 'bad', 'approved', TRUE)`, id, project)
	endFlowRun(readOne[int](t, `SELECT MAX(id) FROM flow_runs`), true)
	if mode := readOne[string](t, `SELECT mode FROM flows WHERE id = $1`, id); mode != flowAsk {
		t.Errorf("after a failure the mode is %s", mode)
	}

	// A runbook: another person approves, and the steps go in order.
	book := readOne[int](t, `INSERT INTO project_runbooks (project_id, service, title, content) VALUES ($1, 'shop', 'Restart', E'1. Look\n2. Restart') RETURNING id`, project)
	status, made := call(first, http.MethodPost, "/runbook", map[string]any{"runbook_id": book})
	if status != http.StatusCreated {
		t.Fatal(made)
	}
	path := "/runs/" + strconv.Itoa(int(made["id"].(float64)))
	steps := []int{readOne[int](t, `SELECT id FROM flow_run_steps WHERE run_id = $1 AND position = 1`, int(made["id"].(float64))), readOne[int](t, `SELECT id FROM flow_run_steps WHERE run_id = $1 AND position = 2`, int(made["id"].(float64)))}
	mark := func(step, want int) {
		t.Helper()
		if status, body := call(first, http.MethodPost, path+"/step", map[string]any{"step_id": step, "worked": true}); status != want {
			t.Errorf("%d %v, want %d", status, body, want)
		}
	}
	mark(steps[0], http.StatusConflict)
	if status, _ := call(first, http.MethodPost, path+"/approve", nil); status != http.StatusForbidden {
		t.Errorf("a person approved their own run: %d", status)
	}
	if status, body := call(second, http.MethodPost, path+"/approve", nil); status != http.StatusOK {
		t.Fatal(body)
	}
	mark(steps[1], http.StatusConflict)
	mark(steps[0], http.StatusOK)
	mark(steps[1], http.StatusOK)
	if state := readOne[string](t, `SELECT state FROM flow_runs WHERE runbook_id = $1`, book); state != "done" {
		t.Error(state)
	}

	// The causes, the map and the role pages read the same records.
	mustExec(t, `INSERT INTO service_map (project_id, service, repo, environment, team, depends_on) VALUES ($1, 'shop', 'a/shop', 'prod', 'shop.team@example.test', '{payments}'), ($1, 'payments', '', 'prod', '', '{}')`, project)
	mustExec(t, `UPDATE k8s_failure_records SET created_at = CURRENT_TIMESTAMP - INTERVAL '20 minutes'`)
	needed, err := createStandaloneIncident(nil, "high", "open", "", nil, "Payments are down", "", &first, project, "payments", "prod")
	if err != nil {
		t.Fatal(err)
	}
	broken, err := createStandaloneIncident(nil, "high", "open", "", nil, "Shop is down", "", &first, project, "shop", "prod")
	if err != nil {
		t.Fatal(err)
	}
	causes, missed := findCauses(*broken)
	links := ""
	for _, c := range causes {
		links += c.Link + " "
	}
	if len(missed) != 0 || !strings.Contains(links, "/incidents/"+strconv.Itoa(needed.ID)) || !strings.Contains(links, "/k8s-failures/") {
		t.Errorf("missed %v, causes %+v", missed, causes)
	}
	services, _, err := loadServiceMap([]int{project})
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]mappedService{}
	for _, s := range services {
		at[s.Service] = s
	}
	if s := at["shop"]; len(services) != 2 || s.Release == nil || s.Release.ID != change || s.Incidents < 1 || !s.Runbook || s.Needs[0] != "payments" || s.Team != "shop.team" || at["payments"].Release != nil {
		t.Errorf("%+v", services)
	}
	user, err := GetUserByID(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range buildRoleViews(first, sectionGrants{Security: true}) {
		for _, n := range view.Numbers {
			if n.Value == nil && !strings.HasPrefix(n.Link, "/cost") {
				t.Errorf("%s has no %s for %s", view.ID, n.Label, user.Username)
			}
		}
	}

	// The activity record only grows, but an account can still be deleted.
	if _, err := DB.Exec(`DELETE FROM admin_audit_log`); err == nil {
		t.Error("the activity record was deleted")
	}
	if _, err := DB.Exec(`UPDATE admin_audit_log SET details = 'x'`); err == nil {
		t.Error("the activity record was changed")
	}
	mustExec(t, `UPDATE admin_audit_log SET admin_user_id = NULL WHERE admin_user_id = $1`, first)
}
