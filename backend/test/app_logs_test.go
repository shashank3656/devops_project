package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPersonalDetailsAreHidden(t *testing.T) {
	key := practiceKeys.Replace("sk_live_{{stripe}}")
	for name, c := range map[string]struct{ text, gone, kept string }{
		"email":           {"order 4821 failed for mia.long+shop@example.co.uk", "mia.long", "order 4821 failed for"},
		"email in a link": {"GET /reset?mail=mia%40example.com 500", "mia%40", "500"},
		"key":             {"paying with " + key, "ZkT2vNcRb", "paying with"},
		"password":        {`login {"user":"u1","password":"hunter2 long"} failed`, "hunter2", `"user":"u1"`},
		"escaped":         {`body {\"password\":\"hunter2\",\"n\":1}`, "hunter2", "body"},
		"short setting":   {"DB_PASSWORD=abc123 host=db", "abc123", "host=db"},
		"bearer":          {"Authorization: Bearer abc.def-123456", "abc.def", "Authorization"},
		"sign-in key":     {"got eyJhbGciOiJI.eyJzdWIiOiIx.c2lnbmF0", "eyJzdWI", "got"},
		"address":         {"postgres://app:pw@10.0.0.4/shop refused", "pw@", "10.0.0.4"},
		"card":            {"card 4242 4242 4242 4242 declined", "4242", "declined"},
		"phone":           {"text sent to +49 170 1234567", "1234567", "text sent to"},
		"visitor":         {"request from 93.184.216.34 took 20ms", "93.184", "took 20ms"},
		"number":          {"ssn 123-45-6789 is wrong", "123-45", "is wrong"},
		"loose key":       {"value Zm9vYmFyQmF6cXV4MTIzNDU2Nzg5MGFiY2RlZkdISg== used", "Zm9vYmFy", "used"},
		"cookie":          {"Cookie: sid=9f8e7d6c5b", "9f8e7d", "Cookie"},
	} {
		got := cleanLogLine(c.text)
		if strings.Contains(got, c.gone) || !strings.Contains(got, c.kept) {
			t.Errorf("%s: %s", name, got)
		}
	}
	for _, plain := range []string{"connect to 10.2.3.4:5432 timed out after 30000 ms", "commit 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b deployed", "2026-12-27T10:11:12.123Z order 1234567890123 not found", "at /app/src/orders/service/checkout/payment.js:12:5"} {
		if got := cleanLogLine(plain); got != plain {
			t.Errorf("too much is hidden: %s", got)
		}
	}
	long := strings.Repeat("a b ", 300) + key
	if got := cleanLogLine(long); len(got) > logLongestLine+3 || strings.Contains(got, "sk_live") {
		t.Errorf("a long line: %d", len(got))
	}
}

// logTool answers as Loki and Tempo do.
func logTool(t *testing.T, at time.Time, asked *[]*http.Request) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r)
		if r.Header.Get("Authorization") != "Bearer read-only-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		query := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/api/search") {
			_, _ = fmt.Fprintf(w, `{"traces":[{"traceID":"abc1","rootServiceName":"checkout","rootTraceName":"POST /pay/mia@example.com","startTimeUnixNano":"%d","durationMs":812}]}`, at.UnixNano())
			return
		}
		from, _ := strconv.ParseInt(query.Get("start"), 10, 64)
		values := [][]string{}
		if strings.Contains(query.Get("query"), `"checkout"`) {
			if from < at.UnixNano() {
				values = append(values, []string{strconv.FormatInt(at.Add(-time.Minute).UnixNano(), 10), "started for mia@example.com"})
			} else {
				values = append(values, []string{strconv.FormatInt(at.Add(time.Second).UnixNano(), 10), "ERROR paying with " + practiceKeys.Replace("sk_live_{{stripe}}")})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"result": []any{map[string]any{"stream": map[string]string{"app": "checkout"}, "values": values}}}})
	}))
	before := logClient
	logClient = server.Client()
	t.Cleanup(func() { logClient = before; server.Close() })
	return server.URL
}

func TestReadLogs(t *testing.T) {
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	asked := []*http.Request{}
	address := logTool(t, at, &asked)
	t.Setenv("LOG_KEY_SHOP", "read-only-1")
	source := logSource{LogsAddress: address, LogsKey: "LOG_KEY_SHOP", LogsQuery: `{app="{service}"}`, TracesAddress: address, TracesKey: "LOG_KEY_SHOP"}
	place := logPlace{Service: "checkout", At: at}
	lines, err := source.readLines(place)
	if err != nil || len(lines) != 2 || !lines[0].At.Before(lines[1].At) || lines[1].Level != "error" {
		t.Fatalf("%v %+v", err, lines)
	}
	if text := linesForModel(lines, at); strings.Contains(text, "mia@") || strings.Contains(text, "sk_live") || !strings.Contains(text, "ERROR") {
		t.Errorf("the model would see: %s", text)
	}
	for _, r := range asked {
		if r.Method != http.MethodGet {
			t.Errorf("the tool must only be read: %s", r.Method)
		}
	}
	failed, err := source.readFailedRequests(place)
	if err != nil || len(failed) != 1 || failed[0].Millis != 812 || strings.Contains(failed[0].Name, "mia") {
		t.Errorf("%v %+v", err, failed)
	}
	t.Setenv("LOG_KEY_SHOP", "wrong")
	if _, err := source.readLines(place); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Errorf("a refused key: %v", err)
	}
	t.Setenv("DATABASE_URL", "postgres://x")
	source.LogsKey = "DATABASE_URL"
	n := len(asked)
	if _, err := source.readLines(place); err == nil || len(asked) != n {
		t.Error("another setting of the server can be sent to the tool")
	}
}

func TestLogsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "app_logs")
	boss := addPerson(t, "logs.boss", "logs-boss-pass-1", "admin")
	outsider := addPerson(t, "logs.outsider", "logs-outsider-1", "user")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Log shop', 'LOGSHOP') RETURNING id`)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	asked := []*http.Request{}
	address := logTool(t, at, &asked)
	t.Setenv("LOG_KEY_SHOP", "read-only-1")
	place := logPlace{Kind: "request_incident", ID: 7, ProjectID: project, Service: "checkout", At: at}
	view := func(userID int, place logPlace, query string) (int, map[string]any) {
		return postJSON(func(w http.ResponseWriter, r *http.Request) { serveLogs(w, r, userID, place) }, http.MethodGet, "/logs"+query, "", "127.0.0.1", nil)
	}
	if status, got := view(boss, place, ""); status != http.StatusOK || !strings.Contains(fmt.Sprint(got["why"]), "No log tool") {
		t.Errorf("not connected: %d %v", status, got)
	}
	source := logSource{ProjectID: project, LogsAddress: "https://logs.example.com", LogsKey: "LOG_KEY_SHOP", LogsQuery: `{app="{service}"}`}
	for name, bad := range map[string]logSource{
		"open address":  {ProjectID: project, LogsAddress: "http://logs.example.com", LogsKey: "LOG_KEY_SHOP", LogsQuery: source.LogsQuery},
		"other setting": {ProjectID: project, LogsAddress: source.LogsAddress, LogsKey: "DATABASE_URL", LogsQuery: source.LogsQuery},
		"no service":    {ProjectID: project, LogsAddress: source.LogsAddress, LogsKey: "LOG_KEY_SHOP", LogsQuery: `{app="x"}`},
	} {
		if saveLogSource(boss, bad) == "" {
			t.Errorf("%s was saved", name)
		}
	}
	if problem := saveLogSource(boss, source); problem != "" {
		t.Fatal(problem)
	}
	mustExec(t, `UPDATE log_sources SET logs_address = $1 WHERE project_id = $2`, address, project)
	status, got := view(boss, place, "")
	raw := fmt.Sprint(got)
	if lines, _ := got["lines"].([]any); status != http.StatusOK || len(lines) != 2 || strings.Contains(raw, "mia@") || strings.Contains(raw, "sk_live") {
		t.Errorf("%d %s", status, raw)
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM admin_audit_log WHERE action = 'logs_viewed' AND admin_user_id = $1`, boss); n != 1 {
		t.Errorf("%d views are recorded", n)
	}
	before := len(asked)
	if status, _ := view(outsider, place, ""); status != http.StatusForbidden || len(asked) != before {
		t.Errorf("an outsider got %d", status)
	}
	other := place
	other.Service = "unknown-service"
	if _, got := view(boss, other, ""); !strings.Contains(fmt.Sprint(got["why"]), "no lines") {
		t.Errorf("missing lines: %v", got)
	}
	mustExec(t, `ALTER TABLE admin_audit_log RENAME TO audit_away`)
	before = len(asked)
	if status, _ := view(boss, place, ""); status != http.StatusInternalServerError || len(asked) != before {
		t.Errorf("a view that is not recorded: %d", status)
	}
}
