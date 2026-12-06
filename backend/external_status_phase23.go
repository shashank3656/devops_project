package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func migrateExternalStatusPhase23Schema() {
	if DB == nil {
		return
	}
	_, _ = DB.Exec(`ALTER TABLE external_status_subscriptions ADD COLUMN IF NOT EXISTS notify_channels JSONB NOT NULL DEFAULT '["in_app"]'::jsonb`)
	_, _ = DB.Exec(`ALTER TABLE external_status_subscriptions ADD COLUMN IF NOT EXISTS notify_digest BOOLEAN NOT NULL DEFAULT FALSE`)
	_, _ = DB.Exec(`ALTER TABLE external_status_subscriptions ADD COLUMN IF NOT EXISTS notify_maintenance BOOLEAN NOT NULL DEFAULT TRUE`)
	_, _ = DB.Exec(`ALTER TABLE external_status_subscriptions ADD COLUMN IF NOT EXISTS recipients_text TEXT NOT NULL DEFAULT ''`)
	_, _ = DB.Exec(`ALTER TABLE external_status_subscriptions ADD COLUMN IF NOT EXISTS paused_at TIMESTAMP`)
	_, _ = DB.Exec(`ALTER TABLE external_status_subscriptions ADD COLUMN IF NOT EXISTS paused_by INTEGER REFERENCES users(id) ON DELETE SET NULL`)
	_, _ = DB.Exec(`ALTER TABLE external_status_subscriptions ADD COLUMN IF NOT EXISTS paused_by_name TEXT NOT NULL DEFAULT ''`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_incident_links (
			id SERIAL PRIMARY KEY,
			external_incident_id INTEGER NOT NULL REFERENCES external_status_incidents(id) ON DELETE CASCADE,
			internal_incident_id INTEGER NOT NULL REFERENCES request_incidents(id) ON DELETE CASCADE,
			link_type VARCHAR(32) NOT NULL DEFAULT 'linked',
			created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(external_incident_id, internal_incident_id)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_incident_links_external ON external_status_incident_links(external_incident_id)`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_incident_links_internal ON external_status_incident_links(internal_incident_id)`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_activity (
			id SERIAL PRIMARY KEY,
			external_incident_id INTEGER REFERENCES external_status_incidents(id) ON DELETE CASCADE,
			provider_id INTEGER REFERENCES external_status_providers(id) ON DELETE SET NULL,
			kind VARCHAR(64) NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_activity_incident ON external_status_activity(external_incident_id)`)
}

func serveExternalStatusPhase23Routes(w http.ResponseWriter, r *http.Request, userID int, rest string) bool {
	switch {
	case rest == "preview-match":
		serveExternalStatusPreviewMatch(w, r, userID)
		return true
	case rest == "history-report":
		serveExternalStatusHistoryReport(w, r, userID)
		return true
	case strings.HasPrefix(rest, "incidents/") && strings.HasSuffix(rest, "/link"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "incidents/"), "/link"))
		serveExternalStatusLinkIncident(w, r, userID, id)
		return true
	case strings.HasPrefix(rest, "incidents/") && strings.HasSuffix(rest, "/create-internal"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "incidents/"), "/create-internal"))
		serveExternalStatusCreateInternalIncident(w, r, userID, id)
		return true
	case strings.HasPrefix(rest, "incidents/") && strings.HasSuffix(rest, "/confirm-impact"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "incidents/"), "/confirm-impact"))
		serveExternalStatusConfirmImpact(w, r, userID, id)
		return true
	default:
		return false
	}
}

func serveExternalStatusPreviewMatch(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		Regions       []string `json:"regions"`
		Components    []string `json:"components"`
		AllServices   bool     `json:"all_services_in_regions"`
		IncludeGlobal bool     `json:"include_global"`
		ProviderKind  string   `json:"provider_kind"`
		StatusURL     string   `json:"status_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	kind := firstNonEmpty(body.ProviderKind, "custom")
	url := strings.TrimSpace(body.StatusURL)
	if url == "" {
		url = defaultExternalStatusURL(kind)
	}
	result, err := collectExternalStatusProvider(ctx, kind, "preview", url)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Preview collection failed. Check the status URL and adapter support.", err)
		return
	}
	matches := []map[string]any{}
	suppressed := 0
	unknown := 0
	for _, event := range result.Events {
		match := matchExternalStatusEvent(externalStatusScope{
			Regions:             body.Regions,
			Components:          body.Components,
			AllServicesInRegion: body.AllServices,
			IncludeGlobal:       body.IncludeGlobal,
		}, externalStatusEventScope{
			Regions:    event.Regions,
			Components: event.Components,
			Confidence: event.Confidence,
			IsGlobal:   event.IsGlobal,
		})
		row := map[string]any{
			"title":      event.Title,
			"status":     event.Status,
			"impact":     event.Impact,
			"kind":       event.Kind,
			"regions":    event.Regions,
			"components": event.Components,
			"relevance":  match.Relevance,
			"reason":     match.Reason,
		}
		switch match.Relevance {
		case relevanceSuppressed:
			suppressed++
		case relevanceScopeUnknown:
			unknown++
			matches = append(matches, row)
		default:
			matches = append(matches, row)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preview_note":     "These events would match your configuration.",
		"matching_events":  matches,
		"suppressed_count": suppressed,
		"unknown_count":    unknown,
		"sample_total":     len(result.Events),
		"coverage_note":    result.CoverageNote,
		"supports_regions": kind == "aws" || kind == "azure",
		"status":           "ok",
	})
}

func serveExternalStatusHistoryReport(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	days, _ := strconv.Atoi(firstNonEmpty(r.URL.Query().Get("days"), "30"))
	if days <= 0 || days > 365 {
		days = 30
	}
	spaceKey := firstNonEmpty(r.URL.Query().Get("space"), "default")
	report, err := buildExternalStatusHistoryReport(spaceKey, days)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "History report could not be loaded.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report, "status": "ok"})
}

func buildExternalStatusHistoryReport(spaceKey string, days int) (map[string]any, error) {
	if DB == nil {
		return map[string]any{}, nil
	}
	type bucket struct {
		Day       string `json:"day"`
		Incidents int    `json:"incidents"`
		Relevant  int    `json:"relevant"`
		Resolved  int    `json:"resolved"`
	}
	rows, err := DB.Query(`
		SELECT to_char(date_trunc('day', COALESCE(i.started_at, i.created_at)), 'YYYY-MM-DD') AS day,
		       COUNT(*) AS incidents,
		       COUNT(*) FILTER (
		         WHERE EXISTS (
		           SELECT 1 FROM external_status_matches m
		           WHERE m.incident_id = i.id
		             AND m.relevance IN ('relevant_provider_outage','confirmed_resource_impact')
		         )
		       ) AS relevant,
		       COUNT(*) FILTER (WHERE i.status = 'resolved') AS resolved
		FROM external_status_incidents i
		JOIN external_status_providers p ON p.id = i.provider_id
		WHERE (p.space_key = $1 OR $1 = 'default')
		  AND COALESCE(i.started_at, i.created_at) >= NOW() - ($2 || ' days')::interval
		GROUP BY 1
		ORDER BY 1 ASC
	`, spaceKey, days)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	series := []bucket{}
	totalIncidents := 0
	totalRelevant := 0
	totalResolved := 0
	for rows.Next() {
		var item bucket
		if err := rows.Scan(&item.Day, &item.Incidents, &item.Relevant, &item.Resolved); err != nil {
			return nil, err
		}
		series = append(series, item)
		totalIncidents += item.Incidents
		totalRelevant += item.Relevant
		totalResolved += item.Resolved
	}
	byProvider := []map[string]any{}
	provRows, err := DB.Query(`
		SELECT p.display_name, COUNT(*) AS incidents,
		       COUNT(*) FILTER (
		         WHERE EXISTS (
		           SELECT 1 FROM external_status_matches m
		           WHERE m.incident_id = i.id
		             AND m.relevance IN ('relevant_provider_outage','confirmed_resource_impact')
		         )
		       ) AS relevant
		FROM external_status_incidents i
		JOIN external_status_providers p ON p.id = i.provider_id
		WHERE (p.space_key = $1 OR $1 = 'default')
		  AND COALESCE(i.started_at, i.created_at) >= NOW() - ($2 || ' days')::interval
		GROUP BY p.display_name
		ORDER BY incidents DESC
	`, spaceKey, days)
	if err == nil {
		defer func() { _ = provRows.Close() }()
		for provRows.Next() {
			var name string
			var incidents, relevant int
			if provRows.Scan(&name, &incidents, &relevant) == nil {
				byProvider = append(byProvider, map[string]any{
					"provider":  name,
					"incidents": incidents,
					"relevant":  relevant,
				})
			}
		}
	}
	return map[string]any{
		"days":            days,
		"total_incidents": totalIncidents,
		"total_relevant":  totalRelevant,
		"total_resolved":  totalResolved,
		"series":          series,
		"by_provider":     byProvider,
	}, nil
}

func serveExternalStatusLinkIncident(w http.ResponseWriter, r *http.Request, userID, externalID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if externalID <= 0 {
		writeAPIError(w, r, http.StatusNotFound, "Incident not found.", errExternalStatusMissing)
		return
	}
	var body struct {
		InternalIncidentID int `json:"internal_incident_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.InternalIncidentID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "internal_incident_id is required", errExternalStatusInvalid)
		return
	}
	internal, err := getRequestIncidentByID(body.InternalIncidentID)
	if err != nil || internal == nil {
		writeAPIError(w, r, http.StatusNotFound, "Internal incident not found.", err)
		return
	}
	if _, err := DB.Exec(`
		INSERT INTO external_status_incident_links (external_incident_id, internal_incident_id, link_type, created_by)
		VALUES ($1,$2,'linked',$3)
		ON CONFLICT (external_incident_id, internal_incident_id) DO NOTHING
	`, externalID, body.InternalIncidentID, userID); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Could not link incident.", err)
		return
	}
	note := fmt.Sprintf("Linked to external provider incident #%d. Provider resolution will update this timeline but will not auto-resolve the internal incident.", externalID)
	_, _ = DB.Exec(`
		UPDATE request_incidents
		SET notes = CASE
			WHEN COALESCE(notes,'') = '' THEN $2
			ELSE notes || E'\n' || $2
		END,
		updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, body.InternalIncidentID, note)
	_, _ = DB.Exec(`
		INSERT INTO external_status_activity (external_incident_id, kind, detail, created_by)
		VALUES ($1,'linked_internal',$2,$3)
	`, externalID, fmt.Sprintf("Linked internal incident %s", firstNonEmpty(internal.IncidentNumber, strconv.Itoa(internal.ID))), userID)
	writeJSON(w, http.StatusOK, map[string]any{
		"linked":            true,
		"internal_incident": internal,
		"note":              "Provider resolution updates the linked timeline but does not automatically resolve the internal incident.",
		"status":            "ok",
	})
}

func serveExternalStatusConfirmImpact(w http.ResponseWriter, r *http.Request, userID, externalID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if _, ok := requireDevopsManager(w, r); !ok {
		return
	}
	if externalID <= 0 {
		writeAPIError(w, r, http.StatusNotFound, "Incident not found.", errExternalStatusMissing)
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	reason := firstNonEmpty(strings.TrimSpace(body.Note), "Impact confirmed by operator from External Status response panel.")
	result, err := DB.Exec(`
		UPDATE external_status_matches
		SET relevance = $2, match_reason = $3, updated_at = CURRENT_TIMESTAMP
		WHERE incident_id = $1
	`, externalID, relevanceConfirmedResourceImpact, reason)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Impact could not be confirmed.", err)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeAPIError(w, r, http.StatusBadRequest, "No matched subscriptions to confirm.", errExternalStatusInvalid)
		return
	}
	_, _ = DB.Exec(`
		INSERT INTO external_status_activity (external_incident_id, kind, detail, created_by)
		VALUES ($1,'impact_confirmed',$2,$3)
	`, externalID, reason, userID)
	detail, _ := getExternalStatusIncidentDetail(externalID)
	writeJSON(w, http.StatusOK, map[string]any{
		"confirmed": true,
		"detail":    detail,
		"note":      "Marked as confirmed internal impact. Provider status remains separate.",
		"status":    "ok",
	})
}

func serveExternalStatusCreateInternalIncident(w http.ResponseWriter, r *http.Request, userID, externalID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if externalID <= 0 {
		writeAPIError(w, r, http.StatusNotFound, "Incident not found.", errExternalStatusMissing)
		return
	}
	var body struct {
		Status      string `json:"status"`
		Summary     string `json:"summary"`
		Notes       string `json:"notes"`
		Service     string `json:"service"`
		Environment string `json:"environment"`
		ProjectID   int    `json:"project_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	var title, providerName, relevance string
	var providerID int
	err := DB.QueryRow(`
		SELECT i.title, p.display_name, i.provider_id,
		       COALESCE((
		         SELECT m.relevance FROM external_status_matches m
		         WHERE m.incident_id = i.id
		         ORDER BY CASE m.relevance
		           WHEN 'confirmed_resource_impact' THEN 1
		           WHEN 'relevant_provider_outage' THEN 2
		           ELSE 3 END
		         LIMIT 1
		       ), 'relevant_provider_outage')
		FROM external_status_incidents i
		JOIN external_status_providers p ON p.id = i.provider_id
		WHERE i.id = $1
	`, externalID).Scan(&title, &providerName, &providerID, &relevance)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Incident not found.", err)
		return
	}
	existingLinks := listExternalStatusLinks(externalID)
	if len(existingLinks) > 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"already_linked": true,
			"links":          existingLinks,
			"note":           "An internal incident is already linked. Open it instead of creating a duplicate.",
			"status":         "ok",
		})
		return
	}
	projectID := body.ProjectID
	environment := strings.TrimSpace(body.Environment)
	serviceName := strings.TrimSpace(body.Service)
	subs, _ := listExternalStatusSubscriptions(providerID, "")
	for _, sub := range subs {
		if projectID <= 0 && sub.ProjectID != nil && *sub.ProjectID > 0 {
			projectID = *sub.ProjectID
		}
		if environment == "" {
			environment = sub.Environment
		}
		if serviceName == "" {
			_ = DB.QueryRow(`SELECT service_name FROM external_status_dependencies WHERE subscription_id = $1 ORDER BY id ASC LIMIT 1`, sub.ID).Scan(&serviceName)
		}
	}
	summary := firstNonEmpty(strings.TrimSpace(body.Summary), title)
	summaryExtra := firstNonEmpty(strings.TrimSpace(body.Notes), fmt.Sprintf(
		"Provider %s · relevance %s. Application impact unconfirmed. Provider resolution must not auto-close this incident.",
		providerName, relevance,
	))
	status := firstNonEmpty(strings.TrimSpace(body.Status), "draft")
	created, err := createStandaloneIncident(nil, "sev2", status, "L1", &userID, summary, summaryExtra, &userID, projectID, serviceName, environment)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Internal incident could not be created.", err)
		return
	}
	_, _ = DB.Exec(`
		INSERT INTO external_status_incident_links (external_incident_id, internal_incident_id, link_type, created_by)
		VALUES ($1,$2,'created',$3)
		ON CONFLICT (external_incident_id, internal_incident_id) DO NOTHING
	`, externalID, created.ID, userID)
	_, _ = DB.Exec(`
		INSERT INTO external_status_activity (external_incident_id, kind, detail, created_by)
		VALUES ($1,'created_internal',$2,$3)
	`, externalID, fmt.Sprintf("Created internal incident %s (%s)", created.IncidentNumber, created.Status), userID)
	writeJSON(w, http.StatusOK, map[string]any{
		"internal_incident": created,
		"note":              "Draft created and linked. Review before opening. Provider resolution will not automatically resolve this internal incident.",
		"status":            "ok",
	})
}

func listExternalStatusLinks(externalID int) []map[string]any {
	out := []map[string]any{}
	if DB == nil || externalID <= 0 {
		return out
	}
	rows, err := DB.Query(`
		SELECT l.internal_incident_id, COALESCE(i.incident_number,''), COALESCE(i.status,''), COALESCE(i.summary,''), l.link_type, l.created_at
		FROM external_status_incident_links l
		JOIN request_incidents i ON i.id = l.internal_incident_id
		WHERE l.external_incident_id = $1
		ORDER BY l.id DESC
	`, externalID)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var internalID int
		var number, status, summary, linkType string
		var created time.Time
		if rows.Scan(&internalID, &number, &status, &summary, &linkType, &created) != nil {
			continue
		}
		out = append(out, map[string]any{
			"internal_incident_id": internalID,
			"incident_number":      number,
			"status":               status,
			"summary":              summary,
			"link_type":            linkType,
			"created_at":           created.UTC(),
		})
	}
	return out
}

func listExternalStatusActivity(externalID int) []map[string]any {
	out := []map[string]any{}
	if DB == nil || externalID <= 0 {
		return out
	}
	rows, err := DB.Query(`
		SELECT kind, detail, created_at
		FROM external_status_activity
		WHERE external_incident_id = $1
		ORDER BY id DESC
		LIMIT 100
	`, externalID)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, detail string
		var created time.Time
		if rows.Scan(&kind, &detail, &created) != nil {
			continue
		}
		out = append(out, map[string]any{"kind": kind, "detail": detail, "created_at": created.UTC()})
	}
	return out
}

func propagateExternalStatusResolutionToLinks(externalID int, providerTitle, providerStatus string) {
	if DB == nil || externalID <= 0 {
		return
	}
	note := fmt.Sprintf(
		"Provider update (%s): %s is now %s. Internal incident was NOT auto-resolved — verify recovery before closing.",
		time.Now().UTC().Format(time.RFC3339),
		providerTitle,
		providerStatus,
	)
	rows, err := DB.Query(`SELECT internal_incident_id FROM external_status_incident_links WHERE external_incident_id = $1`, externalID)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var internalID int
		if rows.Scan(&internalID) != nil {
			continue
		}
		_, _ = DB.Exec(`
			UPDATE request_incidents
			SET notes = CASE
				WHEN COALESCE(notes,'') = '' THEN $2
				ELSE notes || E'\n' || $2
			END,
			status_note = CASE
				WHEN $3 = 'resolved' THEN 'Provider reported resolution; internal recovery not verified'
				ELSE status_note
			END,
			updated_at = CURRENT_TIMESTAMP
			WHERE id = $1
		`, internalID, note, providerStatus)
	}
	_, _ = DB.Exec(`
		INSERT INTO external_status_activity (external_incident_id, kind, detail)
		VALUES ($1,'provider_status',$2)
	`, externalID, note)
}

func deliverExternalStatusChannelNotifications(notificationID, subscriptionID, incidentID int, transition, message string) {
	if DB == nil {
		return
	}
	channels := []string{"in_app"}
	var channelsRaw, recipientsText string
	var digest, notifyMaintenance bool
	_ = DB.QueryRow(`
		SELECT COALESCE(notify_channels::text, '["in_app"]'), COALESCE(notify_digest, false), COALESCE(notify_maintenance, true), COALESCE(recipients_text,'')
		FROM external_status_subscriptions WHERE id = $1
	`, subscriptionID).Scan(&channelsRaw, &digest, &notifyMaintenance, &recipientsText)
	_ = json.Unmarshal([]byte(channelsRaw), &channels)
	if len(channels) == 0 {
		channels = []string{"in_app"}
	}
	var kind string
	_ = DB.QueryRow(`SELECT kind FROM external_status_incidents WHERE id = $1`, incidentID).Scan(&kind)
	if kind == "maintenance" && !notifyMaintenance {
		_, _ = DB.Exec(`UPDATE external_status_notifications SET delivery_state = 'skipped', last_error = 'maintenance notifications disabled' WHERE id = $1`, notificationID)
		return
	}
	if digest && transition != "appeared" && transition != "resolved" && transition != "severity_increased" && transition != "scope_expanded" {
		_, _ = DB.Exec(`UPDATE external_status_notifications SET delivery_state = 'digest', last_error = 'grouped into digest' WHERE id = $1`, notificationID)
		return
	}
	settings, _ := loadOpsNotificationSettings()
	title := "External Status"
	for _, channel := range channels {
		switch strings.ToLower(strings.TrimSpace(channel)) {
		case "email":
			if !settings.EmailEnabled {
				continue
			}
			emails := parseExternalStatusRecipientEmails(recipientsText)
			if len(emails) == 0 {
				for _, userID := range externalStatusNotifyRecipients(0) {
					sendNotificationEmailIfConfigured(userID, "external_status", title, message)
				}
			} else {
				for _, email := range emails {
					_ = SendEmail(email, title, message)
				}
			}
			_, _ = DB.Exec(`
				INSERT INTO external_status_notifications (space_key, subscription_id, incident_id, dedupe_key, transition, channel, delivery_state, delivered_at)
				VALUES ('default',$1,$2,$3,$4,'email','delivered',CURRENT_TIMESTAMP)
				ON CONFLICT (dedupe_key) DO NOTHING
			`, subscriptionID, incidentID, fmt.Sprintf("email:%d:%d:%s", subscriptionID, incidentID, transition), transition)
		case "slack", "chat":
			if !settings.SlackEnabled {
				continue
			}
			if webhook := settings.effectiveSlackWebhookURL(); webhook != "" {
				sendSlackNotificationToWebhook(webhook, title+": "+message, nil)
			}
			_, _ = DB.Exec(`
				INSERT INTO external_status_notifications (space_key, subscription_id, incident_id, dedupe_key, transition, channel, delivery_state, delivered_at)
				VALUES ('default',$1,$2,$3,$4,'slack','delivered',CURRENT_TIMESTAMP)
				ON CONFLICT (dedupe_key) DO NOTHING
			`, subscriptionID, incidentID, fmt.Sprintf("slack:%d:%d:%s", subscriptionID, incidentID, transition), transition)
		case "teams":
			if !settings.TeamsEnabled {
				continue
			}
			if webhook := settings.effectiveTeamsWebhookURL(); webhook != "" {
				sendTeamsNotificationToWebhook(webhook, "**"+title+"**\n\n"+message)
			}
			_, _ = DB.Exec(`
				INSERT INTO external_status_notifications (space_key, subscription_id, incident_id, dedupe_key, transition, channel, delivery_state, delivered_at)
				VALUES ('default',$1,$2,$3,$4,'teams','delivered',CURRENT_TIMESTAMP)
				ON CONFLICT (dedupe_key) DO NOTHING
			`, subscriptionID, incidentID, fmt.Sprintf("teams:%d:%d:%s", subscriptionID, incidentID, transition), transition)
		}
	}
}

func parseExternalStatusRecipientEmails(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == ' '
	})
	out := []string{}
	seen := map[string]bool{}
	for _, part := range parts {
		email := strings.TrimSpace(strings.ToLower(part))
		if email == "" || !strings.Contains(email, "@") || seen[email] {
			continue
		}
		seen[email] = true
		out = append(out, email)
	}
	return out
}

func detectExternalStatusFormatEnhanced(ctx context.Context, statusURL string) (map[string]any, error) {
	body, contentType, err := fetchExternalStatusURL(ctx, statusURL)
	if err != nil {
		return nil, err
	}
	adapter := "unsupported"
	supportsComponents := false
	supportsRegions := false
	sampleCount := 0
	components := []string{}
	coverage := "This status page needs an adapter"
	switch {
	case looksLikeStatuspageSummary(body):
		adapter = "statuspage_v2"
		supportsComponents = true
		supportsRegions = false
		events, _ := parseStatuspageSummary(body)
		sampleCount = len(events)
		for _, event := range events {
			components = append(components, event.Components...)
		}
		coverage = "Statuspage-compatible API detected. Component filtering is supported; structured region filtering usually is not."
	case strings.Contains(contentType, "xml") || strings.Contains(contentType, "rss") || strings.Contains(contentType, "atom") || looksLikeRSSOrAtom(body):
		adapter = "rss_atom"
		supportsComponents = true
		supportsRegions = true
		events, _ := parseGenericRSSAtom(body)
		sampleCount = len(events)
		coverage = "RSS/Atom feed detected. Region and service hints are extracted from structured codes when present; title keyword guessing is not used as the primary match."
	case looksLikeGenericIncidentJSON(body):
		adapter = "json_incidents"
		supportsComponents = true
		supportsRegions = true
		events, _ := parseGenericIncidentJSON(body)
		sampleCount = len(events)
		coverage = "Documented JSON incident feed detected."
	default:
		return map[string]any{
			"adapter":               adapter,
			"supports_components":   false,
			"supports_regions":      false,
			"sample_incident_count": 0,
			"components":            []string{},
			"coverage_note":         coverage,
			"content_type":          contentType,
		}, fmt.Errorf("this status page needs an adapter")
	}
	components = normalizeExternalStatusTokenList(components)
	if len(components) > 20 {
		components = components[:20]
	}
	return map[string]any{
		"adapter":               adapter,
		"supports_components":   supportsComponents,
		"supports_regions":      supportsRegions,
		"sample_incident_count": sampleCount,
		"components":            components,
		"coverage_note":         coverage,
		"content_type":          contentType,
	}, nil
}

func looksLikeRSSOrAtom(body []byte) bool {
	n := len(body)
	if n > 200 {
		n = 200
	}
	lower := strings.ToLower(string(body[:n]))
	return strings.Contains(lower, "<rss") || strings.Contains(lower, "<feed") || strings.Contains(lower, "<atom")
}

func looksLikeGenericIncidentJSON(body []byte) bool {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(body, &probe); err != nil {
		var arr []json.RawMessage
		if err2 := json.Unmarshal(body, &arr); err2 != nil || len(arr) == 0 {
			return false
		}
		return true
	}
	for _, key := range []string{"incidents", "events", "items", "statuses"} {
		if _, ok := probe[key]; ok {
			return true
		}
	}
	return false
}

func parseGenericRSSAtom(body []byte) ([]externalStatusCollectedEvent, error) {
	return parseAWSPublicRSS(body)
}

func parseGenericIncidentJSON(body []byte) ([]externalStatusCollectedEvent, error) {
	if looksLikeStatuspageSummary(body) {
		if events, err := parseStatuspageSummary(body); err == nil {
			return events, nil
		}
	}
	var payload struct {
		Incidents []map[string]any `json:"incidents"`
		Events    []map[string]any `json:"events"`
		Items     []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		var arr []map[string]any
		if err2 := json.Unmarshal(body, &arr); err2 != nil {
			return nil, err
		}
		payload.Items = arr
	}
	rows := payload.Incidents
	if len(rows) == 0 {
		rows = payload.Events
	}
	if len(rows) == 0 {
		rows = payload.Items
	}
	out := []externalStatusCollectedEvent{}
	for _, row := range rows {
		title := firstNonEmpty(stringifyAny(row["title"]), stringifyAny(row["name"]), stringifyAny(row["summary"]))
		if title == "" {
			continue
		}
		regions := decodeMaybeStringList(row["regions"])
		if len(regions) == 0 {
			regions = decodeMaybeStringList(row["affected_regions"])
		}
		components := decodeMaybeStringList(row["components"])
		if len(components) == 0 {
			components = decodeMaybeStringList(row["services"])
		}
		confidence := scopeConfidenceKnown
		isGlobal := false
		if len(regions) == 0 {
			confidence = scopeConfidenceMissing
			if strings.EqualFold(stringifyAny(row["scope"]), "global") {
				isGlobal = true
				confidence = scopeConfidenceGlobal
			}
		}
		out = append(out, externalStatusCollectedEvent{
			ExternalID: firstNonEmpty(stringifyAny(row["id"]), title),
			Title:      sanitizeExternalStatusText(title),
			Status:     normalizeExternalIncidentStatus(firstNonEmpty(stringifyAny(row["status"]), "investigating")),
			Impact:     normalizeExternalImpact(firstNonEmpty(stringifyAny(row["impact"]), stringifyAny(row["severity"]))),
			Kind:       firstNonEmpty(stringifyAny(row["kind"]), "incident"),
			SourceURL:  stringifyAny(row["url"]),
			Regions:    regions,
			Components: components,
			Confidence: confidence,
			IsGlobal:   isGlobal,
			StartedAt:  parseExternalStatusTime(stringifyAny(row["started_at"])),
			UpdatedAt:  parseExternalStatusTime(firstNonEmpty(stringifyAny(row["updated_at"]), stringifyAny(row["started_at"]))),
		})
	}
	return out, nil
}

func decodeMaybeStringList(value any) []string {
	switch typed := value.(type) {
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s := stringifyAny(item); s != "" {
				out = append(out, s)
			}
		}
		return normalizeExternalStatusTokenList(out)
	case []string:
		return normalizeExternalStatusTokenList(typed)
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		return normalizeExternalStatusTokenList(strings.Split(typed, ","))
	default:
		return nil
	}
}

var _ = sql.ErrNoRows
