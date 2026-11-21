package main

import (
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
	rule, _, typ = cleanupRuleForInventoryRow(cleanupInventoryRow{
		ServiceType: "ec2", ResourceID: "eipalloc-1", DisplayName: "static-eip", Status: "unassociated",
	})
	if rule != cleanupRuleUnassociatedIP || typ != "static_address" {
		t.Fatalf("unexpected address rule: %s %s", rule, typ)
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
