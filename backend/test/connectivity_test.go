package main

import (
	"net"
	"strings"
	"testing"
	"time"
)

func TestBlockedConnectivityTargets(t *testing.T) {
	cases := []struct {
		host         string
		allowPrivate bool
		blocked      bool
	}{
		{"169.254.169.254", false, true},
		{"127.0.0.1", false, true},
		{"localhost", false, true},
		{"10.0.0.5", false, true},
		{"10.0.0.5", true, false},
		{"example.com", false, false},
		{"metadata.google.internal", false, true},
	}
	for _, tc := range cases {
		blocked, _ := isBlockedConnectivityTarget(tc.host, tc.allowPrivate)
		if blocked != tc.blocked {
			t.Fatalf("%s allowPrivate=%v: got blocked=%v want %v", tc.host, tc.allowPrivate, blocked, tc.blocked)
		}
	}
}

func TestConnectivityPlanHashStable(t *testing.T) {
	a := connectivityPlanHash(1, 2, 443, "Example.COM", "tls", "live", "agent")
	b := connectivityPlanHash(1, 2, 443, "example.com", "TLS", "LIVE", "agent")
	if a == "" || a != b {
		t.Fatalf("expected stable hash, got %q vs %q", a, b)
	}
	c := connectivityPlanHash(1, 2, 80, "example.com", "tls", "live", "agent")
	if a == c {
		t.Fatal("port change should change hash")
	}
}

func TestNormalizeConnectivityProtocolAndMode(t *testing.T) {
	if normalizeConnectivityProtocol("TLS") != connProtocolTLS {
		t.Fatal("tls")
	}
	if normalizeConnectivityProtocol("http") != "" {
		t.Fatal("http unsupported")
	}
	if normalizeConnectivityMode("STATIC") != connModeStatic {
		t.Fatal("static")
	}
}

func TestValidateConnectivityPort(t *testing.T) {
	if validateConnectivityPort(0) == nil || validateConnectivityPort(70000) == nil {
		t.Fatal("expected invalid ports")
	}
	if err := validateConnectivityPort(443); err != nil {
		t.Fatal(err)
	}
}

func TestNotCheckedPhases(t *testing.T) {
	phases := notCheckedPhases(connPhaseTCP, connPhaseTLS)
	if len(phases) != 2 || phases[0].State != connPhaseNotChecked {
		t.Fatalf("unexpected %#v", phases)
	}
}

func TestConnectivityHeadlineForStatus(t *testing.T) {
	if connectivityHeadlineForStatus(connRunCompleted, connVerdictBlocked, "TCP connection failed") != "TCP connection failed" {
		t.Fatal("fallback headline")
	}
	if !strings.Contains(connectivityHeadlineForStatus(connRunPartial, connVerdictInconclusive, ""), "inconclusive") {
		t.Fatal("inconclusive headline")
	}
}

func TestConnectivityCapabilityGapsAWSStaticLive(t *testing.T) {
	// AWS supports static only; live should gap when enabled path checked via capabilityFor defaults.
	cap := connectivityCapabilityFor("aws")
	if cap == nil {
		t.Fatal("aws capability missing")
	}
	if cap.SupportsLive {
		t.Fatal("aws must not claim live packet tests")
	}
	if !cap.SupportsStatic {
		t.Fatal("aws should support static")
	}
	gaps := connectivityCapabilityGaps("agent", connModeLive, connProtocolTLS)
	if len(gaps) != 0 {
		t.Fatalf("agent live tls should be supported, gaps=%v", gaps)
	}
}

func TestRunStaticProviderAnalysisLabelsStatic(t *testing.T) {
	snap, phases, result := runStaticProviderAnalysis(connectivityRun{
		ID: 1, Provider: "aws", SourceLabel: "eni-1", DestinationHost: "10.0.0.9", DestinationPort: 443, Protocol: "tcp",
	})
	if snap.Provider != "aws" || !strings.Contains(snap.Summary, "not a packet test") {
		t.Fatalf("unexpected snapshot %#v", snap)
	}
	foundRouting := false
	for _, p := range phases {
		if p.Phase == connPhaseRouting && p.Mode == connModeStatic && p.State == connPhaseNotChecked {
			foundRouting = true
		}
		if p.Phase == connPhaseTCP && p.State != connPhaseUnsupported {
			t.Fatal("static must not claim TCP checked")
		}
		if p.State == connPhaseChecked {
			t.Fatalf("static scaffold must not mark %s checked without provider API", p.Phase)
		}
	}
	if !foundRouting {
		t.Fatal("expected routing static not_checked phase until provider API is wired")
	}
	if result.Verdict != connVerdictInconclusive {
		t.Fatalf("static should be inconclusive for runtime, got %s", result.Verdict)
	}
}

func TestRunLocalConnectivityProbeDNSOnly(t *testing.T) {
	result := runLocalConnectivityProbe("localhost", 53, connProtocolDNS, 2*time.Second, nil)
	// localhost is resolved by OS but our DNS phase still runs LookupIP — may succeed then rebinding block,
	// or fail. Either way must not invent firewall causation.
	if result.Headline == "" {
		t.Fatal("expected headline")
	}
	if len(result.Limitations) == 0 {
		t.Fatal("expected limitations")
	}
}

func TestConnectivityLocalProbeNXDOMAIN(t *testing.T) {
	result := runLocalConnectivityProbe("this-host-should-not-resolve-opstrellis-cnet-01.invalid", 443, connProtocolTLS, 2*time.Second, nil)
	if result.Verdict != connVerdictBlocked {
		t.Fatalf("expected blocked on nxdomain, got %s (%s)", result.Verdict, result.Headline)
	}
	if len(result.Phases) == 0 || result.Phases[0].Phase != connPhaseDNS {
		t.Fatalf("expected dns phase first, got %#v", result.Phases)
	}
}

func TestUserCanAccessConnectivityProjectDenied(t *testing.T) {
	if userCanAccessConnectivityProject(0, 1) {
		t.Fatal("anonymous denied")
	}
	if userCanAccessConnectivityProject(1, 0) {
		t.Fatal("missing project denied")
	}
}

func TestConnectivityRebindingBlockedAfterDNS(t *testing.T) {
	// Direct IP metadata/loopback must stay blocked even with allowPrivate for link-local.
	blocked, reason := isBlockedConnectivityTarget("169.254.169.254", true)
	if !blocked {
		t.Fatal("metadata must stay blocked when private allowlist is on")
	}
	if reason == "" {
		t.Fatal("expected reason")
	}
	blocked, _ = isBlockedConnectivityTarget("127.0.0.1", true)
	if !blocked {
		t.Fatal("loopback must stay blocked")
	}
}

func TestConnectivityCancelPreservesHeadlineHelper(t *testing.T) {
	h := connectivityHeadlineForStatus(connRunCancelled, connVerdictInconclusive, "")
	if !strings.Contains(strings.ToLower(h), "cancel") {
		t.Fatalf("unexpected headline %q", h)
	}
}

func TestConnectivityStaticNotPacketTest(t *testing.T) {
	_, phases, result := runStaticProviderAnalysis(connectivityRun{
		ID: 9, Provider: "aws", SourceLabel: "i-abc", DestinationHost: "10.1.2.3", DestinationPort: 443, Protocol: "tcp", Mode: connModeStatic,
	})
	for _, p := range phases {
		if p.Mode != connModeStatic {
			t.Fatalf("expected static mode on phase %s", p.Phase)
		}
		if p.Phase == connPhaseTCP && p.State == connPhaseChecked {
			t.Fatal("static must not claim TCP checked")
		}
		if p.Phase == connPhaseRouting && p.State == connPhaseChecked {
			t.Fatal("static scaffold must not claim routing checked without provider API")
		}
	}
	if result.Status != connRunPartial || result.Verdict != connVerdictInconclusive {
		t.Fatalf("static runtime unproven expected partial/inconclusive, got %s/%s", result.Status, result.Verdict)
	}
}

func TestConnectivityAzureGcpDisabledByDefault(t *testing.T) {
	azure := connectivityCapabilityFor("azure")
	gcp := connectivityCapabilityFor("gcp")
	if azure == nil || gcp == nil {
		t.Fatal("missing capabilities")
	}
	if azure.Enabled || gcp.Enabled {
		t.Fatal("azure/gcp must be disabled until capability flags are set")
	}
	gaps := connectivityCapabilityGaps("azure", connModeLive, connProtocolTCP)
	if len(gaps) == 0 {
		t.Fatal("expected azure gaps when disabled")
	}
}

func TestConnectivityProbeCountAndPortBounds(t *testing.T) {
	if validateConnectivityPort(1) != nil || validateConnectivityPort(65535) != nil {
		t.Fatal("edge ports should be valid")
	}
	if validateConnectivityPort(-1) == nil || validateConnectivityPort(65536) == nil {
		t.Fatal("out of range ports invalid")
	}
}

func TestValidateConnectivityHostname(t *testing.T) {
	if validateConnectivityHostname("api.example.com") != nil {
		t.Fatal("bare hostname should pass")
	}
	if validateConnectivityHostname("https://api.example.com/path") == nil {
		t.Fatal("URL with scheme/path must fail")
	}
	if validateConnectivityHostname("api.example.com:443") == nil {
		t.Fatal("embedded port must fail")
	}
	if validateConnectivityHostname("api.example.com/foo") == nil {
		t.Fatal("path must fail")
	}
	if validateConnectivityHostname("[2001:db8::1]:443") == nil {
		t.Fatal("IPv6 host with embedded port must fail")
	}
}

func TestValidateConnectivitySourceRef(t *testing.T) {
	if validateConnectivitySourceRef("account/p · cluster/c · ns/n", "combined") != nil {
		t.Fatal("combined complete ref should pass")
	}
	if validateConnectivitySourceRef("account/p", "combined") == nil {
		t.Fatal("combined missing cluster/namespace must fail")
	}
	if validateConnectivitySourceRef("account/p · cluster/c", "cluster") != nil {
		t.Fatal("cluster source type should pass with account+cluster")
	}
	if validateConnectivitySourceRef("ns/checkout", "namespace") == nil {
		t.Fatal("namespace without cluster must fail")
	}
	if validateConnectivitySourceRef("account/p", "") == nil {
		t.Fatal("empty source_type must fail")
	}
	if validateConnectivitySourceRef("account/p · cluster/c · ns/n", "bogus") == nil {
		t.Fatal("unknown source_type must fail")
	}
}

func TestAlwaysBlockedConnectivityIP(t *testing.T) {
	if !alwaysBlockedConnectivityIP(net.ParseIP("127.0.0.1")) {
		t.Fatal("loopback must always block")
	}
	if !alwaysBlockedConnectivityIP(net.ParseIP("169.254.169.254")) {
		t.Fatal("metadata must always block")
	}
	if alwaysBlockedConnectivityIP(net.ParseIP("10.0.0.5")) {
		t.Fatal("RFC1918 is not always-blocked; allowlist decides")
	}
}

func TestConnectivityNewRunsDisabledEnv(t *testing.T) {
	t.Setenv("CONNECTIVITY_DISABLE_NEW_RUNS", "")
	if connectivityNewRunsDisabled() {
		t.Fatal("expected enabled by default")
	}
	t.Setenv("CONNECTIVITY_DISABLE_NEW_RUNS", "true")
	if !connectivityNewRunsDisabled() {
		t.Fatal("expected kill-switch on")
	}
}

func TestConnectivityRouteRest(t *testing.T) {
	cases := map[string]string{
		"/api/connectivity":                    "",
		"/api/connectivity/":                   "",
		"/api/connectivity/runs":               "runs",
		"/api/connectivity/runs/9/cancel":      "runs/9/cancel",
		"/api/devops/connectivity":             "",
		"/api/devops/connectivity/":            "",
		"/api/devops/connectivity/previews":    "previews",
		"/api/devops/connectivity/agent/jobs":  "agent/jobs",
		"/api/devops/connectivity/runs/3":      "runs/3",
	}
	for path, want := range cases {
		if got := connectivityRouteRest(path); got != want {
			t.Fatalf("%s: got %q want %q", path, got, want)
		}
	}
}

func TestBuildConnectivityAgentInstallDoc(t *testing.T) {
	doc := buildConnectivityAgentInstallDoc(connectivityAgent{ID: 3, Name: "edge"}, "https://api.example")
	if !strings.Contains(doc, "https://api.example") || !strings.Contains(doc, "CONNECTIVITY_AGENT_TOKEN") {
		t.Fatalf("unexpected install doc: %s", doc)
	}
	if !strings.Contains(doc, "workers/connectivity-agent/connectivity_probe_agent.py") {
		t.Fatal("expected nested worker path in install doc")
	}
	if !strings.Contains(doc, "inbound") {
		t.Fatal("expected inbound listener guidance")
	}
}
