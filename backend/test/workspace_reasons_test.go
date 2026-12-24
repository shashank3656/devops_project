package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func workspaceIDs(items []workspaceQueueItem) []string {
	ids := []string{}
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

func TestWorkspaceApprovalsKeepTheApprovalsPageOrder(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	at := func(hours int) *time.Time { v := now.Add(time.Duration(hours) * time.Hour); return &v }
	make := func(id int, level string, due *time.Time, age int) approvalQueueItem {
		return approvalQueueItem{PRRequest: PRRequest{ID: id, DueDate: due, CreatedAt: now.Add(-time.Duration(age) * time.Hour)}, Risk: approvalRisk{Level: level}}
	}
	queue := []approvalQueueItem{
		make(1, approvalRiskLow, at(-5), 1), make(2, approvalRiskHigh, nil, 2), make(3, approvalRiskMedium, at(40), 3),
		make(4, approvalRiskMedium, at(3), 4), make(5, approvalRiskUnknown, nil, 5), make(6, approvalRiskHigh, nil, 9),
	}
	items := []workspaceQueueItem{}
	for _, req := range queue {
		items = append(items, approvalWorkspaceReason(req, now).apply(workspaceQueueItem{ID: workspaceRequestRef(req.ID), At: req.CreatedAt.Format(time.RFC3339)}))
	}
	sortApprovalQueue(queue)
	want := []string{}
	for _, req := range queue {
		want = append(want, workspaceRequestRef(req.ID))
	}
	sortWorkspaceQueue(items)
	if got := workspaceIDs(items); !slices.Equal(got, want) {
		t.Fatalf("Overview order %v, Approvals page order %v", got, want)
	}
	if !strings.Contains(items[2].Reason, "due in 3 hours") {
		t.Fatalf("reason = %q", items[2].Reason)
	}
}

func TestWorkspaceIncidentReasonUsesItsTarget(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	past, soon := now.Add(-2*time.Hour), now.Add(20*time.Minute)
	missed := incidentWorkspaceReason(requestIncident{Severity: "low", SLA: &incidentSLA{RespondBy: &past}}, now)
	if missed.Rank != workspaceRankHigh || missed.Text != "The first response was due 2 hours ago." {
		t.Fatalf("missed = %+v", missed)
	}
	fixing := incidentWorkspaceReason(requestIncident{Severity: "low", SLA: &incidentSLA{RespondBy: &past, RespondedAt: &past, ResolveBy: &soon}}, now)
	if fixing.Rank != workspaceRankMedium || fixing.Text != "The fix is due in 20 minutes." {
		t.Fatalf("fixing = %+v", fixing)
	}
	if none := incidentWorkspaceReason(requestIncident{Severity: "low"}, now); none.Text != "No response target is recorded." || none.Due != nil {
		t.Fatalf("none = %+v", none)
	}
}

func TestWorkspaceChangeReasonPutsFreezeFirst(t *testing.T) {
	now := time.Now()
	start := now.Add(3*time.Hour + time.Minute)
	item := changeRequestRecord{Status: "new", CABWindowStart: &start}
	clashes := []changeClash{{Kind: "change", Ref: "CHG0000009"}, {Kind: "freeze", Ref: "FRZ-1"}}
	if got := changeWorkspaceReason(item, clashes, now); got.Rank != workspaceRankHigh || !strings.Contains(got.Text, "freeze") {
		t.Fatalf("freeze = %+v", got)
	}
	if got := changeWorkspaceReason(item, clashes[:1], now); got.Text != "Its planned time overlaps CHG0000009." {
		t.Fatalf("overlap = %+v", got)
	}
	if got := changeWorkspaceReason(item, nil, now); got.Text != "It is planned to start in 3 hours." {
		t.Fatalf("planned = %+v", got)
	}
	if got := changeWorkspaceReason(changeRequestRecord{Status: "failed", Environment: "prod"}, nil, now); got.Rank != workspaceRankHigh || got.Text != "The change failed in production." {
		t.Fatalf("failed = %+v", got)
	}
}

func TestOverviewGapsAreUnknownWhenNotChecked(t *testing.T) {
	failed := errors.New("timeout")
	owner, slo := serviceGaps(0, 0, 0, failed)
	empty, _ := serviceGaps(0, 0, 0, nil)
	for _, gap := range []overviewGap{owner, slo, empty, certificateGap(0, 0, 0, nil), certificateGap(3, 0, 3, nil), certificateGap(1, 0, 0, failed), costGap(0, 0, nil), costGap(2, 0, failed)} {
		if gap.Count != nil || gap.Detail == "" {
			t.Fatalf("an unchecked gap must be unknown with a reason: %+v", gap)
		}
	}
	if owner, _ = serviceGaps(4, 0, 2, nil); owner.Count == nil || *owner.Count != 0 {
		t.Fatalf("a checked gap of zero must stay zero: %+v", owner)
	}
	if gap := certificateGap(5, 2, 1, nil); *gap.Count != 2 || !strings.Contains(gap.Detail, "1 not checked recently") {
		t.Fatalf("certificates = %+v", gap)
	}
}

func TestOverviewScopeLimitsProjects(t *testing.T) {
	if where, _ := (overviewScope{Restrict: true}).where("s.project_id", "s.environment"); where != "FALSE" {
		t.Fatalf("a person with no projects must see nothing: %q", where)
	}
	where, args := overviewScope{Restrict: true, Visible: []int{3, 8}, ProjectID: 8, Environment: "Production"}.where("s.project_id", "s.environment")
	if len(args) != 4 || args[3] != "prod%" || !strings.Contains(where, "s.project_id IN ($1, $2)") || !strings.Contains(where, "s.project_id = $3") {
		t.Fatalf("where = %q args = %v", where, args)
	}
}

func TestDatabasePoolStaysBelowThePoolerLimit(t *testing.T) {
	const poolerLimit = 15
	if defaultDBMaxOpenConns >= poolerLimit || defaultDBMaxIdleConns > defaultDBMaxOpenConns {
		t.Fatalf("open %d idle %d: queries fail once the pooler's %d connections are used", defaultDBMaxOpenConns, defaultDBMaxIdleConns, poolerLimit)
	}
}
