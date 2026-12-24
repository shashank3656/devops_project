package main

import (
	"strings"
	"testing"
	"time"
)

func cleanApprovalFacts() approvalFacts {
	return approvalFacts{
		Env: "dev", Service: "eks", HasProject: true, ConflictsChecked: true,
		Plan:   parseTerraformPlan("  # aws_instance.web will be created\nPlan: 1 to add, 0 to change, 0 to destroy."),
		Policy: policyCheckSummary{State: "pass", Passed: 12},
		Cost:   requestCostCheck{HasInfracost: true, Currency: "USD", MonthlyCost: 40, DiffMonthlyCost: 40},
	}
}

func TestApprovalRiskRules(t *testing.T) {
	destroy := parseTerraformPlan("  # aws_db_instance.main will be destroyed\nPlan: 0 to add, 0 to change, 1 to destroy.")
	cases := []struct {
		name   string
		change func(*approvalFacts)
		want   string
	}{
		{"complete evidence with nothing raised", func(*approvalFacts) {}, approvalRiskLow},
		{"no plan is never low", func(f *approvalFacts) { f.Plan = planReview{} }, approvalRiskUnknown},
		{"no policy results is never low", func(f *approvalFacts) { f.Policy = policyCheckSummary{State: "none"} }, approvalRiskUnknown},
		{"production", func(f *approvalFacts) { f.Env = "prod" }, approvalRiskMedium},
		{"production with no plan", func(f *approvalFacts) { f.Env = "prod"; f.Plan = planReview{} }, approvalRiskMedium},
		{"delete outside production", func(f *approvalFacts) { f.Plan = destroy }, approvalRiskMedium},
		{"delete in production", func(f *approvalFacts) { f.Env = "production"; f.Plan = destroy }, approvalRiskHigh},
		{"blocking policy", func(f *approvalFacts) { f.Policy = policyCheckSummary{State: "fail", Blocking: 1} }, approvalRiskHigh},
		{"lower policy finding", func(f *approvalFacts) { f.Policy = policyCheckSummary{State: "warn", Failed: 2} }, approvalRiskMedium},
		{"unacknowledged high-risk merge", func(f *approvalFacts) { f.HighRiskMerge.Required = true }, approvalRiskHigh},
		{"freeze", func(f *approvalFacts) { f.Conflicts = []changeClash{{Kind: "freeze"}} }, approvalRiskHigh},
		{"overlapping change", func(f *approvalFacts) { f.Conflicts = []changeClash{{Kind: "change"}} }, approvalRiskMedium},
		{"over budget", func(f *approvalFacts) { f.Budget = 30 }, approvalRiskHigh},
		{"missing runbook", func(f *approvalFacts) { f.Runbook.Required = true }, approvalRiskMedium},
	}
	for _, tc := range cases {
		facts := cleanApprovalFacts()
		tc.change(&facts)
		risk := assessApprovalRisk(facts)
		if risk.Level != tc.want {
			t.Errorf("%s: level = %s, want %s", tc.name, risk.Level, tc.want)
		}
		if risk.Level != approvalRiskLow && len(risk.Reasons)+len(risk.Missing) == 0 {
			t.Errorf("%s: a raised level must say why", tc.name)
		}
	}
}

func TestApprovalEvidenceShowsUnknownForMissingEvidence(t *testing.T) {
	evidence := buildApprovalEvidence(approvalFacts{Env: "prod", Runbook: prodRunbookGateResult{Required: true, Message: "Add a runbook."}})
	if len(evidence.Cards) != 6 {
		t.Fatalf("cards = %d, want 6", len(evidence.Cards))
	}
	for _, card := range evidence.Cards {
		if card.Summary == "" || card.Details == nil {
			t.Errorf("%s: needs a summary and a details list", card.Key)
		}
		if card.Key == "runbook" {
			continue
		}
		if card.State != approvalStateUnknown || !strings.HasPrefix(card.Summary, "Unknown.") {
			t.Errorf("%s: state = %s, summary = %q", card.Key, card.State, card.Summary)
		}
	}
}

func TestApprovalPlanCardNamesDeletedResources(t *testing.T) {
	facts := cleanApprovalFacts()
	facts.Env = "prod"
	facts.Plan = parseTerraformPlan("  # aws_db_instance.main must be replaced\nPlan: 1 to add, 0 to change, 1 to destroy.")
	card := approvalPlanCard(facts)
	if card.State != approvalStateProblem || card.Summary != "0 to create, 0 to change, 1 to replace, 0 to delete." {
		t.Fatalf("card = %+v", card)
	}
	if len(card.Details) != 1 || card.Details[0] != "Replaces aws_db_instance.main" {
		t.Fatalf("details = %v", card.Details)
	}
}

func TestSortApprovalQueueByRiskThenDueDate(t *testing.T) {
	now := time.Now()
	soon, later := now.Add(time.Hour), now.Add(48*time.Hour)
	item := func(id int, level string, due *time.Time, created time.Time) approvalQueueItem {
		return approvalQueueItem{PRRequest: PRRequest{ID: id, DueDate: due, CreatedAt: created}, Risk: approvalRisk{Level: level}}
	}
	items := []approvalQueueItem{
		item(1, approvalRiskLow, &soon, now), item(2, approvalRiskHigh, nil, now), item(3, approvalRiskHigh, &later, now),
		item(4, approvalRiskUnknown, nil, now), item(5, approvalRiskHigh, &soon, now), item(6, approvalRiskMedium, nil, now),
		item(7, approvalRiskMedium, nil, now.Add(-time.Hour)),
	}
	sortApprovalQueue(items)
	want := []int{5, 3, 2, 7, 6, 4, 1}
	for i, id := range want {
		if items[i].ID != id {
			t.Fatalf("position %d = %d, want %d", i, items[i].ID, id)
		}
	}
}

func TestRequestOrderClausePutsDirectionBeforeNulls(t *testing.T) {
	if got := requestOrderClause("r.due_date", "ASC"); got != " ORDER BY r.due_date ASC NULLS LAST" {
		t.Fatalf("clause = %q", got)
	}
	if got := requestOrderClause("r.created_at", "DESC"); got != " ORDER BY r.created_at DESC" {
		t.Fatalf("clause = %q", got)
	}
}

func TestAuditEntriesInProjects(t *testing.T) {
	one, two := 1, 2
	entries := []AuditLogEntry{{ID: 1, ProjectID: &one}, {ID: 2, ProjectID: &two}, {ID: 3}}
	if got := auditEntriesInProjects(entries, nil); len(got) != 3 {
		t.Fatalf("every project: %d", len(got))
	}
	if got := auditEntriesInProjects(entries, []int{}); len(got) != 0 {
		t.Fatalf("no projects: %d", len(got))
	}
	if got := auditEntriesInProjects(entries, []int{2}); len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("one project: %+v", got)
	}
}

func TestRunParallelRunsEveryTaskAndRaisesPanicsInTheCaller(t *testing.T) {
	results := make([]int, 20)
	tasks := make([]func(), len(results))
	for i := range tasks {
		tasks[i] = func() { results[i] = i + 1 }
	}
	runParallel(3, tasks...)
	for i, got := range results {
		if got != i+1 {
			t.Fatalf("task %d did not run", i)
		}
	}
	defer func() {
		if recover() != "boom" {
			t.Fatal("the panic must reach the caller")
		}
	}()
	runParallel(2, func() {}, func() { panic("boom") }, func() {})
}
