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
			processConnectivityQueue()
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
		run.Status = connRunPartial
		run.Verdict = connVerdictInconclusive
		run.Headline = "Analysis inconclusive"
		run.Explanation = "Registered probe agent is missing. Agent disconnect yields Inconclusive, not Blocked."
		run.Limitations = []string{"Missing agent access — denied source named without exposing other resources."}
		_ = updateConnectivityRunResult(run)
		return nil
	}
	presented := presentConnectivityAgent(agent)
	if presented.Status == connAgentMissing || presented.LastSeenAt == nil {
		// Prefer dispatching a signed job for the outbound agent; if none polls in time, mark inconclusive.
		return dispatchOrLocalProbe(run, agent)
	}
	if presented.Status == connAgentStale && time.Since(presented.LastSeenAt.UTC()) > 30*time.Minute {
		run.Status = connRunPartial
		run.Verdict = connVerdictInconclusive
		run.Headline = "Analysis inconclusive"
		run.Explanation = "Probe agent is stale or unavailable. Agent disconnect yields Inconclusive, not Blocked."
		_ = updateConnectivityRunResult(run)
		_ = appendConnectivityActivity(run.ID, nil, "agent_unavailable", "Agent heartbeat stale.")
		return nil
	}
	return dispatchOrLocalProbe(run, agent)
}

func dispatchOrLocalProbe(run connectivityRun, agent connectivityAgent) error {
	// Always enqueue a signed expiring task for the registered outbound agent.
	maxProbes := 3
	if preview, err := getConnectivityPreview(run.PreviewID); err == nil && preview.ProbeCount > 0 {
		maxProbes = preview.ProbeCount
		if maxProbes > 3 {
			maxProbes = 3
		}
	}
	task := map[string]any{
		"run_id":              run.ID,
		"destination_host":    run.DestinationHost,
		"destination_port":    run.DestinationPort,
		"protocol":            run.Protocol,
		"connect_timeout_sec": int(runConnectTimeout(run).Seconds()),
		"max_probes":          maxProbes,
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

	// Server-side local probe fallback for MVP when CONNECTIVITY_LOCAL_PROBE=true (dev/demo).
	// Production agents must pull jobs; local probe never invents firewall causation.
	if connectivityLocalProbeEnabled() {
		result := runLocalConnectivityProbe(run.DestinationHost, run.DestinationPort, run.Protocol, runConnectTimeout(run), func() bool {
			return connectivityRunCancelRequested(run.ID)
		})
		run.Status = result.Status
		run.Verdict = result.Verdict
		run.Headline = result.Headline
		run.Explanation = result.Explanation
		run.Limitations = result.Limitations
		_ = replaceConnectivityPhases(run.ID, result.Phases)
		_ = updateConnectivityRunResult(run)
		_ = appendConnectivityActivity(run.ID, nil, "local_probe", "Local MVP probe completed (dev fallback). Agent job remains for outbound agents.")
		return nil
	}

	// Wait briefly for agent result; otherwise leave running until lease / timeout handler.
	deadline := time.Now().UTC().Add(2 * time.Second)
	for time.Now().UTC().Before(deadline) {
		updated, err := getConnectivityRun(run.ID)
		if err == nil && updated.Status != connRunRunning && updated.Status != connRunQueued {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	// Keep running; a later worker tick / agent result will finalize. Soft-timeout after overall deadline.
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
