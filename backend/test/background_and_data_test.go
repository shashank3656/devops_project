package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Ignored database errors hide lost data. This number may only go down.
const ignoredDatabaseErrors = 227

func backendSource(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Builder{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		all.Write(raw)
	}
	return all.String()
}

func TestSourceRules(t *testing.T) {
	source := backendSource(t)
	if n := len(regexp.MustCompile(`_, _ = (DB\.Exec|execContext|tx\.Exec)`).FindAllString(source, -1)); n > ignoredDatabaseErrors {
		t.Errorf("%d database errors are thrown away, at most %d are allowed. Report the new one", n, ignoredDatabaseErrors)
	}
	for _, call := range []string{"http.DefaultClient.", "http.Get(", "http.Post(", "http.PostForm(", "http.ListenAndServe("} {
		if strings.Contains(source, call) {
			t.Errorf("%s has no time limit. Use httpClient", call)
		}
	}
	for _, match := range regexp.MustCompile(`FireOutboundWebhooks\("([^"]+)"`).FindAllStringSubmatch(source, -1) {
		if !slices.ContainsFunc(outboundWebhookEvents, func(e webhookEventChoice) bool { return e.ID == match[1] }) {
			t.Errorf("the event %s is sent but cannot be chosen", match[1])
		}
	}
}

func TestWebhookAddressRules(t *testing.T) {
	for address, allowed := range map[string]bool{
		"https://hooks.example.com/a": true, "http://93.184.216.34/x": true,
		"https://localhost/x": false, "http://127.0.0.1:8080": false, "http://10.1.2.3/": false, "http://169.254.169.254/latest": false,
		"http://[::1]/": false, "http://100.64.1.1/": false, "http://backend/": false, "http://db.internal/": false,
		"http://kubernetes.default.svc.cluster.local/": false, "ftp://example.com": false, "https://user:pass@example.com": false, "": false,
	} {
		if err := checkWebhookAddress(address); (err == nil) != allowed {
			t.Errorf("%q: %v", address, err)
		}
	}
	// A public name that points inside is stopped when the connection opens.
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("an internal address was called") }))
	defer server.Close()
	if resp, err := webhookClient.Get(server.URL); err == nil {
		_ = resp.Body.Close()
		t.Error("the internal address answered")
	} else if withoutAddress(err).Error() == err.Error() {
		t.Error("the error still names the address")
	}
}

func TestWebhookDelivery(t *testing.T) {
	t.Setenv("WEBHOOK_ALLOWED_INTERNAL_HOSTS", "127.0.0.1")
	before := webhookClient.Timeout
	webhookClient.Timeout = 300 * time.Millisecond
	t.Cleanup(func() { webhookClient.Timeout = before })
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/silent" {
			<-stop
			return
		}
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("X-Webhook-Signature") != buildWebhookSignature("s3", body) || r.Header.Get("X-Webhook-Event") != "test" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	defer close(stop)
	if err := postWebhook(WebhookJob{URL: server.URL, Event: "test", Secret: "s3", Payload: map[string]any{"a": 1}}); err != nil {
		t.Fatal(err)
	}
	if err := postWebhook(WebhookJob{URL: server.URL, Event: "test", Secret: "other"}); err == nil || webhookProblem(err) != "The other side answered with status 401." {
		t.Fatal(err)
	}
	started := time.Now()
	err := postWebhook(WebhookJob{URL: server.URL + "/silent"})
	if err == nil || time.Since(started) > 3*time.Second || webhookProblem(err) != "The other side did not answer in time." {
		t.Fatalf("%v after %s", err, time.Since(started))
	}
}

func TestWebhookSecretsStayOutOfMessages(t *testing.T) {
	t.Setenv("SESSION_SECRET", "a-long-enough-secret-for-the-tests")
	raw, err := json.Marshal(WebhookJob{URL: "https://a.example", Secret: "hidden-value"})
	if err != nil || strings.Contains(string(raw), "hidden-value") {
		t.Fatalf("%s %v", raw, err)
	}
	clean, changed := withoutWebhookSecret(`{"url":"https://a.example","event":"approved","secret":"hidden-value","payload":{"x":1}}`, func(string) int { return 7 })
	var job WebhookJob
	if err := json.Unmarshal([]byte(clean), &job); err != nil || !changed || strings.Contains(clean, "hidden-value") || job.WebhookID != 7 || job.Event != "approved" {
		t.Fatalf("%s %v", clean, err)
	}
	sealed, err := sealWebhookSecret("hidden-value")
	if err != nil || strings.Contains(sealed, "hidden-value") || readableWebhookSecret(sealed) != "hidden-value" || readableWebhookSecret("older plain") != "older plain" {
		t.Fatalf("%s %v", sealed, err)
	}
	if _, err := checkWebhookEvents("approved,nothing"); err == nil {
		t.Error("an unknown event was accepted")
	}
	if events, err := checkWebhookEvents(" approved, watch.failed ,approved"); err != nil || events != "approved,watch.failed" {
		t.Errorf("%q %v", events, err)
	}
}

func TestRequestLimits(t *testing.T) {
	handler := withRequestLimits(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		flusher := http.NewResponseController(w)
		for range 3 { // A live answer stays open after the body was read.
			_, _ = fmt.Fprintf(w, "%d ", len(body))
			_ = flusher.Flush()
			time.Sleep(20 * time.Millisecond)
		}
		if r.Context().Err() != nil {
			t.Error("the answer was cut")
		}
	}))
	server := httptest.NewUnstartedServer(handler)
	server.Config = newServer("", handler)
	server.Start()
	defer server.Close()
	send := func(path, kind string, size int, chunked bool) (int, string) {
		var body io.Reader = strings.NewReader(strings.Repeat("x", size))
		if chunked {
			body = io.MultiReader(body)
		}
		resp, err := http.DefaultClient.Post(server.URL+path, kind, body)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	if code, body := send("/api/request", "application/json", 10, false); code != 200 || body != "10 10 10 " {
		t.Errorf("small: %d %q", code, body)
	}
	if code, body := send("/api/request", "application/json", 2<<20, false); code != 413 || !strings.Contains(body, "too large") {
		t.Errorf("large: %d %q", code, body)
	}
	if code, _ := send("/api/request", "application/json", 2<<20, true); code != 400 {
		t.Errorf("large without a length: %d", code)
	}
	for path, kind := range map[string]string{"/api/webhooks/ci": "application/json", "/api/security/vuln-agent/jobs/1/results": "application/json", "/api/devops/documents": "multipart/form-data; boundary=x"} {
		if code, _ := send(path, kind, 7<<20, false); code != 200 {
			t.Errorf("%s: %d", path, code)
		}
	}
}

func TestOneBadAlertDoesNotStopTheOthers(t *testing.T) {
	useFakeDB(t)
	before, secret := saveAlert, AlertWebhookSecret
	AlertWebhookSecret = "alert-secret"
	t.Cleanup(func() { saveAlert, AlertWebhookSecret = before, secret })
	saved := []string{}
	saveAlert = func(event parsedAlertEvent) (*requestIncident, string, error) {
		if strings.Contains(event.Title, "three") {
			return nil, "", errors.New("bad row")
		}
		saved = append(saved, event.Title)
		return nil, "silenced", nil
	}
	alerts := []map[string]any{}
	for _, name := range []string{"one", "two", "three", "four", "five"} {
		alerts = append(alerts, map[string]any{"status": "firing", "fingerprint": name, "labels": map[string]string{"alertname": name}, "annotations": map[string]string{"summary": name}})
	}
	raw, _ := json.Marshal(map[string]any{"status": "firing", "version": "4", "receiver": "x", "alerts": alerts})
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/alerts", strings.NewReader(string(raw)))
	req.Header.Set("X-CI-Secret", "alert-secret")
	rec := httptest.NewRecorder()
	alertWebhookHandler(rec, req)
	var answer struct {
		Status  string        `json:"status"`
		Results []alertResult `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec.Code != 500 || len(saved) != 4 || len(answer.Results) != 5 || answer.Results[2].Result != "failed" || answer.Results[4].Result != "silenced" || strings.Contains(rec.Body.String(), "bad row") {
		t.Fatalf("%d saved=%v %s", rec.Code, saved, rec.Body)
	}
}

func mustExec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := DB.Exec(query, args...); err != nil {
		t.Fatalf("%v: %s", err, query)
	}
}

func readOne[T any](t *testing.T, query string, args ...any) T {
	t.Helper()
	var value T
	if err := DB.QueryRow(query, args...).Scan(&value); err != nil {
		t.Fatalf("%v: %s", err, query)
	}
	return value
}

func TestTablesAgainstPostgres(t *testing.T) {
	useFullSchema(t, "tables_test")
	if len(oldTableFailures) > 0 {
		t.Errorf("older table changes failed on an empty database:\n%s", strings.Join(oldTableFailures, "\n"))
	}
	columns := func() string {
		return readOne[string](t, `SELECT STRING_AGG(table_name || '.' || column_name || ':' || data_type, ',' ORDER BY table_name, column_name) FROM information_schema.columns WHERE table_schema = CURRENT_SCHEMA()`)
	}
	first := columns()
	if err := withSchemaLock(prepareSchema); err != nil {
		t.Fatal(err)
	}
	if columns() != first {
		t.Error("a second start changed the tables again")
	}
}

func TestMessagesAgainstPostgres(t *testing.T) {
	useFullSchema(t, "messages_test")
	t.Setenv("SESSION_SECRET", "a-long-enough-secret-for-the-tests")
	before := deliverMessage
	t.Cleanup(func() { deliverMessage = before })
	var sent atomic.Int32
	deliverMessage = func(outboundMessage) error { sent.Add(1); time.Sleep(5 * time.Millisecond); return nil }
	for range 20 {
		enqueueJob("webhook", WebhookJob{URL: "https://a.example", Event: "approved", Secret: "hidden-value"})
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM outbound_messages WHERE state = 'waiting' AND payload NOT LIKE '%hidden-value%'`); n != 20 {
		t.Fatalf("saved %d", n)
	}
	// Two workers at once send each message once.
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for range 10 {
				if _, err := sendWaitingMessages(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if sent.Load() != 20 || readOne[int](t, `SELECT COUNT(*) FROM outbound_messages WHERE state = 'sent' AND payload = ''`) != 20 {
		t.Fatalf("sent %d times", sent.Load())
	}
	// A worker that stops after it claimed a message: another one sends it once.
	sent.Store(0)
	enqueueJob("webhook", WebhookJob{URL: "https://a.example"})
	if claimed, err := claimMessages(); err != nil || len(claimed) != 1 {
		t.Fatalf("%v %v", claimed, err)
	}
	if n, _ := sendWaitingMessages(); n != 0 {
		t.Fatal("a claimed message was taken")
	}
	mustExec(t, `UPDATE outbound_messages SET sending_until = NOW() - INTERVAL '1 second' WHERE state = 'sending'`)
	for range 3 {
		if _, err := sendWaitingMessages(); err != nil {
			t.Fatal(err)
		}
	}
	if sent.Load() != 1 {
		t.Fatalf("sent %d times after the restart", sent.Load())
	}
	// A clean stop hands it back at once.
	enqueueJob("webhook", WebhookJob{URL: "https://a.example"})
	if _, err := claimMessages(); err != nil {
		t.Fatal(err)
	}
	handBackMessages()
	if n, _ := sendWaitingMessages(); n != 1 {
		t.Fatal("the message was not handed back")
	}
	// Three failures, then a person decides.
	deliverMessage = func(outboundMessage) error { return errors.New("down") }
	enqueueJob("webhook", WebhookJob{URL: "https://b.example", Event: "approved"})
	for range 5 {
		if _, err := sendWaitingMessages(); err != nil {
			t.Fatal(err)
		}
		mustExec(t, `UPDATE outbound_messages SET next_try_at = NOW()`)
	}
	if tries := readOne[int](t, `SELECT tries FROM outbound_messages WHERE state = 'failed'`); tries != 3 {
		t.Fatalf("tries %d", tries)
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM ops_delivery_failures WHERE target = 'https://b.example' AND status = 'open'`); n != 1 {
		t.Fatalf("failures %d", n)
	}
	// Old copies are cleaned, waiting ones stay.
	mustExec(t, `UPDATE outbound_messages SET created_at = NOW() - INTERVAL '100 days', finished_at = CASE WHEN state = 'sent' THEN NOW() - INTERVAL '100 days' ELSE finished_at END`)
	mustExec(t, `INSERT INTO github_logs (event_type, message, created_at) VALUES ('old', 'x', NOW() - INTERVAL '91 days'), ('new', 'x', NOW())`)
	mustExec(t, `INSERT INTO admin_audit_log (action, resource_type, created_at) VALUES ('old', 'x', NOW() - INTERVAL '900 days')`)
	removeOldEvents()
	if a, b, c := readOne[int](t, `SELECT COUNT(*) FROM outbound_messages`), readOne[int](t, `SELECT COUNT(*) FROM github_logs`), readOne[int](t, `SELECT COUNT(*) FROM admin_audit_log WHERE action = 'old'`); a != 1 || b != 1 || c != 1 {
		t.Fatalf("after cleaning: %d %d %d", a, b, c)
	}
}

func TestStoppedWorkAgainstPostgres(t *testing.T) {
	useFullSchema(t, "stopped_work")
	mustExec(t, `INSERT INTO vuln_repositories (id, owner, name) VALUES (1, 'acme', 'shop')`)
	mustExec(t, `INSERT INTO vuln_scan_jobs (id, repo_id, state, started_at, heartbeat_at) VALUES
		(1, 1, 'running', NOW() - INTERVAL '20 minutes', NOW() - INTERVAL '10 minutes'),
		(2, 1, 'running', NOW() - INTERVAL '20 minutes', NOW()),
		(3, 1, 'running', NOW() - INTERVAL '20 minutes', NULL),
		(4, 1, 'running', NOW() - INTERVAL '3 hours', NULL)`)
	recoverStoppedWork()
	states := func() string {
		return readOne[string](t, `SELECT STRING_AGG(state || stops, ',' ORDER BY id) FROM vuln_scan_jobs`)
	}
	if got := states(); got != "queued1,running0,running0,queued1" {
		t.Fatal(got)
	}
	for range 3 {
		mustExec(t, `UPDATE vuln_scan_jobs SET state = 'running', heartbeat_at = NOW() - INTERVAL '1 hour' WHERE id = 1 AND state = 'queued'`)
		recoverStoppedWork()
	}
	if got := states(); got != "failed3,running0,running0,queued1" {
		t.Fatal(got)
	}
	// A clean stop hands back what this copy was doing.
	finish := startWork(scanWork, 3)
	handBackWork()
	finish()
	if got := states(); got != "failed3,running0,queued0,queued1" {
		t.Fatal(got)
	}
}

func TestSecretsAndAlertsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "secrets_alerts")
	t.Setenv("SESSION_SECRET", "a-long-enough-secret-for-the-tests")
	mustExec(t, `INSERT INTO inbound_webhook_sources (kind, name, secret) VALUES ('alert', 'old alerts', 'plain-alert'), ('status', 'aws', 'plain-status')`)
	mustExec(t, `INSERT INTO outbound_webhooks (id, url, secret, events) VALUES (41, 'https://a.example/x', 'plain-out', 'approved')`)
	mustExec(t, `INSERT INTO ops_delivery_failures (job_type, payload, error_message) VALUES ('webhook', '{"url":"https://a.example/x","secret":"plain-out","payload":{}}', 'x')`)
	for range 2 { // Running it again changes nothing.
		tx, err := DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err := sealSavedWebhookSecrets(tx); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if n := readOne[int](t, `SELECT (SELECT COUNT(*) FROM inbound_webhook_sources WHERE secret LIKE 'plain%') + (SELECT COUNT(*) FROM outbound_webhooks WHERE secret LIKE 'plain%') + (SELECT COUNT(*) FROM ops_delivery_failures WHERE payload LIKE '%plain-out%')`); n != 0 {
		t.Fatalf("%d secrets are still readable", n)
	}
	if _, ok := matchedInboundConnection(inboundKindAlert, http.Header{"X-Ci-Secret": {"plain-alert"}}, nil); !ok {
		t.Error("an existing webhook stopped working")
	}
	if inboundWebhookSecretValid("plain-alert") || !inboundWebhookSecretValid("plain-status") {
		t.Error("outside status takes the wrong webhook")
	}
	if saved, err := getOutboundWebhook(41); err != nil || saved == nil || saved.Secret != "plain-out" {
		t.Fatalf("%+v %v", saved, err)
	}
	if payload := readOne[string](t, `SELECT payload FROM ops_delivery_failures`); !strings.Contains(payload, `"webhook_id":41`) {
		t.Error(payload)
	}

	// The same alert many times at the same moment opens one incident.
	event := parsedAlertEvent{Source: "grafana", Fingerprint: "cpu", Title: "CPU", Severity: "medium", Status: "firing", Service: "shop", Environment: "dev"}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, _, err := upsertAlertIncident(event); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n, seen := readOne[int](t, `SELECT COUNT(*) FROM request_incidents WHERE fingerprint = 'cpu'`), readOne[int](t, `SELECT MAX(occurrence_count) FROM request_incidents WHERE fingerprint = 'cpu'`); n != 1 || seen != 6 {
		t.Fatalf("%d incidents, seen %d times", n, seen)
	}
	mustExec(t, `UPDATE request_incidents SET status = 'resolved' WHERE fingerprint = 'cpu'`)
	if _, action, err := upsertAlertIncident(event); err != nil || action != "created" {
		t.Fatalf("%s %v", action, err)
	}
	// Copies from before are closed when the rule is added.
	mustExec(t, `DROP INDEX idx_request_incidents_one_open`)
	mustExec(t, `INSERT INTO request_incidents (severity, status, escalation_level, source, alert_source, fingerprint, last_seen_at) VALUES ('low', 'open', 'monitoring', 'alert', 'x', 'two', NOW() - INTERVAL '1 day'), ('low', 'open', 'monitoring', 'alert', 'X', 'two', NOW())`)
	mustExec(t, schemaSteps[8].SQL)
	if got := readOne[string](t, `SELECT STRING_AGG(status, ',' ORDER BY id) FROM request_incidents WHERE fingerprint = 'two'`); got != "closed,open" {
		t.Fatal(got)
	}
}

func TestAccessNeedsAnAuditEntryAgainstPostgres(t *testing.T) {
	useFullSchema(t, "audit_first")
	person := addPerson(t, "maker", "a-long-password", "viewer")
	if err := recordedAccessChange(&person, "user_role_update", "user", "1", "", func() error { return UpdateUserRole(person, "admin") }); err != nil {
		t.Fatal(err)
	}
	mustExec(t, `ALTER TABLE admin_audit_log RENAME TO audit_away`)
	err := recordedAccessChange(&person, "user_role_update", "user", "1", "", func() error { return UpdateUserRole(person, "viewer") })
	if role := readOne[string](t, `SELECT role FROM users WHERE id = $1`, person); err == nil || role != "admin" {
		t.Fatalf("the role changed without an entry: %s %v", role, err)
	}
}

func TestManyIncidentsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "many_incidents")
	mustExec(t, `INSERT INTO request_incidents (incident_number, severity, status, escalation_level, source, summary, updated_at)
		SELECT 'INC' || LPAD(n::text, 7, '0'), 'low', CASE WHEN n % 10 = 0 THEN 'open' ELSE 'closed' END, 'monitoring', 'manual', 'x', NOW() - n * INTERVAL '1 minute' FROM GENERATE_SERIES(1, 10000) n`)
	mustExec(t, `ANALYZE request_incidents`)
	quick := func(name string, limit time.Duration, run func()) {
		started := time.Now()
		run()
		if took := time.Since(started); took > limit {
			t.Errorf("%s took %s", name, took)
		}
	}
	quick("count", 200*time.Millisecond, func() {
		if n, err := countOpenIncidentsFor(authzSubject{ReadAll: true}); err != nil || n != 1000 {
			t.Errorf("open: %d %v", n, err)
		}
	})
	quick("one incident", 200*time.Millisecond, func() {
		if item, err := findIncidentByNumber("inc0000042"); err != nil || item == nil || item.IncidentNumber != "INC0000042" {
			t.Errorf("%v %v", item, err)
		}
	})
	items, closed, err := listIncidentsForRequest(httptest.NewRequest("GET", "/x?closed=50", nil))
	if err != nil || len(items) != 1050 || closed != 9000 {
		t.Fatalf("%d %d %v", len(items), closed, err)
	}
	all, _, err := listIncidentsForRequest(httptest.NewRequest("GET", "/x", nil))
	if err != nil || len(all) != 10000 {
		t.Fatalf("%d %v", len(all), err)
	}
}

func TestOneWorkerGetsAJobAgainstPostgres(t *testing.T) {
	useFullSchema(t, "one_worker")
	mustExec(t, `INSERT INTO projects (id, name, code) VALUES (10, 'shop', 'shop')`)
	mustExec(t, `INSERT INTO outbox_records (id, project_id, organization_id, idempotency_key, name, envelope_id) VALUES (1, 10, $1, 'k', 'n', 'e')`, pilotOrganizationID)
	mustExec(t, `INSERT INTO jobs (id, record_id, project_id, organization_id, environment, state) VALUES (7, 1, 10, $1, 'dev', $2)`, pilotOrganizationID, jobStateQueued)
	var won atomic.Int32
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Go(func() {
			if _, err := claimJob(jobGrant(10, "operator"), 7, fmt.Sprintf("worker-%d", i), time.Now()); err == nil {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 || readOne[int](t, `SELECT COUNT(*) FROM job_attempts WHERE job_id = 7`) > 1 {
		t.Fatalf("%d workers got the job", won.Load())
	}
}

func TestOutsideStatusNeedsOnlyItsSecret(t *testing.T) {
	useFakeDB(t)
	t.Setenv("EXTERNAL_STATUS_INGRESS_SECRET", "status-secret")
	for _, path := range []string{"aws-health", "azure-service-health"} {
		for secret, want := range map[string]int{"": 401, "wrong-secret": 401, "status-secret": 400} { // 400: no provider was named
			req := httptest.NewRequest(http.MethodPost, "/api/devops/external-status/ingress/"+path, strings.NewReader("{}"))
			req.Header.Set("X-CI-Secret", secret)
			rec := httptest.NewRecorder()
			externalStatusHandler(rec, req)
			if rec.Code != want || (want == 400 && !strings.Contains(rec.Body.String(), "provider_id")) {
				t.Errorf("%s with %q: %d %s", path, secret, rec.Code, rec.Body)
			}
		}
	}
}
