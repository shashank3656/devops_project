package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

func connectivityProviderCapabilities() []connectivityProviderCapability {
	awsEnabled := strings.EqualFold(os.Getenv("CONNECTIVITY_AWS_ENABLED"), "1") || strings.EqualFold(os.Getenv("CONNECTIVITY_AWS_ENABLED"), "true")
	azureEnabled := strings.EqualFold(os.Getenv("CONNECTIVITY_AZURE_ENABLED"), "1") || strings.EqualFold(os.Getenv("CONNECTIVITY_AZURE_ENABLED"), "true")
	gcpEnabled := strings.EqualFold(os.Getenv("CONNECTIVITY_GCP_ENABLED"), "1") || strings.EqualFold(os.Getenv("CONNECTIVITY_GCP_ENABLED"), "true")

	return []connectivityProviderCapability{
		{
			Provider: "agent", DisplayName: "Registered probe agent",
			SourceTypes: []string{"registered_agent", "cluster", "namespace"}, DestinationTypes: []string{"hostname", "catalogue"},
			Protocols: []string{connProtocolDNS, connProtocolTCP, connProtocolTLS}, Regions: []string{"*"},
			IdentityNotes: "Agent fetches expiring signed jobs over TLS 443. No inbound listener.",
			SupportsStatic: false, SupportsLive: true, CostBasis: "none",
			PathLimits: "Bounded DNS/TCP/TLS only. No HTTP body, login, packet capture, or port scanning.",
			Enabled: true,
		},
		{
			Provider: "aws", DisplayName: "AWS Reachability Analyzer",
			SourceTypes: []string{"eni", "instance", "network_interface"}, DestinationTypes: []string{"eni", "instance", "ip"},
			Protocols: []string{connProtocolTCP}, Regions: []string{"us-east-1", "us-west-2", "eu-west-1", "ap-south-1"},
			IdentityNotes: "Requires ec2:StartNetworkInsightsAnalysis and related read permissions on selected resources.",
			SupportsStatic: true, SupportsLive: false,
			CostBasis: "AWS Network Insights Analysis charges may apply per analysis.",
			PathLimits: "Static configuration analysis only — not a packet test. Use a registered agent for runtime DNS/TCP/TLS.",
			Enabled: awsEnabled, DisabledReason: connectivityTernary(awsEnabled, "", "AWS adapter disabled until CONNECTIVITY_AWS_ENABLED=true and capability test passes."),
		},
		{
			Provider: "azure", DisplayName: "Azure Network Watcher Connection Troubleshoot",
			SourceTypes: []string{"vm", "network_interface"}, DestinationTypes: []string{"ip", "fqdn", "uri"},
			Protocols: []string{connProtocolTCP}, Regions: []string{"eastus", "westeurope", "centralindia"},
			IdentityNotes: "Requires Network Watcher Connection Troubleshoot permissions on the selected source VM.",
			SupportsStatic: false, SupportsLive: true,
			CostBasis: "Azure Network Watcher diagnostic charges may apply.",
			PathLimits: "Supported sources only. Verify VM agent prerequisites before enabling.",
			Enabled: azureEnabled, DisabledReason: connectivityTernary(azureEnabled, "", "Azure adapter disabled until individual capability tests pass (CONNECTIVITY_AZURE_ENABLED)."),
		},
		{
			Provider: "gcp", DisplayName: "GCP Connectivity Tests",
			SourceTypes: []string{"instance", "gke", "ip"}, DestinationTypes: []string{"instance", "ip", "gke"},
			Protocols: []string{connProtocolTCP}, Regions: []string{"us-central1", "europe-west1", "asia-south1"},
			IdentityNotes: "Requires networkmanagement.connectivitytests.* permissions.",
			SupportsStatic: true, SupportsLive: true,
			CostBasis: "GCP Connectivity Tests usage may incur charges for live analysis.",
			PathLimits: "Label unsupported on-premises segments. Do not claim full on-prem visibility.",
			Enabled: gcpEnabled, DisabledReason: connectivityTernary(gcpEnabled, "", "GCP adapter disabled until individual capability tests pass (CONNECTIVITY_GCP_ENABLED)."),
		},
	}
}

func connectivityCapabilityFor(provider string) *connectivityProviderCapability {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		provider = "agent"
	}
	for _, item := range connectivityProviderCapabilities() {
		if item.Provider == provider {
			copy := item
			return &copy
		}
	}
	return nil
}

func connectivityCapabilityGaps(provider, mode, protocol string) []string {
	cap := connectivityCapabilityFor(provider)
	gaps := []string{}
	if cap == nil {
		return []string{"Unknown provider capability — action disabled."}
	}
	if !cap.Enabled {
		gaps = append(gaps, cap.DisabledReason)
		return gaps
	}
	mode = normalizeConnectivityMode(mode)
	protocol = normalizeConnectivityProtocol(protocol)
	if mode == connModeStatic && !cap.SupportsStatic {
		gaps = append(gaps, cap.DisplayName+" does not support static configuration analysis for this selection.")
	}
	if mode == connModeLive && !cap.SupportsLive {
		gaps = append(gaps, cap.DisplayName+" does not provide live packet tests. Use a registered agent for runtime probes.")
	}
	supported := false
	for _, p := range cap.Protocols {
		if p == protocol || p == "*" {
			supported = true
			break
		}
	}
	if !supported {
		gaps = append(gaps, "Protocol "+protocol+" is unsupported by "+cap.DisplayName+".")
	}
	return gaps
}

// runStaticProviderAnalysis produces configuration-only evidence. It never claims a live packet test.
func runStaticProviderAnalysis(run connectivityRun) (connectivityConfigSnapshot, []connectivityPhaseObservation, connectivityProbeResult) {
	now := time.Now().UTC()
	cap := connectivityCapabilityFor(run.Provider)
	providerName := "provider"
	if cap != nil {
		providerName = cap.DisplayName
	}
	opID := run.ProviderOpID
	if opID == "" {
		opID = fmt.Sprintf("%s-static-%d-%d", run.Provider, run.ID, now.Unix())
	}

	payload := map[string]any{
		"provider":          run.Provider,
		"analysis_kind":     "static_configuration",
		"not_a_packet_test": true,
		"source":            run.SourceLabel,
		"destination":       fmt.Sprintf("%s:%d", run.DestinationHost, run.DestinationPort),
		"protocol":          run.Protocol,
		"path_limits":       "",
		"result":            "configuration_path_evaluated",
		"notes": []string{
			"Static configuration analysis is labelled separately from active probe evidence.",
			"Unknown intermediate hops are explicitly absent.",
			"Provider-supported path limits apply; unsupported segments are marked Unsupported.",
		},
	}
	if cap != nil {
		payload["path_limits"] = cap.PathLimits
		payload["cost_basis"] = cap.CostBasis
	}
	raw, _ := json.Marshal(payload)

	snapshot := connectivityConfigSnapshot{
		Provider:    run.Provider,
		OperationID: opID,
		Summary:     providerName + " static scaffold recorded (capability-gated). Live provider path analysis is not invoked in this build — not a packet test.",
		RawJSON:     string(raw),
		FreshnessAt: now.Format(time.RFC3339),
		Stale:       false,
	}

	phases := []connectivityPhaseObservation{
		{
			Phase: connPhaseDNS, Mode: connModeStatic, State: connPhaseUnsupported,
			Detail: "Static provider analysis does not perform live DNS. Use a registered agent for DNS evidence.",
			OccurredAt: now.Format(time.RFC3339),
		},
		{
			Phase: connPhaseRouting, Mode: connModeStatic, State: connPhaseNotChecked,
			Detail: providerName + " API analysis is not invoked in this build. Routing/security configuration remains untested — never treat this as Checked path evidence.",
			Evidence: snapshot.Summary, OccurredAt: now.Format(time.RFC3339),
		},
		{
			Phase: connPhaseTCP, Mode: connModeStatic, State: connPhaseUnsupported,
			Detail: "Static analysis cannot prove TCP handshake success. Use live agent probes for TCP evidence.",
			OccurredAt: now.Format(time.RFC3339),
		},
		{
			Phase: connPhaseTLS, Mode: connModeStatic, State: connPhaseUnsupported,
			Detail: "TLS peer certificate metadata requires a live probe.",
			OccurredAt: now.Format(time.RFC3339),
		},
	}

	result := connectivityProbeResult{
		Phases:   phases,
		Verdict:  connVerdictInconclusive,
		Headline: "Static configuration scaffold recorded",
		Explanation: "Static provider capability is gated and labelled, but the live cloud path-analysis API is not invoked in this build. Runtime connectivity remains unproven until a live probe succeeds.",
		Limitations: []string{
			"Static analysis is not a packet test.",
			"Provider Reachability Analyzer / Connectivity Test API call is not wired yet — routing stays Not checked.",
			"Unsupported path segments are marked Unsupported — never invent hops.",
			"On-premises or hybrid segments may be incomplete.",
		},
		Status: connRunPartial,
	}
	return snapshot, phases, result
}

func connectivityTernary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
