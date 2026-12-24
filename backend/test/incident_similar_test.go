package main

import (
	"strings"
	"testing"
	"time"
)

func pastCase(id int, service, category, summary string) pastIncident {
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, id)
	resolved := created.Add(95 * time.Minute)
	return pastIncident{requestIncident: requestIncident{ID: id, Service: service, Category: category, Summary: summary, Environment: "prod",
		Status: "resolved", StatusNote: "Rolled back.", CreatedAt: created}, ResolvedAt: &resolved}
}

// Twenty made-up past incidents. No production data.
func similarHistory() []pastIncident {
	return []pastIncident{
		pastCase(1, "checkout", "database", "Checkout timeouts, database connections exhausted"),
		pastCase(2, "checkout", "network", "TLS handshake failures on checkout ingress"),
		pastCase(3, "checkout", "software", "Checkout pods crash after deploy, out of memory"),
		pastCase(4, "payments", "database", "Payments replica lag growing"),
		pastCase(5, "payments", "software", "Card authorisation errors from payments provider"),
		pastCase(6, "payments", "network", "DNS lookup failures reaching the bank gateway"),
		pastCase(7, "search", "software", "Search index stale after nightly rebuild"),
		pastCase(8, "search", "hardware", "Search node disk full"),
		pastCase(9, "login", "software", "Login redirect loop after cookie change"),
		pastCase(10, "login", "network", "VPN outage blocks staff login"),
		pastCase(11, "orders", "software", "Order queue backlog, consumers stuck"),
		pastCase(12, "orders", "database", "Deadlocks writing to the orders table"),
		pastCase(13, "email", "software", "Password reset emails delayed"),
		pastCase(14, "email", "network", "SMTP relay refused connections"),
		pastCase(15, "reports", "software", "Monthly report export fails with memory error"),
		pastCase(16, "reports", "hardware", "Report worker disk full"),
		pastCase(17, "catalog", "software", "Catalog cache returns old prices"),
		pastCase(18, "catalog", "database", "Slow catalog queries after index dropped"),
		pastCase(19, "gateway", "network", "Load balancer health checks failing"),
		pastCase(20, "gateway", "software", "Rate limit blocks partner traffic"),
	}
}

func TestSimilarIncidentsFindAUsefulMatchInTheFirstThree(t *testing.T) {
	cases := []struct {
		service, category, summary string
		want                       int
	}{
		{"checkout", "database", "Database pool exhausted on checkout", 1},
		{"checkout", "", "Checkout certificate TLS handshake errors", 2},
		{"checkout", "software", "Memory climbing on checkout pods", 3},
		{"payments", "", "Replica lag on the payments database", 4},
		{"payments", "software", "Provider rejects card payments", 5},
		{"payments", "", "Cannot reach bank: DNS failure", 6},
		{"search", "", "Stale search results since index rebuild", 7},
		{"search", "hardware", "Node out of disk", 8},
		{"login", "", "Users stuck in redirect loop", 9},
		{"orders", "", "Consumers not draining the queue", 11},
		{"orders", "database", "Deadlock errors", 12},
		{"email", "", "Reset emails arriving late", 13},
		{"reports", "", "Export crashes: memory", 15},
		{"catalog", "", "Old prices shown from cache", 17},
		{"catalog", "database", "Queries slow", 18},
		{"gateway", "", "Health checks fail on the balancer", 19},
		{"billing", "", "Card authorisation errors at the provider", 5},
		{"gateway", "", "Partners throttled unexpectedly", 20},
		{"login", "", "Staff cannot sign in remotely", 10},
		{"email", "", "Mail provider unreachable", 14},
	}
	found := 0
	for _, tc := range cases {
		open := requestIncident{ID: 99, Service: tc.service, Category: tc.category, Summary: tc.summary, Environment: "prod", CreatedAt: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
		hit := false
		for _, match := range buildSimilarIncidents(open, similarHistory(), nil) {
			hit = hit || match.ID == tc.want
			if match.Why == "" {
				t.Fatalf("match without a reason: %+v", match)
			}
		}
		if hit {
			found++
		} else {
			t.Logf("missed: %s / %s", tc.service, tc.summary)
		}
	}
	t.Logf("useful match in the first three: %d of %d", found, len(cases))
	if found*100 < len(cases)*70 {
		t.Fatalf("only %d of %d found a useful match, need 70%%", found, len(cases))
	}
}

func TestSimilarIncidentsRanksTheSameAlertFirstAndHidesDismissed(t *testing.T) {
	past := similarHistory()
	past[7].Fingerprint, past[7].AlertSource = "disk-full", "grafana"
	open := requestIncident{ID: 99, Service: "checkout", Category: "database", Summary: "Database timeouts", Fingerprint: "disk-full", AlertSource: "grafana", CreatedAt: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	got := buildSimilarIncidents(open, past, nil)
	if len(got) < 2 || got[0].ID != 8 || got[0].Why != "Same alert" || got[0].MinutesToResolve == nil || *got[0].MinutesToResolve != 95 || got[0].RecoveryNote != "Rolled back." {
		t.Fatalf("matches = %+v", got)
	}
	for _, item := range buildSimilarIncidents(open, past, map[int]bool{8: true}) {
		if item.ID == 8 {
			t.Fatal("a dismissed match must not come back")
		}
	}
}

func TestSimilarIncidentsShowsNothingWhenTheMatchIsWeak(t *testing.T) {
	open := requestIncident{ID: 99, Service: "checkout", Summary: "Button colour is wrong", CreatedAt: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	if got := buildSimilarIncidents(open, similarHistory(), nil); len(got) != 0 {
		t.Fatalf("matches = %+v", got)
	}
	if got := buildSimilarIncidents(requestIncident{ID: 99}, similarHistory(), nil); len(got) != 0 {
		t.Fatalf("an empty incident matched: %+v", got)
	}
}

func TestKnownErrorNeedsAWorkaroundAndVisibleProject(t *testing.T) {
	linked, project := 5, 10
	open := requestIncident{ID: 99, Service: "checkout", Category: "database", Summary: "Database timeouts", ProblemID: &linked}
	problems := []problemRecord{
		{ID: 4, KnownError: true, Service: "checkout", Category: "database", Workaround: "Restart the pool.", ProjectID: &project, Environment: "dev"},
		{ID: 5, KnownError: true, Service: "other", Workaround: "Fail over.", ProjectID: &project, Environment: "dev"},
		{ID: 6, KnownError: true, Service: "checkout", Category: "database"},
	}
	if got := pickKnownError(open, problems); got == nil || got.ID != 5 || !strings.Contains(got.Why, "Linked") {
		t.Fatalf("known error = %+v", got)
	}
	open.ProblemID = nil
	if got := pickKnownError(open, problems); got == nil || got.ID != 4 {
		t.Fatalf("known error = %+v", got)
	}
	if got := pickKnownError(open, problems[2:]); got != nil {
		t.Fatalf("a known error with no workaround was shown: %+v", got)
	}
	if got := visibleProblems(workspaceActor("viewer", 11, []string{"dev"}), append([]problemRecord{}, problems...)); len(got) != 0 {
		t.Fatalf("problems from another project were shown: %+v", got)
	}
	if got := visibleProblems(workspaceActor("viewer", 10, []string{"dev"}), append([]problemRecord{}, problems[:2]...)); len(got) != 2 {
		t.Fatalf("own problems were hidden: %+v", got)
	}
}
