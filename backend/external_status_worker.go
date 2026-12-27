package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

func startExternalStatusWorker() {
	go func() {
		// Spec: poll about every 2–5 minutes; do not promise instantaneous detection.
		ticker := time.NewTicker(3 * time.Minute)
		defer ticker.Stop()
		onOneInstance("outside status", runExternalStatusSweep)
		for range ticker.C {
			onOneInstance("outside status", runExternalStatusSweep)
		}
	}()
}

func runExternalStatusSweep() {
	if DB == nil {
		return
	}
	providers, err := listExternalStatusProviders("default")
	if err != nil {
		log.Printf("[external-status] list providers: %v", err)
		return
	}
	for _, provider := range providers {
		if providerRecentlyCollected(provider.ID, 90*time.Second) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		_, err := runExternalStatusCollection(ctx, provider.ID, 0)
		cancel()
		if err != nil {
			log.Printf("[external-status] collect provider %d: %v", provider.ID, err)
		}
	}
	markStaleExternalStatusProviders()
	deliverExternalStatusNotifications()
}

func providerRecentlyCollected(providerID int, within time.Duration) bool {
	if DB == nil || providerID <= 0 {
		return false
	}
	var count int
	_ = DB.QueryRow(`
		SELECT COUNT(*) FROM external_status_collection_jobs
		WHERE provider_id = $1
		  AND created_at > NOW() - ($2::text || ' seconds')::interval
		  AND state IN ('checking','updated','queued','failed')
	`, providerID, int(within.Seconds())).Scan(&count)
	return count > 0
}

func markStaleExternalStatusProviders() {
	if DB == nil {
		return
	}
	_, _ = DB.Exec(`
		UPDATE external_status_providers
		SET collection_state = 'stale', updated_at = CURRENT_TIMESTAMP
		WHERE collection_state = 'ok'
		  AND (
			last_success_at IS NULL
			OR last_success_at < NOW() - INTERVAL '15 minutes'
		  )
	`)
}

func deliverExternalStatusNotifications() {
	if DB == nil {
		return
	}
	rows, err := DB.Query(`
		SELECT n.id, n.subscription_id, n.incident_id, n.transition, n.channel,
		       COALESCE(i.title, 'Provider incident'), COALESCE(p.display_name, 'Provider'),
		       COALESCE(i.impact, ''), COALESCE(xs.project_id, 0), COALESCE(i.affected_regions::text, '[]')
		FROM external_status_notifications n
		JOIN external_status_incidents i ON i.id = n.incident_id
		JOIN external_status_providers p ON p.id = i.provider_id
		LEFT JOIN external_status_subscriptions xs ON xs.id = n.subscription_id
		WHERE n.delivery_state = 'queued' AND n.channel = 'in_app'
		ORDER BY n.id ASC
		LIMIT 50
	`)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, subscriptionID, incidentID, projectID int
		var transition, channel, title, providerName, impact, regionsRaw string
		if err := rows.Scan(&id, &subscriptionID, &incidentID, &transition, &channel, &title, &providerName, &impact, &projectID, &regionsRaw); err != nil {
			continue
		}
		message := formatExternalStatusNotification(providerName, title, impact, regionsRaw, transition, incidentID)
		recipients := externalStatusNotifyRecipients(projectID)
		delivered := 0
		for _, userID := range recipients {
			if err := InsertUserNotification(userID, nil, nullableProjectID(projectID), "external_status", message); err == nil {
				delivered++
			}
		}
		if delivered == 0 {
			_, _ = DB.Exec(`
				UPDATE external_status_notifications
				SET attempts = attempts + 1, last_error = $2, delivery_state = CASE WHEN attempts + 1 >= 5 THEN 'failed' ELSE 'queued' END
				WHERE id = $1
			`, id, "No in-app recipients available")
			continue
		}
		_, _ = DB.Exec(`
			UPDATE external_status_notifications
			SET delivery_state = 'delivered', attempts = attempts + 1, last_error = '', delivered_at = CURRENT_TIMESTAMP
			WHERE id = $1
		`, id)
		deliverExternalStatusChannelNotifications(id, subscriptionID, incidentID, transition, message)
	}
}

func nullableProjectID(projectID int) *int {
	if projectID <= 0 {
		return nil
	}
	return &projectID
}

func formatExternalStatusNotification(providerName, title, impact, regionsRaw, transition string, incidentID int) string {
	regions := decodeJSONList(regionsRaw)
	regionLabel := "selected scope"
	if len(regions) > 0 {
		regionLabel = strings.Join(regions, ", ")
	}
	switch transition {
	case "resolved":
		return fmt.Sprintf("%s resolved — %s (%s). Internal incidents are not auto-closed. View: /external-status/%d", providerName, title, regionLabel, incidentID)
	case "severity_increased":
		return fmt.Sprintf("%s severity increased (%s) — %s in %s. Application impact unconfirmed. View: /external-status/%d", providerName, impact, title, regionLabel, incidentID)
	case "scope_expanded":
		return fmt.Sprintf("%s expanded into your scope — %s (%s). View: /external-status/%d", providerName, title, regionLabel, incidentID)
	default:
		return fmt.Sprintf("%s issue — %s. Matches your dependency configuration in %s. Application impact unconfirmed. View: /external-status/%d", providerName, title, regionLabel, incidentID)
	}
}

func externalStatusNotifyRecipients(projectID int) []int {
	if DB == nil {
		return nil
	}
	_ = projectID // reserved for project-scoped recipients once access maps are wired into this path
	users, err := GetDevopsUsers()
	out := []int{}
	if err == nil {
		for _, user := range users {
			if user.ID > 0 {
				out = append(out, user.ID)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	rows, qerr := DB.Query(`
		SELECT id FROM users
		WHERE COALESCE(user_type, 'portal_user') = 'devops_user' OR role = 'admin' OR COALESCE(is_portal_manager, false) = true
		ORDER BY id ASC
		LIMIT 50
	`)
	if qerr != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}
