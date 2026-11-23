package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestCleanupExecutionDisabledByDefault(t *testing.T) {
	_ = os.Unsetenv("CLEANUP_EXECUTION_ENABLED")
	if !cleanupExecutionDisabled() {
		t.Fatal("expected execution disabled by default")
	}
	t.Setenv("CLEANUP_EXECUTION_ENABLED", "true")
	if cleanupExecutionDisabled() {
		t.Fatal("expected execution enabled when flag set")
	}
}

func TestCleanupPlanHashStable(t *testing.T) {
	a := buildCleanupPlanHash(1, []int{2, 3}, `[{"resource_id":"vol-1"}]`, "retire unused")
	b := buildCleanupPlanHash(1, []int{2, 3}, `[{"resource_id":"vol-1"}]`, "retire unused")
	c := buildCleanupPlanHash(1, []int{2, 3}, `[{"resource_id":"vol-1"}]`, "different")
	if a == "" || a != b {
		t.Fatalf("expected stable hash, got %q vs %q", a, b)
	}
	if a == c {
		t.Fatal("expected rationale change to invalidate hash")
	}
}

func TestCleanupRuleForInventoryRow(t *testing.T) {
	rule, reason, typ := cleanupRuleForInventoryRow(cleanupInventoryRow{
		ServiceType: "ebs", ResourceID: "vol-abc", DisplayName: "orphan-vol", Status: "available",
	})
	if rule != cleanupRuleUnattachedVolume || typ != "block_volume" || reason == "" {
		t.Fatalf("unexpected volume rule: %s %s %s", rule, typ, reason)
	}
	if !strings.Contains(reason, "has not been verified") || strings.Contains(reason, "continuously unattached") {
		t.Fatalf("incomplete inventory reason must not claim continuous inactivity: %q", reason)
	}
	rule, _, typ = cleanupRuleForInventoryRow(cleanupInventoryRow{
		ServiceType: "ec2", ResourceID: "eipalloc-1", DisplayName: "static-eip", Status: "unassociated",
	})
	if rule != cleanupRuleUnassociatedIP || typ != "static_address" {
		t.Fatalf("unexpected address rule: %s %s", rule, typ)
	}
}

func TestCleanupCandidateReasonMatchesEvidence(t *testing.T) {
	incomplete := cleanupCandidateReason("block_volume", 14, false)
	if incomplete != "Unattached when last observed. Continuous inactivity over 14 days has not been verified." {
		t.Fatalf("got %q", incomplete)
	}
	complete := cleanupCandidateReason("block_volume", 14, true)
	if !strings.Contains(complete, "continuously unattached for 14 days") {
		t.Fatalf("complete evidence may claim continuous window: %q", complete)
	}
}

func TestCleanupProtectedPurposeExcluded(t *testing.T) {
	if cleanupRowEligible(cleanupInventoryRow{
		ServiceType: "ebs", ResourceID: "vol-dr", Status: "available", Purpose: "DR retain",
	}) {
		t.Fatal("DR/retain purpose must be excluded")
	}
}

func TestIsConcreteCleanupEnvironment(t *testing.T) {
	if isConcreteCleanupEnvironment("all") || isConcreteCleanupEnvironment("") {
		t.Fatal("all/empty must be rejected")
	}
	if !isConcreteCleanupEnvironment("prod") {
		t.Fatal("prod must be accepted")
	}
}

func TestCleanupRouteRest(t *testing.T) {
	if got := cleanupRouteRest("/api/cleanup/candidates/12/decision"); got != "candidates/12/decision" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRouteRest("/api/devops/cleanup/plans/3/preflight"); got != "plans/3/preflight" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRouteRest("/api/cleanup/runs/9"); got != "runs/9" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRouteRest("/api/cleanup/accounts"); got != "accounts" {
		t.Fatalf("got %q", got)
	}
}

func TestCleanupCreateRunRequiresScope(t *testing.T) {
	_, err := createAndExecuteCleanupRun(0, "prod", []int{1}, []string{"ap-south-1"}, nil, 14, 1)
	if err == nil {
		t.Fatal("expected invalid project to fail")
	}
	_, err = createAndExecuteCleanupRun(1, "prod", nil, []string{"ap-south-1"}, nil, 14, 1)
	if err == nil {
		t.Fatal("expected missing accounts to fail")
	}
	_, err = createAndExecuteCleanupRun(1, "prod", []int{1}, nil, nil, 14, 1)
	if err == nil {
		t.Fatal("expected missing regions to fail")
	}
}

func TestCleanupExecutionModeDefaultsSimulate(t *testing.T) {
	_ = os.Unsetenv("CLEANUP_EXECUTION_MODE")
	if got := cleanupExecutionMode(); got != "simulate" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("CLEANUP_EXECUTION_MODE", "live")
	if got := cleanupExecutionMode(); got != "live" {
		t.Fatalf("got %q", got)
	}
}

func TestCleanupLiveDeleteOffByDefault(t *testing.T) {
	_ = os.Unsetenv("CLEANUP_LIVE_DELETE")
	if cleanupLiveDeleteEnabled() {
		t.Fatal("live delete should be off by default")
	}
	t.Setenv("CLEANUP_LIVE_DELETE", "true")
	if !cleanupLiveDeleteEnabled() {
		t.Fatal("expected live delete when flag set")
	}
}

func TestCleanupRequireSeparateApproverDefault(t *testing.T) {
	_ = os.Unsetenv("CLEANUP_REQUIRE_SEPARATE_APPROVER")
	if !cleanupRequireSeparateApprover() {
		t.Fatal("separate approver should default on")
	}
	t.Setenv("CLEANUP_REQUIRE_SEPARATE_APPROVER", "false")
	if cleanupRequireSeparateApprover() {
		t.Fatal("expected separate approver disabled")
	}
}

func TestCleanupRecoveryLimits(t *testing.T) {
	if !strings.Contains(cleanupRecoveryLimitsForType("block_volume"), "unrecoverable") {
		t.Fatal("volume recovery note missing")
	}
	if !strings.Contains(cleanupRecoveryLimitsForType("static_address"), "unrecoverable") {
		t.Fatal("address recovery note missing")
	}
	if cleanupAdapterSupportsQuarantine("block_volume") {
		t.Fatal("pilot adapters must not invent quarantine")
	}
}

func TestCleanupRouteRestPhase3(t *testing.T) {
	if got := cleanupRouteRest("/api/cleanup/plans/3/approve"); got != "plans/3/approve" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRouteRest("/api/cleanup/plans/3/execute"); got != "plans/3/execute" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRouteRest("/api/cleanup/plans/3/verify-savings"); got != "plans/3/verify-savings" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRouteRest("/api/cleanup/plans/3/cancel"); got != "plans/3/cancel" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRouteRest("/api/cleanup/candidates/bulk-decision"); got != "candidates/bulk-decision" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRouteRest("/api/cleanup/schedules"); got != "schedules" {
		t.Fatalf("got %q", got)
	}
}

func TestCleanupOpsHoldBlockedNoDB(t *testing.T) {
	blocked, _ := cleanupOpsHoldBlocked(0, "prod")
	if blocked {
		t.Fatal("expected no hold without DB/project")
	}
}

func TestCleanupCandidateIsFixture(t *testing.T) {
	if !cleanupCandidateIsFixture(cleanupCandidate{DisplayName: "[FIXTURE] orphan", ResourceID: "vol-1"}) {
		t.Fatal("expected fixture by display name")
	}
	if !cleanupCandidateIsFixture(cleanupCandidate{DisplayName: "real", ResourceID: "vol-0demo0001"}) {
		t.Fatal("expected fixture by demo resource id")
	}
	if !cleanupCandidateIsFixture(cleanupCandidate{DisplayName: "real", ResourceID: "vol-1", SnapshotJSON: `{"fixture":true}`}) {
		t.Fatal("expected fixture by snapshot")
	}
	if cleanupCandidateIsFixture(cleanupCandidate{DisplayName: "payments-vol", ResourceID: "vol-abc", SnapshotJSON: `{"fixture":false}`}) {
		t.Fatal("did not expect fixture")
	}
}

func TestDecorateCleanupFixtureForcesIncompleteEvidence(t *testing.T) {
	item := cleanupCandidate{
		DisplayName: "[FIXTURE] orphan", ResourceID: "vol-0demo0001",
		ResourceType: "block_volume", EvidenceWindowDays: 14,
		EvidenceComplete: true, EvidenceSummary: "14 days · complete",
		Reason: "continuously unattached for 14 days",
	}
	decorateCleanupCandidate(&item)
	if !item.IsFixture || item.Provenance != "demo" {
		t.Fatalf("expected demo provenance, got fixture=%v provenance=%q", item.IsFixture, item.Provenance)
	}
	if item.EvidenceComplete {
		t.Fatal("fixtures must not report complete evidence")
	}
	if !strings.Contains(strings.ToLower(item.EvidenceSummary), "incomplete") {
		t.Fatalf("expected incomplete evidence summary, got %q", item.EvidenceSummary)
	}
	if item.Reason != "Unattached when last observed. Continuous inactivity over 14 days has not been verified." {
		t.Fatalf("expected honest incomplete reason, got %q", item.Reason)
	}
	keep := cleanupCandidate{
		DisplayName: "[FIXTURE] keep", ResourceID: "vol-0demo0009",
		EvidenceComplete: true,
		EvidenceSummary:  "Incomplete evidence (demo fixture): continuous attachment/activity telemetry is not available.",
	}
	decorateCleanupCandidate(&keep)
	if keep.EvidenceSummary != "Incomplete evidence (demo fixture): continuous attachment/activity telemetry is not available." {
		t.Fatalf("should preserve incomplete summary, got %q", keep.EvidenceSummary)
	}
}

func TestCleanupDependencyRetentionNotPassedWithoutVerification(t *testing.T) {
	checks := buildCleanupDependencyChecks(cleanupCandidate{OwnerName: ""}, cleanupInventoryRow{Status: "available"})
	found := false
	for _, c := range checks {
		if c.CheckKey != "retention" {
			continue
		}
		found = true
		if c.Status != cleanupDepUnknown {
			t.Fatalf("retention must stay unknown without verification, got %s", c.Status)
		}
		if strings.Contains(strings.ToLower(c.Detail), "verified") && !strings.Contains(strings.ToLower(c.Detail), "not independently verified") {
			t.Fatalf("retention detail overstates verification: %s", c.Detail)
		}
	}
	if !found {
		t.Fatal("retention check missing")
	}
	for _, c := range checks {
		if c.CheckKey == "attachment" && c.Status == cleanupDepPassed {
			t.Fatal("attachment must not pass on inventory-only absence")
		}
	}
}

func TestCleanupFixtureSQLExclude(t *testing.T) {
	clause := cleanupFixtureSQLExclude("")
	if !strings.Contains(clause, "[FIXTURE]") || !strings.Contains(clause, "demo") {
		t.Fatalf("unexpected exclude clause: %s", clause)
	}
	include := cleanupFixtureSQLInclude("")
	if !strings.Contains(include, "[FIXTURE]") || !strings.Contains(include, " OR ") {
		t.Fatalf("unexpected include clause: %s", include)
	}
}

func TestCleanupHasSafetyAck(t *testing.T) {
	if !cleanupHasSafetyAck([]string{"iac_unmanaged", "activity_reviewed"}, "iac_unmanaged", "activity_reviewed") {
		t.Fatal("expected both acks present")
	}
	if cleanupHasSafetyAck([]string{"iac_unmanaged"}, "activity_reviewed") {
		t.Fatal("expected missing activity ack")
	}
}

func TestCleanupPlanStatusLabel(t *testing.T) {
	if got := cleanupPlanStatusLabel(cleanupPlanAwaitingApproval); got != "awaiting approval" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupReviewStateLabel(cleanupCandRetireProposed); got != "retirement proposed" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupRuleLabel(cleanupRuleUnattachedVolume); got != "Unattached block volume" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupDepStatusLabel(cleanupDepUnknown); got != "Unknown" {
		t.Fatalf("got %q", got)
	}
	if got := cleanupSafetyAckLabel("iac_unmanaged"); !strings.Contains(got, "IaC") {
		t.Fatalf("got %q", got)
	}
}

func TestCleanupUserFacingError(t *testing.T) {
	err := fmt.Errorf("%w: plan must be approved before execution (currently awaiting approval)", errCleanupBlocked)
	got := cleanupUserFacingError(err)
	if !strings.Contains(got, "Plan must be approved") || strings.Contains(got, "cleanup action blocked") {
		t.Fatalf("got %q", got)
	}
}

func TestCleanupRetirementReadinessIncludesOwnerEvidence(t *testing.T) {
	cand := &cleanupCandidate{
		DisplayName: "vol-1", ResourceID: "vol-1", OwnerName: "",
		EvidenceComplete: false, DependencyCoverage: cleanupDepUnknown,
	}
	ready := buildCleanupRetirementReadiness(cand, nil)
	rows, _ := ready["rows"].([]map[string]interface{})
	if len(rows) < 5 {
		t.Fatalf("expected readiness rows, got %d", len(rows))
	}
	foundOwnerBlocked := false
	for _, row := range rows {
		if row["key"] == "owner" && row["status"] == "blocked" {
			foundOwnerBlocked = true
		}
	}
	if !foundOwnerBlocked {
		t.Fatal("expected unresolved owner to block readiness")
	}
}

func TestCleanupRetirementReadinessExecutionReadyWhenEnabled(t *testing.T) {
	t.Setenv("CLEANUP_EXECUTION_ENABLED", "true")
	t.Setenv("CLEANUP_EXECUTION_MODE", "simulate")
	cand := &cleanupCandidate{
		DisplayName: "vol-ready", ResourceID: "vol-ready", OwnerName: "owner",
		EvidenceComplete: true, DependencyCoverage: cleanupDepPassed,
	}
	plans := []cleanupRetirementPlan{{Status: cleanupPlanApproved}}
	ready := buildCleanupRetirementReadiness(cand, plans)
	if ready["execution_ready"] != true {
		t.Fatalf("expected execution_ready true when simulate enabled and gates pass, got %#v", ready)
	}
	rows, _ := ready["rows"].([]map[string]interface{})
	for _, row := range rows {
		if row["key"] == "execution" && row["status"] != "ready" {
			t.Fatalf("expected execution row ready, got %#v", row)
		}
	}
}

func TestCleanupExecutionGateSkipsAlreadyDone(t *testing.T) {
	plan := &cleanupRetirementPlan{CandidateIDs: []int{42}}
	done := map[int]cleanupExecutionAttempt{
		42: {CandidateID: 42, Status: cleanupAttemptSucceeded},
	}
	gate, err := cleanupExecutionGate(plan, done)
	if err != nil {
		t.Fatalf("gate: %v", err)
	}
	if len(gate) != 0 {
		t.Fatalf("expected already-done candidates to skip re-gate, got %v", gate)
	}
}

func TestCleanupPlanHasLiveVerifiedSuccess(t *testing.T) {
	if cleanupPlanHasLiveVerifiedSuccess(0) {
		t.Fatal("expected empty/invalid plan id to be false without DB rows")
	}
}

func TestCleanupAttemptSimulatedConstant(t *testing.T) {
	if cleanupAttemptSimulated != "simulation_completed" {
		t.Fatalf("got %q", cleanupAttemptSimulated)
	}
}

func TestCleanupActivityAckKeepsIncompleteUnknown(t *testing.T) {
	// Unit-level: buildCleanupDependencyChecks must not pass attachment/activity on inventory-only rows.
	checks := buildCleanupDependencyChecks(cleanupCandidate{}, cleanupInventoryRow{Status: "available"})
	for _, c := range checks {
		if c.CheckKey == "activity" && c.Status == cleanupDepPassed {
			t.Fatal("activity must not pass without continuous telemetry")
		}
		if c.CheckKey == "attachment" && c.Status == cleanupDepPassed {
			t.Fatal("attachment must not pass on inventory-only absence")
		}
	}
}
