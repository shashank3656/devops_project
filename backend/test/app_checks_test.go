package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The test program plays the part of the check process, so the real start, stop and limits are tested.
func init() {
	if len(os.Args) == 2 && os.Args[1] == checkWorkerArg {
		if os.Getenv("SESSION_SECRET")+os.Getenv("DATABASE_URL")+os.Getenv("COPILOT_API_KEY") != "" {
			_, _ = fmt.Fprintln(os.Stderr, "The process can see a key of the server.")
			os.Exit(1)
		}
		os.Exit(checkWorkerMain())
	}
}

func TestCheckRunsInItsOwnProcess(t *testing.T) {
	t.Setenv("SESSION_SECRET", "server-key")
	t.Setenv("DATABASE_URL", "server-database")
	count, done := 0, false
	err := startCheckWorker(context.Background(), checkJob{Kind: "code", Archive: practiceArchive(t, nil)}, func() bool { return false }, func(line checkLine) {
		if line.Type == "finding" {
			count++
		}
		done = done || line.Type == "done"
	})
	if err != nil || count < 25 || !done {
		t.Fatalf("%d findings, done %t: %v", count, done, err)
	}
	damaged := t.TempDir() + "/bad.tar.gz"
	if err := os.WriteFile(damaged, []byte("not an archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := startCheckWorker(context.Background(), checkJob{Kind: "code", Archive: damaged}, func() bool { return false }, func(checkLine) {}); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("a damaged repository: %v", err)
	}
}

func TestStopEndsACheckWithinTenSeconds(t *testing.T) {
	var asked atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		asked.Store(true)
		<-r.Context().Done()
	}))
	defer site.Close()
	started := time.Now()
	err := startCheckWorker(context.Background(), checkJob{Kind: "web", Target: practiceTarget(site.URL), Private: true}, asked.Load, func(checkLine) {})
	if !errors.Is(err, errCheckStopped) || time.Since(started) > 10*time.Second {
		t.Fatalf("%v after %s", err, time.Since(started))
	}
}

func TestRankFollowsFixedRules(t *testing.T) {
	items := func() []problemView {
		return []problemView{
			{ID: 1, Title: "missing header", Severity: "low", Internet: "yes", Live: "yes", HasFix: "yes"},
			{ID: 2, Title: "code", Severity: "critical", Internet: "unknown", Live: "unknown", HasFix: "yes"},
			{ID: 3, Title: "used in attacks", Severity: "medium", Attacked: true, Internet: "unknown", Live: "no"},
			{ID: 4, Title: "open to the internet", Severity: "high", Internet: "yes", Live: "no", HasFix: "yes"},
			{ID: 5, Title: "accepted", Severity: "critical", Attacked: true, Internet: "yes", Status: vulnLifeAccepted},
			{ID: 6, Title: "overdue", Severity: "high", Internet: "yes", Live: "no", HasFix: "yes", Overdue: true, State: "likely_false", AI: &problemAI{FalseAlarm: true}},
		}
	}
	for range 3 {
		list := items()
		slices.Reverse(list)
		rankProblems(list)
		order := []int{}
		for _, p := range list {
			order = append(order, p.ID)
			if len(p.Reasons) == 0 {
				t.Errorf("%s has no reason", p.Title)
			}
		}
		// The doubt of the AI about 6 changes nothing in its place.
		if !slices.Equal(order, []int{3, 6, 4, 2, 1, 5}) {
			t.Fatalf("%v", order)
		}
	}
}

func TestPullRequestComment(t *testing.T) {
	old := []checkFinding{{Rule: "a", File: "x.go", Print: "1", Severity: "high"}, {Rule: "b", File: "old.go", Print: "2", Severity: "high"}}
	added := addedProblems(old, []checkFinding{
		{Rule: "a", File: "x.go", Print: "1", Line: 99, Severity: "high"}, // moved lines
		{Rule: "b", File: "new.go", Print: "2", Severity: "high"},         // renamed file
		{Rule: "c", Title: "Weak thing", File: "x.go", Print: "3", Line: 7, Severity: "medium", Why: "w", Fix: "f"},
		{Rule: "secret.x", Title: "Stripe secret key", File: "k.go", Print: "4", Line: 3, Severity: "critical", Part: "secret"},
	})
	if len(added) != 2 || added[0].Title != "Stripe secret key" {
		t.Fatalf("%+v", added)
	}
	public, private := prComment(added, true, "", "https://portal"), prComment(added, false, "", "https://portal")
	if strings.Contains(public, "Stripe") || strings.Contains(public, "k.go") || !strings.Contains(public, "Weak thing") || !strings.Contains(public, "x.go:7") {
		t.Errorf("public: %s", public)
	}
	if !strings.Contains(private, "Stripe") || !strings.HasPrefix(private, prCheckMarker) {
		t.Errorf("private: %s", private)
	}
	fixed := markFixed(added, added[:1])
	if text := prComment(fixed, false, "", ""); !strings.Contains(text, "1 problem from an earlier version is fixed") {
		t.Error(text)
	}
	if text := prComment(markFixed(added, nil), false, "", ""); !strings.Contains(text, "2 problems are fixed") {
		t.Error(text)
	}
	if text := prComment(nil, false, "GitHub did not answer.", ""); !strings.Contains(text, "not a pass") {
		t.Error(text)
	}
	many := []prProblem{}
	for i := range 6 {
		many = append(many, prProblem{Key: fmt.Sprint(i), Title: "Weak", Severity: "low"})
	}
	if text := prComment(many, false, "", ""); strings.Count(text, "Suggested change") != 3 || !strings.Contains(text, "3 more") {
		t.Error(text)
	}
	for _, item := range []struct {
		added   []prProblem
		failure error
		block   bool
		want    string
	}{{nil, nil, true, "success"}, {added, nil, false, "success"}, {added, nil, true, "failure"}, {added[1:], nil, true, "success"}, {nil, errors.New("x"), false, "error"}} {
		if got, _ := prStatus(item.added, item.failure, item.block); got != item.want {
			t.Errorf("%+v: %s", item, got)
		}
	}
}

func TestSARIFBecomesOneList(t *testing.T) {
	key := practiceKeys.Replace("sk_live_{{stripe}}")
	raw := []byte(`{"runs":[{"tool":{"driver":{"name":"Semgrep","version":"1.9","rules":[{"id":"sqli","shortDescription":{"text":"SQL from a request"},"properties":{"tags":["CWE-89: SQL Injection"],"security-severity":"9.1"}}]}},
		"results":[{"ruleId":"sqli","message":{"text":"m"},"locations":[{"physicalLocation":{"artifactLocation":{"uri":"api/server.go"},"region":{"startLine":12,"snippet":{"text":"db.Query(x)"}}}}]},{"ruleId":"none"}]},
		{"tool":{"driver":{"name":"gitleaks"}},"results":[{"ruleId":"stripe","message":{"text":"` + key + `"},"locations":[{"physicalLocation":{"artifactLocation":{"uri":"a.js"},"region":{"startLine":3,"snippet":{"text":"` + key + `"}}}}]}]}]}`)
	found := parseSARIFFindings(raw)
	if len(found) != 2 || found[0].Severity != "critical" || found[0].CWE != "CWE-89" || found[0].Tool != "Semgrep 1.9" || found[1].Part != "secret" {
		t.Fatalf("%+v", found)
	}
	if text, _ := json.Marshal(found); strings.Contains(string(text), key) {
		t.Error("the key of another scanner was kept")
	}
	if !sameProblem(checkFinding{File: "api/server.go", Line: 12, CWE: "CWE-89"}, found[0]) || sameProblem(checkFinding{File: "api/server.go", Line: 30, CWE: "CWE-89"}, found[0]) {
		t.Error("the same weakness on the same line must stay one problem")
	}
}

func TestGitHubAppAccess(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_APP_ID", "77")
	t.Setenv("GITHUB_APP_PRIVATE_KEY", strings.ReplaceAll(string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})), "\n", `\n`))
	token, err := gitHubAppToken(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	signature, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, 5, sum[:], signature); err != nil {
		t.Fatal(err)
	}
	status, asked := http.StatusCreated, []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		asked = append(asked, r.URL.Path+" "+string(raw)+" "+r.Header.Get("Authorization"))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"token":"short-lived"}`)
	}))
	defer server.Close()
	addressBefore, readBefore := gitHubAPIAddress, readRepositoryConnection
	gitHubAPIAddress = server.URL
	connection := repositoryConnection{Ref: 1, Installation: 500, State: gitHubConnected}
	readRepositoryConnection = func(string, string) (repositoryConnection, error) { return connection, nil }
	defer func() {
		gitHubAPIAddress, readRepositoryConnection = addressBefore, readBefore
		forgetInstallationTokens(500)
	}()
	for range 2 {
		if _, err := gitHubClientFor("acme", "shop"); err != nil {
			t.Fatal(err)
		}
	}
	if len(asked) != 1 || !strings.Contains(asked[0], `"repositories":["shop"]`) || strings.Contains(asked[0], "write") {
		t.Fatalf("access must be for one repository, to read only, and be asked for once: %v", asked)
	}
	if _, err := gitHubClientWith("acme", "shop", gitHubReadBuilds); err != nil {
		t.Fatal(err)
	}
	for _, right := range []string{`"actions":"read"`, `"checks":"read"`, `"pull_requests":"read"`} {
		if len(asked) != 2 || !strings.Contains(asked[1], right) || strings.Contains(asked[1], "write") {
			t.Fatalf("builds must ask for %s, and never to write: %v", right, asked)
		}
	}
	forgetInstallationTokens(500)
	status = http.StatusUnprocessableEntity
	if _, err := gitHubClientWith("acme", "shop", gitHubReadBuilds); err == nil || !strings.Contains(err.Error(), "may not read builds") {
		t.Errorf("a missing right must be named: %v", err)
	}
	forgetInstallationTokens(500)
	status = http.StatusNotFound
	if _, err := gitHubClientFor("acme", "shop"); err == nil {
		t.Error("access after the app was removed")
	}
	connection.State = gitHubRemoved
	asked = nil
	if _, err := gitHubClientFor("acme", "shop"); err == nil || len(asked) > 0 {
		t.Error("a removed app must not use the shared token or ask again")
	}
}

// Every part of a request answers "not found" to a person who has nothing to do with it (SHA-102).
func TestAnUnrelatedPersonGetsNoPartOfARequestAgainstPostgres(t *testing.T) {
	useFullSchema(t, "unrelated_person_test")
	t.Setenv("SESSION_SECRET", "a-long-enough-secret-for-the-tests")
	owner, stranger := addPerson(t, "owner", "x", "contributor"), addPerson(t, "stranger", "x", "contributor")
	// A request without a project is in the queue of the whole DevOps team, so this one has a project.
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Private', 'private') RETURNING id`)
	id := readOne[int](t, `INSERT INTO pr_requests (team, env, cloud, service, pr_url, branch, file_path, status, config, created_by, project_id) VALUES ('t','dev','aws','s3','','','','pending_approval','{}',$1,$2) RETURNING id`, owner, project)
	token, err := signSessionToken(stranger)
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile("request_detail.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(source)
	body = body[strings.Index(body, "switch parts[1]"):]
	pages := []string{""}
	for _, line := range strings.Split(body, "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), `case "`); ok {
			pages = append(pages, "/"+name[:strings.Index(name, `"`)])
		}
		if strings.HasPrefix(line, "}") {
			break
		}
	}
	if len(pages) < 15 {
		t.Fatalf("found only %v", pages)
	}
	for _, page := range pages {
		for _, method := range []string{"GET", "POST"} {
			if code, _ := postJSON(requestDetailHandler, method, fmt.Sprintf("/api/request/%d%s", id, page), token, "192.0.2.9", map[string]string{}); code != http.StatusNotFound {
				t.Errorf("%s %s: %d", method, page, code)
			}
		}
	}
}

func TestCheckMyAppAgainstPostgres(t *testing.T) {
	useFullSchema(t, "check_my_app_test")
	t.Setenv("SESSION_SECRET", "a-long-enough-secret-for-the-tests")
	t.Setenv("SECRET_MASTER_KEY", strings.Repeat("master-key", 4))
	admin, other, third := addPerson(t, "admin", "x", "admin"), addPerson(t, "other", "x", "admin"), addPerson(t, "third", "x", "admin")
	outsider := addPerson(t, "outsider", "x", "viewer")
	tokens := map[int]string{}
	for _, id := range []int{admin, other, third, outsider} {
		token, err := signSessionToken(id)
		if err != nil {
			t.Fatal(err)
		}
		tokens[id] = token
	}
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Shop','shop') RETURNING id`)
	call := func(person int, method, path string, body any) (int, map[string]any) {
		mux := http.NewServeMux()
		registerRoutes(mux)
		return postJSON(mux.ServeHTTP, method, path, tokens[person], "192.0.2.1", body)
	}
	start := map[string]any{"kind": "web", "project_id": project, "address": "https://shop.example.com", "confirmed": true}
	if code, _ := call(outsider, "POST", "/api/devops/checks", start); code != http.StatusConflict {
		t.Fatalf("a person without the project started a check: %d", code)
	}
	if code, _ := call(admin, "POST", "/api/devops/checks", map[string]any{"kind": "web", "project_id": project, "address": "http://169.254.169.254", "confirmed": true}); code != http.StatusConflict {
		t.Fatalf("an inside address: %d", code)
	}
	code, answer := call(admin, "POST", "/api/devops/checks", start)
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, answer)
	}
	id := int(answer["id"].(float64))
	if _, again := call(admin, "POST", "/api/devops/checks", start); int(again["id"].(float64)) != id {
		t.Error("the same check was started twice")
	}
	// Two runs: the first finds two problems, the second finds one.
	found := []checkFinding{{Part: "web", Rule: "web.a", Title: "A", Severity: "critical", State: findingProven, File: "/"}, {Part: "secret", Rule: "secret.b", Title: "B", Severity: "high", State: findingReview, File: "/app.js", Print: "p"}}
	partial, read, looked := false, []string{}, []string{}
	before := startCheckWorker
	defer func() { startCheckWorker = before }()
	startCheckWorker = func(_ context.Context, job checkJob, _ func() bool, each func(checkLine)) error {
		if job.Target.Token != "" {
			t.Error("the process got the proof value")
		}
		for i := range found {
			each(checkLine{Type: "finding", Finding: &found[i]})
		}
		for _, file := range read {
			each(checkLine{Type: "read", Text: file})
		}
		looked = job.Look
		each(checkLine{Type: "checked", Text: "pages"})
		each(checkLine{Type: "done", Partial: partial})
		return nil
	}
	run := func(id int) {
		mustExec(t, `UPDATE app_checks SET state = 'running', started_at = NOW() WHERE id = $1`, id)
		runAppCheck(id)
	}
	run(id)
	_, answer = call(admin, "GET", fmt.Sprintf("/api/devops/checks/%d", id), nil)
	problems := answer["problems"].([]any)
	if len(problems) != 2 || answer["check"].(map[string]any)["state"] != "done" || problems[0].(map[string]any)["title"] != "A" {
		t.Fatalf("%v", answer)
	}
	first := int(problems[0].(map[string]any)["id"].(float64))
	if code, _ := call(outsider, "GET", fmt.Sprintf("/api/devops/checks/%d", id), nil); code != http.StatusNotFound {
		t.Errorf("another project can open the check: %d", code)
	}
	if code, _ := call(outsider, "GET", fmt.Sprintf("/api/devops/checks/problems/%d", first), nil); code != http.StatusNotFound {
		t.Errorf("another project can open the problem: %d", code)
	}
	// The same owner, due date and exception actions as for packages.
	if code, body := call(admin, "PATCH", fmt.Sprintf("/api/devops/security/findings/%d", first), map[string]any{"owner": "Web team"}); code != http.StatusOK {
		t.Errorf("owner: %d %v", code, body)
	}
	if items, err := listVulnFindings(admin, 0, 0, "", "all", ""); err != nil || len(items) != 0 {
		t.Errorf("the package page shows page problems: %v %v", items, err)
	}
	// An incident opened for a problem shows on that problem, and only a person who sees the problem can link it.
	incident := func(person int) (int, map[string]any) {
		return call(person, "POST", "/api/devops/incidents", map[string]any{"summary": "A key is public", "status": "new", "priority": "high", "project_id": project, "problem_ids": []int{first}})
	}
	if code, _ := incident(outsider); code == http.StatusOK {
		t.Error("a person without the project opened an incident in it")
	}
	if p, err := loadProblem(admin, first); err != nil || p.Incident != nil {
		t.Errorf("an incident before there is one: %+v %v", p.Incident, err)
	}
	if code, body := incident(admin); code != http.StatusOK {
		t.Errorf("incident: %d %v", code, body)
	}
	if p, err := loadProblem(admin, first); err != nil || p.Incident == nil || !p.Incident.Open || p.Incident.Number == "" {
		t.Errorf("the incident is not on the problem: %+v %v", p.Incident, err)
	}
	mustExec(t, `UPDATE request_incidents SET status = 'resolved' WHERE id = (SELECT linked_incident_id FROM vuln_findings WHERE id = $1)`, first)
	if p, err := loadProblem(admin, first); err != nil || p.Incident == nil || p.Incident.Open {
		t.Errorf("a resolved incident counts as open: %+v %v", p.Incident, err)
	}
	again := func() {
		code, answer := call(admin, "POST", fmt.Sprintf("/api/devops/checks/problems/%d/check-again", first), nil)
		if code != http.StatusCreated {
			t.Fatalf("%d %v", code, answer)
		}
		run(int(answer["id"].(float64)))
	}
	found, partial = found[1:], true
	again()
	if p, err := loadProblem(admin, first); err != nil || p.Status != vulnLifeOpen {
		t.Errorf("an incomplete check marked a problem as fixed: %+v %v", p, err)
	}
	// An incomplete check closes a saved key only when it read that file in full.
	found, read = nil, []string{"/app.js", "/"}
	again()
	if len(looked) != 1 || looked[0] != "/app.js" {
		t.Errorf("the file with an open problem is not read again: %v", looked)
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM vuln_findings f JOIN check_finding_details d ON d.finding_id = f.id WHERE d.rule = 'secret.b' AND f.lifecycle = 'fixed'`); n != 1 {
		t.Errorf("a key that is gone from a file that was read is still open: %d", n)
	}
	if p, err := loadProblem(admin, first); err != nil || p.Status != vulnLifeOpen {
		t.Errorf("an incomplete check closed a problem of the whole site: %+v %v", p, err)
	}
	partial = false
	again()
	if p, err := loadProblem(admin, first); err != nil || p.Status != vulnLifeFixed || p.Owner != "Web team" {
		t.Errorf("%+v %v", p, err)
	}
	if code, _ := call(admin, "GET", fmt.Sprintf("/api/devops/checks/%d/report", id), nil); code != http.StatusOK {
		t.Errorf("report: %d", code)
	}

	// Ownership and production approvals.
	target := readOne[int](t, `SELECT id FROM check_targets`)
	path := fmt.Sprintf("/api/devops/check-targets/%d", target)
	proofBefore := proveTarget
	defer func() { proveTarget = proofBefore }()
	proofOK := false
	proveTarget = func(context.Context, checkTarget, string) error {
		if proofOK {
			return nil
		}
		return errors.New("not found")
	}
	if code, _ := call(admin, "POST", path+"/prove", map[string]any{"way": "dns"}); code != http.StatusConflict {
		t.Errorf("a missing proof: %d", code)
	}
	proofOK = true
	if code, _ := call(admin, "POST", path+"/prove", map[string]any{"way": "dns"}); code != http.StatusOK {
		t.Errorf("a proof: %d", code)
	}
	if code, body := call(admin, "PUT", path, map[string]any{"environment": "production", "speed": 2}); code != http.StatusOK {
		t.Fatalf("limits: %d %v", code, body)
	}
	if code, body := call(admin, "POST", path+"/approvals", map[string]any{"reason": "yearly test"}); code != http.StatusCreated {
		t.Fatalf("%d %v", code, body)
	}
	approval := readOne[int](t, `SELECT id FROM check_approvals`)
	vote := map[string]any{"approval_id": approval, "approve": true}
	if code, _ := call(admin, "POST", path+"/approvals", vote); code != http.StatusForbidden {
		t.Errorf("own approval: %d", code)
	}
	reload := func() checkTarget {
		loaded, err := loadCheckTarget(admin, target)
		if err != nil {
			t.Fatal(err)
		}
		return loaded
	}
	for i, person := range []int{other, other, third} {
		if code, _ := call(person, "POST", path+"/approvals", vote); code != http.StatusOK {
			t.Errorf("approval %d: %d", i, code)
		}
		if problem := mayStartCheck(t.Context(), reload(), admin, checkProduction, true); (problem == "") != (i == 2) {
			t.Errorf("after vote %d: %q", i, problem)
		}
	}
	proofOK = false
	if problem := mayStartCheck(t.Context(), reload(), admin, checkProduction, true); problem == "" {
		t.Error("the proof was not looked up again")
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM check_rule_events WHERE outcome = 'refused'`); n < 5 {
		t.Errorf("refusals recorded: %d", n)
	}

	// Saved secrets: project, use record, change of the key and way back.
	if code, body := call(admin, "POST", "/api/devops/secrets", map[string]any{"project_id": project, "name": "test user", "purpose": "API check", "value": "token-value-1"}); code != http.StatusOK || strings.Contains(fmt.Sprint(body), "token-value") {
		t.Fatalf("%d %v", code, body)
	}
	secret := readOne[int](t, `SELECT id FROM saved_secrets`)
	if value, err := useSecret(secret, project, admin, "test"); err != nil || value != "token-value-1" || readOne[int](t, `SELECT COUNT(*) FROM saved_secret_uses`) != 1 {
		t.Errorf("%q %v", value, err)
	}
	if _, err := useSecret(secret, project+1, admin, "test"); err == nil {
		t.Error("another project used the secret")
	}
	t.Setenv("SECRET_MASTER_KEY", "")
	oldForm, err := sealWebhookSecret("webhook-value")
	if err != nil {
		t.Fatal(err)
	}
	hook := readOne[int](t, `INSERT INTO outbound_webhooks (url, events, secret) VALUES ('https://a.example','approved',$1) RETURNING id`, oldForm)
	t.Setenv("SECRET_MASTER_KEY", strings.Repeat("second-key", 4))
	t.Setenv("SECRET_MASTER_KEY_PREVIOUS", strings.Repeat("master-key", 4))
	if moved, failed, err := moveSecretsToStore(); moved != 2 || failed != 0 || err != nil {
		t.Fatalf("%d %d %v", moved, failed, err)
	}
	t.Setenv("SECRET_MASTER_KEY_PREVIOUS", "")
	if value, err := useSecret(secret, project, admin, "test"); err != nil || value != "token-value-1" {
		t.Errorf("after the change: %q %v", value, err)
	}
	hookValue := func() string { return readOne[string](t, `SELECT secret FROM outbound_webhooks WHERE id = $1`, hook) }
	if value, err := openWebhookSecret(hookValue()); !isStoreSealed(hookValue()) || value != "webhook-value" || err != nil {
		t.Errorf("%q %v", value, err)
	}
	if back, err := undoSecretMove(); err != nil || back != 1 || hookValue() != oldForm {
		t.Errorf("the way back: %d %v", back, err)
	}

	// AI limits count in the database.
	mustExec(t, `INSERT INTO ai_areas (area, enabled, monthly_limit, updated_by) VALUES ('security', TRUE, 2, 1)`)
	for i := range 3 {
		if _, outcome := startModelUse(aiSecurity, admin, "test"); (outcome == "") != (i < 2) {
			t.Errorf("use %d: %q", i+1, outcome)
		}
	}
	if _, outcome := startModelUse(aiCost, admin, "test"); outcome != aiOutcomeOff {
		t.Errorf("a new area must be off: %q", outcome)
	}
}
