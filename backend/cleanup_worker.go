package main

import (
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

func startCleanupWorker() {
	if DB == nil {
		return
	}
	if !cleanupDiscoveryEnabled() {
		log.Println("[cleanup] discovery worker disabled")
		return
	}
	interval := 6 * time.Hour
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("CLEANUP_WORKER_INTERVAL_SEC"))); err == nil && v > 0 {
		interval = time.Duration(v) * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		onOneInstance("cleanup", runCleanupWorkerPass)
		for range ticker.C {
			onOneInstance("cleanup", runCleanupWorkerPass)
		}
	}()
	log.Printf("[cleanup] worker started interval=%s", interval)
}

func runCleanupWorkerPass() {
	if DB == nil {
		return
	}
	// Return expired Keep exceptions to owner review (owner silence is never consent to delete).
	expRows, expErr := DB.Query(`
		SELECT id, project_id FROM cleanup_candidates
		WHERE review_state = 'kept'
		  AND keep_until IS NOT NULL
		  AND keep_until < CURRENT_TIMESTAMP
		LIMIT 200
	`)
	if expErr == nil {
		type expiredKeep struct{ id, projectID int }
		var expired []expiredKeep
		for expRows.Next() {
			var row expiredKeep
			if err := expRows.Scan(&row.id, &row.projectID); err == nil {
				expired = append(expired, row)
			}
		}
		_ = expRows.Close()
		for _, row := range expired {
			_, _ = DB.Exec(`
				UPDATE cleanup_candidates
				SET review_state = 'owner_review', updated_at = CURRENT_TIMESTAMP
				WHERE id = $1 AND review_state = 'kept'`, row.id)
			recordCleanupActivity(row.projectID, row.id, 0, 0, "state_transition", "Keep exception expired — returned to owner review.")
		}
	}

	// Reattached / renamed resources: if inventory status no longer looks unattached, mark ineligible.
	rows, err := DB.Query(`
		SELECT c.id, c.resource_id, COALESCE(r.status,'')
		FROM cleanup_candidates c
		LEFT JOIN cloud_resources r ON r.resource_id = c.resource_id
		WHERE c.review_state IN ('detected','investigating','owner_review','retirement_proposed')
		LIMIT 200
	`)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int
		var resourceID, status string
		if err := rows.Scan(&id, &resourceID, &status); err != nil {
			continue
		}
		st := strings.ToLower(status)
		if strings.Contains(st, "in-use") || strings.Contains(st, "attached") || (strings.Contains(st, "associated") && !strings.Contains(st, "unassociated")) {
			_ = markCleanupCandidateIneligible(id, "Resource reattached or associated after candidate detection; eligibility removed. History preserved.")
		}
	}

	runDueCleanupSchedules()
}
