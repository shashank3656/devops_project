package main

import (
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

func startK8sFailureRecorderWorker() {
	interval := 2 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("K8S_FAILURE_WORKER_INTERVAL_SEC")); raw != "" {
		if sec, err := strconv.Atoi(raw); err == nil && sec >= 30 {
			interval = time.Duration(sec) * time.Second
		}
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		runK8sFailureRecorderSweep()
		for range ticker.C {
			runK8sFailureRecorderSweep()
		}
	}()
	log.Printf("[k8s-failures] worker started interval=%s", interval)
}

func runK8sFailureRecorderSweep() {
	if DB == nil {
		return
	}
	if _, err := markStaleK8sFailureCollectors(); err != nil {
		log.Printf("[k8s-failures] stale mark: %v", err)
	}
	collectors, err := listAllK8sFailureCollectors()
	if err != nil {
		log.Printf("[k8s-failures] list collectors: %v", err)
		return
	}
	for _, collector := range collectors {
		if deleted, err := expireK8sFailureRecordsForCollector(collector); err != nil {
			log.Printf("[k8s-failures] retention collector %d: %v", collector.ID, err)
		} else if deleted > 0 {
			log.Printf("[k8s-failures] retention collector %d expired %d records", collector.ID, deleted)
		}
	}
	if deleted, err := expireOrphanK8sFailureRecords(30); err != nil {
		log.Printf("[k8s-failures] orphan retention: %v", err)
	} else if deleted > 0 {
		log.Printf("[k8s-failures] orphan retention expired %d records", deleted)
	}
}

func seedK8sFailureAcceptanceFixtures(projectID int, environment string, collector *k8sFailureCollector, actorUserID int) ([]k8sFailureRecord, error) {
	now := time.Now().UTC()
	clusterUID := "fixture-cluster-uid"
	clusterName := "fixture-cluster"
	collectorID := (*int)(nil)
	captureLogs := true
	if collector != nil {
		clusterUID = collector.ClusterUID
		clusterName = collector.ClusterName
		id := collector.ID
		collectorID = &id
		captureLogs = collector.CaptureLogs
		if environment == "" {
			environment = collector.Environment
		}
	}
	ns := "payments"
	if collector != nil && len(collector.Namespaces) > 0 {
		ns = collector.Namespaces[0]
	}

	type fixture struct {
		name string
		item k8sFailureIngestItem
	}
	exit1 := 1
	oomCode := 137
	fixtures := []fixture{
		{
			name: "oomkilled",
			item: k8sFailureIngestItem{
				ExitReason: "OOMKilled", ExitCode: &oomCode, FailureKind: k8sFailureKindRestart,
				PodUID: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", PodName: "checkout-7d9f", ContainerName: "api",
				Workload: "checkout", OwnerRef: "Deployment/checkout", RestartCount: 3,
				ResourcesJSON: `{"limits":{"memory":"256Mi"},"requests":{"memory":"128Mi"}}`,
				StatusJSON: `{"lastState":{"terminated":{"reason":"OOMKilled","exitCode":137}}}`,
				LogAvailable: captureLogs, LogSnippet: "fatal: out of memory token=super-secret-token-value",
				MetricRef: "/metrics?query=container_memory_working_set_bytes",
				EventsJSON: `[{"reason":"OOMKilling","message":"Memory cgroup out of memory"}]`,
			},
		},
		{
			name: "exit1",
			item: k8sFailureIngestItem{
				ExitReason: "Error", ExitCode: &exit1, FailureKind: k8sFailureKindRestart,
				PodUID: "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", PodName: "checkout-7d9f", ContainerName: "sidecar",
				Workload: "checkout", OwnerRef: "Deployment/checkout", RestartCount: 1,
				StatusJSON: `{"lastState":{"terminated":{"reason":"Error","exitCode":1}}}`,
				LogAvailable: false, LogReason: "Previous container logs unavailable after replacement",
			},
		},
		{
			name: "eviction",
			item: k8sFailureIngestItem{
				ExitReason: "Evicted", FailureKind: k8sFailureKindEviction,
				PodUID: "cccccccc-cccc-cccc-cccc-cccccccccccc", PodName: "worker-1", ContainerName: "main",
				Workload: "worker", OwnerRef: "Deployment/worker",
				StatusJSON: `{"reason":"Evicted","message":"The node was low on resource: memory."}`,
				LogAvailable: false, LogReason: "Previous container logs unavailable after replacement",
			},
		},
		{
			name: "pod_replacement",
			item: k8sFailureIngestItem{
				ExitReason: "Completed", FailureKind: k8sFailureKindReplacement,
				PodUID: "dddddddd-dddd-dddd-dddd-dddddddddddd", PodName: "checkout-7d9f", ContainerName: "api",
				Workload: "checkout", OwnerRef: "ReplicaSet/checkout",
				StatusJSON: `{"phase":"Succeeded","message":"same-name replacement with new UID"}`,
				LogAvailable: false, LogReason: "Previous container logs unavailable after replacement",
				CoverageGap: "",
			},
		},
		{
			name: "node_unavailable",
			item: k8sFailureIngestItem{
				ExitReason: "NodeNotReady", FailureKind: k8sFailureKindNode,
				PodUID: "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee", PodName: "api-2", ContainerName: "api",
				Workload: "api", OwnerRef: "Deployment/api",
				StatusJSON: `{"reason":"NodeNotReady"}`,
				LogAvailable: false, LogReason: "Node unreachable; previous container logs unavailable",
				PermissionDenied: "",
			},
		},
		{
			name: "rollout",
			item: k8sFailureIngestItem{
				ExitReason: "Error", ExitCode: &exit1, FailureKind: k8sFailureKindRollout,
				PodUID: "ffffffff-ffff-ffff-ffff-ffffffffffff", PodName: "api-3", ContainerName: "api",
				Workload: "api", OwnerRef: "ReplicaSet/api-rollout",
				StatusJSON: `{"metadata":{"annotations":{"deployment.kubernetes.io/revision":"12"}}}`,
				LogAvailable: captureLogs, LogSnippet: "migration failed authorization=Bearer abc.def.ghi",
			},
		},
		{
			name: "deleted_before_log",
			item: k8sFailureIngestItem{
				ExitReason: "OOMKilled", ExitCode: &oomCode, FailureKind: k8sFailureKindRestart,
				PodUID: "12121212-1212-1212-1212-121212121212", PodName: "jobs-1", ContainerName: "job",
				Workload: "jobs", Completeness: k8sFailureCompletenessPartial,
				LogAvailable: false, LogReason: "Deleted pod before log read",
				StatusJSON: `{"lastState":{"terminated":{"reason":"OOMKilled"}}}`,
			},
		},
		{
			name: "expired_watch_gap",
			item: k8sFailureIngestItem{
				ExitReason: "Error", ExitCode: &exit1, FailureKind: k8sFailureKindRestart,
				PodUID: "34343434-3434-3434-3434-343434343434", PodName: "api-4", ContainerName: "api",
				Workload: "api", CoverageGap: "Watch history expired; relist recorded a coverage gap",
				CheckpointRV: "fixture-rv-expired",
				LogAvailable: false, LogReason: "Coverage gap during watch reconnect",
				StatusJSON: `{"phase":"Failed"}`,
			},
		},
		{
			name: "api_denial",
			item: k8sFailureIngestItem{
				ExitReason: "Unknown", FailureKind: k8sFailureKindRestart,
				PodUID: "56565656-5656-5656-5656-565656565656", PodName: "api-5", ContainerName: "api",
				Workload: "api", PermissionDenied: "pods/log",
				Completeness: k8sFailureCompletenessPartial,
				StatusJSON: "",
			},
		},
		{
			name: "spool_full",
			item: k8sFailureIngestItem{
				ExitReason: "Error", ExitCode: &exit1, FailureKind: k8sFailureKindRestart,
				PodUID: "78787878-7878-7878-7878-787878787878", PodName: "api-6", ContainerName: "api",
				Workload: "api", SpoolDropped: true,
				LogAvailable: false, LogReason: "Spool full; evidence drop recorded instead of filling the node",
				StatusJSON: `{"phase":"Failed"}`,
			},
		},
	}

	out := []k8sFailureRecord{}
	for i, fx := range fixtures {
		fx.item.ProjectID = projectID
		fx.item.Environment = environment
		fx.item.CollectorID = collectorID
		fx.item.ClusterUID = clusterUID
		fx.item.ClusterName = clusterName
		fx.item.Namespace = ns
		fx.item.OccurredAt = now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)
		fx.item.StartedAt = now.Add(-time.Duration(i)*time.Minute - 2*time.Minute).Format(time.RFC3339)
		fx.item.FinishedAt = fx.item.OccurredAt
		fx.item.ExecutionKey = fx.name + ":" + fx.item.PodUID + ":" + fx.item.ContainerName
		fx.item.Revision = "rev-fixture"
		fx.item.ImageDigest = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
		saved, err := applyK8sFailureIngest(fx.item, actorUserID)
		if err != nil {
			return out, err
		}
		out = append(out, saved)
	}

	// Duplicate replay of first fixture should not create a second identity.
	if len(fixtures) > 0 {
		dup := fixtures[0].item
		dup.ProjectID = projectID
		dup.Environment = environment
		dup.CollectorID = collectorID
		dup.ClusterUID = clusterUID
		dup.ClusterName = clusterName
		dup.Namespace = ns
		dup.OccurredAt = fixtures[0].item.OccurredAt
		dup.StartedAt = fixtures[0].item.StartedAt
		dup.FinishedAt = fixtures[0].item.FinishedAt
		dup.ExecutionKey = fixtures[0].item.ExecutionKey
		dup.Revision = "rev-fixture"
		dup.ImageDigest = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
		if _, err := applyK8sFailureIngest(dup, actorUserID); err != nil {
			return out, err
		}
	}

	if collectorID != nil {
		_ = touchK8sFailureCollector(*collectorID, k8sCollectorCoverageCurrent, "")
		_ = updateK8sFailureCollectorCheckpoint(*collectorID, "fixture-rv-seeded", false)
	}
	return out, nil
}
