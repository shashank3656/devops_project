package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOneReleaseOrder(t *testing.T) {
	cases := []struct {
		project       []string
		current, next string
	}{
		{nil, "dev", "uat"}, {nil, "Development", "uat"}, {nil, "test", "uat"}, {nil, "uat", "stage"},
		{nil, "stage", "prod"}, {nil, "staging", "prod"}, {nil, "prod", ""}, {nil, "Production", ""}, {nil, "", ""},
		{[]string{"dev", "prod", "uat"}, "dev", "uat"}, {[]string{"dev", "prod", "uat"}, "uat", "prod"},
		{[]string{"dev", "production", "staging"}, "dev", "staging"}, {[]string{"dev", "production", "staging"}, "stage", "production"},
		{[]string{"dev", "prod"}, "dev", "prod"}, {[]string{"dev"}, "dev", ""},
		{[]string{"payments-eu", "uat", "prod"}, "payments-eu", "uat"}, {[]string{"dev", "payments-eu", "prod"}, "dev", "prod"},
	}
	before := loadProjectEnvironments
	defer func() { loadProjectEnvironments = before }()
	id := 7
	for _, item := range cases {
		loadProjectEnvironments = func(int) ([]string, error) { return item.project, nil }
		step, err := releaseStep(&id, item.current)
		if err != nil || step != item.next || nextReleaseEnvironment(&id, item.current) != item.next {
			t.Errorf("%v %q goes to %q, want %q (%v)", item.project, item.current, step, item.next, err)
		}
		list := []promotionCenterItem{{ProjectID: &id, Environment: item.current}}
		if setNextEnvironments(list); list[0].NextEnvironment != item.next {
			t.Errorf("the Releases page says %q, want %q", list[0].NextEnvironment, item.next)
		}
	}
	loadProjectEnvironments = func(int) ([]string, error) { return nil, errors.New("down") }
	if _, err := releaseStep(&id, "dev"); err == nil {
		t.Error("a failed read must stop a promotion")
	}
}

// approvalStub keeps requests in memory so the rules can be checked without a database.
type approvalStub struct {
	sync.Mutex
	status map[int]string
	moves  []requestMove
	opened atomic.Int32
	after  int
	fail   func(requestMove) error
}

func (s *approvalStub) install(t *testing.T) {
	beforeChecks, beforeMove := approvalChecks, moveRequest
	t.Cleanup(func() { approvalChecks, moveRequest = beforeChecks, beforeMove })
	useFakeDB(t)
	approvalChecks.Visible = func(int, *int) (bool, error) { return true, nil }
	approvalChecks.Freeze = func(*PRRequest) string { return "" }
	approvalChecks.Runbook = func(*PRRequest) prodRunbookGateResult { return prodRunbookGateResult{} }
	approvalChecks.HighRisk = func(*PRRequest) highRiskMergeGateResult { return highRiskMergeGateResult{} }
	approvalChecks.OpenPR = func(*PRRequest) (string, error) {
		s.opened.Add(1)
		return "https://github.com/acme/infra/pull/12", nil
	}
	approvalChecks.After = func(*PRRequest, string, approvalCall) { s.Lock(); s.after++; s.Unlock() }
	moveRequest = func(move requestMove) error {
		s.Lock()
		defer s.Unlock()
		if s.fail != nil {
			if err := s.fail(move); err != nil {
				return err
			}
		}
		for _, from := range move.From {
			if s.status[move.ID] == from {
				s.status[move.ID] = move.To
				s.moves = append(s.moves, move)
				return nil
			}
		}
		return errRequestMoved
	}
}

func waitingRequest(env string, createdBy int) *PRRequest {
	return &PRRequest{ID: 1, Env: env, Service: "api", Status: "pending_devops_approval", CreatedBy: &createdBy, Config: "{}"}
}

func TestApprovalRulesAreTheSameOnEveryRoute(t *testing.T) {
	cases := []struct {
		name    string
		req     *PRRequest
		change  func()
		call    approvalCall
		ok      bool
		problem string
		note    bool
	}{
		{name: "plain", req: waitingRequest("dev", 2), ok: true},
		{name: "own request outside production", req: waitingRequest("dev", 9), ok: true, note: true},
		{name: "own request for prod", req: waitingRequest("prod", 9), problem: "someone else"},
		{name: "own request for production", req: waitingRequest("Production", 9), problem: "someone else"},
		{name: "freeze", req: waitingRequest("prod", 2), change: func() { approvalChecks.Freeze = func(*PRRequest) string { return "A release freeze is active" } }, problem: "freeze"},
		{name: "project not visible", req: waitingRequest("dev", 2), change: func() { approvalChecks.Visible = func(int, *int) (bool, error) { return false, nil } }, problem: "not found"},
		{name: "access not readable", req: waitingRequest("dev", 2), change: func() { approvalChecks.Visible = func(int, *int) (bool, error) { return true, errors.New("down") } }, problem: "could not be checked"},
		{name: "runbook missing", req: waitingRequest("prod", 2), change: func() {
			approvalChecks.Runbook = func(*PRRequest) prodRunbookGateResult {
				return prodRunbookGateResult{Required: true, Message: "add a runbook"}
			}
		}, problem: "runbook"},
		{name: "runbook acknowledged", req: waitingRequest("prod", 2), call: approvalCall{RunbookAcknowledged: true}, change: func() {
			approvalChecks.Runbook = func(*PRRequest) prodRunbookGateResult { return prodRunbookGateResult{Required: true} }
		}, ok: true},
		{name: "high risk", req: waitingRequest("prod", 2), change: func() {
			approvalChecks.HighRisk = func(*PRRequest) highRiskMergeGateResult {
				return highRiskMergeGateResult{Required: true, Message: "high risk"}
			}
		}, problem: "high risk"},
		{name: "already decided", req: func() *PRRequest { r := waitingRequest("dev", 2); r.Status = "rejected"; return r }(), problem: "not waiting"},
	}
	for _, route := range []string{"admin", "devops_manager"} {
		for _, item := range cases {
			t.Run(route+"/"+item.name, func(t *testing.T) {
				stub := &approvalStub{status: map[int]string{1: item.req.Status}}
				stub.install(t)
				if item.change != nil {
					item.change()
				}
				call := item.call
				call.ActorID, call.Route = 9, route
				if route == "admin" {
					call.From = waitingStatuses
				}
				result := approveRequest(item.req, call)
				if result.OK != item.ok || !strings.Contains(result.Problem, item.problem) || (result.Note != "") != item.note {
					t.Fatalf("got %+v", result)
				}
				if !item.ok {
					if stub.opened.Load() != 0 || len(stub.moves) != 0 {
						t.Fatal("a refused approval changed something")
					}
					return
				}
				last := stub.moves[len(stub.moves)-1]
				if stub.status[1] != "in_progress" || stub.after != 1 || last.Action != "request_approve" || !strings.HasPrefix(last.Details, route) {
					t.Fatalf("status %s, notices %d, audit %+v", stub.status[1], stub.after, last)
				}
			})
		}
	}
}

func TestTenApprovalsOpenOnePullRequest(t *testing.T) {
	stub := &approvalStub{status: map[int]string{1: "pending_devops_approval"}}
	stub.install(t)
	var wait sync.WaitGroup
	var won atomic.Int32
	for range 10 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if approveRequest(waitingRequest("dev", 2), approvalCall{ActorID: 9, Route: "admin"}).OK {
				won.Add(1)
			}
		}()
	}
	wait.Wait()
	if won.Load() != 1 || stub.opened.Load() != 1 {
		t.Fatalf("approved %d, pull requests %d", won.Load(), stub.opened.Load())
	}
}

func TestFailedApprovalCanBeTriedAgain(t *testing.T) {
	stub := &approvalStub{status: map[int]string{1: "pending_devops_approval"}}
	stub.install(t)
	open := approvalChecks.OpenPR
	approvalChecks.OpenPR = func(*PRRequest) (string, error) { return "", errors.New("token ghp_secret refused") }
	call := approvalCall{ActorID: 9, Route: "admin"}
	result := approveRequest(waitingRequest("dev", 2), call)
	if result.OK || stub.status[1] != "pending_devops_approval" || strings.Contains(result.Problem, "secret") {
		t.Fatalf("%+v, status %s", result, stub.status[1])
	}
	approvalChecks.OpenPR = open
	failOnce := true
	stub.fail = func(move requestMove) error {
		if move.To == "in_progress" && failOnce {
			failOnce = false
			return errors.New("connection lost")
		}
		return nil
	}
	if result = approveRequest(waitingRequest("dev", 2), call); result.OK || stub.status[1] != "pending_devops_approval" {
		t.Fatalf("%+v, status %s", result, stub.status[1])
	}
	if result = approveRequest(waitingRequest("dev", 2), call); !result.OK || stub.status[1] != "in_progress" {
		t.Fatalf("%+v, status %s", result, stub.status[1])
	}
}

func TestFreezeReadFailureHoldsReleases(t *testing.T) {
	useFakeDB(t)
	before := readReleaseFreeze
	defer func() { readReleaseFreeze = before }()
	readReleaseFreeze = func(*int, string) (releaseFreeze, error) { return releaseFreeze{}, errors.New("down") }
	id := 3
	req := &PRRequest{ID: 1, ProjectID: &id, Env: "production", Service: "api"}
	if held := requestHeldByFreeze(req); held != freezeUnreadable {
		t.Fatalf("held %q", held)
	}
	if blocked, _ := deploymentFreezeBlocksDay2(3, "prod"); !blocked {
		t.Fatal("a failed read let the action through")
	}
	readReleaseFreeze = func(_ *int, env string) (releaseFreeze, error) {
		return releaseFreeze{Active: true, Reason: "year end", EndsAt: time.Now()}, nil
	}
	if held := requestHeldByFreeze(req); !strings.Contains(held, "year end") {
		t.Fatalf("held %q", held)
	}
}

func TestStatusMovesByHand(t *testing.T) {
	link := "https://github.com/acme/infra/pull/12"
	cases := []struct {
		from, to, url string
		ok            bool
	}{
		{"in_progress", "completed", link, true}, {"completed", "in_progress", link, true}, {"rejected", "in_progress", link, true},
		{"rejected", "in_progress", "", false}, {"pending_devops_approval", "in_progress", "", false}, {"pending_approval", "completed", "", false},
		{"draft", "completed", "", false}, {"draft", "rejected", "", false}, {"pending_approval", "rejected", "", true},
		{"in_progress", "rejected", link, true}, {requestOpeningPR, "completed", "", false}, {"completed", "completed", link, false}, {"in_progress", "draft", link, false},
	}
	for _, item := range cases {
		problem := adminStatusMoveProblem(&PRRequest{Status: item.from, PRURL: item.url}, item.to)
		if (problem == "") != item.ok {
			t.Errorf("%s to %s: %q", item.from, item.to, problem)
		}
	}
}

func TestRollbackTakesOnlySavedVersions(t *testing.T) {
	useFakeDB(t)
	owner := 5
	for _, body := range []string{`{"config":"{\"size\":\"huge\"}"}`, `{"config":"x","history_id":3}`, `{}`} {
		for _, status := range []string{"draft", "in_progress"} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/request/1/rollback", strings.NewReader(body))
			requestRollbackHandler(rec, req, 1, &PRRequest{ID: 1, Status: status, CreatedBy: &owner}, owner)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "saved versions") {
				t.Errorf("%s %s: %d %s", status, body, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestTeamCheckRefusesWhenUnsure(t *testing.T) {
	before := DB
	t.Cleanup(func() { DB = before })
	useFakeDB(t)
	if problem := requestTeamProblem(4, "payments", false); problem == "" {
		t.Error("a person without a team was let through")
	}
	if problem := requestTeamProblem(4, "payments", true); problem != "" {
		t.Errorf("a project member was refused: %s", problem)
	}
}

func TestReleaseRulesAgainstPostgres(t *testing.T) {
	useFullSchema(t, "release_rules")
	admin, maker := addPerson(t, "boss", "a-long-password", "admin"), addPerson(t, "maker", "a-long-password", "contributor")
	projects := map[string]int{}
	for _, name := range []string{"shop", "bank"} {
		var id int
		if err := DB.QueryRow(`INSERT INTO projects (name, code) VALUES ($1, $1) RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		projects[name] = id
	}
	shop, bank := projects["shop"], projects["bank"]
	add := func(project int, env, link string) *PRRequest {
		req := &PRRequest{ProjectID: &project, Team: "core", Env: env, Cloud: "aws", Service: "api", ApplicationID: fmt.Sprintf("a%d", time.Now().UnixMicro()%1e9), Priority: "medium",
			PRURL: link, Branch: "b", FilePath: "f", Status: "pending_devops_approval", Config: "{}", CreatedBy: &maker}
		if err := SavePRRequest(req); err != nil {
			t.Fatal(err)
		}
		return req
	}

	if err := insertDeploymentFreeze(&shop, "prod", "year end", time.Now().Add(-time.Hour), time.Now().Add(time.Hour), admin); err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{"prod", "production"} {
		if releaseHeldReason(&shop, env, "api") == "" {
			t.Errorf("the freeze does not cover %s", env)
		}
		if held := releaseHeldReason(&bank, env, "api"); held != "" {
			t.Errorf("another project is held: %s", held)
		}
	}
	if held := releaseHeldReason(&shop, "dev", "api"); held != "" {
		t.Errorf("dev is held by a production freeze: %s", held)
	}

	first, longer := add(shop, "dev", "https://github.com/Acme/Infra/pull/12"), add(shop, "dev", "https://github.com/acme/infra/pull/123")
	other := add(bank, "dev", "https://github.com/acme/other/pull/12")
	got := []int{}
	for _, item := range []struct {
		repo   string
		number int
	}{{"infra", 12}, {"infra", 123}, {"other", 12}} {
		if found := findRequestForPullRequest("acme", item.repo, item.number); found != nil {
			got = append(got, found.ID)
		}
	}
	if !reflect.DeepEqual(got, []int{first.ID, longer.ID, other.ID}) || findRequestForPullRequest("acme", "infra", 1) != nil {
		t.Errorf("pull requests matched %v, want %v", got, []int{first.ID, longer.ID, other.ID})
	}

	checks := approvalChecks
	t.Cleanup(func() { approvalChecks = checks })
	var opened atomic.Int32
	approvalChecks.OpenPR = func(*PRRequest) (string, error) {
		opened.Add(1)
		time.Sleep(20 * time.Millisecond)
		return "https://github.com/acme/infra/pull/77", nil
	}
	target := add(bank, "dev", "")
	var wait sync.WaitGroup
	for range 10 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			copied := *target
			approveRequest(&copied, approvalCall{ActorID: admin, Route: "admin", From: waitingStatuses})
		}()
	}
	wait.Wait()
	saved, _ := GetPRRequestByID(target.ID)
	var audits int
	_ = DB.QueryRow(`SELECT COUNT(*) FROM admin_audit_log WHERE action = 'request_approve' AND resource_id = $1`, strconv.Itoa(target.ID)).Scan(&audits)
	if opened.Load() != 1 || saved.Status != "in_progress" || audits != 1 || findRequestForPullRequest("acme", "infra", 77).ID != target.ID {
		t.Errorf("opened %d, status %s, audit entries %d", opened.Load(), saved.Status, audits)
	}

	stuck := add(bank, "dev", "")
	if err := moveRequest(requestMove{ID: stuck.ID, From: []string{"pending_devops_approval"}, To: requestOpeningPR}); err != nil {
		t.Fatal(err)
	}
	restoreStuckApprovals()
	if now, _ := GetPRRequestByID(stuck.ID); now.Status != requestOpeningPR {
		t.Error("a running approval was put back too early")
	}
	if _, err := DB.Exec(`UPDATE pr_requests SET updated_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, stuck.ID); err != nil {
		t.Fatal(err)
	}
	restoreStuckApprovals()
	if now, _ := GetPRRequestByID(stuck.ID); now.Status != "pending_devops_approval" {
		t.Errorf("the stuck approval is %s", now.Status)
	}
}
