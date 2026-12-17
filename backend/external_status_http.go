package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func externalStatusHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/external-status"), "/")
	if serveExternalStatusPhase23Routes(w, r, userID, rest) {
		return
	}
	switch {
	case rest == "" || rest == "summary":
		serveExternalStatusHome(w, r, userID)
	case strings.HasPrefix(rest, "providers/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "providers/"))
		serveExternalStatusProviderDetail(w, r, userID, id)
	case rest == "providers":
		serveExternalStatusProviders(w, r, userID)
	case strings.HasPrefix(rest, "subscriptions/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "subscriptions/"))
		serveExternalStatusSubscriptionDetail(w, r, userID, id)
	case rest == "subscriptions":
		serveExternalStatusSubscriptions(w, r, userID)
	case rest == "detect":
		serveExternalStatusDetect(w, r, userID)
	case rest == "refresh":
		serveExternalStatusRefresh(w, r, userID)
	case strings.HasPrefix(rest, "incidents/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "incidents/"))
		serveExternalStatusIncident(w, r, userID, id)
	case rest == "incidents":
		serveExternalStatusIncidents(w, r, userID)
	case rest == "ingress/aws-health":
		serveExternalStatusAWSHealthIngress(w, r)
	case rest == "ingress/azure-service-health":
		serveExternalStatusAzureHealthIngress(w, r)
	default:
		writeAPIError(w, r, http.StatusNotFound, "Unknown external status route.", nil)
	}
}

func serveExternalStatusHome(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	spaceKey := firstNonEmpty(r.URL.Query().Get("space"), "default")
	providers, err := listExternalStatusProviders(spaceKey)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Providers could not be loaded.", err)
		return
	}
	relevant, err := listExternalStatusIncidents(map[string]string{
		"provider":    r.URL.Query().Get("provider"),
		"status":      r.URL.Query().Get("status"),
		"region":      r.URL.Query().Get("region"),
		"component":   r.URL.Query().Get("component"),
		"project_id":  r.URL.Query().Get("project_id"),
		"environment": r.URL.Query().Get("environment"),
	}, true)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Incidents could not be loaded.", err)
		return
	}
	subscriptions, _ := listExternalStatusSubscriptions(0, spaceKey)
	summary := summarizeExternalStatus(relevant, providers)
	lastChecked := ""
	for _, provider := range providers {
		if provider.LastAttemptAt != nil {
			stamp := provider.LastAttemptAt.UTC().Format(time.RFC3339)
			if lastChecked == "" || stamp > lastChecked {
				lastChecked = stamp
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary":       summary,
		"providers":     providers,
		"subscriptions": subscriptions,
		"incidents":     relevant,
		"last_checked":  lastChecked,
		"note":          "Last checked times reflect collection jobs. Instantaneous detection is not promised. A provider outage does not automatically mark an internal service as down.",
		"labels": map[string]string{
			"relevant_provider_outage":  "Relevant provider outage",
			"confirmed_resource_impact": "Confirmed resource impact",
		},
		"status": "ok",
	})
}

func serveExternalStatusProviderDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	if id <= 0 {
		writeAPIError(w, r, http.StatusNotFound, "Provider not found.", errExternalStatusMissing)
		return
	}
	switch r.Method {
	case http.MethodGet:
		provider, err := getExternalStatusProvider(id)
		if err != nil {
			writeAPIError(w, r, http.StatusNotFound, "Provider not found.", err)
			return
		}
		subs, _ := listExternalStatusSubscriptions(id, "")
		incidents, _ := listExternalStatusIncidents(map[string]string{}, false)
		relevantCount := 0
		for _, item := range incidents {
			if item.ProviderID != id {
				continue
			}
			if item.Status != "resolved" && (item.Relevance == relevanceRelevantProviderOutage || item.Relevance == relevanceConfirmedResourceImpact) {
				relevantCount++
			}
		}
		providerStatus := "No disruption"
		if relevantCount == 1 {
			providerStatus = "Disruption reported"
		} else if relevantCount > 1 {
			providerStatus = fmt.Sprintf("%d disruptions", relevantCount)
		}
		if provider.CollectionState == "failed" || provider.CollectionState == "stale" || provider.CollectionState == "not_connected" {
			// Keep provider status separate from collection health; do not invent healthy.
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"provider":           provider,
			"subscriptions":      subs,
			"relevant_incidents": relevantCount,
			"provider_status":    providerStatus,
			"collection_health":  collectionHealthLabel(provider.CollectionState),
			"diagnostics": map[string]any{
				"last_attempt_at": provider.LastAttemptAt,
				"last_success_at": provider.LastSuccessAt,
				"last_error":      provider.LastError,
				"coverage_note":   provider.CoverageNote,
				"guidance":        externalStatusDiagnoseGuidance(provider),
			},
			"status": "ok",
		})
	case http.MethodPatch:
		userID, ok := requireDevopsManager(w, r)
		if !ok {
			return
		}
		var body struct {
			DisplayName     *string `json:"display_name"`
			IntegrationType *string `json:"integration_type"`
			StatusURL       *string `json:"status_url"`
			AccountRef      *string `json:"account_ref"`
			IncludeGlobal   *bool   `json:"include_global"`
			CoverageNote    *string `json:"coverage_note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return
		}
		if _, err := getExternalStatusProvider(id); err != nil {
			writeAPIError(w, r, http.StatusNotFound, "Provider not found.", err)
			return
		}
		item, err := updateExternalStatusProvider(id, externalStatusProviderUpdate{
			DisplayName:     body.DisplayName,
			IntegrationType: body.IntegrationType,
			StatusURL:       body.StatusURL,
			AccountRef:      body.AccountRef,
			IncludeGlobal:   body.IncludeGlobal,
			CoverageNote:    body.CoverageNote,
		})
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Provider could not be updated.", err)
			return
		}
		_, _ = DB.Exec(`
			INSERT INTO external_status_activity (provider_id, kind, detail, created_by)
			VALUES ($1,'provider_updated',$2,$3)
		`, item.ID, fmt.Sprintf("Provider settings updated (url=%s)", item.StatusURL), userID)
		writeJSON(w, http.StatusOK, map[string]any{
			"provider": item,
			"note":     "Provider settings saved. Refresh to re-check the status feed.",
			"status":   "ok",
		})
	case http.MethodDelete:
		_, ok := requireDevopsManager(w, r)
		if !ok {
			return
		}
		provider, err := getExternalStatusProvider(id)
		if err != nil {
			writeAPIError(w, r, http.StatusNotFound, "Provider not found.", err)
			return
		}
		if err := deleteExternalStatusProvider(id); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Provider could not be deleted.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"deleted": true,
			"id":      id,
			"name":    provider.DisplayName,
			"note":    "Provider, subscriptions, and stored incidents for this provider were removed.",
			"status":  "ok",
		})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveExternalStatusProviders(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		items, err := listExternalStatusProviders(firstNonEmpty(r.URL.Query().Get("space"), "default"))
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Providers could not be loaded.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"providers": items, "status": "ok"})
	case http.MethodPost:
		_, ok := requireDevopsManager(w, r)
		if !ok {
			return
		}
		var body struct {
			SpaceKey        string `json:"space_key"`
			ProviderKind    string `json:"provider_kind"`
			DisplayName     string `json:"display_name"`
			IntegrationType string `json:"integration_type"`
			StatusURL       string `json:"status_url"`
			AccountRef      string `json:"account_ref"`
			IncludeGlobal   *bool  `json:"include_global"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return
		}
		includeGlobal := true
		if body.IncludeGlobal != nil {
			includeGlobal = *body.IncludeGlobal
		}
		item, err := createExternalStatusProvider(userID, body.SpaceKey, body.ProviderKind, body.DisplayName, body.IntegrationType, body.StatusURL, body.AccountRef, includeGlobal)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Provider could not be saved. Use HTTPS and a supported feed.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"provider": item, "status": "ok"})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveExternalStatusSubscriptions(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		providerID, _ := strconv.Atoi(r.URL.Query().Get("provider_id"))
		items, err := listExternalStatusSubscriptions(providerID, r.URL.Query().Get("space"))
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Subscriptions could not be loaded.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"subscriptions": items, "status": "ok"})
	case http.MethodPost:
		_, ok := requireDevopsManager(w, r)
		if !ok {
			return
		}
		var body struct {
			ProviderID           int                 `json:"provider_id"`
			SpaceKey             string              `json:"space_key"`
			ProjectID            int                 `json:"project_id"`
			Environment          string              `json:"environment"`
			Regions              []string            `json:"regions"`
			Components           []string            `json:"components"`
			AllServicesInRegions bool                `json:"all_services_in_regions"`
			IncludeGlobal        *bool               `json:"include_global"`
			GlobalOnlyConfirmed  bool                `json:"global_only_confirmed"`
			SeverityThreshold    string              `json:"severity_threshold"`
			NotifyEnabled        *bool               `json:"notify_enabled"`
			NotifyChannels       []string            `json:"notify_channels"`
			NotifyDigest         bool                `json:"notify_digest"`
			NotifyMaintenance    *bool               `json:"notify_maintenance"`
			RecipientsText       string              `json:"recipients_text"`
			UseInheritedEmail    bool                `json:"use_inherited_email"`
			SlackDestination     string              `json:"slack_destination"`
			TeamsDestination     string              `json:"teams_destination"`
			Dependencies         []map[string]string `json:"dependencies"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return
		}
		includeGlobal := true
		if body.IncludeGlobal != nil {
			includeGlobal = *body.IncludeGlobal
		}
		notify := true
		if body.NotifyEnabled != nil {
			notify = *body.NotifyEnabled
		}
		notifyMaintenance := true
		if body.NotifyMaintenance != nil {
			notifyMaintenance = *body.NotifyMaintenance
		}
		provider, providerErr := getExternalStatusProvider(body.ProviderID)
		if providerErr != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Provider not found for this subscription.", providerErr)
			return
		}
		if err := validateExternalStatusSubscriptionInput(provider.ProviderKind, body.Regions, includeGlobal, body.GlobalOnlyConfirmed, notify, body.NotifyChannels, body.RecipientsText, body.UseInheritedEmail, body.SlackDestination, body.TeamsDestination, body.SeverityThreshold); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, err.Error(), err)
			return
		}
		threshold := body.SeverityThreshold
		if strings.EqualFold(strings.TrimSpace(threshold), "maintenance") {
			threshold = "degraded"
			notifyMaintenance = true
		}
		recipients := body.RecipientsText
		if body.UseInheritedEmail {
			recipients = ""
		}
		item, err := createExternalStatusSubscription(userID, body.ProviderID, body.SpaceKey, body.ProjectID, body.Environment, body.Regions, body.Components, body.AllServicesInRegions, includeGlobal, notify, threshold, body.NotifyChannels, body.NotifyDigest, notifyMaintenance, recipients)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Subscription could not be saved.", err)
			return
		}
		if len(body.Dependencies) > 0 {
			_ = saveExternalStatusDependencies(item.ID, body.Dependencies)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"subscription": item,
			"preview_note": "These events would match your configuration after the next successful collection.",
			"status":       "ok",
		})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveExternalStatusSubscriptionDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	if id <= 0 {
		writeAPIError(w, r, http.StatusNotFound, "Subscription not found.", errExternalStatusMissing)
		return
	}
	switch r.Method {
	case http.MethodGet:
		item, err := getExternalStatusSubscription(id)
		if err != nil {
			writeAPIError(w, r, http.StatusNotFound, "Subscription not found.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"subscription": item, "status": "ok"})
	case http.MethodPatch:
		_, ok := requireDevopsManager(w, r)
		if !ok {
			return
		}
		var body struct {
			Environment          *string             `json:"environment"`
			Regions              []string            `json:"regions"`
			Components           []string            `json:"components"`
			AllServicesInRegions *bool               `json:"all_services_in_regions"`
			IncludeGlobal        *bool               `json:"include_global"`
			GlobalOnlyConfirmed  bool                `json:"global_only_confirmed"`
			SeverityThreshold    *string             `json:"severity_threshold"`
			NotifyEnabled        *bool               `json:"notify_enabled"`
			NotifyChannels       []string            `json:"notify_channels"`
			NotifyDigest         *bool               `json:"notify_digest"`
			NotifyMaintenance    *bool               `json:"notify_maintenance"`
			RecipientsText       *string             `json:"recipients_text"`
			UseInheritedEmail    bool                `json:"use_inherited_email"`
			SlackDestination     string              `json:"slack_destination"`
			TeamsDestination     string              `json:"teams_destination"`
			Dependencies         []map[string]string `json:"dependencies"`
			Pause                *bool               `json:"pause"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return
		}
		current, err := getExternalStatusSubscription(id)
		if err != nil {
			writeAPIError(w, r, http.StatusNotFound, "Subscription not found.", err)
			return
		}
		provider, providerErr := getExternalStatusProvider(current.ProviderID)
		if providerErr != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Provider not found for this subscription.", providerErr)
			return
		}
		regions := current.Regions
		if body.Regions != nil {
			regions = body.Regions
		}
		includeGlobal := current.IncludeGlobal
		if body.IncludeGlobal != nil {
			includeGlobal = *body.IncludeGlobal
		}
		notify := current.NotifyEnabled
		if body.Pause != nil {
			notify = !*body.Pause
		}
		if body.NotifyEnabled != nil {
			notify = *body.NotifyEnabled
		}
		channels := current.NotifyChannels
		if body.NotifyChannels != nil {
			channels = body.NotifyChannels
		}
		threshold := current.SeverityThreshold
		if body.SeverityThreshold != nil {
			threshold = *body.SeverityThreshold
		}
		if strings.EqualFold(strings.TrimSpace(threshold), "maintenance") {
			threshold = "degraded"
		}
		recipients := current.RecipientsText
		if body.RecipientsText != nil {
			recipients = *body.RecipientsText
		}
		if body.UseInheritedEmail {
			recipients = ""
		}
		pauseOnly := body.Pause != nil && body.Regions == nil && body.Components == nil && body.NotifyChannels == nil && body.Environment == nil && body.SeverityThreshold == nil
		if !pauseOnly {
			useInherited := body.UseInheritedEmail || (recipients == "" && containsStringFold(channels, "email"))
			if err := validateExternalStatusSubscriptionInput(provider.ProviderKind, regions, includeGlobal, body.GlobalOnlyConfirmed || len(normalizeExternalStatusTokenList(regions)) > 0, notify, channels, recipients, useInherited, body.SlackDestination, body.TeamsDestination, threshold); err != nil {
				writeAPIError(w, r, http.StatusBadRequest, err.Error(), err)
				return
			}
		}
		pausedByName := ""
		if !notify {
			_ = DB.QueryRow(`SELECT COALESCE(username, email, '') FROM users WHERE id = $1`, userID).Scan(&pausedByName)
		}
		item, err := updateExternalStatusSubscription(id, externalStatusSubscriptionUpdate{
			Environment:          body.Environment,
			Regions:              body.Regions,
			Components:           body.Components,
			AllServicesInRegions: body.AllServicesInRegions,
			IncludeGlobal:        body.IncludeGlobal,
			SeverityThreshold:    &threshold,
			NotifyEnabled:        &notify,
			NotifyChannels:       body.NotifyChannels,
			NotifyDigest:         body.NotifyDigest,
			NotifyMaintenance:    body.NotifyMaintenance,
			RecipientsText:       &recipients,
			PausedBy:             &userID,
			PausedByName:         &pausedByName,
		})
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Subscription could not be updated.", err)
			return
		}
		if body.Dependencies != nil {
			_ = saveExternalStatusDependencies(item.ID, body.Dependencies)
		}
		_, _ = DB.Exec(`
			INSERT INTO external_status_activity (provider_id, kind, detail, created_by)
			VALUES ($1,'subscription_updated',$2,$3)
		`, item.ProviderID, fmt.Sprintf("Subscription #%d updated (notify=%t)", item.ID, item.NotifyEnabled), userID)
		writeJSON(w, http.StatusOK, map[string]any{"subscription": item, "status": "ok"})
	case http.MethodDelete:
		_, ok := requireDevopsManager(w, r)
		if !ok {
			return
		}
		current, err := getExternalStatusSubscription(id)
		if err != nil {
			writeAPIError(w, r, http.StatusNotFound, "Subscription not found.", err)
			return
		}
		if err := deleteExternalStatusSubscription(id); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Subscription could not be deleted.", err)
			return
		}
		_, _ = DB.Exec(`
			INSERT INTO external_status_activity (provider_id, kind, detail, created_by)
			VALUES ($1,'subscription_deleted',$2,$3)
		`, current.ProviderID, fmt.Sprintf("Subscription #%d deleted", id), userID)
		writeJSON(w, http.StatusOK, map[string]any{
			"deleted":     true,
			"id":          id,
			"provider_id": current.ProviderID,
			"note":        "Subscription removed. Provider remains until deleted separately.",
			"status":      "ok",
		})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveExternalStatusDetect(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	_, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	var body struct {
		StatusURL string `json:"status_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, err := detectExternalStatusFormat(ctx, body.StatusURL)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "This status page needs an adapter or the URL is not allowed.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"detection": result, "status": "ok"})
}

func serveExternalStatusRefresh(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		ProviderID int `json:"provider_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	if body.ProviderID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "provider_id is required", errExternalStatusInvalid)
		return
	}
	if providerRecentlyCollected(body.ProviderID, 60*time.Second) {
		writeJSON(w, http.StatusOK, map[string]any{
			"job_state": "queued",
			"detail":    "Queued → Checking (rate-limited). A collection already ran recently for this provider.",
			"status":    "ok",
		})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	state, err := runExternalStatusCollection(ctx, body.ProviderID, userID)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"job_state": state,
			"detail":    "Queued check finished with failure. Collection stays Stale/Failed and never Healthy from silence.",
			"error":     "Collection failed.",
			"status":    "ok",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"job_state": state,
		"detail":    "Queued → Checking → Updated",
		"status":    "ok",
	})
}

func serveExternalStatusIncidents(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	relevantOnly := r.URL.Query().Get("view") != "all"
	items, err := listExternalStatusIncidents(map[string]string{
		"provider":    r.URL.Query().Get("provider"),
		"status":      r.URL.Query().Get("status"),
		"region":      r.URL.Query().Get("region"),
		"component":   r.URL.Query().Get("component"),
		"project_id":  r.URL.Query().Get("project_id"),
		"environment": r.URL.Query().Get("environment"),
	}, relevantOnly)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Incidents could not be loaded.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"incidents": items,
		"view":      map[bool]string{true: "relevant", false: "all"}[relevantOnly],
		"status":    "ok",
	})
}

func serveExternalStatusIncident(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	if id <= 0 {
		writeAPIError(w, r, http.StatusNotFound, "Incident not found.", errExternalStatusMissing)
		return
	}
	detail, err := getExternalStatusIncidentDetail(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Incident not found.", err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func serveExternalStatusAWSHealthIngress(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	// Authenticated ingress for account-specific AWS Health via EventBridge → API destination.
	secret := strings.TrimSpace(r.Header.Get("X-CI-Secret"))
	if secret == "" || !inboundWebhookSecretValid(secret) {
		writeAPIError(w, r, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	providerID, _ := strconv.Atoi(r.URL.Query().Get("provider_id"))
	if providerID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "provider_id is required", errExternalStatusInvalid)
		return
	}
	event := normalizeAWSHealthEvent(body)
	incidentID, _, previousImpact, err := upsertExternalStatusIncident(providerID, event)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Health event could not be stored.", err)
		return
	}
	_ = rematchExternalStatusIncidentWithPreviousImpact(incidentID, previousImpact)
	markExternalStatusProviderCollection(providerID, "ok", "", coverageNoteForProvider("aws", "eventbridge"), true)
	writeJSON(w, http.StatusOK, map[string]any{"incident_id": incidentID, "status": "ok"})
}

func serveExternalStatusAzureHealthIngress(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	secret := strings.TrimSpace(r.Header.Get("X-CI-Secret"))
	if secret == "" || !inboundWebhookSecretValid(secret) {
		writeAPIError(w, r, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	providerID, _ := strconv.Atoi(r.URL.Query().Get("provider_id"))
	if providerID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "provider_id is required", errExternalStatusInvalid)
		return
	}
	event := normalizeAzureServiceHealthEvent(body)
	incidentID, _, previousImpact, err := upsertExternalStatusIncident(providerID, event)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Service Health event could not be stored.", err)
		return
	}
	_ = rematchExternalStatusIncidentWithPreviousImpact(incidentID, previousImpact)
	markExternalStatusProviderCollection(providerID, "ok", "", coverageNoteForProvider("azure", "service_health_webhook"), true)
	writeJSON(w, http.StatusOK, map[string]any{"incident_id": incidentID, "status": "ok"})
}

func inboundWebhookSecretValid(secret string) bool {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return false
	}
	expected := strings.TrimSpace(getEnv("EXTERNAL_STATUS_INGRESS_SECRET", ""))
	if expected != "" && subtleConstantTimeEq(expected, secret) {
		return true
	}
	if DB == nil {
		return false
	}
	rows, err := DB.Query(`
		SELECT COALESCE(secret,'') FROM inbound_webhook_sources
		WHERE enabled = TRUE AND COALESCE(secret,'') <> ''
	`)
	if err != nil {
		return false
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var stored string
		if err := rows.Scan(&stored); err != nil {
			return false
		}
		if subtleConstantTimeEq(strings.TrimSpace(stored), secret) {
			return true
		}
	}
	return false
}

func subtleConstantTimeEq(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	var diff byte
	for i := 0; i < len(left); i++ {
		diff |= left[i] ^ right[i]
	}
	return diff == 0
}

func normalizeAWSHealthEvent(body map[string]any) externalStatusCollectedEvent {
	detail, _ := body["detail"].(map[string]any)
	if detail == nil {
		detail = body
	}
	eventTypeCode := stringifyAny(detail["eventTypeCode"])
	service := stringifyAny(detail["service"])
	region := stringifyAny(detail["eventRegion"])
	if region == "" {
		region = stringifyAny(detail["region"])
	}
	// Match using affected scope, not the EventBridge delivery region.
	affected := []string{}
	if region != "" && !strings.EqualFold(region, "global") {
		affected = append(affected, region)
	}
	if arr, ok := detail["affectedEntities"].([]any); ok {
		for _, entity := range arr {
			if row, ok := entity.(map[string]any); ok {
				if entityValue := stringifyAny(row["entityValue"]); entityValue != "" {
					affected = append(affected, entityValue)
				}
			}
		}
	}
	isGlobal := strings.EqualFold(region, "global") || strings.Contains(strings.ToLower(eventTypeCode), "global")
	confidence := scopeConfidenceKnown
	if isGlobal {
		confidence = scopeConfidenceGlobal
	} else if len(affected) == 0 {
		confidence = scopeConfidenceMissing
	}
	status := normalizeExternalIncidentStatus(stringifyAny(detail["statusCode"]))
	impact := normalizeExternalImpact(stringifyAny(detail["eventTypeCategory"]))
	if impact == "unknown" {
		impact = "degraded"
	}
	title := firstNonEmpty(stringifyAny(detail["eventTypeCode"]), stringifyAny(detail["service"]), "AWS Health event")
	components := []string{}
	if service != "" {
		components = append(components, service)
	}
	return externalStatusCollectedEvent{
		ExternalID: firstNonEmpty(stringifyAny(detail["eventArn"]), stringifyAny(body["id"]), title),
		Title:      sanitizeExternalStatusText(title),
		Status:     status,
		Impact:     impact,
		Kind:       "incident",
		SourceURL:  "",
		Regions:    affected,
		Components: components,
		Confidence: confidence,
		IsGlobal:   isGlobal,
		StartedAt:  parseExternalStatusTime(stringifyAny(detail["startTime"])),
		UpdatedAt:  parseExternalStatusTime(stringifyAny(detail["lastUpdatedTime"])),
		Updates: []externalStatusCollectedUpdate{{
			ExternalID: "ingress",
			Status:     status,
			Body:       sanitizeExternalStatusText(stringifyAny(detail["eventDescription"])),
			ObservedAt: time.Now().UTC(),
		}},
	}
}

func normalizeAzureServiceHealthEvent(body map[string]any) externalStatusCollectedEvent {
	data, _ := body["data"].(map[string]any)
	if data == nil {
		data = body
	}
	essentials, _ := data["essentials"].(map[string]any)
	if essentials == nil {
		essentials = data
	}
	region := stringifyAny(essentials["targetResourceRegion"])
	if region == "" {
		region = stringifyAny(essentials["region"])
	}
	service := stringifyAny(essentials["service"])
	if service == "" {
		service = stringifyAny(essentials["impactedService"])
	}
	title := firstNonEmpty(stringifyAny(essentials["incidentType"]), stringifyAny(essentials["title"]), "Azure Service Health event")
	status := normalizeExternalIncidentStatus(stringifyAny(essentials["monitorCondition"]))
	impact := normalizeExternalImpact(stringifyAny(essentials["severity"]))
	confidence := scopeConfidenceKnown
	isGlobal := strings.EqualFold(region, "global") || region == ""
	if region == "" {
		confidence = scopeConfidenceMissing
	}
	if isGlobal && region == "" {
		confidence = scopeConfidenceGlobal
	}
	regions := []string{}
	if region != "" && !strings.EqualFold(region, "global") {
		regions = append(regions, region)
	}
	components := []string{}
	if service != "" {
		components = append(components, service)
	}
	return externalStatusCollectedEvent{
		ExternalID: firstNonEmpty(stringifyAny(essentials["alertId"]), stringifyAny(essentials["trackingId"]), title),
		Title:      sanitizeExternalStatusText(title),
		Status:     status,
		Impact:     impact,
		Kind:       "incident",
		Regions:    regions,
		Components: components,
		Confidence: confidence,
		IsGlobal:   strings.EqualFold(region, "global"),
		StartedAt:  parseExternalStatusTime(stringifyAny(essentials["firedDateTime"])),
		UpdatedAt:  parseExternalStatusTime(stringifyAny(essentials["firedDateTime"])),
		Updates: []externalStatusCollectedUpdate{{
			ExternalID: "ingress",
			Status:     status,
			Body:       sanitizeExternalStatusText(stringifyAny(data["alertContext"])),
			ObservedAt: time.Now().UTC(),
		}},
	}
}

func stringifyAny(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

func collectionHealthLabel(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "ok", "current":
		return "Current"
	case "stale":
		return "Stale"
	case "failed":
		return "Collection failed"
	case "not_connected":
		return "Not connected"
	default:
		return "Unknown"
	}
}

func externalStatusDiagnoseGuidance(provider externalStatusProvider) string {
	switch strings.ToLower(strings.TrimSpace(provider.CollectionState)) {
	case "failed":
		return "Latest status could not be verified. Review the coverage note and retry collection. Showing the last known update if one exists."
	case "stale":
		return "Collection is stale. Refresh to re-check the official feed. Do not treat this source as Healthy."
	case "not_connected":
		return "This provider is not connected. Finish account or webhook setup, then Start monitoring again."
	default:
		if strings.TrimSpace(provider.LastError) != "" {
			return "A previous collection error was recorded. Refresh and confirm the official status URL still responds."
		}
		return "Collection looks current. Provider status and collection health remain separate signals."
	}
}
