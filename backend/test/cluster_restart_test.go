package main

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// practiceCluster answers as the Kubernetes API does for one workload.
type practiceCluster struct {
	sync.Mutex
	generation, observed, copies, updated, working int
	refuse, stuck                                  bool
	patches                                        []string
	server                                         *httptest.Server
}

func startPracticeCluster(t *testing.T) *practiceCluster {
	t.Helper()
	c := &practiceCluster{generation: 3, observed: 3, copies: 2, updated: 2, working: 2}
	c.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.Lock()
		defer c.Unlock()
		if r.Header.Get("Authorization") != "Bearer restart-only-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/apis/apps/v1/namespaces/shop/deployments/checkout" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPatch {
			if c.refuse {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			raw, _ := io.ReadAll(r.Body)
			c.patches = append(c.patches, r.Header.Get("Content-Type")+" "+string(raw))
			c.generation++
			if !c.stuck {
				c.observed = c.generation
			}
		} else if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_, _ = fmt.Fprintf(w, `{"metadata":{"name":"checkout","generation":%d},"spec":{"replicas":%d,"strategy":{"type":"RollingUpdate"},"template":{"spec":{"containers":[{"name":"app","image":"shop/checkout:1.4"}]}}},"status":{"observedGeneration":%d,"replicas":%d,"updatedReplicas":%d,"availableReplicas":%d}}`,
			c.generation, c.copies, c.observed, c.copies, c.updated, c.working)
	}))
	problem, ip, watch, every := clusterAddressProblem, clusterIPProblem, restartWatchFor, restartLookEvery
	clusterAddressProblem, clusterIPProblem = func(string) error { return nil }, func(net.IP) error { return nil }
	restartWatchFor, restartLookEvery = 2*time.Second, 20*time.Millisecond
	t.Cleanup(func() {
		c.server.Close()
		clusterAddressProblem, clusterIPProblem, restartWatchFor, restartLookEvery = problem, ip, watch, every
	})
	t.Setenv("RESTART_KEY_SHOP", "restart-only-1")
	t.Setenv("RESTART_KEY_SHOP_CA", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.server.Certificate().Raw})))
	return c
}

func TestRestartRequest(t *testing.T) {
	practice := startPracticeCluster(t)
	c := restartCluster{KeyName: "RESTART_KEY_SHOP", On: true, endpoint: practice.server.URL, allowed: practice.server.URL}
	now, err := c.deployment(context.Background(), "shop", "checkout", false)
	if err != nil || !now.ready() || now.copies() != 2 {
		t.Fatalf("%v %+v", err, now)
	}
	preview, problem := previewRestart(now)
	if problem != "" || preview.Copies != 2 || preview.Images[0] != "shop/checkout:1.4" || !strings.Contains(preview.Undo, "no undo") {
		t.Errorf("%s %+v", problem, preview)
	}
	if _, err := c.deployment(context.Background(), "shop", "checkout", true); err != nil {
		t.Fatal(err)
	}
	if len(practice.patches) != 1 || !strings.HasPrefix(practice.patches[0], `application/strategic-merge-patch+json {"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":"`) {
		t.Errorf("sent: %v", practice.patches)
	}
	if _, err := c.deployment(context.Background(), "shop", "other", false); !errors.Is(err, errClusterSaidNo) {
		t.Errorf("a missing workload: %v", err)
	}
	for name, change := range map[string]func(*restartCluster){
		"another address": func(c *restartCluster) { c.endpoint = "https://other.example.com" },
		"another setting": func(c *restartCluster) { c.KeyName = "DATABASE_URL" },
		"no key":          func(c *restartCluster) { c.KeyName = "RESTART_KEY_NONE" },
	} {
		bad := c
		change(&bad)
		if _, _, err := bad.client(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	paused, none, one := clusterDeployment{}, clusterDeployment{}, clusterDeployment{}
	zero := 0
	paused.Spec.Paused, none.Spec.Replicas, one.Spec.Strategy.Type = true, &zero, "Recreate"
	if _, problem := previewRestart(paused); problem == "" {
		t.Error("a paused workload can't be restarted")
	}
	if _, problem := previewRestart(none); problem == "" {
		t.Error("a workload without copies can't be restarted")
	}
	if preview, _ := previewRestart(one); len(preview.Warn) != 3 {
		t.Errorf("one copy that stops first: %v", preview.Warn)
	}
	clusterIPProblem = assertK8sProbeIPAllowed
	if _, err := c.deployment(context.Background(), "shop", "checkout", false); err == nil {
		t.Error("an inside address was reached")
	}
}

func TestRestartAgainstPostgres(t *testing.T) {
	useFullSchema(t, "cluster_restart")
	practice := startPracticeCluster(t)
	t.Setenv("SESSION_SECRET", "a-long-enough-secret-for-the-tests")
	admin, second := addPerson(t, "restart.admin", "restart-admin-1", "admin"), addPerson(t, "restart.second", "restart-second-1", "admin")
	reader := addPerson(t, "restart.reader", "restart-reader-1", "user")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Restart shop', 'RESTARTSHOP') RETURNING id`)
	mustExec(t, `INSERT INTO teams (name, slug, team_type, k8s_access) VALUES ('Readers', 'readers', 'devops', 'read')`)
	team := readOne[int](t, `SELECT id FROM teams WHERE slug = 'readers'`)
	mustExec(t, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, team, reader)
	mustExec(t, `INSERT INTO project_team_access (project_id, team_id, k8s_access) VALUES ($1, $2, 'read')`, project, team)
	connection := readOne[int](t, `INSERT INTO project_k8s_connections (project_id, cloud, cluster_name, cluster_endpoint, environment, auth_mode) VALUES ($1, 'aws', 'a-cluster-with-a-rather-long-name-in-the-region-eu-central-1', $2, 'staging', 'token') RETURNING id`, project, practice.server.URL)
	ask := restartAsk{Connection: connection, Namespace: "shop", Workload: "checkout", Reason: "It hangs since the last release"}
	want := func(step string, wantCode, code int, problem, part string) {
		t.Helper()
		if code != wantCode || !strings.Contains(problem, part) {
			t.Errorf("%s: %d %q", step, code, problem)
		}
	}
	try := func(user int) (int, int, string) {
		_, id, code, problem := askRestart(context.Background(), user, ask)
		return id, code, problem
	}
	patches := func() int { practice.Lock(); defer practice.Unlock(); return len(practice.patches) }

	_, code, problem := try(admin)
	want("the switch is off at first", http.StatusConflict, code, problem, "turned off")
	code, problem = setRestartSwitch(reader, true)
	want("a reader turns it on", http.StatusForbidden, code, problem, "administrator")
	code, problem = setRestartSwitch(admin, true)
	want("the switch", http.StatusOK, code, problem, "")
	_, code, problem = try(admin)
	want("the cluster is not chosen", http.StatusConflict, code, problem, "not allowed for this cluster")
	code, problem = setRestartCluster(admin, restartCluster{Connection: connection, On: true, KeyName: "DATABASE_URL", MostPerHour: 1})
	want("another setting as key", http.StatusBadRequest, code, problem, "RESTART_KEY_")
	code, problem = setRestartCluster(admin, restartCluster{Connection: connection, On: true, KeyName: "RESTART_KEY_SHOP", MostPerHour: 2})
	want("the cluster", http.StatusOK, code, problem, "")
	_, code, problem = try(reader)
	want("a reader asks", http.StatusForbidden, code, problem, "write access")

	id, code, problem := try(admin)
	want("ask", http.StatusOK, code, problem, "")
	_, code, problem = try(second)
	want("ask twice", http.StatusConflict, code, problem, "already waiting")
	code, problem = decideRestart(context.Background(), admin, id, true)
	want("approve my own", http.StatusForbidden, code, problem, "Another person")
	code, problem = decideRestart(context.Background(), reader, id, true)
	want("a reader approves", http.StatusNotFound, code, problem, "")
	if patches() != 0 {
		t.Fatal("something was sent without an approval")
	}
	token := generateToken(second)
	code, _ = postJSON(clusterRestartHandler, http.MethodPost, fmt.Sprintf("/api/devops/k8s-restarts/%d/approve", id), token, "127.0.0.1", nil)
	want("approve", http.StatusOK, code, "", "")
	state := func(id int) string { return readOne[string](t, `SELECT state FROM restart_runs WHERE id = $1`, id) }
	waitFor(t, 5*time.Second, "the restart to end", func() bool { return state(id) == "done" })
	if patches() != 1 || readOne[int](t, `SELECT COUNT(*) FROM restart_runs WHERE id = $1 AND asked_by = $2 AND decided_by = $3 AND result LIKE 'All 2%'`, id, admin, second) != 1 {
		t.Error("the record is not complete")
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM admin_audit_log WHERE resource_type = 'cluster_restart' AND resource_id = $1`, fmt.Sprint(id)); n != 3 {
		t.Errorf("%d lines in the audit log", n)
	}
	code, problem = decideRestart(context.Background(), second, id, true)
	want("approve twice", http.StatusConflict, code, problem, "not waiting")

	// The workload changed after the request.
	id, _, _ = try(admin)
	practice.Lock()
	practice.generation++
	practice.Unlock()
	code, problem = decideRestart(context.Background(), second, id, true)
	want("changed since", http.StatusConflict, code, problem, "changed after")
	code, problem = decideRestart(context.Background(), second, id, false)
	want("refuse", http.StatusOK, code, problem, "")

	// A failed run says so.
	practice.Lock()
	practice.observed, practice.refuse = practice.generation, true
	practice.Unlock()
	id, _, _ = try(admin)
	code, problem = decideRestart(context.Background(), second, id, true)
	want("the cluster refuses", http.StatusOK, code, problem, "")
	if got := readOne[string](t, `SELECT state || ' ' || result FROM restart_runs WHERE id = $1`, id); !strings.HasPrefix(got, "failed") || !strings.Contains(got, "the key may not do this") {
		t.Errorf("a refused restart: %s", got)
	}

	// Two started within the hour, so the third is refused, also when two people approve at the same moment.
	practice.Lock()
	practice.refuse = false
	practice.Unlock()
	id, _, _ = try(admin)
	code, problem = decideRestart(context.Background(), second, id, true)
	want("over the limit", http.StatusConflict, code, problem, "limit of 2")
	mustExec(t, `UPDATE restart_clusters SET most_per_hour = 3`)
	practice.Lock()
	practice.stuck = true
	practice.Unlock()
	third := addPerson(t, "restart.third", "restart-third-1", "admin")
	before, passed := patches(), make(chan int, 2)
	for _, person := range []int{second, third} {
		go func() { code, _ := decideRestart(context.Background(), person, id, true); passed <- code }()
	}
	if a, b := <-passed, <-passed; a+b != http.StatusOK+http.StatusConflict || patches() != before+1 {
		t.Errorf("two approvals at once: %d %d, %d sent", a, b, patches()-before)
	}
	waitFor(t, 6*time.Second, "the stuck restart to end", func() bool { return state(id) == "failed" })

	// Off means off, also for a request that waits.
	mustExec(t, `UPDATE restart_clusters SET most_per_hour = 20`)
	practice.Lock()
	practice.observed = practice.generation
	practice.Unlock()
	id, _, _ = try(admin)
	if code, problem = setRestartSwitch(admin, false); code != http.StatusOK {
		t.Fatal(problem)
	}
	code, problem = decideRestart(context.Background(), second, id, true)
	want("off", http.StatusConflict, code, problem, "turned off")
	if code, problem = setRestartSwitch(admin, true); code != http.StatusOK {
		t.Fatal(problem)
	}
	mustExec(t, `UPDATE project_k8s_connections SET cluster_endpoint = 'https://elsewhere.example.com' WHERE id = $1`, connection)
	code, problem = decideRestart(context.Background(), second, id, true)
	want("the address changed", http.StatusConflict, code, problem, "address of this cluster changed")
	mustExec(t, `UPDATE restart_runs SET asked_at = NOW() - INTERVAL '2 hours' WHERE id = $1`, id)
	code, list := postJSON(clusterRestartHandler, http.MethodGet, "/api/devops/k8s-restarts", token, "127.0.0.1", nil)
	if code != http.StatusOK || state(id) != "late" || len(list["runs"].([]any)) == 0 {
		t.Errorf("an old request: %d %s", code, state(id))
	}
	if code, list = postJSON(clusterRestartHandler, http.MethodGet, "/api/devops/k8s-restarts", generateToken(reader), "127.0.0.1", nil); code != http.StatusOK || len(list["may_ask"].([]any)) != 0 || strings.Contains(fmt.Sprint(list), "RESTART_KEY_") {
		t.Errorf("a reader sees: %d %v", code, list)
	}
}
