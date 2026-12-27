package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAlertStormAgainstPostgres(t *testing.T) {
	useFullSchema(t, "alert_storm")
	boss := addPerson(t, "storm.boss", "storm-boss-pass-1", "admin")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Storm shop', 'STORMSHOP') RETURNING id`)
	mustExec(t, `INSERT INTO service_map (service, project_id, depends_on) VALUES ('web', $1, ARRAY['api']), ('api', $1, ARRAY['db'])`, project)
	start := time.Now().UTC().Add(-5 * time.Minute)
	event := func(i int, service, status string) parsedAlertEvent {
		return parsedAlertEvent{Source: "practice", Fingerprint: fmt.Sprint("f", i), Severity: "low", Title: fmt.Sprint("Alert ", i), Service: service, Environment: "production", BoundProject: project, Status: status, StartsAt: start.Add(time.Duration(i) * time.Second)}
	}
	var wait sync.WaitGroup
	services := []string{"web", "api", "db"}
	for i := range 40 { // At the same time, as two servers would.
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, _, err := upsertAlertIncident(event(i, services[i%3], "firing")); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	open := `SELECT COUNT(*) FROM request_incidents WHERE project_id = $1 AND LOWER(status) NOT IN ('resolved','closed','monitoring')`
	if got := readOne[int](t, open, project); got != 1 {
		t.Fatalf("40 alerts made %d incidents", got)
	}
	id := readOne[int](t, `SELECT id FROM request_incidents WHERE project_id = $1 AND LOWER(status) = 'open'`, project)
	if got := readOne[int](t, `SELECT COUNT(*) FROM incident_alerts WHERE incident_id = $1`, id); got != 40 {
		t.Fatalf("%d of 40 alerts are shown", got)
	}
	if _, action, err := upsertAlertIncident(event(99, "mail", "firing")); err != nil || action != "created" {
		t.Errorf("an unrelated alert: %s %v", action, err)
	}

	// A moved alert stays out.
	item, err := getRequestIncidentByID(id)
	if err != nil {
		t.Fatal(err)
	}
	alert := readOne[int](t, `SELECT id FROM incident_alerts WHERE incident_id = $1 AND fingerprint = 'f7'`, id)
	made, _, words, err := moveAlertOut(boss, *item, alert)
	if err != nil || made == id {
		t.Fatalf("%v %s", err, words)
	}
	if again, _, err := upsertAlertIncident(event(7, "api", "firing")); err != nil || again.ID != made {
		t.Errorf("it came back: %+v %v", again, err)
	}

	// The incident stays open until the last alert recovered.
	for i := range 40 {
		if i == 7 {
			continue
		}
		if _, _, err := upsertAlertIncident(event(i, services[i%3], "resolved")); err != nil {
			t.Fatal(err)
		}
		state := readOne[string](t, `SELECT LOWER(status) FROM request_incidents WHERE id = $1`, id)
		if last := i == 39; last == (state == "open") {
			t.Fatalf("after alert %d the incident is %s", i, state)
		}
	}
	if got := readOne[int](t, `SELECT COUNT(*) FROM helper_choices WHERE helper = 'alert_group' AND choice = 'moved_out'`); got != 1 {
		t.Errorf("counted %d", got)
	}

	// Turned off, every alert has its own incident.
	mustExec(t, `INSERT INTO alert_group_settings (project_id, minutes, updated_by) VALUES ($1, 0, $2)`, project, boss)
	before := readOne[int](t, open, project)
	for i := 200; i < 203; i++ {
		if _, _, err := upsertAlertIncident(event(i, "web", "firing")); err != nil {
			t.Fatal(err)
		}
	}
	if got := readOne[int](t, open, project); got != before+3 {
		t.Errorf("%d new incidents", got-before)
	}
}

func TestCodeChangesAgainstPostgres(t *testing.T) {
	useFullSchema(t, "code_changes")
	boss := addPerson(t, "code.boss", "code-boss-pass-1", "admin")
	other := addPerson(t, "code.other", "code-other-pass-1", "user")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Code shop', 'CODESHOP') RETURNING id`)
	repo := readOne[int](t, `INSERT INTO vuln_repositories (project_id, provider, owner, name, branch) VALUES ($1, 'github', 'o', 'shop', 'main') RETURNING id`, project)
	crash := func(at time.Time) int {
		one, err := upsertK8sFailureRecord(k8sFailureRecord{ProjectID: project, Environment: "production", ClusterUID: "c", Namespace: "shop", PodUID: "3f2a9c1e-5b7d-4e8a-9c21-7d4e5f6a8b90", PodName: "p", ContainerName: "app", ExecutionKey: at.String(), Workload: "checkout", OwnerRef: "Deployment/checkout",
			ExitReason: "OOMKilled", ResourcesJSON: `{"limits":{"memory":"256Mi"}}`, StatusJSON: "{}", OccurredAt: at.Format(time.RFC3339)})
		if err != nil {
			t.Fatal(err)
		}
		return one.ID
	}
	id := crash(time.Now().UTC().Add(-time.Hour))
	host := &practiceHost{files: map[string]string{"k8s/checkout.yaml": practiceDeploy}}
	was := openCodeHost
	openCodeHost = func(string, string, bool) (codeHost, error) { return host, nil }
	t.Cleanup(func() { openCodeHost = was })
	token := func(user int) string {
		value, err := signSessionToken(user)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	bossKey, otherKey := token(boss), token(other)
	call := func(key, method, step string, body map[string]any) (int, map[string]any) {
		return postJSON(codeChangesHandler, method, "/api/devops/code-changes"+step, key, "192.0.2.6", body)
	}
	ask := map[string]any{"source": helperCrash, "repo_id": repo, "failure_id": id}
	if status, _ := call(bossKey, http.MethodPost, "/preview", ask); status != http.StatusForbidden {
		t.Errorf("it is off until a manager allows it: %d", status)
	}
	if status, _ := call(otherKey, http.MethodPut, "/repositories", map[string]any{"repo_id": repo, "on": true}); status == http.StatusOK {
		t.Error("only a manager may turn it on")
	}
	if status, body := call(bossKey, http.MethodPut, "/repositories", map[string]any{"repo_id": repo, "on": true}); status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	if status, _ := call(otherKey, http.MethodPost, "/preview", ask); status == http.StatusOK {
		t.Error("a person of another project")
	}
	status, body := call(bossKey, http.MethodPost, "/preview", ask)
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	ask["check"] = body["preview"].(map[string]any)["check"]

	// Nothing is opened when the file changed, and a refusal of GitHub leaves nothing behind.
	host.files["k8s/checkout.yaml"] = practiceDeploy + "# new\n"
	if status, _ := call(bossKey, http.MethodPost, "/open", ask); status != http.StatusConflict || len(host.made) != 0 {
		t.Errorf("the file changed: %d", status)
	}
	host.files["k8s/checkout.yaml"], host.fails = practiceDeploy, true
	if status, _ := call(bossKey, http.MethodPost, "/open", ask); status != http.StatusBadGateway {
		t.Errorf("GitHub refused: %d", status)
	}
	host.fails = false

	// Two people press at the same time: one pull request.
	var wait sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wait.Add(1)
		go func() {
			defer wait.Done()
			codes[i], _ = call(bossKey, http.MethodPost, "/open", ask)
		}()
	}
	wait.Wait()
	if len(host.made) != 1 {
		t.Fatalf("%d pull requests, %v", len(host.made), codes)
	}
	if p := host.made[0]; p.Base != "main" || !strings.HasPrefix(p.Branch, "opstrellis/") || len(p.Files) != 1 || !strings.Contains(p.Texts[0], "384Mi") {
		t.Errorf("%+v", p)
	}
	if got := readOne[int](t, `SELECT COUNT(*) FROM admin_audit_log WHERE action = 'code_change_opened'`); got != 1 {
		t.Errorf("%d audit entries", got)
	}

	// After the merge the same crash is shown as coming back.
	host.state = changeMerged
	mustExec(t, `UPDATE code_changes SET checked_at = NOW() - INTERVAL '1 hour'`)
	if status, body := call(bossKey, http.MethodGet, "?source="+helperCrash, nil); status != http.StatusOK || !strings.Contains(fmt.Sprint(body["changes"]), "merged") {
		t.Errorf("%d %v", status, body["changes"])
	}
	crash(time.Now().UTC().Add(time.Minute))
	status, body = postJSON(k8sFailureRecorderHandler, http.MethodGet, fmt.Sprintf("/api/devops/k8s-failures/failures/%d/fix", id), bossKey, "192.0.2.6", nil)
	if status != http.StatusOK || !strings.Contains(fmt.Sprint(body["after"]), "crashed for the same reason") {
		t.Errorf("%d %v", status, body)
	}
}

func TestTerraformHelpAgainstPostgres(t *testing.T) {
	useFullSchema(t, "terraform_help")
	boss := addPerson(t, "tf.boss", "tf-boss-pass-1", "admin")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('TF shop', 'TFSHOP') RETURNING id`)
	account := readOne[int](t, `INSERT INTO cloud_accounts (provider, account_id, display_name, project_id, status) VALUES ('aws', '111122223333', 'Shop', $1, 'connected') RETURNING id`, project)
	if err := saveCloudFacts(account, cloudFacts{Account: "111122223333", Currency: "USD", Regions: []string{"eu-west-1"}, Instances: []cloudInstance{{ID: "i-0abc123", Type: "t3.large", Region: "eu-west-1", State: "running", Tags: map[string]string{"Name": "web"}}}}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	mustExec(t, `INSERT INTO change_requests (change_number, title, project_id, environment, status, cab_status, cab_approved_by, repo, sha, summary) VALUES ('CHG-5', 'More power', $1, 'prod', 'approved', 'approved', $2, 'o/shop', 'abc', 'Resize i-0abc123')`, project, boss)
	id := readOne[int](t, `SELECT id FROM cloud_resources WHERE resource_id = 'i-0abc123'`)
	key, err := signSessionToken(boss)
	if err != nil {
		t.Fatal(err)
	}
	status, body := postJSON(codeChangesHandler, http.MethodPost, "/api/devops/code-changes/terraform", key, "192.0.2.7", map[string]any{"resource_id": id, "address": "aws_instance.web", "type": "t3.small"})
	if status != http.StatusOK || !strings.Contains(fmt.Sprint(body["known_changes"]), "CHG-5") || !strings.Contains(fmt.Sprint(body["effect"]), "stops and starts") {
		t.Fatalf("%d %v", status, body)
	}
	if status, body := postJSON(codeChangesHandler, http.MethodPost, "/api/devops/code-changes/terraform", key, "192.0.2.7", map[string]any{"resource_id": id}); status != http.StatusOK || !strings.Contains(fmt.Sprint(body["import"]), "i-0abc123") {
		t.Errorf("%d %v", status, body)
	}
	if work, err := terraformWork(boss, codeAsk{Resource: id, Address: "aws_instance.web", Type: "t3.small"}); err != nil {
		t.Error(err)
	} else if got, err := previewCodeChange(context.Background(), &practiceHost{files: map[string]string{"main.tf": practiceTerraform}}, codeRepository{branch: "main"}, work, ""); err != nil || len(got.Lines) != 1 {
		t.Errorf("%v %+v", err, got)
	}
}
