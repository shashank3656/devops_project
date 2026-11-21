package main

import (
	"os"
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
}
