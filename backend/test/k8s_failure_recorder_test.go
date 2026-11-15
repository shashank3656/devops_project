package main

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeK8sFailureRecordRejectsHealthy(t *testing.T) {
	_, err := normalizeK8sFailureRecord(k8sFailureRecord{
		ProjectID: 1, Namespace: "payments", PodUID: "11111111-1111-1111-1111-111111111111",
		ExitReason: "healthy", OccurredAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != errK8sFailureInvalid {
		t.Fatalf("expected invalid healthy reason, got %v", err)
	}
}

func TestNormalizeK8sFailureRecordBuildsExecutionKey(t *testing.T) {
	occurred := "2026-11-15T10:00:00Z"
	item, err := normalizeK8sFailureRecord(k8sFailureRecord{
		ProjectID: 1, Namespace: "payments", PodUID: "11111111-1111-1111-1111-111111111111",
		ContainerName: "api", ExitReason: "OOMKilled", OccurredAt: occurred, FailureKind: k8sFailureKindRestart,
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.ExecutionKey == "" {
		t.Fatal("expected execution key")
	}
	if item.Completeness != k8sFailureCompletenessObserved {
		t.Fatalf("unexpected completeness %s", item.Completeness)
	}
}

func TestCollectorNeedsAttention(t *testing.T) {
	item := k8sFailureCollector{CoverageState: k8sCollectorCoverageCurrent}
	if !collectorNeedsAttention(item) {
		t.Fatal("missing heartbeat should need attention")
	}
	now := time.Now().UTC()
	item.HeartbeatAt = &now
	if collectorNeedsAttention(item) {
		t.Fatal("fresh heartbeat should not need attention")
	}
	item.CoverageState = k8sCollectorCoverageGap
	if !collectorNeedsAttention(item) {
		t.Fatal("coverage gap should need attention")
	}
}

func TestSummarizeK8sFailures(t *testing.T) {
	now := time.Now().UTC()
	summary := summarizeK8sFailures(
		[]k8sFailureRecord{
			{Workload: "api", Completeness: k8sFailureCompletenessPartial},
			{Workload: "api", Completeness: k8sFailureCompletenessComplete},
			{Workload: "worker", Completeness: k8sFailureCompletenessObserved},
		},
		[]k8sFailureCollector{
			presentCollector(k8sFailureCollector{CoverageState: k8sCollectorCoverageGap, HeartbeatAt: &now}),
			presentCollector(k8sFailureCollector{CoverageState: k8sCollectorCoverageCurrent, HeartbeatAt: &now}),
		},
	)
	if summary.FailuresInPeriod != 3 || summary.AffectedWorkloads != 2 || summary.PartialCaptures != 2 {
		t.Fatalf("unexpected summary %+v", summary)
	}
	if summary.CollectorsNeedingAttention != 1 {
		t.Fatalf("expected 1 collector attention, got %d", summary.CollectorsNeedingAttention)
	}
}

func TestFailureKindLabel(t *testing.T) {
	if failureKindLabel(k8sFailureKindEviction) != "Eviction" {
		t.Fatal("unexpected eviction label")
	}
}

func TestUserCanAccessK8sFailureProjectCrossSpace(t *testing.T) {
	if userCanAccessK8sFailureProject(0, 10) {
		t.Fatal("anonymous must be denied")
	}
	if userCanAccessK8sFailureProject(1, 0) {
		t.Fatal("missing project must be denied")
	}
}

func TestRequireHTTPSAPIShapeInInstallYAML(t *testing.T) {
	yamlDoc := buildK8sFailureCollectorInstallYAML(k8sFailureCollector{
		ID: 9, ProjectID: 3, ClusterName: "demo", ClusterUID: "uid", CaptureLogs: true, Namespaces: []string{"payments"},
	}, "https://opstrellis.example")
	if !strings.Contains(yamlDoc, "https://opstrellis.example") {
		t.Fatal("expected https api url in install yaml")
	}
	if !strings.Contains(yamlDoc, "REPLACE_WITH_COLLECTOR_TOKEN") {
		t.Fatal("expected token placeholder")
	}
	if !strings.Contains(yamlDoc, "pods/log") {
		t.Fatal("expected optional pods/log when capture logs enabled")
	}
}

func TestEnforceK8sFailureNamespaceScope(t *testing.T) {
	collector := k8sFailureCollector{Namespaces: []string{"payments", "checkout"}}
	if err := enforceK8sFailureNamespaceScope(collector, "payments"); err != nil {
		t.Fatal(err)
	}
	if err := enforceK8sFailureNamespaceScope(collector, "other"); err != errK8sFailureDenied {
		t.Fatalf("expected denied, got %v", err)
	}
	if err := enforceK8sFailureNamespaceScope(k8sFailureCollector{Namespaces: []string{"*"}}, "anything"); err != nil {
		t.Fatal(err)
	}
}

func TestBuildK8sFailureEvidenceSummary(t *testing.T) {
	summary := buildK8sFailureEvidenceSummary(k8sFailureRecord{
		Workload: "checkout", ContainerName: "api", ExitReason: "OOMKilled", FailureKind: k8sFailureKindRestart,
		ClusterUID: "c1", Namespace: "payments", PodUID: "11111111-1111-1111-1111-111111111111",
		Completeness: k8sFailureCompletenessPartial, InvestigationStatus: k8sFailureInvestigationOpen,
		Evidence: []k8sFailureEvidence{{Kind: "logs", Availability: "unavailable", AvailabilityReason: "gone", ObjectRef: "https://logs.example"}},
	})
	if summary.Headline == "" || len(summary.Bullets) == 0 || len(summary.SourceLinks) == 0 {
		t.Fatalf("unexpected summary %#v", summary)
	}
	if !strings.Contains(summary.Note, "not causation") {
		t.Fatalf("expected causation disclaimer, got %q", summary.Note)
	}
}

func TestClassifyK8sFailureKind(t *testing.T) {
	if classifyK8sFailureKind("Evicted", "", "") != k8sFailureKindEviction {
		t.Fatal("expected eviction")
	}
	if classifyK8sFailureKind("Error", `{"reason":"NodeNotReady"}`, "") != k8sFailureKindNode {
		t.Fatal("expected node")
	}
	if classifyK8sFailureKind("Error", "", k8sFailureKindRollout) != k8sFailureKindRollout {
		t.Fatal("expected explicit rollout")
	}
}

func TestRedactK8sFailureSnippet(t *testing.T) {
	out := redactK8sFailureSnippet("password=super-secret and Bearer abc.def")
	if strings.Contains(out, "super-secret") || strings.Contains(out, "abc.def") {
		t.Fatalf("expected redaction, got %q", out)
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("expected redacted marker, got %q", out)
	}
}

func TestEnrichPresentationMarksMissingLogs(t *testing.T) {
	item := enrichK8sFailurePresentation(k8sFailureRecord{
		ExitReason: "OOMKilled", FailureKind: k8sFailureKindRestart, ClusterUID: "c1",
		Namespace: "ns", PodUID: "11111111-1111-1111-1111-111111111111", ContainerName: "api",
		OccurredAt: "2026-11-15T10:00:00Z", Completeness: k8sFailureCompletenessPartial,
		Evidence: []k8sFailureEvidence{{Kind: "logs", Availability: "unavailable", AvailabilityReason: "Previous container logs unavailable after replacement"}},
	})
	if len(item.WhatWeKnow) == 0 {
		t.Fatal("expected known facts")
	}
	found := false
	for _, line := range item.WhatIsUnavailable {
		if line == "Previous container logs unavailable after replacement" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unavailable logs reason, got %#v", item.WhatIsUnavailable)
	}
	if len(item.Timeline) == 0 {
		t.Fatal("expected timeline")
	}
}

func TestNormalizeK8sFailureNamespaceMappings(t *testing.T) {
	serviceID := 42
	out := normalizeK8sFailureNamespaceMappings(
		[]string{"payments", "checkout"},
		[]k8sFailureNamespaceMapping{{Namespace: "payments", ServiceID: &serviceID, ServiceName: "payments-api"}},
		"staging",
	)
	if len(out) != 2 {
		t.Fatalf("expected 2 mappings, got %d", len(out))
	}
	if !out[0].Mapped || out[0].ServiceName != "payments-api" || out[0].Environment != "staging" {
		t.Fatalf("unexpected mapped row: %#v", out[0])
	}
	if out[1].Mapped || out[1].Namespace != "checkout" {
		t.Fatalf("expected unmapped checkout row, got %#v", out[1])
	}
}

func TestSuggestServiceForNamespace(t *testing.T) {
	services := []serviceMapEntry{
		{ID: 1, Service: "payments-api", Environment: "staging"},
		{ID: 2, Service: "checkout", Environment: "staging"},
	}
	exact := suggestServiceForNamespace(services, "checkout")
	if exact == nil || exact.ID != 2 {
		t.Fatalf("expected exact checkout match, got %#v", exact)
	}
	contains := suggestServiceForNamespace(services, "payments")
	if contains == nil || contains.ID != 1 {
		t.Fatalf("expected contains match for payments, got %#v", contains)
	}
	if suggestServiceForNamespace(services, "unknown") != nil {
		t.Fatal("expected nil for unknown namespace")
	}
}

func TestEncodeDecodeK8sFailureNamespaceMappings(t *testing.T) {
	serviceID := 7
	raw := encodeK8sFailureNamespaceMappings([]k8sFailureNamespaceMapping{
		{Namespace: "api", ServiceID: &serviceID, ServiceName: "api", Environment: "dev", Mapped: true},
	})
	decoded := decodeK8sFailureNamespaceMappings(raw)
	if len(decoded) != 1 || decoded[0].Namespace != "api" || decoded[0].ServiceID == nil || *decoded[0].ServiceID != 7 {
		t.Fatalf("unexpected decode: %#v", decoded)
	}
}

func TestCollectorLifecycleNeverConnectedOnPolicySave(t *testing.T) {
	item := presentCollector(k8sFailureCollector{CoverageState: k8sCollectorCoverageNotConnected})
	if item.ConnectionTested {
		t.Fatal("policy save / not_connected must not set connection_tested")
	}
	if item.LifecycleStatus != "awaiting_collector" {
		t.Fatalf("expected awaiting_collector, got %q", item.LifecycleStatus)
	}
	now := time.Now().UTC()
	connected := presentCollector(k8sFailureCollector{CoverageState: k8sCollectorCoverageCurrent, HeartbeatAt: &now})
	if !connected.ConnectionTested || connected.LifecycleStatus != "connected" {
		t.Fatalf("expected connected after heartbeat, got tested=%v status=%q", connected.ConnectionTested, connected.LifecycleStatus)
	}
	stale := presentCollector(k8sFailureCollector{CoverageState: k8sCollectorCoverageStale, HeartbeatAt: &now})
	if stale.LifecycleStatus != "stale" {
		t.Fatalf("expected stale, got %q", stale.LifecycleStatus)
	}
	failed := presentCollector(k8sFailureCollector{CoverageState: k8sCollectorCoverageGap, LastError: "watch failed"})
	if failed.LifecycleStatus != "failed" {
		t.Fatalf("expected failed, got %q", failed.LifecycleStatus)
	}
}

func TestPermissionManifestExcludesSecretsExecMutations(t *testing.T) {
	manifest := collectorPermissionManifest(false)
	verbs, _ := manifest["verbs"].([]string)
	for _, verb := range verbs {
		switch verb {
		case "create", "update", "patch", "delete", "deletecollection":
			t.Fatalf("mutating verb %q must not be granted", verb)
		}
	}
	resources, _ := manifest["resources"].([]string)
	for _, resource := range resources {
		if resource == "secrets" || resource == "pods/exec" || resource == "pods/log" {
			t.Fatalf("resource %q must not be in base grants", resource)
		}
	}
	optional, _ := manifest["optional_resources"].([]string)
	if len(optional) != 0 {
		t.Fatalf("expected no optional log access when capture_logs=false, got %#v", optional)
	}
	withLogs := collectorPermissionManifest(true)
	optionalLogs, _ := withLogs["optional_resources"].([]string)
	if len(optionalLogs) != 1 || optionalLogs[0] != "pods/log" {
		t.Fatalf("expected pods/log only when capture_logs=true, got %#v", optionalLogs)
	}
	denied, _ := manifest["denied_by_default"].([]string)
	needles := []string{"secrets", "pods/exec", "create", "delete"}
	for _, needle := range needles {
		found := false
		for _, item := range denied {
			if item == needle {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected %q in denied_by_default", needle)
		}
	}
}

func TestFailureIdentityDistinguishesPodUID(t *testing.T) {
	occurred := "2026-11-15T10:00:00Z"
	a, err := normalizeK8sFailureRecord(k8sFailureRecord{
		ProjectID: 1, Namespace: "payments", PodUID: "11111111-1111-1111-1111-111111111111",
		PodName: "checkout-abc", ContainerName: "api", ExitReason: "OOMKilled", OccurredAt: occurred, FailureKind: k8sFailureKindRestart,
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := normalizeK8sFailureRecord(k8sFailureRecord{
		ProjectID: 1, Namespace: "payments", PodUID: "22222222-2222-2222-2222-222222222222",
		PodName: "checkout-abc", ContainerName: "api", ExitReason: "OOMKilled", OccurredAt: occurred, FailureKind: k8sFailureKindRestart,
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.ExecutionKey == b.ExecutionKey {
		t.Fatalf("same pod name with different UIDs must not share execution key: %q", a.ExecutionKey)
	}
	if !strings.Contains(a.ExecutionKey, a.PodUID) || !strings.Contains(b.ExecutionKey, b.PodUID) {
		t.Fatalf("execution key must include pod UID: %q / %q", a.ExecutionKey, b.ExecutionKey)
	}
}

func TestK8sFailureFixturesBlockedInProductionRuntime(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	if k8sFailureFixturesAllowed() {
		t.Fatal("fixtures must be disabled when APP_ENV=production")
	}
	t.Setenv("APP_ENV", "local")
	t.Setenv("ALLOW_K8S_FAILURE_FIXTURES", "")
	if !k8sFailureFixturesAllowed() {
		t.Fatal("fixtures should be allowed in non-prod by default")
	}
	t.Setenv("ALLOW_K8S_FAILURE_FIXTURES", "false")
	if k8sFailureFixturesAllowed() {
		t.Fatal("fixtures must honor ALLOW_K8S_FAILURE_FIXTURES=false")
	}
}

func TestConcreteEnvironmentRejectsAll(t *testing.T) {
	if isConcreteK8sFailureEnvironment("") || isConcreteK8sFailureEnvironment("all") || isConcreteK8sFailureEnvironment("All environments") {
		t.Fatal("All environments must not be concrete")
	}
	if !isConcreteK8sFailureEnvironment("staging") {
		t.Fatal("staging should be concrete")
	}
}
