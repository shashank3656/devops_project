package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// An empty database: every read finds nothing and every write succeeds.
type emptyConnector struct{}
type emptyConn struct{}
type emptyRows struct{}

func (emptyConnector) Connect(context.Context) (driver.Conn, error) { return emptyConn{}, nil }
func (emptyConnector) Driver() driver.Driver                        { return nil }
func (emptyConn) Prepare(string) (driver.Stmt, error)               { return nil, driver.ErrSkip }
func (emptyConn) Close() error                                      { return nil }
func (emptyConn) Begin() (driver.Tx, error)                         { return emptyConn{}, nil }
func (emptyConn) Commit() error                                     { return nil }
func (emptyConn) Rollback() error                                   { return nil }
func (emptyConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return emptyRows{}, nil
}
func (emptyConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(0), nil
}
func (emptyConn) CheckNamedValue(*driver.NamedValue) error { return nil }
func (emptyRows) Columns() []string                        { return nil }
func (emptyRows) Close() error                             { return nil }
func (emptyRows) Next([]driver.Value) error                { return io.EOF }

// Addresses that answer without a sign-in, and why. Add one only when a stranger may use it.
var openAddresses = map[string]string{
	"GET /health":                 "uptime check",
	"GET /ready":                  "uptime check",
	"GET /mcp":                    "names the tools; using one needs a sign-in",
	"GET /api/public/sso/options": "the sign-in page",

	"POST /api/auth/login":             "before sign-in",
	"POST /api/auth/signup":            "before sign-in",
	"GET /api/auth/oidc/start":         "before sign-in",
	"GET /api/auth/oidc/callback":      "before sign-in",
	"POST /api/auth/oidc/exchange":     "before sign-in",
	"POST /api/auth/forgot-password":   "before sign-in",
	"POST /api/auth/reset-password":    "before sign-in",
	"POST /api/auth/verify-2fa":        "before sign-in",
	"POST /api/auth/resend-2fa":        "before sign-in",
	"POST /api/verify-otp":             "before sign-in",
	"GET /api/verify-email":            "before sign-in",
	"POST /api/public/access-requests": "before sign-in",

	"GET /api/integrations/jira/oauth/callback": "Jira returns here with a one-time state",
	"POST /api/security/agent/enroll":           "needs a one-time token in the body",
	"POST /api/webhooks/inbox/1":                "needs the connection's signature",
	"POST /api/webhooks/monitoring-samples":     "needs a signature once the source is known",

	"POST /api/webhooks/jira": "needs Jira's signature once the site is known",
}

// Addresses that tell a stranger "not found" in place of "sign in". Each one checks the caller first.
var hiddenAddresses = []string{
	"/api/automation/rules", "/api/automation/rules/disable", "/api/automation/runs", "/api/automation/runs/retry",
	"/api/outbound-sync/deliver", "/api/outbound-sync/gate", "/api/outbound-sync/reconcile",
	"/api/reports/definitions", "/api/reports/drafts", "/api/reports/drafts/publish", "/api/reports/views",
	"/api/workspace", "/api/workspace/services", "/api/workspace/work",
	"/api/history/1",
}

// A real address under a path that ends in a slash, where "1" alone is not one.
var sampleAddresses = map[string]string{
	"/api/devops/prs/":             "/api/devops/prs/1/impact",
	"/api/devops/teams/":           "/api/devops/teams/1/members",
	"/api/me/teams/":               "/api/me/teams/1/members",
	"/api/security/agent/":         "/api/security/agent/enroll",
	"/api/devops/resource-context": "/api/devops/resource-context?kind=ticket&id=1",
}

func TestEveryAddressAsksWhoIsCalling(t *testing.T) {
	t.Setenv("CHATOPS_SECRET", "")
	t.Setenv("GITHUB_WEBHOOK_SECRET", "")
	t.Setenv("SLACK_SIGNING_SECRET", "")
	t.Setenv("TEAMS_OUTGOING_SECRET", "")
	secretBefore := CIWebhookSecret
	CIWebhookSecret = ""
	defer func() { CIWebhookSecret = secretBefore }()
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`HandleFunc\("([^"]+)"`).FindAllStringSubmatch(string(source), -1)
	if len(found) < 300 {
		t.Fatalf("found only %d addresses, so this test is not reading them all", len(found))
	}
	mux := http.NewServeMux()
	registerRoutes(mux)
	before := DB
	DB = sql.OpenDB(emptyConnector{})
	defer func() { DB = before }()

	used := map[string]bool{}
	for _, m := range found {
		target := m[1]
		if sample, ok := sampleAddresses[target]; ok {
			target = sample
		} else if strings.HasSuffix(target, "/") {
			target += "1"
		}
		refused, listed := false, slices.Contains(hiddenAddresses, target)
		if listed {
			used[target] = true
		}
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader("{}")).WithContext(ctx))
			cancel()
			if _, ok := openAddresses[method+" "+target]; ok {
				used[method+" "+target] = true
				listed = true
				continue
			}
			if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden {
				refused = true
			}
			if rec.Code < 400 && target != "/health" && target != "/ready" {
				t.Errorf("%s %s answers %d without a sign-in", method, target, rec.Code)
			}
		}
		if !refused && !listed {
			t.Errorf("%s never asks for a sign-in. Add an access check, or list it here with a reason", target)
		}
	}
	for address := range openAddresses {
		if !used[address] {
			t.Errorf("%s is listed as open but is not an address any more", address)
		}
	}
	for _, address := range hiddenAddresses {
		if !used[address] {
			t.Errorf("%s is listed but is not an address any more", address)
		}
	}
}

func TestLogListsAreGone(t *testing.T) {
	mux := http.NewServeMux()
	registerRoutes(mux)
	for _, path := range []string{"/api/logs/cloud", "/api/logs/github"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s answers %d, want 404", path, rec.Code)
		}
	}
}

func TestHistoryShowsOnlyWhatThePersonMaySee(t *testing.T) {
	cases := []struct {
		name    string
		viewer  int
		all     bool
		members []int
		asked   int
		wantID  int
		wantIn  []int
		ok      bool
	}{
		{name: "nobody signed in", viewer: 0},
		{name: "nobody signed in, naming an admin", viewer: 0, asked: 1},
		{name: "own requests", viewer: 7, members: []int{7}, wantID: 7, ok: true},
		{name: "naming yourself", viewer: 7, members: []int{7}, asked: 7, wantID: 7, ok: true},
		{name: "naming someone else", viewer: 7, members: []int{7}, asked: 8},
		{name: "manager", viewer: 7, members: []int{7, 8}, wantID: 7, wantIn: []int{7, 8}, ok: true},
		{name: "manager naming a teammate", viewer: 7, members: []int{7, 8}, asked: 8, wantID: 8, ok: true},
		{name: "manager naming an outsider", viewer: 7, members: []int{7, 8}, asked: 9},
		{name: "admin", viewer: 1, all: true, ok: true},
		{name: "admin naming a person", viewer: 1, all: true, asked: 8, wantID: 8, ok: true},
	}
	for _, c := range cases {
		id, in, ok := historyOwners(c.viewer, c.all, c.members, c.asked)
		if ok != c.ok || id != c.wantID || !slices.Equal(in, c.wantIn) {
			t.Errorf("%s: got %d %v %v", c.name, id, in, ok)
		}
	}
}

func TestAnUnrelatedPersonCannotOpenARequest(t *testing.T) {
	before := DB
	DB = sql.OpenDB(emptyConnector{})
	defer func() { DB = before }()
	owner, project := 7, 3
	for _, req := range []*PRRequest{nil, {ID: 1, CreatedBy: &owner}, {ID: 1, CreatedBy: &owner, ProjectID: &project}} {
		if callerCanOpenRequest(9, req) || callerCanOpenRequest(0, req) || canAcknowledgePRImpact(9, req) {
			t.Errorf("an unrelated person can open %+v", req)
		}
	}
	mine := &PRRequest{ID: 1, CreatedBy: &owner, ProjectID: &project}
	if !callerCanOpenRequest(owner, mine) {
		t.Error("the person who made the request cannot open it")
	}
	if canAcknowledgePRImpact(owner, mine) {
		t.Error("the requester can acknowledge their own risk")
	}
}

// useFakeDB answers every query with nothing found.
func useFakeDB(t *testing.T) {
	t.Helper()
	before := DB
	DB = sql.OpenDB(emptyConnector{})
	t.Cleanup(func() { DB = before })
}
