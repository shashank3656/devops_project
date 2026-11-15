package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	k8sFailureLogCapBytes     = 256 * 1024
	k8sFailureCorrelationWin  = 2 * time.Hour
	k8sFailureRedactionVer    = "v1"
)

var (
	k8sSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(api[_-]?key|token|password|secret|authorization)\s*[:=]\s*\S+`),
		regexp.MustCompile(`(?i)bearer\s+[a-z0-9\-\._~+/]+=*`),
		regexp.MustCompile(`(?i)AKIA[0-9A-Z]{16}`),
	}
)

type k8sFailureIngestItem struct {
	ProjectID       int      `json:"project_id"`
	Environment     string   `json:"environment"`
	CollectorID     *int     `json:"collector_id"`
	ClusterUID      string   `json:"cluster_uid"`
	ClusterName     string   `json:"cluster_name"`
	Namespace       string   `json:"namespace"`
	PodUID          string   `json:"pod_uid"`
	PodName         string   `json:"pod_name"`
	ContainerName   string   `json:"container_name"`
	ExecutionKey    string   `json:"execution_key"`
	Workload        string   `json:"workload"`
	OwnerRef        string   `json:"owner_ref"`
	ExitReason      string   `json:"exit_reason"`
	ExitCode        *int     `json:"exit_code"`
	Signal          *int     `json:"signal"`
	RestartCount    int      `json:"restart_count"`
	FailureKind     string   `json:"failure_kind"`
	Completeness    string   `json:"completeness"`
	ResourcesJSON   string   `json:"resources_json"`
	StatusJSON      string   `json:"status_json"`
	OccurredAt      string   `json:"occurred_at"`
	StartedAt       string   `json:"started_at"`
	FinishedAt      string   `json:"finished_at"`
	ClockSkew       bool     `json:"clock_skew"`
	Revision        string   `json:"revision"`
	ImageDigest     string   `json:"image_digest"`
	LogSnippet      string   `json:"log_snippet"`
	LogAvailable    bool     `json:"log_available"`
	LogReason       string   `json:"log_unavailable_reason"`
	MetricRef       string   `json:"metric_ref"`
	CoverageGap     string   `json:"coverage_gap"`
	EventsJSON      string   `json:"events_json"`
	PermissionDenied string  `json:"permission_denied"`
	CheckpointRV    string   `json:"checkpoint_rv"`
	SpoolDropped    bool     `json:"spool_dropped"`
}

func classifyK8sFailureKind(reason, statusJSON, explicit string) string {
	explicit = strings.TrimSpace(explicit)
	switch explicit {
	case k8sFailureKindRestart, k8sFailureKindReplacement, k8sFailureKindEviction, k8sFailureKindNode, k8sFailureKindRollout:
		return explicit
	}
	blob := strings.ToLower(reason + " " + statusJSON)
	switch {
	case strings.Contains(blob, "evict"):
		return k8sFailureKindEviction
	case strings.Contains(blob, "node not ready"), strings.Contains(blob, "nodenotready"), strings.Contains(blob, "nodeunreachable"):
		return k8sFailureKindNode
	case strings.Contains(blob, "rollout"), strings.Contains(blob, "replicaset"), strings.Contains(blob, "deployment.kubernetes.io"):
		return k8sFailureKindRollout
	case strings.Contains(blob, "replacement"), strings.Contains(blob, "new pod uid"), strings.Contains(blob, "pod deleted"):
		return k8sFailureKindReplacement
	default:
		return k8sFailureKindRestart
	}
}

func redactK8sFailureSnippet(raw string) string {
	out := raw
	out = k8sSecretPatterns[0].ReplaceAllString(out, "${1}=[REDACTED]")
	out = k8sSecretPatterns[1].ReplaceAllString(out, "authorization=[REDACTED]")
	out = k8sSecretPatterns[2].ReplaceAllString(out, "[REDACTED_AWS_KEY]")
	if out == "" {
		return out
	}
	for len(out) > k8sFailureLogCapBytes {
		_, size := utf8.DecodeLastRuneInString(out)
		if size <= 0 {
			break
		}
		out = out[:len(out)-size]
	}
	return out
}

func applyK8sFailureIngest(item k8sFailureIngestItem, actorUserID int) (k8sFailureRecord, error) {
	if item.CollectorID != nil && *item.CollectorID > 0 {
		collector, err := getK8sFailureCollector(*item.CollectorID)
		if err != nil {
			return k8sFailureRecord{}, err
		}
		if err := enforceK8sFailureNamespaceScope(collector, item.Namespace); err != nil {
			return k8sFailureRecord{}, err
		}
		if item.ProjectID <= 0 {
			item.ProjectID = collector.ProjectID
		}
		if item.ProjectID != collector.ProjectID {
			return k8sFailureRecord{}, errK8sFailureDenied
		}
	}

	kind := classifyK8sFailureKind(item.ExitReason, item.StatusJSON, item.FailureKind)
	completeness := firstNonEmpty(strings.TrimSpace(item.Completeness), k8sFailureCompletenessEnriching)
	if item.PermissionDenied != "" {
		completeness = k8sFailureCompletenessPartial
	} else if item.LogAvailable && strings.TrimSpace(item.LogSnippet) != "" && strings.TrimSpace(item.StatusJSON) != "" {
		completeness = k8sFailureCompletenessComplete
	} else if strings.TrimSpace(item.LogReason) != "" || strings.TrimSpace(item.CoverageGap) != "" || item.SpoolDropped {
		completeness = k8sFailureCompletenessPartial
	} else if completeness == "" {
		completeness = k8sFailureCompletenessObserved
	}

	saved, err := upsertK8sFailureRecord(k8sFailureRecord{
		ProjectID: item.ProjectID, Environment: item.Environment, CollectorID: item.CollectorID, ClusterUID: item.ClusterUID,
		ClusterName: item.ClusterName, Namespace: item.Namespace, PodUID: item.PodUID, PodName: item.PodName,
		ContainerName: item.ContainerName, ExecutionKey: item.ExecutionKey, Workload: item.Workload, OwnerRef: item.OwnerRef,
		ExitReason: item.ExitReason, ExitCode: item.ExitCode, Signal: item.Signal, RestartCount: item.RestartCount,
		FailureKind: kind, Completeness: completeness, ResourcesJSON: item.ResourcesJSON, StatusJSON: item.StatusJSON,
		OccurredAt: item.OccurredAt, StartedAt: item.StartedAt, FinishedAt: item.FinishedAt, ClockSkew: item.ClockSkew,
		Revision: item.Revision, ImageDigest: item.ImageDigest,
	})
	if err != nil {
		return k8sFailureRecord{}, err
	}

	statusAvail := "unavailable"
	statusReason := "Status snapshot not provided"
	statusSnippet := ""
	if strings.TrimSpace(item.StatusJSON) != "" {
		statusAvail = "available"
		statusReason = ""
		statusSnippet = redactK8sFailureSnippet(item.StatusJSON)
	}
	if item.PermissionDenied != "" {
		statusAvail = "denied"
		statusReason = "Permission denied: " + item.PermissionDenied
	}
	_, _ = upsertK8sFailureEvidence(k8sFailureEvidence{
		FailureID: saved.ID, Kind: "status_json", Availability: statusAvail, AvailabilityReason: statusReason,
		Snippet: statusSnippet, Checksum: "status_json", RedactionVersion: k8sFailureRedactionVer,
	})

	eventSnippet := firstNonEmpty(strings.TrimSpace(item.EventsJSON), item.ExitReason)
	_, _ = upsertK8sFailureEvidence(k8sFailureEvidence{
		FailureID: saved.ID, Kind: "events", Availability: "available", Snippet: redactK8sFailureSnippet(eventSnippet),
		Checksum: "events", RedactionVersion: k8sFailureRedactionVer,
	})

	attachObservabilityEvidence(saved.ID, item)

	_ = correlateK8sFailure(saved)

	if item.CollectorID != nil && *item.CollectorID > 0 {
		coverage := k8sCollectorCoverageCurrent
		errText := ""
		if strings.TrimSpace(item.CoverageGap) != "" {
			coverage = k8sCollectorCoverageGap
			errText = item.CoverageGap
		}
		if item.PermissionDenied != "" {
			coverage = k8sCollectorCoverageGap
			errText = "Permission denied: " + item.PermissionDenied
		}
		_ = touchK8sFailureCollector( *item.CollectorID, coverage, errText)
		if strings.TrimSpace(item.CheckpointRV) != "" {
			_ = updateK8sFailureCollectorCheckpoint(*item.CollectorID, item.CheckpointRV, item.SpoolDropped)
		} else if item.SpoolDropped {
			_ = updateK8sFailureCollectorCheckpoint(*item.CollectorID, "", true)
		}
	}

	uid := actorUserID
	var actor *int
	if uid > 0 {
		actor = &uid
	}
	_ = appendK8sFailureActivity(saved.ID, actor, "ingested", "Failure evidence ingested")
	if completeness == k8sFailureCompletenessEnriching {
		_ = setK8sFailureCompleteness(saved.ID, k8sFailureCompletenessPartial)
	}
	return getK8sFailureRecord(saved.ID)
}

func correlateK8sFailure(item k8sFailureRecord) error {
	occurred, err := time.Parse(time.RFC3339, item.OccurredAt)
	if err != nil {
		return nil
	}
	windowStart := occurred.Add(-k8sFailureCorrelationWin)
	env := firstNonEmpty(item.Environment, item.Namespace)

	if attempts, err := listDeploymentAttempts(item.ProjectID, env); err == nil {
		for _, attempt := range attempts {
			observed := strings.TrimSpace(attempt.ObservedAt)
			if observed == "" {
				continue
			}
			when, parseErr := time.Parse(time.RFC3339, observed)
			if parseErr != nil {
				continue
			}
			if when.Before(windowStart) || when.After(occurred.Add(15*time.Minute)) {
				continue
			}
			delta := int(occurred.Sub(when).Seconds())
			_, _ = saveK8sFailureCorrelation(k8sFailureCorrelation{
				FailureID: item.ID, SourceKind: "deployment",
				SourceRef: fmt.Sprintf("deployment_attempt:%d", attempt.ID),
				Title: fmt.Sprintf("Deployment %s (%s)", firstNonEmpty(attempt.CommitSHA, "unknown"), attempt.State),
				TimeDeltaSeconds: delta,
				ConfidenceBasis: "Same project/environment within configurable correlation window. Correlation is not causation.",
				OccurredAt: observed,
			})
		}
	}

	if changes, err := listChangeRequests(item.ProjectID, env, "", item.Workload); err == nil {
		for _, change := range changes {
			if item.Workload != "" && change.Service != "" && !strings.EqualFold(change.Service, item.Workload) && !strings.Contains(strings.ToLower(change.Title), strings.ToLower(item.Workload)) {
				continue
			}
			occurredAt := ""
			if change.WatchStartedAt != nil {
				occurredAt = change.WatchStartedAt.UTC().Format(time.RFC3339)
			}
			if occurredAt == "" {
				continue
			}
			when, parseErr := time.Parse(time.RFC3339, occurredAt)
			if parseErr != nil || when.Before(windowStart) || when.After(occurred.Add(15*time.Minute)) {
				continue
			}
			delta := int(occurred.Sub(when).Seconds())
			_, _ = saveK8sFailureCorrelation(k8sFailureCorrelation{
				FailureID: item.ID, SourceKind: "change",
				SourceRef: firstNonEmpty(change.ChangeNumber, fmt.Sprintf("change:%d", change.ID)),
				Title: firstNonEmpty(change.Title, change.ChangeNumber),
				TimeDeltaSeconds: delta,
				ConfidenceBasis: "Change request overlapped the failure window. Correlation is not causation.",
				OccurredAt: occurredAt,
			})
		}
	}
	return nil
}

func setK8sFailureCompleteness(id int, completeness string) error {
	if DB == nil || id <= 0 {
		return errK8sFailureMissing
	}
	_, err := DB.Exec(`UPDATE k8s_failure_records SET completeness = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, id, completeness)
	return err
}

func enforceK8sFailureNamespaceScope(collector k8sFailureCollector, namespace string) error {
	namespace = strings.ToLower(strings.TrimSpace(namespace))
	if namespace == "" {
		return errK8sFailureInvalid
	}
	if len(collector.Namespaces) == 0 {
		return nil
	}
	for _, allowed := range collector.Namespaces {
		allowed = strings.ToLower(strings.TrimSpace(allowed))
		if allowed == "*" || allowed == namespace {
			return nil
		}
	}
	return errK8sFailureDenied
}

func resolveK8sFailureObservabilityRefs(projectID int, environment, workload, namespace string) (logRef, metricRef string) {
	if projectID <= 0 {
		return "", ""
	}
	env := firstNonEmpty(strings.ToLower(strings.TrimSpace(environment)), strings.ToLower(strings.TrimSpace(namespace)))
	query := workload
	if collectors, err := listK8sFailureCollectors(projectID, env); err == nil {
		for i := range collectors {
			if mapped := serviceNameForK8sFailureNamespace(&collectors[i], namespace); mapped != "" {
				query = mapped
				break
			}
		}
	}
	entries, err := listServiceMap(projectID, env, query)
	if err == nil {
		for _, entry := range entries {
			if query != "" && !strings.EqualFold(entry.Service, query) && !strings.Contains(strings.ToLower(entry.Service), strings.ToLower(query)) {
				continue
			}
			if metricRef == "" {
				metricRef = firstNonEmpty(entry.MetricsURL, entry.DashboardURL)
			}
			if logRef == "" && entry.RunbookURL != "" {
				// Runbook is not logs; prefer dashboard as browseable context for operators.
				logRef = firstNonEmpty(entry.DashboardURL, entry.MetricsURL)
			}
			if metricRef != "" && logRef != "" {
				break
			}
		}
	}
	connectors, err := listObservabilityConnectors(projectID)
	if err == nil {
		for _, connector := range connectors {
			if !connector.Enabled || strings.EqualFold(connector.Status, "error") {
				continue
			}
			base := strings.TrimSpace(connector.BaseURL)
			if base == "" {
				continue
			}
			source := strings.ToLower(connector.SourceType)
			if metricRef == "" && (strings.Contains(source, "prometheus") || strings.Contains(source, "grafana") || strings.Contains(source, "metric")) {
				metricRef = strings.TrimRight(base, "/") + "/explore"
			}
			if logRef == "" && (strings.Contains(source, "loki") || strings.Contains(source, "log") || strings.Contains(source, "elastic")) {
				logRef = strings.TrimRight(base, "/") + "/explore"
			}
		}
	}
	return logRef, metricRef
}

func attachObservabilityEvidence(failureID int, item k8sFailureIngestItem) {
	logRef, metricRef := resolveK8sFailureObservabilityRefs(item.ProjectID, item.Environment, item.Workload, item.Namespace)
	if strings.TrimSpace(item.MetricRef) != "" {
		metricRef = item.MetricRef
	}

	logAvailability := "unavailable"
	logReason := firstNonEmpty(strings.TrimSpace(item.LogReason), "Previous container logs unavailable after replacement")
	snippet := ""
	objectRef := ""
	if item.LogAvailable && strings.TrimSpace(item.LogSnippet) != "" {
		logAvailability = "available"
		logReason = ""
		snippet = redactK8sFailureSnippet(item.LogSnippet)
	} else if logRef != "" {
		objectRef = logRef
		logReason = firstNonEmpty(logReason, "Previous container logs unavailable after replacement; open central logs if permitted")
	}
	_, _ = upsertK8sFailureEvidence(k8sFailureEvidence{
		FailureID: failureID, Kind: "logs", ObjectRef: objectRef, Availability: logAvailability, AvailabilityReason: logReason,
		Snippet: snippet, Checksum: "logs", RedactionVersion: k8sFailureRedactionVer,
	})

	if metricRef != "" {
		_, _ = upsertK8sFailureEvidence(k8sFailureEvidence{
			FailureID: failureID, Kind: "metrics", ObjectRef: metricRef, Availability: "available", Checksum: "metrics",
		})
	} else {
		_, _ = upsertK8sFailureEvidence(k8sFailureEvidence{
			FailureID: failureID, Kind: "metrics", Availability: "unavailable",
			AvailabilityReason: "No permitted metrics connector or service-map metrics URL is configured for this workload",
			Checksum:           "metrics",
		})
	}
}

func buildK8sFailureEvidenceSummary(item k8sFailureRecord) k8sFailureEvidenceSummary {
	bullets := []string{
		fmt.Sprintf("Reported termination %s (%s)", item.ExitReason, failureKindLabel(item.FailureKind)),
		fmt.Sprintf("Identity cluster=%s namespace=%s pod=%s container=%s", firstNonEmpty(item.ClusterUID, "unknown"), item.Namespace, item.PodUID, item.ContainerName),
		fmt.Sprintf("Capture completeness: %s; investigation: %s", item.Completeness, item.InvestigationStatus),
	}
	if item.ExitCode != nil {
		bullets = append(bullets, fmt.Sprintf("Exit code %d", *item.ExitCode))
	}
	links := []k8sFailureSourceLink{}
	for _, ev := range item.Evidence {
		label := ev.Kind
		if len(label) > 0 {
			label = strings.ToUpper(label[:1]) + label[1:]
		}
		if ev.Kind == "status_json" {
			label = "Status JSON"
		}
		links = append(links, k8sFailureSourceLink{
			Kind: ev.Kind, Label: label, URL: ev.ObjectRef,
			Available: ev.Availability == "available", Reason: ev.AvailabilityReason,
		})
	}
	for _, corr := range item.Correlations {
		links = append(links, k8sFailureSourceLink{
			Kind: "correlation", Label: firstNonEmpty(corr.Title, corr.SourceRef), Available: true,
			Reason: corr.ConfidenceBasis,
		})
	}
	limitations := append([]string{}, item.WhatIsUnavailable...)
	limitations = append(limitations, "This summary cites stored evidence only and does not claim root cause.")
	return k8sFailureEvidenceSummary{
		Headline:    fmt.Sprintf("%s/%s terminated with %s", item.Workload, item.ContainerName, item.ExitReason),
		Bullets:     uniqueStrings(bullets),
		SourceLinks: links,
		Limitations: uniqueStrings(limitations),
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Note:        "Evidence-based summary with source links. Correlation is not causation.",
	}
}
