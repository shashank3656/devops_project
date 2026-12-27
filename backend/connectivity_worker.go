package main

import (
	"encoding/json"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

func startConnectivityWorker() {
	interval := 5 * time.Second
	if v := strings.TrimSpace(os.Getenv("CONNECTIVITY_WORKER_INTERVAL_SEC")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			interval = time.Duration(n) * time.Second
		}
	}
	go func() {
		log.Printf("[connectivity] worker started interval=%s", interval)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			onOneInstance("connectivity", processConnectivityQueue)
			<-ticker.C
		}
	}()
}

func processConnectivityQueue() {
	if DB == nil {
		return
	}
	if deleted, err := retainConnectivityReports(); err != nil {
		log.Printf("[connectivity] retention: %v", err)
	} else if deleted > 0 {
		log.Printf("[connectivity] retention expired %d runs", deleted)
	}
	runs, err := listQueuedConnectivityRuns(5)
	if err != nil {
		log.Printf("[connectivity] list queued: %v", err)
		return
	}
	for _, run := range runs {
		if err := executeConnectivityRun(run); err != nil {
			log.Printf("[connectivity] run %d: %v", run.ID, err)
		}
	}
}

func executeConnectivityRun(run connectivityRun) error {
	if connectivityRunCancelRequested(run.ID) {
		run.Status = connRunCancelled
		run.Verdict = connVerdictInconclusive
		run.Headline = "Analysis cancelled"
		run.Explanation = "Cancel stopped new probes; completed evidence is preserved."
		return updateConnectivityRunResult(run)
	}
	if err := markConnectivityRunRunning(run.ID, runOverallTimeout(run)+30); err != nil {
		return err
	}
	_ = appendConnectivityActivity(run.ID, nil, "started", "Diagnostic run started.")

	if run.Mode == connModeStatic || (run.Provider != "agent" && run.Provider != "") {
		if run.Mode == connModeStatic {
			return executeStaticConnectivityRun(run)
		}
	}
	return executeLiveConnectivityRun(run)
}

func runOverallTimeout(run connectivityRun) int {
	preview, err := getConnectivityPreview(run.PreviewID)
	if err != nil || preview.OverallTimeoutSec <= 0 {
		return 60
	}
	return preview.OverallTimeoutSec
}

func runConnectTimeout(run connectivityRun) time.Duration {
	preview, err := getConnectivityPreview(run.PreviewID)
	sec := 5
	if err == nil && preview.ConnectTimeoutSec > 0 {
		sec = preview.ConnectTimeoutSec
	}
	return time.Duration(sec) * time.Second
}

func executeStaticConnectivityRun(run connectivityRun) error {
	cap := connectivityCapabilityFor(run.Provider)
	if cap == nil || !cap.Enabled || !cap.SupportsStatic {
		run.Status = connRunFailed
		run.Verdict = connVerdictInconclusive
		run.Headline = "Static analysis unsupported"
		run.Explanation = "Unknown capability disables the relevant action."
		if cap != nil && cap.DisabledReason != "" {
			run.Explanation = cap.DisabledReason
		}
		_ = updateConnectivityRunResult(run)
		return nil
	}
	// Reuse provider operation ID on retry — never start duplicate paid analyses after ambiguous timeout.
	if run.ProviderOpID == "" {
		run.ProviderOpID = run.Provider + "-op-" + strconv.Itoa(run.ID)
		_ = updateConnectivityRunResult(run)
	}
	snap, phases, result := runStaticProviderAnalysis(run)
	_ = saveConnectivityConfigSnapshot(run.ID, snap)
	_ = replaceConnectivityPhases(run.ID, phases)
	run.Status = result.Status
	run.Verdict = result.Verdict
	run.Headline = result.Headline
	run.Explanation = result.Explanation
	run.Limitations = result.Limitations
	run.ProviderOpID = snap.OperationID
	if err := updateConnectivityRunResult(run); err != nil {
		return err
	}
	_ = appendConnectivityActivity(run.ID, nil, "static_complete", "Static configuration analysis stored separately from live probe evidence.")
	return nil
}

func executeLiveConnectivityRun(run connectivityRun) error {
	agent, err := getConnectivityAgent(run.SourceAgentID)
	if err != nil {
		return finalizeLiveAgentInconclusive(run, "Registered probe agent is missing. Agent disconnect yields Inconclusive, not Blocked.", "agent_missing")
	}
	if agent.IsFixture || strings.EqualFold(agent.SourceKind, "fixture") {
		return finalizeLiveAgentInconclusive(run, "Fixture agents cannot produce genuine live diagnostic evidence. Use a registered production agent.", "fixture_blocked")
	}
	presented := presentConnectivityAgent(agent)
	// Offline / never-seen / unavailable agents must not fall through to an API-host local probe
	// (that would fabricate Reachable/Blocked as if the destination failed).
	if presented.Status == connAgentMissing || presented.LastSeenAt == nil {
		return finalizeLiveAgentInconclusive(run, "Probe agent is offline or has never heartbeated. Agent disconnect yields Inconclusive, not Blocked.", "agent_unavailable")
	}
	if presented.Status == connAgentStale && time.Since(presented.LastSeenAt.UTC()) > 30*time.Minute {
		return finalizeLiveAgentInconclusive(run, "Probe agent is stale or unavailable. Agent disconnect yields Inconclusive, not Blocked.", "agent_unavailable")
	}
	return dispatchAgentConnectivityJob(run, agent)
}

func finalizeLiveAgentInconclusive(run connectivityRun, explanation, activity string) error {
	run.Status = connRunPartial
	run.Verdict = connVerdictInconclusive
	run.Headline = "Analysis inconclusive"
	run.Explanation = explanation
	run.Limitations = []string{"Agent disconnect or unreadiness yields Inconclusive, never Destination unreachable."}
	_ = updateConnectivityRunResult(run)
	_ = appendConnectivityActivity(run.ID, nil, activity, explanation)
	return nil
}

func dispatchAgentConnectivityJob(run connectivityRun, agent connectivityAgent) error {
	maxProbes := 3
	allowPrivate := false
	if preview, err := getConnectivityPreview(run.PreviewID); err == nil {
		if preview.ProbeCount > 0 {
			maxProbes = preview.ProbeCount
			if maxProbes > 3 {
				maxProbes = 3
			}
		}
		allowPrivate = hostnameAllowlisted(run.ProjectID, run.Environment, run.DestinationHost)
	}
	task := map[string]any{
		"run_id":              run.ID,
		"destination_host":    run.DestinationHost,
		"destination_port":    run.DestinationPort,
		"protocol":            run.Protocol,
		"connect_timeout_sec": int(runConnectTimeout(run).Seconds()),
		"max_probes":          maxProbes,
		"allow_private":       allowPrivate,
		"bind_agent_id":       agent.ID,
		"scope": map[string]any{
			"project_id":  run.ProjectID,
			"environment": run.Environment,
		},
	}
	raw, _ := json.Marshal(task)
	expires := time.Now().UTC().Add(time.Duration(runOverallTimeout(run)) * time.Second)
	jobID, nonce, err := createConnectivityAgentJob(run.ID, agent.ID, string(raw), expires)
	if err != nil {
		return err
	}
	_ = appendConnectivityActivity(run.ID, nil, "job_dispatched", "Signed expiring task dispatched to agent (job "+strconv.Itoa(jobID)+", nonce "+nonce[:8]+"…).")

	// Optional same-host probe for non-prod demos only when a healthy agent is selected.
	// Never used as a substitute for an offline agent.
	if connectivityLocalProbeEnabled() && presentConnectivityAgent(agent).Status == connAgentHealthy {
		result := runLocalConnectivityProbeWithPolicy(run.DestinationHost, run.DestinationPort, run.Protocol, runConnectTimeout(run), allowPrivate, func() bool {
			return connectivityRunCancelRequested(run.ID)
		})
		if connectivityRunCancelRequested(run.ID) {
			result.Status = connRunCancelled
			result.Verdict = connVerdictInconclusive
			result.Headline = "Analysis cancelled"
			result.Explanation = "Cancel stopped new probes; completed evidence is preserved."
		}
		run.Status = result.Status
		run.Verdict = result.Verdict
		run.Headline = result.Headline
		run.Explanation = result.Explanation
		run.Limitations = append(result.Limitations, "Local MVP probe ran on the API host while a healthy agent was selected (CONNECTIVITY_LOCAL_PROBE).")
		_ = replaceConnectivityPhases(run.ID, result.Phases)
		_ = updateConnectivityRunResult(run)
		_ = appendConnectivityActivity(run.ID, nil, "local_probe", "Local MVP probe completed (dev). Agent job remains for outbound agents.")
		return nil
	}

	deadline := time.Now().UTC().Add(2 * time.Second)
	for time.Now().UTC().Before(deadline) {
		updated, err := getConnectivityRun(run.ID)
		if err == nil && updated.Status != connRunRunning && updated.Status != connRunQueued {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	go finalizeConnectivityIfTimedOut(run.ID, time.Duration(runOverallTimeout(run))*time.Second)
	return nil
}

func finalizeConnectivityIfTimedOut(runID int, overall time.Duration) {
	time.Sleep(overall)
	run, err := getConnectivityRun(runID)
	if err != nil {
		return
	}
	if run.Status != connRunRunning && run.Status != connRunQueued {
		return
	}
	if connectivityRunCancelRequested(runID) {
		run.Status = connRunCancelled
		run.Verdict = connVerdictInconclusive
		run.Headline = "Analysis cancelled"
		run.Explanation = "Cancel stopped new probes; completed evidence is preserved."
	} else {
		// Ambiguous timeout: do not start a duplicate paid analysis; mark timed out.
		run.Status = connRunTimedOut
		run.Verdict = connVerdictInconclusive
		run.Headline = "Analysis timed out"
		run.Explanation = "Overall agent job deadline elapsed without complete evidence. Retries reuse provider operation IDs."
		run.Limitations = append(run.Limitations, "Timed out waiting for agent or provider. Incomplete coverage is not a green success.")
	}
	_ = updateConnectivityRunResult(run)
	_ = appendConnectivityActivity(runID, nil, "timeout", run.Explanation)
}

func connectivityLocalProbeEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CONNECTIVITY_LOCAL_PROBE")))
	if v == "0" || v == "false" || v == "no" {
		return false
	}
	if v == "1" || v == "true" || v == "yes" {
		return true
	}
	// Default on outside production so the wizard produces evidence without a deployed agent.
	return !isProductionRuntime()
}
