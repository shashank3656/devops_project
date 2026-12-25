package main

import (
	"log"
	"time"
)

const lateRequestInterval = 15 * time.Minute

func startLateRequestCheck() {
	go func() {
		time.Sleep(time.Minute)
		for {
			onOneInstance("late requests", func() {
				if _, err := notifyLateRequests(); err != nil {
					log.Printf("[Late requests] %v", err)
				}
			})
			time.Sleep(lateRequestInterval)
		}
	}()
}

// notifyLateRequests tells people about requests that are late or due within a day, at most once a day for each.
func notifyLateRequests() (int, error) {
	requests, err := GetAtRiskRequestsForSLABreach(50)
	if err != nil {
		return 0, err
	}
	notified := 0
	for i := range requests {
		// Marked first, so a second check at the same moment does not send it again.
		result, err := execContext(`
			UPDATE pr_requests SET sla_breach_notified_at = NOW()
			WHERE id = $1 AND (sla_breach_notified_at IS NULL OR sla_breach_notified_at < NOW() - INTERVAL '24 hours')`, requests[i].ID)
		if err != nil {
			return notified, err
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			continue
		}
		if err := NotifySLABreach(&requests[i]); err != nil {
			log.Printf("[Late requests] request %d: %v", requests[i].ID, err)
			if _, err := execContext(`UPDATE pr_requests SET sla_breach_notified_at = NULL WHERE id = $1`, requests[i].ID); err != nil {
				log.Printf("[Late requests] request %d stays marked: %v", requests[i].ID, err)
			}
			continue
		}
		notified++
	}
	return notified, nil
}
