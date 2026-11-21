package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func connectivityHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	path := r.URL.Path
	rest := connectivityRouteRest(path)

	// Agent endpoints authenticate with agent token, not user session.
	if rest == "agent/jobs" || rest == "agent/heartbeat" || strings.HasPrefix(rest, "agent/jobs/") {
		serveConnectivityAgentAPI(w, r, rest)
		return
	}

	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}

	switch {
	case rest == "" || rest == "summary":
		serveConnectivityHome(w, r, userID)
	case rest == "capabilities":
		serveConnectivityCapabilities(w, r)
	case rest == "previews":
		serveConnectivityPreviews(w, r, userID)
	case rest == "runs":
		serveConnectivityRuns(w, r, userID)
	case strings.HasPrefix(rest, "runs/") && strings.HasSuffix(rest, "/cancel"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "runs/"), "/cancel"))
		serveConnectivityCancel(w, r, userID, id)
	case strings.HasPrefix(rest, "runs/") && strings.HasSuffix(rest, "/compare"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "runs/"), "/compare"))
		serveConnectivityCompare(w, r, userID, id)
	case strings.HasPrefix(rest, "runs/") && strings.HasSuffix(rest, "/incident-link"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "runs/"), "/incident-link"))
		serveConnectivityIncidentLink(w, r, userID, id)
	case strings.HasPrefix(rest, "runs/") && strings.HasSuffix(rest, "/create-incident"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "runs/"), "/create-incident"))
		serveConnectivityCreateIncident(w, r, userID, id)
	case strings.HasPrefix(rest, "runs/") && strings.HasSuffix(rest, "/save-pair"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "runs/"), "/save-pair"))
		serveConnectivitySavePair(w, r, userID, id)
	case strings.HasPrefix(rest, "runs/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "runs/"))
		serveConnectivityRunDetail(w, r, userID, id)
	case rest == "agents":
		serveConnectivityAgents(w, r, userID)
	case strings.HasPrefix(rest, "agents/") && strings.HasSuffix(rest, "/install"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "agents/"), "/install"))
		serveConnectivityAgentInstall(w, r, userID, id)
	case strings.HasPrefix(rest, "agents/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "agents/"))
		serveConnectivityAgentDetail(w, r, userID, id)
	case rest == "endpoints":
		serveConnectivityEndpoints(w, r, userID)
	case strings.HasPrefix(rest, "endpoints/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "endpoints/"))
		serveConnectivityEndpointDetail(w, r, userID, id)
	case rest == "seed-fixtures":
		serveConnectivitySeedFixtures(w, r, userID)
	default:
		writeAPIError(w, r, http.StatusNotFound, "Unknown connectivity route.", nil)
	}
}

func serveConnectivityHome(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
	if projectID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "project_id is required.", errConnectivityInvalid)
		return
	}
	if !userCanAccessConnectivityProject(userID, projectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
		return
	}
	environment := strings.TrimSpace(r.URL.Query().Get("environment"))
	if !isConcreteConnectivityEnvironment(environment) {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "A concrete environment is required. All environments is not a valid connectivity scope.", errConnectivityInvalid)
		return
	}
	periodHours, _ := strconv.Atoi(r.URL.Query().Get("period_hours"))
	if periodHours <= 0 {
		periodHours = 24
	}
	summary, err := summarizeConnectivity(projectID, environment, periodHours)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Summary could not be loaded.", err)
		return
	}
	runs, err := listConnectivityRuns(projectID, environment, 25)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Recent diagnostics could not be loaded.", err)
		return
	}
	agents, _ := listConnectivityAgents(projectID, environment)
	pairs, _ := listConnectivitySavedPairs(projectID, environment)
	note := "Recent diagnostics and saved endpoint pairs. A successful probe proves only the tested source, destination, protocol, and time."
	setupNeeded := true
	for _, agent := range agents {
		if !agent.IsFixture && !strings.EqualFold(agent.SourceKind, "fixture") {
			setupNeeded = false
			break
		}
	}
	if setupNeeded {
		note = "No probe agent connected. Connect an agent or choose a supported provider source before running live diagnostics. Fixture rows are not genuine evidence."
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary":      summary,
		"runs":         runs,
		"agents":       agents,
		"saved_pairs":  pairs,
		"setup_needed": setupNeeded,
		"note":         note,
		"status":       "ok",
	})
}

func serveConnectivityCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"capabilities": connectivityProviderCapabilities(),
		"status":       "ok",
	})
}

func serveConnectivityPreviews(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		ProjectID       int    `json:"project_id"`
		Environment     string `json:"environment"`
		SourceRef       string `json:"source_ref"`
		SourceAgentID   int    `json:"source_agent_id"`
		DestinationRef  string `json:"destination_ref"`
		DestinationHost string `json:"destination_host"`
		Protocol        string `json:"protocol"`
		Port            int    `json:"port"`
		Mode            string `json:"mode"`
		Provider        string `json:"provider"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Invalid preview payload.", errConnectivityInvalid)
		return
	}
	if body.ProjectID <= 0 || !userCanAccessConnectivityProject(userID, body.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
		return
	}
	if !isConcreteConnectivityEnvironment(body.Environment) {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "A concrete environment is required.", errConnectivityInvalid)
		return
	}
	if !projectHasConnectivityEnvironment(body.ProjectID, body.Environment) {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "Environment is not registered for this project.", errConnectivityInvalid)
		return
	}
	protocol := normalizeConnectivityProtocol(body.Protocol)
	mode := normalizeConnectivityMode(body.Mode)
	if protocol == "" || mode == "" {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "protocol and mode are required (dns|tcp|tls and live|static).", errConnectivityInvalid)
		return
	}
	if protocol == connProtocolDNS {
		if body.Port == 0 {
			body.Port = 53
		}
		// DNS does not use a destination service port; ignore non-default values in the plan.
		body.Port = 53
	} else if err := validateConnectivityPort(body.Port); err != nil {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "port must be 1–65535.", errConnectivityInvalid)
		return
	}
	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	if provider == "" {
		if mode == connModeStatic {
			provider = "aws"
		} else {
			provider = "agent"
		}
	}
	host := strings.TrimSpace(body.DestinationHost)
	if host == "" {
		host = strings.TrimSpace(body.DestinationRef)
	}
	if host == "" {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "destination_host or destination_ref is required.", errConnectivityInvalid)
		return
	}
	if err := validateConnectivityHostname(host); err != nil {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "hostname must be a bare hostname or IP — no scheme, path, or embedded port.", errConnectivityInvalid)
		return
	}
	allowPrivate := hostnameAllowlisted(body.ProjectID, body.Environment, host)
	if blocked, reason := isBlockedConnectivityTarget(host, allowPrivate); blocked {
		writeAPIError(w, r, http.StatusUnprocessableEntity, reason, errConnectivityInvalid)
		return
	}
	// External targets disabled by default until allowlisted (except when env explicitly opens them).
	if !allowPrivate && !connectivityExternalTargetsOpen() && looksLikePublicHostname(host) {
		// still allow; BRD says disable external by default — enforce via allowlist for non-RFC1918
		if !hostnameAllowlisted(body.ProjectID, body.Environment, host) && !connectivityAllowUnlistedExternal() {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "External destinations are disabled until allowlisted for this project.", errConnectivityDenied)
			return
		}
	}

	agentID := body.SourceAgentID
	sourceLabel := strings.TrimSpace(body.SourceRef)
	if mode == connModeStatic && sourceLabel == "" {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "A concrete cloud source resource is required for static analysis.", errConnectivityInvalid)
		return
	}
	if provider == "agent" || mode == connModeLive {
		if agentID <= 0 {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "A registered probe agent is required for live checks.", errConnectivityInvalid)
			return
		}
		agent, err := getConnectivityAgent(agentID)
		if err != nil || agent.ProjectID != body.ProjectID {
			writeAPIError(w, r, http.StatusForbidden, "Selected source agent is not permitted.", errConnectivityDenied)
			return
		}
		if agent.IsFixture || strings.EqualFold(agent.SourceKind, "fixture") {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Fixture agents cannot be used for live diagnostics. Register a real probe agent.", errConnectivityInvalid)
			return
		}
		if agent.OwnerTeamID != nil && !userIsConnectivityTeamMember(userID, *agent.OwnerTeamID) {
			writeAPIError(w, r, http.StatusForbidden, "You are not a member of the agent owner team.", errConnectivityDenied)
			return
		}
		sourceLabel = agent.Name
		presented := presentConnectivityAgent(agent)
		if presented.Status == connAgentMissing {
			// Preview still allowed; run finalises Inconclusive if the agent stays offline.
		}
	}
	gaps := connectivityCapabilityGaps(provider, mode, protocol)
	cap := connectivityCapabilityFor(provider)
	estimated := ""
	approval := false
	if cap != nil && strings.TrimSpace(cap.CostBasis) != "" && cap.CostBasis != "none" {
		estimated = cap.CostBasis
		approval = true
	}
	if len(gaps) > 0 && mode == connModeStatic && provider != "agent" {
		// still return preview with gaps so UI can disable run
	}
	resolved := host
	if ip := net.ParseIP(host); ip != nil {
		resolved = ip.String()
	}
	planHash := connectivityPlanHash(body.ProjectID, agentID, body.Port, host, protocol, mode, provider)
	probeCount := 1
	if protocol != connProtocolDNS {
		probeCount = 1 // MVP: one bounded probe per phase set; hard max 3 probes/run
	}
	if probeCount > 3 {
		probeCount = 3
	}
	preview, err := createConnectivityPreview(connectivityPreview{
		ProjectID: body.ProjectID, Environment: body.Environment, SourceAgentID: agentID, SourceLabel: sourceLabel,
		DestinationHost: host, DestinationPort: body.Port, Protocol: protocol, Mode: mode, Provider: provider,
		ResolvedTarget: resolved, PlanHash: planHash, ProbeCount: probeCount, ConnectTimeoutSec: 5, OverallTimeoutSec: 60,
		EstimatedCharge: estimated, CapabilityGaps: gaps, ApprovalRequired: approval,
	}, userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Preview could not be created.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preview": preview,
		"note":    "Preview shows source execution point, resolved target, port, timeout, probe count, and provider charges if known. Permission is required before an active probe or paid provider analysis.",
		"status":  "ok",
	})
}

func serveConnectivityRuns(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		if projectID <= 0 || !userCanAccessConnectivityProject(userID, projectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
			return
		}
		runs, err := listConnectivityRuns(projectID, r.URL.Query().Get("environment"), 50)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Runs could not be loaded.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "status": "ok"})
	case http.MethodPost:
		var body struct {
			PreviewID int    `json:"preview_id"`
			PlanHash  string `json:"plan_hash"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Invalid run payload.", errConnectivityInvalid)
			return
		}
		preview, err := getConnectivityPreview(body.PreviewID)
		if err != nil {
			writeAPIError(w, r, http.StatusNotFound, "Preview not found or expired.", err)
			return
		}
		if !userCanAccessConnectivityProject(userID, preview.ProjectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
			return
		}
		expires, _ := time.Parse(time.RFC3339, preview.ExpiresAt)
		if time.Now().UTC().After(expires) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Preview expired. Create a new preview.", errConnectivityInvalid)
			return
		}
		if strings.TrimSpace(body.PlanHash) == "" || body.PlanHash != preview.PlanHash {
			writeAPIError(w, r, http.StatusConflict, "plan_hash does not match the preview. Recreate the preview.", errConnectivityConflict)
			return
		}
		if len(preview.CapabilityGaps) > 0 {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Capability gaps block this run: "+strings.Join(preview.CapabilityGaps, "; "), errConnectivityInvalid)
			return
		}
		if preview.ApprovalRequired && !connectivityPaidAnalysisApproved(r) {
			writeAPIError(w, r, http.StatusForbidden, "Paid provider analysis requires explicit approval (X-Connectivity-Approve: 1) after reviewing the preview charge warning.", errConnectivityDenied)
			return
		}
		idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if preview.ApprovalRequired && idemKey == "" {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Paid provider analysis requires an Idempotency-Key so charges are not duplicated.", errConnectivityInvalid)
			return
		}
		if connectivityNewRunsDisabled() {
			writeAPIError(w, r, http.StatusServiceUnavailable, "New connectivity runs are disabled (rollback kill-switch). Existing evidence is unchanged.", errConnectivityDenied)
			return
		}
		if limited, retryAfter := connectivityRateLimited(preview.ProjectID, preview.DestinationHost); limited {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeAPIError(w, r, http.StatusTooManyRequests, fmt.Sprintf("Rate limit: too many probes to this destination. Retry after %d seconds.", retryAfter), errConnectivityInvalid)
			return
		}
		run, replay, err := createConnectivityRun(connectivityRun{
			ProjectID: preview.ProjectID, Environment: preview.Environment, PreviewID: preview.ID, PlanHash: preview.PlanHash,
			SourceAgentID: preview.SourceAgentID, SourceLabel: preview.SourceLabel, DestinationHost: preview.DestinationHost,
			DestinationPort: preview.DestinationPort, Protocol: preview.Protocol, Mode: preview.Mode, Provider: preview.Provider,
		}, userID, idemKey)
		if errors.Is(err, errConnectivityConflict) {
			writeAPIError(w, r, http.StatusConflict, "Idempotency-Key was reused with a different payload.", err)
			return
		}
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Run could not be created.", err)
			return
		}
		status := http.StatusAccepted
		if replay {
			status = http.StatusOK
		}
		writeJSON(w, status, map[string]any{
			"run":      run,
			"job_id":   run.ID,
			"status_url": fmt.Sprintf("/api/connectivity/runs/%d", run.ID),
			"replay":   replay,
			"status":   "ok",
		})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveConnectivityRunDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	run, err := getConnectivityRun(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Diagnostic run not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, run.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This diagnostic is not permitted.", errConnectivityDenied)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run, "status": "ok"})
}

func serveConnectivityCancel(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	run, err := getConnectivityRun(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Diagnostic run not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, run.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This diagnostic is not permitted.", errConnectivityDenied)
		return
	}
	if err := requestConnectivityRunCancel(id, &userID); err != nil {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "Run is not cancellable in its current state.", err)
		return
	}
	updated, _ := getConnectivityRun(id)
	writeJSON(w, http.StatusOK, map[string]any{"run": updated, "note": "Cancel stops new probes and preserves completed evidence.", "status": "ok"})
}

func serveConnectivityCompare(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	run, err := getConnectivityRun(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Diagnostic run not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, run.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This diagnostic is not permitted.", errConnectivityDenied)
		return
	}
	previous, err := findComparableConnectivityRun(run.ProjectID, run.SourceAgentID, run.DestinationPort, run.DestinationHost, run.Protocol, run.Mode, run.ID)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"current": run,
			"previous": nil,
			"note":    "No prior run with matching endpoints and mode. Comparisons require identical source, destination, protocol, and mode.",
			"status":  "ok",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current":  run,
		"previous": previous,
		"note":     "Compared only because endpoints and mode match. Differences do not invent causation.",
		"status":   "ok",
	})
}

func serveConnectivityIncidentLink(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	run, err := getConnectivityRun(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Diagnostic run not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, run.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This diagnostic is not permitted.", errConnectivityDenied)
		return
	}
	var body struct {
		IncidentID     int    `json:"incident_id"`
		IncidentNumber string `json:"incident_number"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil || body.IncidentID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "incident_id is required.", errConnectivityInvalid)
		return
	}
	if strings.TrimSpace(body.IncidentNumber) == "" {
		body.IncidentNumber = fmt.Sprintf("INC-%d", body.IncidentID)
	}
	if err := linkConnectivityIncident(id, body.IncidentID, body.IncidentNumber, &userID); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Incident link failed.", err)
		return
	}
	updated, _ := getConnectivityRun(id)
	writeJSON(w, http.StatusOK, map[string]any{"run": updated, "status": "ok"})
}

func serveConnectivityCreateIncident(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	run, err := getConnectivityRun(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Diagnostic run not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, run.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This diagnostic is not permitted.", errConnectivityDenied)
		return
	}
	if run.LinkedIncidentID != nil && *run.LinkedIncidentID > 0 {
		updated, _ := getConnectivityRun(id)
		writeJSON(w, http.StatusOK, map[string]any{"run": updated, "note": "Diagnostic already linked to an incident.", "status": "ok"})
		return
	}
	title := run.Headline
	if title == "" {
		title = "Connectivity diagnostic"
	}
	notes := fmt.Sprintf("Created from Cloud Connectivity Investigator #%d.\nSource: %s\nDestination: %s:%d\nProtocol: %s\nMode: %s\nVerdict: %s\nEvidence remains in /connectivity/%d.\nNo automatic firewall or network changes were made.",
		run.ID, run.SourceLabel, run.DestinationHost, run.DestinationPort, run.Protocol, run.Mode, run.Verdict, run.ID)
	created, err := createStandaloneIncident(nil, "sev2", "investigating", "l1", &userID, title, notes, &userID, run.ProjectID, run.SourceLabel, run.Environment)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Incident could not be created.", err)
		return
	}
	number := created.IncidentNumber
	if strings.TrimSpace(number) == "" {
		number = fmt.Sprintf("INC-%d", created.ID)
	}
	if err := linkConnectivityIncident(id, created.ID, number, &userID); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Incident created but link failed.", err)
		return
	}
	updated, _ := getConnectivityRun(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"run":      updated,
		"incident": created,
		"note":     "Diagnostic report attached to the new incident. No automatic cloud or firewall changes.",
		"status":   "ok",
	})
}

func serveConnectivitySavePair(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	run, err := getConnectivityRun(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Diagnostic run not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, run.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This diagnostic is not permitted.", errConnectivityDenied)
		return
	}
	label := fmt.Sprintf("%s → %s:%d", run.SourceLabel, run.DestinationHost, run.DestinationPort)
	pair, err := saveConnectivityPair(connectivitySavedPair{
		ProjectID: run.ProjectID, Environment: run.Environment, Label: label,
		SourceAgentID: run.SourceAgentID, DestinationHost: run.DestinationHost, DestinationPort: run.DestinationPort,
		Protocol: run.Protocol, Mode: run.Mode,
	})
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Saved pair could not be created.", err)
		return
	}
	_ = appendConnectivityActivity(id, &userID, "pair_saved", "Saved endpoint pair for comparison.")
	writeJSON(w, http.StatusOK, map[string]any{"pair": pair, "status": "ok"})
}

func serveConnectivityAgents(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		if projectID <= 0 || !userCanAccessConnectivityProject(userID, projectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
			return
		}
		agents, err := listConnectivityAgents(projectID, r.URL.Query().Get("environment"))
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Agents could not be loaded.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"agents": agents, "status": "ok"})
	case http.MethodPost:
		var body struct {
			connectivityAgent
			SourceType string `json:"source_type"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Invalid agent payload.", errConnectivityInvalid)
			return
		}
		if body.ProjectID <= 0 || !userCanAccessConnectivityProject(userID, body.ProjectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
			return
		}
		if !isConcreteConnectivityEnvironment(body.Environment) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "A concrete environment is required.", errConnectivityInvalid)
			return
		}
		if !projectHasConnectivityEnvironment(body.ProjectID, body.Environment) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Environment is not registered for this project.", errConnectivityInvalid)
			return
		}
		body.Name = strings.TrimSpace(body.Name)
		if body.Name == "" {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Agent name is required.", errConnectivityInvalid)
			return
		}
		body.Region = strings.TrimSpace(body.Region)
		if body.Region == "" {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Region is required so the execution location is known.", errConnectivityInvalid)
			return
		}
		body.SourceRef = strings.TrimSpace(body.SourceRef)
		if err := validateConnectivitySourceRef(body.SourceRef, body.SourceType); err != nil {
			writeAPIError(w, r, http.StatusUnprocessableEntity, err.Error(), errConnectivityInvalid)
			return
		}
		if body.SourceKind == "" {
			body.SourceKind = "registered_agent"
		}
		if body.OwnerTeamID != nil && !userIsConnectivityTeamMember(userID, *body.OwnerTeamID) {
			writeAPIError(w, r, http.StatusForbidden, "You are not a member of the selected owner team.", errConnectivityDenied)
			return
		}
		agent, token, err := createConnectivityAgent(body.connectivityAgent, userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Agent could not be registered.", err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"agent":        agent,
			"agent_token":  token,
			"token_note":   "Token is shown once. Store it as CONNECTIVITY_AGENT_TOKEN for the outbound agent.",
			"status":       "ok",
		})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveConnectivityAgentDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	agent, err := getConnectivityAgent(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Agent not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, agent.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This agent is not permitted.", errConnectivityDenied)
		return
	}
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent": agent, "status": "ok"})
}

func serveConnectivityAgentInstall(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	agent, err := getConnectivityAgent(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Agent not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, agent.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This agent is not permitted.", errConnectivityDenied)
		return
	}
	apiURL := strings.TrimSpace(r.URL.Query().Get("api_url"))
	if apiURL == "" {
		apiURL = "https://REPLACE_WITH_API_HOST"
	}
	doc := buildConnectivityAgentInstallDoc(agent, apiURL)
	writeJSON(w, http.StatusOK, map[string]any{
		"agent":   agent,
		"install": doc,
		"status":  "ok",
	})
}

func serveConnectivityEndpoints(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		if projectID <= 0 || !userCanAccessConnectivityProject(userID, projectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
			return
		}
		items, err := listConnectivityEndpoints(projectID, r.URL.Query().Get("environment"))
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Endpoints could not be loaded.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"endpoints": items, "status": "ok"})
	case http.MethodPost:
		var body connectivityEndpoint
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Invalid endpoint payload.", errConnectivityInvalid)
			return
		}
		if body.ProjectID <= 0 || !userCanAccessConnectivityProject(userID, body.ProjectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
			return
		}
		if !isConcreteConnectivityEnvironment(body.Environment) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "A concrete environment is required.", errConnectivityInvalid)
			return
		}
		if !projectHasConnectivityEnvironment(body.ProjectID, body.Environment) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Environment is not registered for this project.", errConnectivityInvalid)
			return
		}
		body.Hostname = strings.TrimSpace(strings.ToLower(body.Hostname))
		if body.Hostname == "" {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "hostname is required.", errConnectivityInvalid)
			return
		}
		if err := validateConnectivityHostname(body.Hostname); err != nil {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "hostname must be a bare hostname or IP — no scheme, path, or embedded port.", errConnectivityInvalid)
			return
		}
		if blocked, reason := isBlockedConnectivityTarget(body.Hostname, true); blocked && !body.Allowlisted {
			writeAPIError(w, r, http.StatusUnprocessableEntity, reason, errConnectivityInvalid)
			return
		}
		if body.Kind == "" {
			body.Kind = "hostname"
		}
		if body.Protocol == "" {
			body.Protocol = connProtocolTLS
		}
		body.Protocol = normalizeConnectivityProtocol(body.Protocol)
		if body.Protocol == "" {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "protocol must be dns, tcp, or tls.", errConnectivityInvalid)
			return
		}
		if body.Protocol == connProtocolDNS {
			body.Port = 53
		} else {
			if body.Port == 0 {
				body.Port = 443
			}
			if err := validateConnectivityPort(body.Port); err != nil {
				writeAPIError(w, r, http.StatusUnprocessableEntity, "port must be 1–65535.", errConnectivityInvalid)
				return
			}
		}
		if body.Label == "" {
			body.Label = body.Hostname
		}
		item, err := upsertConnectivityEndpoint(body, userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Endpoint could not be saved.", err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"endpoint": item, "status": "ok"})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveConnectivityEndpointDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	item, err := getConnectivityEndpoint(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Allowlist entry not found.", err)
		return
	}
	if !userCanAccessConnectivityProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This allowlist entry is not permitted.", errConnectivityDenied)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"endpoint": item, "status": "ok"})
	case http.MethodDelete:
		if err := deleteConnectivityEndpoint(id, userID); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Allowlist entry could not be removed.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "note": "Allowlist entry removed for this project environment."})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveConnectivitySeedFixtures(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if !connectivityFixturesAllowed() {
		writeAPIError(w, r, http.StatusForbidden, "Connectivity fixtures are disabled in this runtime.", errConnectivityDenied)
		return
	}
	var body struct {
		ProjectID   int    `json:"project_id"`
		Environment string `json:"environment"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body)
	if body.ProjectID <= 0 || !userCanAccessConnectivityProject(userID, body.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errConnectivityDenied)
		return
	}
	if !isConcreteConnectivityEnvironment(body.Environment) || isProductionConnectivityEnvironment(body.Environment) {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "Fixtures require a non-production concrete environment.", errConnectivityInvalid)
		return
	}
	agent, token, err := createConnectivityAgent(connectivityAgent{
		ProjectID: body.ProjectID, Environment: body.Environment, Name: "[FIXTURE] demo-agent",
		SourceKind: "fixture", SourceRef: "fixture", Region: "local", IsFixture: true,
		Capabilities: []string{connProtocolDNS, connProtocolTCP, connProtocolTLS},
	}, userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Fixture agent failed.", err)
		return
	}
	// Leave unavailable — fixtures must not appear as genuine healthy diagnostic evidence.
	_, _ = upsertConnectivityEndpoint(connectivityEndpoint{
		ProjectID: body.ProjectID, Environment: body.Environment, Kind: "hostname", Label: "[FIXTURE] example.com",
		Hostname: "example.com", Port: 443, Protocol: connProtocolTLS, Allowlisted: true,
	}, userID)
	writeJSON(w, http.StatusOK, map[string]any{
		"agent":       agent,
		"agent_token": token,
		"note":        "Non-prod fixtures only. Fixture agents stay unavailable and cannot produce genuine live diagnostics.",
		"status":      "ok",
	})
}

func serveConnectivityAgentAPI(w http.ResponseWriter, r *http.Request, rest string) {
	token := strings.TrimSpace(r.Header.Get("X-Connectivity-Agent-Token"))
	if token == "" {
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			token = strings.TrimSpace(auth[7:])
		}
	}
	agent, err := getConnectivityAgentByToken(token)
	if err != nil {
		writeAPIError(w, r, http.StatusUnauthorized, "Invalid agent token.", errConnectivityDenied)
		return
	}
	switch {
	case rest == "agent/heartbeat" && r.Method == http.MethodPost:
		_ = touchConnectivityAgent(agent.ID, "")
		writeJSON(w, http.StatusOK, map[string]any{"agent_id": agent.ID, "status": "ok"})
	case rest == "agent/jobs" && r.Method == http.MethodGet:
		_ = touchConnectivityAgent(agent.ID, "")
		job, err := claimConnectivityAgentJob(agent.ID)
		if errors.Is(err, errConnectivityMissing) {
			writeJSON(w, http.StatusOK, map[string]any{"job": nil, "status": "ok"})
			return
		}
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Job claim failed.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"job": job, "status": "ok"})
	case strings.HasPrefix(rest, "agent/jobs/") && strings.HasSuffix(rest, "/result") && r.Method == http.MethodPost:
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "agent/jobs/"), "/result"))
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		runID, err := completeConnectivityAgentJob(id, string(raw))
		if err != nil {
			writeAPIError(w, r, http.StatusConflict, "Job result could not be accepted.", err)
			return
		}
		applyConnectivityAgentResult(runID, string(raw))
		_ = touchConnectivityAgent(agent.ID, "")
		writeJSON(w, http.StatusOK, map[string]any{"run_id": runID, "status": "ok"})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func applyConnectivityAgentResult(runID int, resultJSON string) {
	run, err := getConnectivityRun(runID)
	if err != nil {
		return
	}
	var payload struct {
		Phases      []connectivityPhaseObservation `json:"phases"`
		Verdict     string                         `json:"verdict"`
		Headline    string                         `json:"headline"`
		Explanation string                         `json:"explanation"`
		Limitations []string                       `json:"limitations"`
		Status      string                         `json:"status"`
		Error       string                         `json:"error"`
	}
	_ = json.Unmarshal([]byte(resultJSON), &payload)
	// Always keep completed phase evidence, even when cancel was requested mid-flight.
	if len(payload.Phases) > 0 {
		_ = replaceConnectivityPhases(runID, payload.Phases)
	}
	if connectivityRunCancelRequested(runID) || run.CancelRequested {
		run.Status = connRunCancelled
		run.Verdict = connVerdictInconclusive
		run.Headline = "Analysis cancelled"
		run.Explanation = "Cancel stopped new probes; completed evidence is preserved."
		if payload.Explanation != "" {
			run.Explanation = payload.Explanation + " Cancelled before further probes."
		}
		run.Limitations = append(payload.Limitations, "Cancel requested while running — completed phases kept; no destination-unreachable verdict.")
		_ = updateConnectivityRunResult(run)
		_ = appendConnectivityActivity(runID, nil, "cancelled", "Run finalised as Cancelled; completed evidence preserved.")
		return
	}
	if payload.Error != "" && len(payload.Phases) == 0 {
		run.Status = connRunFailed
		run.Verdict = connVerdictInconclusive
		run.Headline = "Probe execution failed"
		run.Explanation = payload.Error
		run.Limitations = []string{"Agent disconnect or execution failure yields Inconclusive, not Blocked."}
		_ = updateConnectivityRunResult(run)
		_ = appendConnectivityActivity(runID, nil, "agent_error", payload.Error)
		return
	}
	if payload.Status == "" {
		payload.Status = connRunCompleted
	}
	run.Status = payload.Status
	run.Verdict = payload.Verdict
	run.Headline = connectivityHeadlineForStatus(payload.Status, payload.Verdict, payload.Headline)
	run.Explanation = payload.Explanation
	run.Limitations = payload.Limitations
	_ = updateConnectivityRunResult(run)
	_ = appendConnectivityActivity(runID, nil, "agent_result", "Agent submitted phase observations.")
}

func buildConnectivityAgentInstallDoc(agent connectivityAgent, apiURL string) string {
	return fmt.Sprintf(`# Connectivity probe agent — %s

Agent fetches expiring signed jobs over TLS 443. No inbound listener.

export OPSTRELLIS_API_URL=%s
export CONNECTIVITY_AGENT_TOKEN=REPLACE_WITH_AGENT_TOKEN
export CONNECTIVITY_AGENT_ID=%d

python3 workers/connectivity-agent/connectivity_probe_agent.py --poll

Bounded operations only: DNS lookup, TCP connect, TLS handshake with validation.
No HTTP request body, login, packet capture, or port scanning.
`, agent.Name, strings.TrimRight(apiURL, "/"), agent.ID)
}

func userCanAccessConnectivityProject(userID, projectID int) bool {
	if userID <= 0 || projectID <= 0 {
		return false
	}
	user, err := GetUserByID(userID)
	if err != nil || user == nil {
		return false
	}
	if strings.EqualFold(user.Role, "admin") {
		return true
	}
	return catalogEnvironmentsAllowed(authzSubjectForUser(userID), projectID, nil, authzRead)
}

func userIsConnectivityTeamMember(userID, teamID int) bool {
	if userID <= 0 || teamID <= 0 || DB == nil {
		return false
	}
	if user, err := GetUserByID(userID); err == nil && user != nil && strings.EqualFold(user.Role, "admin") {
		return true
	}
	var ok bool
	_ = DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM team_members WHERE team_id = $1 AND user_id = $2)`, teamID, userID).Scan(&ok)
	return ok
}

func isConcreteConnectivityEnvironment(env string) bool {
	e := strings.ToLower(strings.TrimSpace(env))
	return e != "" && e != "all" && e != "*" && e != "all environments"
}

func projectHasConnectivityEnvironment(projectID int, environment string) bool {
	if DB == nil || projectID <= 0 || !isConcreteConnectivityEnvironment(environment) {
		return false
	}
	env := strings.ToLower(strings.TrimSpace(environment))
	var catalogCount, matchCount int
	_ = DB.QueryRow(`SELECT COUNT(*) FROM project_environments WHERE project_id = $1`, projectID).Scan(&catalogCount)
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM project_environments
		WHERE project_id = $1 AND LOWER(environment) = $2
	`, projectID, env).Scan(&matchCount)
	if matchCount > 0 {
		return true
	}
	// First-time projects with no catalogued environments may use any concrete env.
	return catalogCount == 0
}

func isProductionConnectivityEnvironment(env string) bool {
	e := strings.ToLower(strings.TrimSpace(env))
	return e == "prod" || e == "production" || strings.HasPrefix(e, "prod-") || strings.HasPrefix(e, "production-") || strings.HasPrefix(e, "prod_")
}

func connectivityFixturesAllowed() bool {
	if isProductionRuntime() {
		return false
	}
	flag := strings.ToLower(strings.TrimSpace(os.Getenv("ALLOW_CONNECTIVITY_FIXTURES")))
	if flag == "" {
		return true
	}
	return flag == "1" || flag == "true" || flag == "yes"
}

func connectivityExternalTargetsOpen() bool {
	return strings.EqualFold(os.Getenv("CONNECTIVITY_ALLOW_EXTERNAL"), "1") || strings.EqualFold(os.Getenv("CONNECTIVITY_ALLOW_EXTERNAL"), "true")
}

func connectivityAllowUnlistedExternal() bool {
	// Default closed unless explicitly opened for non-prod demos.
	if connectivityExternalTargetsOpen() {
		return true
	}
	return !isProductionRuntime() && strings.EqualFold(os.Getenv("CONNECTIVITY_ALLOW_UNLISTED_EXTERNAL"), "true")
}

func looksLikePublicHostname(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsPrivate() && !ip.IsLoopback()
	}
	return strings.Contains(host, ".")
}

func connectivityPaidAnalysisApproved(r *http.Request) bool {
	v := strings.TrimSpace(r.Header.Get("X-Connectivity-Approve"))
	return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
}

func connectivityNewRunsDisabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CONNECTIVITY_DISABLE_NEW_RUNS")))
	return v == "1" || v == "true" || v == "yes"
}

func connectivityRouteRest(path string) string {
	switch {
	case strings.HasPrefix(path, "/api/devops/connectivity"):
		return strings.Trim(strings.TrimPrefix(path, "/api/devops/connectivity"), "/")
	case strings.HasPrefix(path, "/api/connectivity"):
		return strings.Trim(strings.TrimPrefix(path, "/api/connectivity"), "/")
	default:
		return strings.Trim(path, "/")
	}
}
