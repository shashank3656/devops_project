package main

import (
	"log"
	"time"
)

// Copies of handled events and old notices are removed after 90 days, a small part at a time. The audit log is kept.
const (
	savedEventDays  = 90
	cleanupBatch    = 1000
	cleanupAtMost   = 100 // batches for each table in one run
	cleanupInterval = 6 * time.Hour
)

var savedEventTables = []struct{ Table, Key, When string }{
	{"github_logs", "id", "created_at"},
	{"github_webhook_deliveries", "body_hash", "received_at"},
	{"jira_processed_events", "event_id", "processed_at"},
	{"user_notifications", "id", "created_at"},
	{"outbound_messages", "id", "finished_at"},
}

func startSavedEventCleanup() {
	go func() {
		time.Sleep(5 * time.Minute)
		for !apiStopping.Load() {
			onOneInstance("saved events", removeOldEvents)
			time.Sleep(cleanupInterval)
		}
	}()
}

func removeOldEvents() {
	for _, item := range savedEventTables {
		removed := int64(0)
		for batch := 0; batch < cleanupAtMost && !apiStopping.Load(); batch++ {
			result, err := execContext(`DELETE FROM `+item.Table+` WHERE `+item.Key+` IN (
				SELECT `+item.Key+` FROM `+item.Table+` WHERE `+item.When+` < CURRENT_TIMESTAMP - $1 * INTERVAL '1 day' LIMIT $2)`, savedEventDays, cleanupBatch)
			if err != nil {
				log.Printf("[Cleanup] %s: %v", item.Table, err)
				break
			}
			n, err := result.RowsAffected()
			if err != nil || n == 0 {
				break
			}
			removed += n
			if n < cleanupBatch {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if removed > 0 {
			log.Printf("[Cleanup] %s: %d rows older than %d days removed", item.Table, removed, savedEventDays)
		}
	}
}
