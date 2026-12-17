package main

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

var (
	blockedConnectivityCIDRs = []string{
		"169.254.0.0/16",
		"169.254.169.254/32",
		"0.0.0.0/8",
		"127.0.0.0/8",
		"::1/128",
		"fe80::/10",
		"fc00::/7",
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
	}
)

func connectivityPlanHash(projectID, agentID, port int, host, protocol, mode, provider string) string {
	raw := fmt.Sprintf("%d|%d|%s|%d|%s|%s|%s", projectID, agentID, strings.ToLower(strings.TrimSpace(host)), port, strings.ToLower(protocol), strings.ToLower(mode), strings.ToLower(provider))
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

func normalizeConnectivityProtocol(protocol string) string {
	p := strings.ToLower(strings.TrimSpace(protocol))
	switch p {
	case connProtocolTCP, connProtocolTLS, connProtocolDNS:
		return p
	default:
		return ""
	}
}

func normalizeConnectivityMode(mode string) string {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case connModeLive, connModeStatic:
		return m
	default:
		return ""
	}
}

func isBlockedConnectivityTarget(host string, allowPrivate bool) (bool, string) {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" {
		return true, "destination host is required"
	}
	if host == "localhost" || host == "metadata" || host == "metadata.google.internal" || strings.HasSuffix(host, ".local") {
		return true, "localhost, link-local metadata, and .local names are blocked"
	}
	if strings.HasPrefix(host, "169.254.") || host == "169.254.169.254" {
		return true, "link-local and cloud metadata addresses are blocked"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false, ""
	}
	// Reuse expiry SSRF guard for non-allowlisted destinations.
	if !allowPrivate && !ipIsPublicForProbe(ip) {
		if ip.IsPrivate() {
			return true, "private destinations require an explicit allowlist policy"
		}
		return true, "loopback, link-local, unspecified, and multicast targets are blocked"
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true, "loopback, link-local, unspecified, and multicast targets are blocked"
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 169 && ip4[1] == 254 {
		return true, "link-local and cloud metadata addresses are blocked"
	}
	for _, cidr := range blockedConnectivityCIDRs {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			continue
		}
		if network.Contains(ip) {
			if allowPrivate && (strings.HasPrefix(cidr, "10.") || strings.HasPrefix(cidr, "172.16.") || strings.HasPrefix(cidr, "192.168.") || strings.HasPrefix(cidr, "fc00:")) {
				continue
			}
			// Always block metadata/link-local ranges even when private destinations are allowlisted.
			if strings.HasPrefix(cidr, "169.254.") || strings.HasPrefix(cidr, "0.0.0.0/") || strings.HasPrefix(cidr, "127.") || strings.HasPrefix(cidr, "::1") || strings.HasPrefix(cidr, "fe80:") {
				return true, "destination matches a blocked range (" + cidr + ")"
			}
			if !allowPrivate {
				return true, "destination matches a blocked range (" + cidr + ")"
			}
		}
	}
	return false, ""
}

func validateConnectivityPort(port int) error {
	if port < 1 || port > 65535 {
		return errConnectivityInvalid
	}
	return nil
}

func validateConnectivitySourceRef(sourceRef, sourceType string) error {
	ref := strings.TrimSpace(sourceRef)
	if ref == "" {
		return fmt.Errorf("execution point is required (account, cluster, and/or namespace)")
	}
	lower := strings.ToLower(ref)
	hasAccount := strings.Contains(lower, "account/")
	hasCluster := strings.Contains(lower, "cluster/")
	hasNS := strings.Contains(lower, "ns/")
	if !hasAccount && !hasCluster && !hasNS {
		return fmt.Errorf("execution point must include account/, cluster/, and/or ns/ segments")
	}
	if hasNS && !hasCluster {
		return fmt.Errorf("namespace requires a cluster in the execution point")
	}
	if hasCluster && !hasAccount {
		return fmt.Errorf("cluster requires an account / project in the execution point")
	}
	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case "combined":
		if !hasAccount || !hasCluster || !hasNS {
			return fmt.Errorf("combined source type requires account, cluster, and namespace")
		}
	case "account":
		if !hasAccount {
			return fmt.Errorf("account source type requires account/")
		}
	case "cluster":
		if !hasAccount || !hasCluster {
			return fmt.Errorf("cluster source type requires account and cluster")
		}
	case "namespace":
		if !hasAccount || !hasCluster || !hasNS {
			return fmt.Errorf("namespace source type requires account, cluster, and namespace")
		}
	case "":
		return fmt.Errorf("source_type is required (combined|account|cluster|namespace)")
	default:
		return fmt.Errorf("source_type must be combined, account, cluster, or namespace")
	}
	return nil
}

func validateConnectivityHostname(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return errConnectivityInvalid
	}
	lower := strings.ToLower(host)
	if strings.Contains(lower, "://") || strings.Contains(host, "/") || strings.Contains(host, " ") {
		return errConnectivityInvalid
	}
	// Reject host:port or IPv6 bracket forms with port — destination port is a separate field.
	if strings.Count(host, ":") == 1 {
		hostPart, portPart, ok := strings.Cut(host, ":")
		if ok && hostPart != "" && portPart != "" {
			if _, err := strconv.Atoi(portPart); err == nil {
				return errConnectivityInvalid
			}
		}
	}
	if strings.HasPrefix(host, "[") && strings.Contains(host, "]:") {
		return errConnectivityInvalid
	}
	return nil
}

func alwaysBlockedConnectivityIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 169 && ip4[1] == 254 {
		return true
	}
	return false
}

type connectivityProbeResult struct {
	Phases      []connectivityPhaseObservation
	Verdict     string
	Headline    string
	Explanation string
	Limitations []string
	Status      string
}

func runLocalConnectivityProbe(host string, port int, protocol string, connectTimeout time.Duration, cancelCheck func() bool) connectivityProbeResult {
	return runLocalConnectivityProbeWithPolicy(host, port, protocol, connectTimeout, false, cancelCheck)
}

func runLocalConnectivityProbeWithPolicy(host string, port int, protocol string, connectTimeout time.Duration, allowPrivate bool, cancelCheck func() bool) connectivityProbeResult {
	now := time.Now().UTC()
	phases := make([]connectivityPhaseObservation, 0, 4)
	limitations := []string{
		"A successful probe proves only the tested source, destination, protocol, and time.",
		"DNS success with a TCP timeout does not identify a firewall as the definite cause.",
	}

	if cancelCheck != nil && cancelCheck() {
		return connectivityProbeResult{
			Phases:      phases,
			Verdict:     connVerdictInconclusive,
			Headline:    "Analysis cancelled",
			Explanation: "Cancel stopped new probes; completed evidence is preserved.",
			Limitations: limitations,
			Status:      connRunCancelled,
		}
	}

	// DNS phase — resolve once, policy-check every address, then dial only a validated IP.
	dnsStart := time.Now()
	ips, err := net.LookupIP(host)
	dnsMS := int(time.Since(dnsStart).Milliseconds())
	if err != nil {
		detail := err.Error()
		category := "dns_failure"
		if strings.Contains(strings.ToLower(detail), "no such host") || strings.Contains(strings.ToLower(detail), "nxdomain") {
			category = "nxdomain"
		}
		phases = append(phases, connectivityPhaseObservation{
			Phase: connPhaseDNS, Mode: connModeLive, State: connPhaseFailed,
			LatencyMS: &dnsMS, Detail: detail, ErrorCategory: category, OccurredAt: now.Format(time.RFC3339),
		})
		phases = append(phases, notCheckedPhases(connPhaseRouting, connPhaseTCP, connPhaseTLS)...)
		return connectivityProbeResult{
			Phases: phases, Verdict: connVerdictBlocked, Headline: "DNS resolution failed",
			Explanation: "The destination hostname did not resolve from the probe source.", Limitations: limitations, Status: connRunCompleted,
		}
	}
	resolved := make([]string, 0, len(ips))
	approved := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		resolved = append(resolved, ip.String())
		if alwaysBlockedConnectivityIP(ip) {
			phases = append(phases, connectivityPhaseObservation{
				Phase: connPhaseDNS, Mode: connModeLive, State: connPhaseFailed,
				LatencyMS: &dnsMS, Detail: "DNS resolved to a disallowed address (loopback, link-local, or metadata)",
				Evidence: strings.Join(resolved, ", "), ErrorCategory: "rebinding_or_blocked", OccurredAt: now.Format(time.RFC3339),
			})
			phases = append(phases, notCheckedPhases(connPhaseRouting, connPhaseTCP, connPhaseTLS)...)
			return connectivityProbeResult{
				Phases: phases, Verdict: connVerdictBlocked, Headline: "Resolved destination blocked by policy",
				Explanation: "Every resolved address is rechecked before connect; loopback/link-local/metadata targets are never dialled.", Limitations: limitations, Status: connRunCompleted,
			}
		}
		if blocked, reason := isBlockedConnectivityTarget(ip.String(), allowPrivate); blocked {
			phases = append(phases, connectivityPhaseObservation{
				Phase: connPhaseDNS, Mode: connModeLive, State: connPhaseFailed,
				LatencyMS: &dnsMS, Detail: "DNS resolved to a disallowed address: " + reason,
				Evidence: strings.Join(resolved, ", "), ErrorCategory: "rebinding_or_blocked", OccurredAt: now.Format(time.RFC3339),
			})
			phases = append(phases, notCheckedPhases(connPhaseRouting, connPhaseTCP, connPhaseTLS)...)
			return connectivityProbeResult{
				Phases: phases, Verdict: connVerdictBlocked, Headline: "Resolved destination blocked by policy",
				Explanation: reason, Limitations: limitations, Status: connRunCompleted,
			}
		}
		approved = append(approved, ip)
	}
	phases = append(phases, connectivityPhaseObservation{
		Phase: connPhaseDNS, Mode: connModeLive, State: connPhaseChecked,
		LatencyMS: &dnsMS, Detail: "Resolved " + strconv.Itoa(len(resolved)) + " address(es)",
		Evidence: strings.Join(resolved, ", "), OccurredAt: now.Format(time.RFC3339),
	})
	phases = append(phases, connectivityPhaseObservation{
		Phase: connPhaseRouting, Mode: connModeLive, State: connPhaseNotChecked,
		Detail: "Intermediate hops are not invented. Use a provider static analysis for routing/security evidence where supported.",
		OccurredAt: now.Format(time.RFC3339),
	})

	if protocol == connProtocolDNS {
		return connectivityProbeResult{
			Phases: append(phases, notCheckedPhases(connPhaseTCP, connPhaseTLS)...),
			Verdict: connVerdictReachable, Headline: "DNS resolution succeeded",
			Explanation: "DNS resolved successfully. TCP and TLS were not requested.", Limitations: limitations, Status: connRunCompleted,
		}
	}

	if cancelCheck != nil && cancelCheck() {
		return connectivityProbeResult{
			Phases: phases, Verdict: connVerdictInconclusive, Headline: "Analysis cancelled",
			Explanation: "Cancel stopped new probes; completed evidence is preserved.", Limitations: limitations, Status: connRunCancelled,
		}
	}
	if len(approved) == 0 {
		phases = append(phases, notCheckedPhases(connPhaseTCP, connPhaseTLS)...)
		return connectivityProbeResult{
			Phases: phases, Verdict: connVerdictBlocked, Headline: "Resolved destination blocked by policy",
			Explanation: "No approved address remained after policy recheck.", Limitations: limitations, Status: connRunCompleted,
		}
	}

	// Dial the first approved IP only — do not re-resolve the hostname (DNS rebinding TOCTOU).
	dialIP := approved[0]
	addr := net.JoinHostPort(dialIP.String(), strconv.Itoa(port))
	tcpStart := time.Now()
	conn, err := net.DialTimeout("tcp", addr, connectTimeout)
	tcpMS := int(time.Since(tcpStart).Milliseconds())
	if err != nil {
		category := "tcp_failure"
		headline := "TCP connection failed"
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "refused") {
			category = "connection_refused"
		} else if strings.Contains(lower, "timeout") || strings.Contains(lower, "i/o timeout") {
			category = "timeout"
			headline = "TCP connection timed out"
		}
		phases = append(phases, connectivityPhaseObservation{
			Phase: connPhaseTCP, Mode: connModeLive, State: connPhaseFailed,
			LatencyMS: &tcpMS, Detail: err.Error() + " (dialled " + addr + ")", ErrorCategory: category, OccurredAt: time.Now().UTC().Format(time.RFC3339),
		})
		phases = append(phases, notCheckedPhases(connPhaseTLS)...)
		return connectivityProbeResult{
			Phases: phases, Verdict: connVerdictBlocked, Headline: headline,
			Explanation: "The probe source could not complete a TCP handshake to the tested destination and port.", Limitations: limitations, Status: connRunCompleted,
		}
	}
	defer func() { _ = conn.Close() }()
	phases = append(phases, connectivityPhaseObservation{
		Phase: connPhaseTCP, Mode: connModeLive, State: connPhaseChecked,
		LatencyMS: &tcpMS, Detail: "TCP handshake completed to " + addr, OccurredAt: time.Now().UTC().Format(time.RFC3339),
	})

	if protocol == connProtocolTCP {
		phases = append(phases, connectivityPhaseObservation{
			Phase: connPhaseTLS, Mode: connModeLive, State: connPhaseNotChecked,
			Detail: "TLS was not requested for this run.", OccurredAt: time.Now().UTC().Format(time.RFC3339),
		})
		return connectivityProbeResult{
			Phases: phases, Verdict: connVerdictReachable, Headline: "TCP connection succeeded",
			Explanation: "TCP handshake completed from the registered probe source. TLS was not tested.", Limitations: limitations, Status: connRunCompleted,
		}
	}

	tlsStart := time.Now()
	tlsConn := tls.Client(conn, &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: false,
	})
	_ = tlsConn.SetDeadline(time.Now().Add(connectTimeout))
	err = tlsConn.Handshake()
	tlsMS := int(time.Since(tlsStart).Milliseconds())
	if err != nil {
		category := "tls_failure"
		headline := "TLS handshake failed"
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "certificate") || strings.Contains(lower, "hostname") {
			category = "hostname_mismatch_or_cert"
			headline = "TLS certificate validation failed"
		}
		phases = append(phases, connectivityPhaseObservation{
			Phase: connPhaseTLS, Mode: connModeLive, State: connPhaseFailed,
			LatencyMS: &tlsMS, Detail: err.Error(), ErrorCategory: category, OccurredAt: time.Now().UTC().Format(time.RFC3339),
		})
		return connectivityProbeResult{
			Phases: phases, Verdict: connVerdictBlocked, Headline: headline,
			Explanation: "TCP succeeded but TLS validation failed. TLS validation remains enabled.", Limitations: limitations, Status: connRunCompleted,
		}
	}
	state := tlsConn.ConnectionState()
	peer := ""
	if len(state.PeerCertificates) > 0 {
		cert := state.PeerCertificates[0]
		peer = fmt.Sprintf("subject=%s issuer=%s not_after=%s", cert.Subject.CommonName, cert.Issuer.CommonName, cert.NotAfter.UTC().Format(time.RFC3339))
	}
	_ = tlsConn.Close()
	phases = append(phases, connectivityPhaseObservation{
		Phase: connPhaseTLS, Mode: connModeLive, State: connPhaseChecked,
		LatencyMS: &tlsMS, Detail: "TLS handshake and hostname validation succeeded", Evidence: peer, OccurredAt: time.Now().UTC().Format(time.RFC3339),
	})
	return connectivityProbeResult{
		Phases: phases, Verdict: connVerdictReachable, Headline: "TLS connection succeeded",
		Explanation: "DNS, TCP, and TLS phases completed from the registered probe source.", Limitations: limitations, Status: connRunCompleted,
	}
}

func notCheckedPhases(phases ...string) []connectivityPhaseObservation {
	out := make([]connectivityPhaseObservation, 0, len(phases))
	now := time.Now().UTC().Format(time.RFC3339)
	for _, phase := range phases {
		out = append(out, connectivityPhaseObservation{
			Phase: phase, Mode: connModeLive, State: connPhaseNotChecked,
			Detail: "Not checked for this run.", OccurredAt: now,
		})
	}
	return out
}

func connectivityHeadlineForStatus(status, verdict, fallback string) string {
	if strings.TrimSpace(fallback) != "" {
		return fallback
	}
	switch status {
	case connRunCancelled:
		return "Analysis cancelled"
	case connRunTimedOut:
		return "Analysis timed out"
	case connRunFailed:
		return "Analysis failed"
	case connRunPartial:
		return "Analysis inconclusive"
	}
	switch verdict {
	case connVerdictReachable:
		return "Reachable at tested layer"
	case connVerdictBlocked:
		return "Blocked with evidence"
	default:
		return "Analysis inconclusive"
	}
}
