package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	errExternalStatusInvalid = errors.New("external status input is invalid")
	errExternalStatusDenied  = errors.New("external status access denied")
	errExternalStatusMissing = errors.New("external status record not found")
)

type externalStatusProvider struct {
	ID              int        `json:"id"`
	SpaceKey        string     `json:"space_key"`
	ProviderKind    string     `json:"provider_kind"`
	DisplayName     string     `json:"display_name"`
	IntegrationType string     `json:"integration_type"`
	StatusURL       string     `json:"status_url"`
	AccountRef      string     `json:"account_ref,omitempty"`
	IncludeGlobal   bool       `json:"include_global"`
	CollectionState string     `json:"collection_state"`
	LastAttemptAt   *time.Time `json:"last_attempt_at,omitempty"`
	LastSuccessAt   *time.Time `json:"last_success_at,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	CoverageNote    string     `json:"coverage_note,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type externalStatusSubscription struct {
	ID                   int        `json:"id"`
	ProviderID           int        `json:"provider_id"`
	SpaceKey             string     `json:"space_key"`
	ProjectID            *int       `json:"project_id,omitempty"`
	Environment          string     `json:"environment,omitempty"`
	Regions              []string   `json:"regions"`
	Components           []string   `json:"components"`
	AllServicesInRegions bool       `json:"all_services_in_regions"`
	IncludeGlobal        bool       `json:"include_global"`
	SeverityThreshold    string     `json:"severity_threshold"`
	NotifyEnabled        bool       `json:"notify_enabled"`
	NotifyChannels       []string   `json:"notify_channels,omitempty"`
	NotifyDigest         bool       `json:"notify_digest"`
	NotifyMaintenance    bool       `json:"notify_maintenance"`
	RecipientsText       string     `json:"recipients_text,omitempty"`
	PausedAt             *time.Time `json:"paused_at,omitempty"`
	PausedBy             *int       `json:"paused_by,omitempty"`
	PausedByName         string     `json:"paused_by_name,omitempty"`
}

type externalStatusIncidentView struct {
	ID                 int        `json:"id"`
	ProviderID         int        `json:"provider_id"`
	ProviderKind       string     `json:"provider_kind"`
	ProviderName       string     `json:"provider_name"`
	ExternalID         string     `json:"external_id"`
	Title              string     `json:"title"`
	Status             string     `json:"status"`
	Impact             string     `json:"impact"`
	Kind               string     `json:"kind"`
	SourceURL          string     `json:"source_url,omitempty"`
	AffectedRegions    []string   `json:"affected_regions"`
	AffectedComponents []string   `json:"affected_components"`
	ScopeConfidence    string     `json:"scope_confidence"`
	Relevance          string     `json:"relevance"`
	MatchReason        string     `json:"match_reason,omitempty"`
	MappedServiceCount int        `json:"mapped_service_count"`
	StartedAt          *time.Time `json:"started_at,omitempty"`
	UpdatedAtSource    *time.Time `json:"updated_at_source,omitempty"`
	ResolvedAt         *time.Time `json:"resolved_at,omitempty"`
	CollectionState    string     `json:"collection_state"`
	LastSuccessAt      *time.Time `json:"last_success_at,omitempty"`
}

type externalStatusSummary struct {
	RelevantActive      int `json:"relevant_active"`
	MappedServices      int `json:"mapped_services_potentially_affected"`
	UpcomingMaintenance int `json:"upcoming_maintenance"`
	StaleSources        int `json:"stale_sources"`
}

func encodeJSONList(values []string) string {
	raw, _ := json.Marshal(normalizeExternalStatusTokenList(values))
	return string(raw)
}

func decodeJSONList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return []string{}
	}
	return normalizeExternalStatusTokenList(values)
}

func createExternalStatusProvider(userID int, spaceKey, kind, name, integrationType, statusURL, accountRef string, includeGlobal bool) (externalStatusProvider, error) {
	if DB == nil {
		return externalStatusProvider{}, fmt.Errorf("database not initialized")
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	name = strings.TrimSpace(name)
	integrationType = strings.ToLower(strings.TrimSpace(integrationType))
	statusURL = strings.TrimSpace(statusURL)
	spaceKey = firstNonEmpty(strings.TrimSpace(spaceKey), "default")
	if kind == "" || name == "" {
		return externalStatusProvider{}, errExternalStatusInvalid
	}
	statusURL = normalizeExternalStatusURL(kind, statusURL)
	if statusURL != "" {
		if err := externalStatusURLAllowed(statusURL); err != nil {
			return externalStatusProvider{}, errExternalStatusInvalid
		}
	}
	if integrationType == "" {
		switch kind {
		case "github", "cloudflare":
			integrationType = "statuspage"
		case "aws":
			integrationType = "public_feed"
		case "azure":
			integrationType = "public_status"
		default:
			integrationType = "custom"
		}
	}
	note := coverageNoteForProvider(kind, integrationType)
	var id int
	err := DB.QueryRow(`
		INSERT INTO external_status_providers (
			space_key, provider_kind, display_name, integration_type, status_url, account_ref,
			include_global, collection_state, coverage_note, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'not_connected',$8,$9)
		RETURNING id
	`, spaceKey, kind, name, integrationType, statusURL, strings.TrimSpace(accountRef), includeGlobal, note, userID).Scan(&id)
	if err != nil {
		return externalStatusProvider{}, err
	}
	return getExternalStatusProvider(id)
}

func getExternalStatusProvider(id int) (externalStatusProvider, error) {
	var item externalStatusProvider
	var lastAttempt, lastSuccess sql.NullTime
	err := DB.QueryRow(`
		SELECT id, space_key, provider_kind, display_name, integration_type, status_url, account_ref,
		       include_global, collection_state, last_attempt_at, last_success_at, last_error, coverage_note, created_at, updated_at
		FROM external_status_providers WHERE id = $1
	`, id).Scan(
		&item.ID, &item.SpaceKey, &item.ProviderKind, &item.DisplayName, &item.IntegrationType, &item.StatusURL, &item.AccountRef,
		&item.IncludeGlobal, &item.CollectionState, &lastAttempt, &lastSuccess, &item.LastError, &item.CoverageNote, &item.CreatedAt, &item.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return externalStatusProvider{}, errExternalStatusMissing
	}
	if err != nil {
		return externalStatusProvider{}, err
	}
	if lastAttempt.Valid {
		t := lastAttempt.Time.UTC()
		item.LastAttemptAt = &t
	}
	if lastSuccess.Valid {
		t := lastSuccess.Time.UTC()
		item.LastSuccessAt = &t
	}
	return item, nil
}

type externalStatusProviderUpdate struct {
	DisplayName     *string
	IntegrationType *string
	StatusURL       *string
	AccountRef      *string
	IncludeGlobal   *bool
	CoverageNote    *string
}

func updateExternalStatusProvider(id int, patch externalStatusProviderUpdate) (externalStatusProvider, error) {
	current, err := getExternalStatusProvider(id)
	if err != nil {
		return externalStatusProvider{}, err
	}
	name := current.DisplayName
	if patch.DisplayName != nil {
		name = strings.TrimSpace(*patch.DisplayName)
	}
	if name == "" {
		return externalStatusProvider{}, errExternalStatusInvalid
	}
	integrationType := current.IntegrationType
	if patch.IntegrationType != nil {
		integrationType = strings.ToLower(strings.TrimSpace(*patch.IntegrationType))
	}
	if integrationType == "" {
		integrationType = current.IntegrationType
	}
	statusURL := current.StatusURL
	urlChanged := false
	if patch.StatusURL != nil {
		statusURL = normalizeExternalStatusURL(current.ProviderKind, *patch.StatusURL)
		urlChanged = statusURL != current.StatusURL
	}
	if statusURL != "" {
		if err := externalStatusURLAllowed(statusURL); err != nil {
			return externalStatusProvider{}, errExternalStatusInvalid
		}
	}
	accountRef := current.AccountRef
	if patch.AccountRef != nil {
		accountRef = strings.TrimSpace(*patch.AccountRef)
	}
	includeGlobal := current.IncludeGlobal
	if patch.IncludeGlobal != nil {
		includeGlobal = *patch.IncludeGlobal
	}
	coverageNote := current.CoverageNote
	if patch.CoverageNote != nil {
		coverageNote = strings.TrimSpace(*patch.CoverageNote)
	} else if urlChanged || (patch.IntegrationType != nil && integrationType != current.IntegrationType) {
		coverageNote = coverageNoteForProvider(current.ProviderKind, integrationType)
	}
	collectionState := current.CollectionState
	lastError := current.LastError
	if urlChanged {
		collectionState = "not_connected"
		lastError = ""
	}
	_, err = DB.Exec(`
		UPDATE external_status_providers
		SET display_name = $2,
		    integration_type = $3,
		    status_url = $4,
		    account_ref = $5,
		    include_global = $6,
		    coverage_note = $7,
		    collection_state = $8,
		    last_error = $9,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, id, name, integrationType, statusURL, accountRef, includeGlobal, coverageNote, collectionState, lastError)
	if err != nil {
		return externalStatusProvider{}, err
	}
	return getExternalStatusProvider(id)
}

func listExternalStatusProviders(spaceKey string) ([]externalStatusProvider, error) {
	if DB == nil {
		return []externalStatusProvider{}, nil
	}
	spaceKey = firstNonEmpty(strings.TrimSpace(spaceKey), "default")
	rows, err := DB.Query(`
		SELECT id FROM external_status_providers
		WHERE space_key = $1 OR $1 = 'default'
		ORDER BY id DESC
	`, spaceKey)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []externalStatusProvider{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		item, err := getExternalStatusProvider(id)
		if err != nil {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

type externalStatusSubscriptionUpdate struct {
	Environment          *string
	Regions              []string
	Components           []string
	AllServicesInRegions *bool
	IncludeGlobal        *bool
	SeverityThreshold    *string
	NotifyEnabled        *bool
	NotifyChannels       []string
	NotifyDigest         *bool
	NotifyMaintenance    *bool
	RecipientsText       *string
	PausedBy             *int
	PausedByName         *string
}

func deleteExternalStatusProvider(id int) error {
	if DB == nil || id <= 0 {
		return errExternalStatusInvalid
	}
	if _, err := getExternalStatusProvider(id); err != nil {
		return err
	}
	_, err := DB.Exec(`DELETE FROM external_status_providers WHERE id = $1`, id)
	return err
}

func deleteExternalStatusSubscription(id int) error {
	if DB == nil || id <= 0 {
		return errExternalStatusInvalid
	}
	if _, err := getExternalStatusSubscription(id); err != nil {
		return err
	}
	_, err := DB.Exec(`DELETE FROM external_status_subscriptions WHERE id = $1`, id)
	return err
}

func updateExternalStatusSubscription(id int, patch externalStatusSubscriptionUpdate) (externalStatusSubscription, error) {
	current, err := getExternalStatusSubscription(id)
	if err != nil {
		return externalStatusSubscription{}, err
	}
	environment := current.Environment
	if patch.Environment != nil {
		environment = strings.TrimSpace(*patch.Environment)
	}
	regions := current.Regions
	if patch.Regions != nil {
		regions = patch.Regions
	}
	components := current.Components
	if patch.Components != nil {
		components = patch.Components
	}
	allServices := current.AllServicesInRegions
	if patch.AllServicesInRegions != nil {
		allServices = *patch.AllServicesInRegions
	}
	includeGlobal := current.IncludeGlobal
	if patch.IncludeGlobal != nil {
		includeGlobal = *patch.IncludeGlobal
	}
	threshold := current.SeverityThreshold
	if patch.SeverityThreshold != nil {
		threshold = firstNonEmpty(strings.TrimSpace(*patch.SeverityThreshold), "degraded")
		if strings.EqualFold(threshold, "maintenance") {
			threshold = "degraded"
		}
	}
	notify := current.NotifyEnabled
	if patch.NotifyEnabled != nil {
		notify = *patch.NotifyEnabled
	}
	channels := current.NotifyChannels
	if patch.NotifyChannels != nil {
		channels = patch.NotifyChannels
	}
	if len(channels) == 0 {
		channels = []string{"in_app"}
	}
	digest := current.NotifyDigest
	if patch.NotifyDigest != nil {
		digest = *patch.NotifyDigest
	}
	notifyMaintenance := current.NotifyMaintenance
	if patch.NotifyMaintenance != nil {
		notifyMaintenance = *patch.NotifyMaintenance
	}
	recipients := current.RecipientsText
	if patch.RecipientsText != nil {
		recipients = strings.TrimSpace(*patch.RecipientsText)
	}
	pausedAt := current.PausedAt
	pausedBy := current.PausedBy
	pausedByName := current.PausedByName
	if patch.NotifyEnabled != nil {
		if !notify {
			now := time.Now().UTC()
			pausedAt = &now
			if patch.PausedBy != nil {
				pausedBy = patch.PausedBy
			}
			if patch.PausedByName != nil {
				pausedByName = strings.TrimSpace(*patch.PausedByName)
			}
		} else {
			pausedAt = nil
			pausedBy = nil
			pausedByName = ""
		}
	}
	var pausedByArg any
	if pausedBy != nil {
		pausedByArg = *pausedBy
	}
	_, err = DB.Exec(`
		UPDATE external_status_subscriptions
		SET environment = $2,
		    regions = $3::jsonb,
		    components = $4::jsonb,
		    all_services_in_regions = $5,
		    include_global = $6,
		    severity_threshold = $7,
		    notify_enabled = $8,
		    notify_channels = $9::jsonb,
		    notify_digest = $10,
		    notify_maintenance = $11,
		    recipients_text = $12,
		    paused_at = $13,
		    paused_by = $14,
		    paused_by_name = $15,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, id, environment, encodeJSONList(regions), encodeJSONList(components), allServices, includeGlobal, threshold, notify, encodeJSONList(channels), digest, notifyMaintenance, recipients, pausedAt, pausedByArg, pausedByName)
	if err != nil {
		return externalStatusSubscription{}, err
	}
	return getExternalStatusSubscription(id)
}

func createExternalStatusSubscription(userID, providerID int, spaceKey string, projectID int, environment string, regions, components []string, allServices, includeGlobal, notify bool, threshold string, channels []string, digest, notifyMaintenance bool, recipientsText string) (externalStatusSubscription, error) {
	if DB == nil {
		return externalStatusSubscription{}, fmt.Errorf("database not initialized")
	}
	if providerID <= 0 {
		return externalStatusSubscription{}, errExternalStatusInvalid
	}
	if _, err := getExternalStatusProvider(providerID); err != nil {
		return externalStatusSubscription{}, err
	}
	spaceKey = firstNonEmpty(strings.TrimSpace(spaceKey), "default")
	threshold = firstNonEmpty(strings.TrimSpace(threshold), "degraded")
	if len(channels) == 0 {
		channels = []string{"in_app"}
	}
	var projectArg any
	if projectID > 0 {
		projectArg = projectID
	}
	var id int
	err := DB.QueryRow(`
		INSERT INTO external_status_subscriptions (
			provider_id, space_key, project_id, environment, regions, components,
			all_services_in_regions, include_global, severity_threshold, notify_enabled,
			notify_channels, notify_digest, notify_maintenance, recipients_text, created_by
		) VALUES ($1,$2,$3,$4,$5::jsonb,$6::jsonb,$7,$8,$9,$10,$11::jsonb,$12,$13,$14,$15)
		RETURNING id
	`, providerID, spaceKey, projectArg, strings.TrimSpace(environment), encodeJSONList(regions), encodeJSONList(components),
		allServices, includeGlobal, threshold, notify, encodeJSONList(channels), digest, notifyMaintenance, strings.TrimSpace(recipientsText), userID).Scan(&id)
	if err != nil {
		return externalStatusSubscription{}, err
	}
	return getExternalStatusSubscription(id)
}

func getExternalStatusSubscription(id int) (externalStatusSubscription, error) {
	var item externalStatusSubscription
	var projectID sql.NullInt64
	var regionsRaw, componentsRaw, channelsRaw string
	var pausedAt sql.NullTime
	var pausedBy sql.NullInt64
	err := DB.QueryRow(`
		SELECT id, provider_id, space_key, project_id, environment, regions::text, components::text,
		       all_services_in_regions, include_global, severity_threshold, notify_enabled,
		       COALESCE(notify_channels::text, '["in_app"]'), COALESCE(notify_digest, false),
		       COALESCE(notify_maintenance, true), COALESCE(recipients_text, ''),
		       paused_at, paused_by, COALESCE(paused_by_name, '')
		FROM external_status_subscriptions WHERE id = $1
	`, id).Scan(
		&item.ID, &item.ProviderID, &item.SpaceKey, &projectID, &item.Environment, &regionsRaw, &componentsRaw,
		&item.AllServicesInRegions, &item.IncludeGlobal, &item.SeverityThreshold, &item.NotifyEnabled,
		&channelsRaw, &item.NotifyDigest, &item.NotifyMaintenance, &item.RecipientsText,
		&pausedAt, &pausedBy, &item.PausedByName,
	)
	if err == sql.ErrNoRows {
		return externalStatusSubscription{}, errExternalStatusMissing
	}
	if err != nil {
		return externalStatusSubscription{}, err
	}
	if projectID.Valid {
		value := int(projectID.Int64)
		item.ProjectID = &value
	}
	if pausedAt.Valid {
		value := pausedAt.Time.UTC()
		item.PausedAt = &value
	}
	if pausedBy.Valid {
		value := int(pausedBy.Int64)
		item.PausedBy = &value
	}
	item.Regions = decodeJSONList(regionsRaw)
	item.Components = decodeJSONList(componentsRaw)
	item.NotifyChannels = decodeJSONList(channelsRaw)
	if len(item.NotifyChannels) == 0 {
		item.NotifyChannels = []string{"in_app"}
	}
	return item, nil
}

func listExternalStatusSubscriptions(providerID int, spaceKey string) ([]externalStatusSubscription, error) {
	if DB == nil {
		return []externalStatusSubscription{}, nil
	}
	args := []any{}
	query := `SELECT id FROM external_status_subscriptions WHERE 1=1`
	if providerID > 0 {
		args = append(args, providerID)
		query += fmt.Sprintf(` AND provider_id = $%d`, len(args))
	}
	if strings.TrimSpace(spaceKey) != "" {
		args = append(args, strings.TrimSpace(spaceKey))
		query += fmt.Sprintf(` AND space_key = $%d`, len(args))
	}
	query += ` ORDER BY id DESC`
	rows, err := DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []externalStatusSubscription{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		item, err := getExternalStatusSubscription(id)
		if err != nil {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func saveExternalStatusDependencies(subscriptionID int, services []map[string]string) error {
	if DB == nil || subscriptionID <= 0 {
		return errExternalStatusInvalid
	}
	_, _ = DB.Exec(`DELETE FROM external_status_dependencies WHERE subscription_id = $1`, subscriptionID)
	for _, service := range services {
		name := strings.TrimSpace(service["service_name"])
		team := strings.TrimSpace(service["team_name"])
		if name == "" {
			continue
		}
		_, err := DB.Exec(`
			INSERT INTO external_status_dependencies (subscription_id, service_name, team_name)
			VALUES ($1,$2,$3)
		`, subscriptionID, name, team)
		if err != nil {
			return err
		}
	}
	return nil
}

func countExternalStatusDependencies(subscriptionID int) int {
	if DB == nil {
		return 0
	}
	var count int
	_ = DB.QueryRow(`SELECT COUNT(*) FROM external_status_dependencies WHERE subscription_id = $1`, subscriptionID).Scan(&count)
	return count
}

func upsertExternalStatusIncident(providerID int, event externalStatusCollectedEvent) (int, bool, string, error) {
	if DB == nil {
		return 0, false, "", fmt.Errorf("database not initialized")
	}
	var existingID int
	var previousStatus, previousImpact string
	var previousUpdated sql.NullTime
	err := DB.QueryRow(`
		SELECT id, status, impact, updated_at_source
		FROM external_status_incidents
		WHERE provider_id = $1 AND external_id = $2
	`, providerID, event.ExternalID).Scan(&existingID, &previousStatus, &previousImpact, &previousUpdated)
	if err != nil && err != sql.ErrNoRows {
		return 0, false, "", err
	}
	regions := encodeJSONList(event.Regions)
	components := encodeJSONList(event.Components)
	confidence := firstNonEmpty(event.Confidence, scopeConfidenceKnown)
	if existingID == 0 {
		err = DB.QueryRow(`
			INSERT INTO external_status_incidents (
				provider_id, external_id, title, status, impact, kind, source_url,
				affected_regions, affected_components, scope_confidence, started_at, updated_at_source, resolved_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9::jsonb,$10,$11,$12,$13)
			RETURNING id
		`, providerID, event.ExternalID, event.Title, event.Status, event.Impact, firstNonEmpty(event.Kind, "incident"), event.SourceURL,
			regions, components, confidence, event.StartedAt, event.UpdatedAt, event.ResolvedAt).Scan(&existingID)
		if err != nil {
			return 0, false, "", err
		}
		for _, update := range event.Updates {
			_, _ = DB.Exec(`
				INSERT INTO external_status_incident_updates (incident_id, external_update_id, status, body, observed_at)
				VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (incident_id, external_update_id) DO NOTHING
			`, existingID, firstNonEmpty(update.ExternalID, update.ObservedAt.UTC().Format(time.RFC3339Nano)), update.Status, update.Body, update.ObservedAt.UTC())
		}
		return existingID, true, "", nil
	}
	var prevUpdatedPtr *time.Time
	if previousUpdated.Valid {
		t := previousUpdated.Time.UTC()
		prevUpdatedPtr = &t
	}
	applyLifecycle := externalStatusShouldApplyLifecycle(previousStatus, prevUpdatedPtr, event.Status, event.UpdatedAt)
	if applyLifecycle {
		_, err = DB.Exec(`
			UPDATE external_status_incidents
			SET title = $2, status = $3, impact = $4, kind = $5, source_url = $6,
			    affected_regions = $7::jsonb, affected_components = $8::jsonb, scope_confidence = $9,
			    started_at = COALESCE($10, started_at), updated_at_source = COALESCE($11, updated_at_source),
			    resolved_at = COALESCE($12, resolved_at), updated_at = CURRENT_TIMESTAMP
			WHERE id = $1
		`, existingID, event.Title, event.Status, event.Impact, firstNonEmpty(event.Kind, "incident"), event.SourceURL,
			regions, components, confidence, event.StartedAt, event.UpdatedAt, event.ResolvedAt)
	} else {
		// Keep lifecycle fields stable; still enrich scope/title when useful and retain update history.
		_, err = DB.Exec(`
			UPDATE external_status_incidents
			SET title = CASE WHEN $2 <> '' THEN $2 ELSE title END,
			    source_url = CASE WHEN $3 <> '' THEN $3 ELSE source_url END,
			    affected_regions = CASE WHEN $4::jsonb <> '[]'::jsonb THEN $4::jsonb ELSE affected_regions END,
			    affected_components = CASE WHEN $5::jsonb <> '[]'::jsonb THEN $5::jsonb ELSE affected_components END,
			    scope_confidence = CASE WHEN $6 <> '' THEN $6 ELSE scope_confidence END,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $1
		`, existingID, event.Title, event.SourceURL, regions, components, confidence)
	}
	if err != nil {
		return 0, false, previousImpact, err
	}
	for _, update := range event.Updates {
		_, _ = DB.Exec(`
			INSERT INTO external_status_incident_updates (incident_id, external_update_id, status, body, observed_at)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (incident_id, external_update_id) DO NOTHING
		`, existingID, firstNonEmpty(update.ExternalID, update.ObservedAt.UTC().Format(time.RFC3339Nano)), update.Status, update.Body, update.ObservedAt.UTC())
	}
	changed := applyLifecycle && (previousStatus != event.Status || previousImpact != event.Impact)
	return existingID, changed, previousImpact, nil
}

func rematchExternalStatusIncident(incidentID int) error {
	return rematchExternalStatusIncidentWithPreviousImpact(incidentID, "")
}

func rematchExternalStatusIncidentWithPreviousImpact(incidentID int, previousImpact string) error {
	if DB == nil {
		return nil
	}
	var providerID int
	var regionsRaw, componentsRaw, confidence string
	var impact, status string
	err := DB.QueryRow(`
		SELECT provider_id, affected_regions::text, affected_components::text, scope_confidence, impact, status
		FROM external_status_incidents WHERE id = $1
	`, incidentID).Scan(&providerID, &regionsRaw, &componentsRaw, &confidence, &impact, &status)
	if err != nil {
		return err
	}
	subs, err := listExternalStatusSubscriptions(providerID, "")
	if err != nil {
		return err
	}
	event := externalStatusEventScope{
		Regions:    decodeJSONList(regionsRaw),
		Components: decodeJSONList(componentsRaw),
		Confidence: confidence,
		IsGlobal:   confidence == scopeConfidenceGlobal || (len(decodeJSONList(regionsRaw)) == 0 && confidence != scopeConfidenceMissing),
	}
	for _, sub := range subs {
		var previousRelevance string
		_ = DB.QueryRow(`SELECT relevance FROM external_status_matches WHERE incident_id = $1 AND subscription_id = $2`, incidentID, sub.ID).Scan(&previousRelevance)
		result := matchExternalStatusEvent(externalStatusScope{
			Regions:             sub.Regions,
			Components:          sub.Components,
			AllServicesInRegion: sub.AllServicesInRegions,
			IncludeGlobal:       sub.IncludeGlobal,
		}, event)
		if result.Relevance == relevanceSuppressed {
			_, _ = DB.Exec(`DELETE FROM external_status_matches WHERE incident_id = $1 AND subscription_id = $2`, incidentID, sub.ID)
			continue
		}
		mapped := countExternalStatusDependencies(sub.ID)
		_, err = DB.Exec(`
			INSERT INTO external_status_matches (incident_id, subscription_id, relevance, match_reason, mapped_service_count)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (incident_id, subscription_id) DO UPDATE
			SET relevance = EXCLUDED.relevance, match_reason = EXCLUDED.match_reason,
			    mapped_service_count = EXCLUDED.mapped_service_count, updated_at = CURRENT_TIMESTAMP
		`, incidentID, sub.ID, result.Relevance, result.Reason, mapped)
		if err != nil {
			return err
		}
		var incidentKind string
		_ = DB.QueryRow(`SELECT kind FROM external_status_incidents WHERE id = $1`, incidentID).Scan(&incidentKind)
		if incidentKind == "maintenance" {
			if !sub.NotifyEnabled || !sub.NotifyMaintenance {
				continue
			}
		} else if !sub.NotifyEnabled || !externalStatusMeetsThreshold(impact, sub.SeverityThreshold) {
			continue
		}
		if result.Relevance != relevanceRelevantProviderOutage && result.Relevance != relevanceConfirmedResourceImpact {
			continue
		}
		transition := ""
		switch {
		case status == "resolved":
			transition = "resolved"
		case previousRelevance == relevanceSuppressed:
			transition = "scope_expanded"
		case previousRelevance == "":
			transition = "appeared"
		case previousImpact != "" && impactSeverityRank(impact) > impactSeverityRank(previousImpact):
			transition = "severity_increased"
		default:
			// Routine provider text updates are not re-notified.
			continue
		}
		dedupe := fmt.Sprintf("%s:%d:%d:%s", sub.SpaceKey, sub.ID, incidentID, transition)
		if transition == "severity_increased" {
			dedupe = fmt.Sprintf("%s:%d:%d:%s:%s", sub.SpaceKey, sub.ID, incidentID, transition, impact)
		}
		_, _ = DB.Exec(`
			INSERT INTO external_status_notifications (space_key, subscription_id, incident_id, dedupe_key, transition, channel, delivery_state)
			VALUES ($1,$2,$3,$4,$5,'in_app','queued')
			ON CONFLICT (dedupe_key) DO NOTHING
		`, sub.SpaceKey, sub.ID, incidentID, dedupe, transition)
		if transition == "resolved" {
			var title string
			_ = DB.QueryRow(`SELECT title FROM external_status_incidents WHERE id = $1`, incidentID).Scan(&title)
			propagateExternalStatusResolutionToLinks(incidentID, title, status)
		}
	}
	return nil
}

func markExternalStatusProviderCollection(providerID int, state, lastError, coverageNote string, success bool) {
	if DB == nil || providerID <= 0 {
		return
	}
	now := time.Now().UTC()
	if success {
		_, _ = DB.Exec(`
			UPDATE external_status_providers
			SET collection_state = $2, last_attempt_at = $3, last_success_at = $3, last_error = '', coverage_note = COALESCE(NULLIF($4,''), coverage_note), updated_at = CURRENT_TIMESTAMP
			WHERE id = $1
		`, providerID, state, now, coverageNote)
		return
	}
	_, _ = DB.Exec(`
		UPDATE external_status_providers
		SET collection_state = $2, last_attempt_at = $3, last_error = $4, coverage_note = COALESCE(NULLIF($5,''), coverage_note), updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, providerID, state, now, lastError, coverageNote)
}

func runExternalStatusCollection(ctx context.Context, providerID int, requestedBy int) (string, error) {
	provider, err := getExternalStatusProvider(providerID)
	if err != nil {
		return "", err
	}
	var jobID int
	_ = DB.QueryRow(`
		INSERT INTO external_status_collection_jobs (provider_id, state, requested_by, detail)
		VALUES ($1,'checking',$2,'Checking provider feed')
		RETURNING id
	`, providerID, nullInt(requestedBy)).Scan(&jobID)
	markExternalStatusProviderCollection(providerID, "checking", "", provider.CoverageNote, false)
	result, err := collectExternalStatusProvider(ctx, provider.ProviderKind, provider.IntegrationType, provider.StatusURL)
	if err != nil {
		markExternalStatusProviderCollection(providerID, "failed", err.Error(), result.CoverageNote, false)
		if jobID > 0 {
			_, _ = DB.Exec(`UPDATE external_status_collection_jobs SET state = 'failed', detail = $2, finished_at = CURRENT_TIMESTAMP WHERE id = $1`, jobID, err.Error())
		}
		return "failed", err
	}
	for _, event := range result.Events {
		incidentID, _, previousImpact, upsertErr := upsertExternalStatusIncident(providerID, event)
		if upsertErr != nil {
			continue
		}
		_ = rematchExternalStatusIncidentWithPreviousImpact(incidentID, previousImpact)
	}
	markExternalStatusProviderCollection(providerID, "ok", "", result.CoverageNote, true)
	if jobID > 0 {
		_, _ = DB.Exec(`UPDATE external_status_collection_jobs SET state = 'updated', detail = $2, finished_at = CURRENT_TIMESTAMP WHERE id = $1`, jobID, fmt.Sprintf("Updated %d events", len(result.Events)))
	}
	return "updated", nil
}

func nullInt(value int) any {
	if value <= 0 {
		return nil
	}
	return value
}

func listExternalStatusIncidents(filter map[string]string, relevantOnly bool) ([]externalStatusIncidentView, error) {
	if DB == nil {
		return []externalStatusIncidentView{}, nil
	}
	query := `
		SELECT i.id, i.provider_id, p.provider_kind, p.display_name, i.external_id, i.title, i.status, i.impact, i.kind, i.source_url,
		       i.affected_regions::text, i.affected_components::text, i.scope_confidence, i.started_at, i.updated_at_source, i.resolved_at,
		       p.collection_state, p.last_success_at,
		       COALESCE(m.relevance, CASE WHEN i.scope_confidence IN ('missing','ambiguous') THEN 'scope_unknown' ELSE 'suppressed' END),
		       COALESCE(m.match_reason, ''), COALESCE(m.mapped_service_count, 0)
		FROM external_status_incidents i
		JOIN external_status_providers p ON p.id = i.provider_id
		LEFT JOIN LATERAL (
			SELECT relevance, match_reason, mapped_service_count
			FROM external_status_matches
			WHERE incident_id = i.id
			ORDER BY CASE relevance
				WHEN 'confirmed_resource_impact' THEN 1
				WHEN 'relevant_provider_outage' THEN 2
				WHEN 'scope_unknown' THEN 3
				ELSE 4 END
			LIMIT 1
		) m ON TRUE
		WHERE 1=1
	`
	args := []any{}
	if relevantOnly {
		query += ` AND COALESCE(m.relevance, '') IN ('relevant_provider_outage','confirmed_resource_impact','scope_unknown')`
	}
	if provider := strings.TrimSpace(filter["provider"]); provider != "" {
		args = append(args, provider)
		query += fmt.Sprintf(` AND p.provider_kind = $%d`, len(args))
	}
	if status := strings.TrimSpace(filter["status"]); status != "" {
		args = append(args, status)
		query += fmt.Sprintf(` AND i.status = $%d`, len(args))
	}
	if region := strings.TrimSpace(filter["region"]); region != "" {
		args = append(args, normalizeExternalStatusToken(region))
		query += fmt.Sprintf(` AND EXISTS (
			SELECT 1 FROM jsonb_array_elements_text(i.affected_regions) AS region(value)
			WHERE lower(region.value) = $%d
		)`, len(args))
	}
	if component := strings.TrimSpace(filter["component"]); component != "" {
		args = append(args, normalizeExternalStatusToken(component))
		query += fmt.Sprintf(` AND EXISTS (
			SELECT 1 FROM jsonb_array_elements_text(i.affected_components) AS component(value)
			WHERE lower(component.value) = $%d
		)`, len(args))
	}
	if projectID := strings.TrimSpace(filter["project_id"]); projectID != "" {
		args = append(args, projectID)
		query += fmt.Sprintf(` AND EXISTS (
			SELECT 1 FROM external_status_matches xm
			JOIN external_status_subscriptions xs ON xs.id = xm.subscription_id
			WHERE xm.incident_id = i.id AND xs.project_id = $%d
		)`, len(args))
	}
	if environment := strings.TrimSpace(filter["environment"]); environment != "" {
		args = append(args, strings.ToLower(environment))
		query += fmt.Sprintf(` AND EXISTS (
			SELECT 1 FROM external_status_matches xm
			JOIN external_status_subscriptions xs ON xs.id = xm.subscription_id
			WHERE xm.incident_id = i.id AND lower(COALESCE(xs.environment, '')) = $%d
		)`, len(args))
	}
	query += ` ORDER BY COALESCE(i.updated_at_source, i.updated_at) DESC LIMIT 200`
	rows, err := DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []externalStatusIncidentView{}
	for rows.Next() {
		var item externalStatusIncidentView
		var regionsRaw, componentsRaw string
		var started, updated, resolved, lastSuccess sql.NullTime
		if err := rows.Scan(
			&item.ID, &item.ProviderID, &item.ProviderKind, &item.ProviderName, &item.ExternalID, &item.Title, &item.Status, &item.Impact, &item.Kind, &item.SourceURL,
			&regionsRaw, &componentsRaw, &item.ScopeConfidence, &started, &updated, &resolved,
			&item.CollectionState, &lastSuccess, &item.Relevance, &item.MatchReason, &item.MappedServiceCount,
		); err != nil {
			return nil, err
		}
		item.AffectedRegions = decodeJSONList(regionsRaw)
		item.AffectedComponents = decodeJSONList(componentsRaw)
		if started.Valid {
			t := started.Time.UTC()
			item.StartedAt = &t
		}
		if updated.Valid {
			t := updated.Time.UTC()
			item.UpdatedAtSource = &t
		}
		if resolved.Valid {
			t := resolved.Time.UTC()
			item.ResolvedAt = &t
		}
		if lastSuccess.Valid {
			t := lastSuccess.Time.UTC()
			item.LastSuccessAt = &t
		}
		out = append(out, item)
	}
	return out, nil
}

func getExternalStatusIncidentDetail(id int) (map[string]any, error) {
	items, err := listExternalStatusIncidents(map[string]string{}, false)
	if err != nil {
		return nil, err
	}
	var found *externalStatusIncidentView
	for i := range items {
		if items[i].ID == id {
			found = &items[i]
			break
		}
	}
	if found == nil {
		return nil, errExternalStatusMissing
	}
	updates := []map[string]any{}
	rows, err := DB.Query(`
		SELECT external_update_id, status, body, observed_at
		FROM external_status_incident_updates
		WHERE incident_id = $1 AND status <> 'impact_marker'
		ORDER BY observed_at DESC, id DESC
	`, id)
	if err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var externalID, status, body string
			var observed time.Time
			if err := rows.Scan(&externalID, &status, &body, &observed); err != nil {
				break
			}
			updates = append(updates, map[string]any{
				"external_update_id": externalID,
				"status":             status,
				"body":               body,
				"observed_at":        observed.UTC(),
			})
		}
	}
	deps := []map[string]any{}
	projectIDs := map[int]bool{}
	depRows, err := DB.Query(`
		SELECT d.service_name, d.team_name, COALESCE(d.service_id, 0), COALESCE(xs.environment, ''),
		       COALESCE(xs.project_id, 0), COALESCE(p.name, ''), COALESCE(p.code, ''),
		       COALESCE(owner_team.name, ''), m.relevance, m.match_reason
		FROM external_status_matches m
		JOIN external_status_dependencies d ON d.subscription_id = m.subscription_id
		JOIN external_status_subscriptions xs ON xs.id = m.subscription_id
		LEFT JOIN projects p ON p.id = xs.project_id
		LEFT JOIN teams owner_team ON owner_team.id = p.owner_team_id
		WHERE m.incident_id = $1
		ORDER BY d.service_name
	`, id)
	if err == nil {
		defer func() { _ = depRows.Close() }()
		for depRows.Next() {
			var service, team, environment, projectName, projectCode, ownerTeam, relevance, reason string
			var serviceID, projectID int
			if err := depRows.Scan(&service, &team, &serviceID, &environment, &projectID, &projectName, &projectCode, &ownerTeam, &relevance, &reason); err != nil {
				break
			}
			serviceImpact := "Potentially affected"
			if relevance == relevanceConfirmedResourceImpact {
				serviceImpact = "Confirmed"
			}
			if found.Status == "resolved" {
				serviceImpact = "Recovered"
			}
			if projectID > 0 {
				projectIDs[projectID] = true
			}
			owner := strings.TrimSpace(team)
			if owner == "" {
				owner = strings.TrimSpace(ownerTeam)
			}
			deps = append(deps, map[string]any{
				"service_name":    service,
				"service_id":      nilIfZero(serviceID),
				"team_name":       owner,
				"project_id":      nilIfZero(projectID),
				"project_name":    projectName,
				"project_code":    projectCode,
				"environment":     environment,
				"relevance":       relevance,
				"match_reason":    reason,
				"observed_health": "Unknown",
				"service_impact":  serviceImpact,
				"exposure":        serviceImpact,
				"note":            "Mapped from your subscription. Provider status alone does not confirm internal downtime.",
			})
		}
	}
	potentialCount := 0
	confirmedCount := 0
	for _, dep := range deps {
		switch dep["service_impact"] {
		case "Confirmed":
			confirmedCount++
		case "Potentially affected":
			potentialCount++
		}
	}
	serviceImpact := "Potentially affected"
	if found.Relevance == relevanceConfirmedResourceImpact || confirmedCount > 0 {
		serviceImpact = "Confirmed"
	}
	if found.MappedServiceCount == 0 && len(deps) == 0 {
		serviceImpact = "No mapped services"
	}
	if found.Status == "resolved" {
		serviceImpact = "Recovered"
	}
	response := buildExternalStatusResponseContext(found, deps, projectIDs)
	return map[string]any{
		"incident":                found,
		"updates":                 updates,
		"dependencies":            deps,
		"links":                   listExternalStatusLinks(found.ID),
		"activity":                listExternalStatusActivity(found.ID),
		"service_impact":          serviceImpact,
		"potential_exposure":      potentialCount,
		"confirmed_impact_count":  confirmedCount,
		"provider_reports_outage": found.Status != "resolved" && found.Kind != "maintenance",
		"match_reason":            found.MatchReason,
		"response":                response,
		"labels": map[string]string{
			"relevant_provider_outage":  "Potentially affected",
			"confirmed_resource_impact": "Confirmed internal impact",
			"scope_unknown":             "Scope unknown",
		},
		"status": "ok",
	}, nil
}

func nilIfZero(value int) any {
	if value <= 0 {
		return nil
	}
	return value
}

func buildExternalStatusResponseContext(incident *externalStatusIncidentView, deps []map[string]any, projectIDs map[int]bool) map[string]any {
	primaryProjectID := 0
	for id := range projectIDs {
		if primaryProjectID == 0 || id < primaryProjectID {
			primaryProjectID = id
		}
	}
	if primaryProjectID == 0 {
		subs, _ := listExternalStatusSubscriptions(incident.ProviderID, "")
		for _, sub := range subs {
			if sub.ProjectID != nil && *sub.ProjectID > 0 {
				primaryProjectID = *sub.ProjectID
				break
			}
		}
	}

	ownerTeam := ""
	projectName := ""
	projectCode := ""
	if primaryProjectID > 0 {
		if project, err := getProjectCatalogByID(primaryProjectID); err == nil && project != nil {
			ownerTeam = strings.TrimSpace(project.OwnerTeam)
			projectName = project.Name
			projectCode = project.Code
		}
	}
	if ownerTeam == "" {
		for _, dep := range deps {
			if name, _ := dep["team_name"].(string); strings.TrimSpace(name) != "" {
				ownerTeam = strings.TrimSpace(name)
				break
			}
		}
	}

	oncall := map[string]any{
		"available": false,
		"contacts":  []map[string]any{},
	}
	if primaryProjectID > 0 {
		month := time.Now().UTC().Format("2006-01")
		if days, _, today, err := buildOncallProjectDays(primaryProjectID, month, "UTC"); err == nil {
			contacts := []map[string]any{}
			for _, day := range days {
				if !day.Today && day.Date != today {
					continue
				}
				for _, shift := range day.Teams {
					name := strings.TrimSpace(shift.CoverName)
					if name == "" {
						name = strings.TrimSpace(shift.Name)
					}
					if name == "" {
						continue
					}
					contacts = append(contacts, map[string]any{
						"team_id":   shift.TeamID,
						"team_name": shift.TeamName,
						"user_id":   firstNonZero(shift.CoverUser, shift.UserID),
						"name":      name,
						"role":      "primary",
					})
					if backup := strings.TrimSpace(shift.BackupName); backup != "" {
						contacts = append(contacts, map[string]any{
							"team_id":   shift.TeamID,
							"team_name": shift.TeamName,
							"user_id":   shift.BackupUserID,
							"name":      backup,
							"role":      "backup",
						})
					}
				}
				break
			}
			oncall["available"] = len(contacts) > 0
			oncall["contacts"] = contacts
			oncall["date"] = today
		}
	}

	runbooks := []map[string]any{}
	if primaryProjectID > 0 {
		serviceHints := map[string]bool{}
		for _, dep := range deps {
			if name, _ := dep["service_name"].(string); strings.TrimSpace(name) != "" {
				serviceHints[strings.ToLower(strings.TrimSpace(name))] = true
			}
		}
		if listed, err := listProjectRunbooks(primaryProjectID); err == nil {
			for _, item := range listed {
				service := strings.ToLower(strings.TrimSpace(item.Service))
				include := service == "" || len(serviceHints) == 0 || serviceHints[service]
				if !include {
					continue
				}
				runbooks = append(runbooks, map[string]any{
					"id":         item.ID,
					"title":      item.Title,
					"service":    item.Service,
					"link_url":   item.LinkURL,
					"project_id": item.ProjectID,
				})
				if len(runbooks) >= 5 {
					break
				}
			}
		}
	}

	candidates := listExternalStatusCandidateIncidents(primaryProjectID, 8)
	primaryService := ""
	if len(deps) > 0 {
		if name, _ := deps[0]["service_name"].(string); name != "" {
			primaryService = name
		}
	}

	return map[string]any{
		"project_id":          nilIfZero(primaryProjectID),
		"project_name":        projectName,
		"project_code":        projectCode,
		"owner_team":          ownerTeam,
		"primary_service":     primaryService,
		"oncall":              oncall,
		"runbooks":            runbooks,
		"candidate_incidents": candidates,
		"recommended_action":  externalStatusRecommendedAction(incident, len(deps)),
		"draft_summary":       strings.TrimSpace(incident.Title),
		"draft_notes":         fmt.Sprintf("External provider: %s\nMatch: %s\nApplication impact unconfirmed until confirmed by operators.\nProvider resolution must not auto-close an internal incident.", incident.ProviderName, firstNonEmpty(incident.MatchReason, incident.Relevance)),
	}
}

func firstNonZero(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func externalStatusRecommendedAction(incident *externalStatusIncidentView, depCount int) string {
	if incident == nil {
		return "Review the provider update and mapped dependencies."
	}
	if incident.Status == "resolved" {
		return "Provider reports recovery. Keep internal incidents open until your services recover."
	}
	if depCount == 0 {
		return "No mapped internal services yet. Link or create an internal incident if you still need a response trail."
	}
	if incident.Relevance == relevanceConfirmedResourceImpact {
		return "Internal impact is confirmed. Use the response panel to coordinate with the owner and on-call."
	}
	return "Treat mapped services as potentially affected until internal monitoring confirms impact."
}

func listExternalStatusCandidateIncidents(projectID, limit int) []map[string]any {
	if DB == nil || limit <= 0 {
		return []map[string]any{}
	}
	query := `
		SELECT i.id, COALESCE(i.incident_number,''), COALESCE(i.summary,''), COALESCE(i.status,''),
		       COALESCE(i.service,''), COALESCE(i.environment,''), COALESCE(p.name,'')
		FROM request_incidents i
		LEFT JOIN projects p ON p.id = i.project_id
		WHERE COALESCE(i.status,'') NOT IN ('resolved','closed','cancelled')
	`
	args := []any{}
	if projectID > 0 {
		args = append(args, projectID)
		query += fmt.Sprintf(` AND i.project_id = $%d`, len(args))
	}
	query += ` ORDER BY i.updated_at DESC LIMIT ` + strconv.Itoa(limit)
	rows, err := DB.Query(query, args...)
	if err != nil {
		return []map[string]any{}
	}
	defer func() { _ = rows.Close() }()
	out := []map[string]any{}
	for rows.Next() {
		var id int
		var number, summary, status, service, environment, projectName string
		if err := rows.Scan(&id, &number, &summary, &status, &service, &environment, &projectName); err != nil {
			break
		}
		out = append(out, map[string]any{
			"id":              id,
			"incident_number": number,
			"summary":         summary,
			"status":          status,
			"service":         service,
			"environment":     environment,
			"project_name":    projectName,
		})
	}
	return out
}

func summarizeExternalStatus(relevant []externalStatusIncidentView, providers []externalStatusProvider) externalStatusSummary {
	summary := externalStatusSummary{}
	serviceSet := map[string]bool{}
	for _, item := range relevant {
		if item.Kind == "maintenance" && item.Status != "resolved" {
			summary.UpcomingMaintenance++
		}
		if item.Kind != "maintenance" && item.Status != "resolved" &&
			(item.Relevance == relevanceRelevantProviderOutage || item.Relevance == relevanceConfirmedResourceImpact) {
			summary.RelevantActive++
			if item.MappedServiceCount > 0 {
				serviceSet[fmt.Sprintf("%d", item.ID)] = true
				summary.MappedServices += item.MappedServiceCount
			}
		}
	}
	for _, provider := range providers {
		if provider.CollectionState == "failed" || provider.CollectionState == "stale" || provider.CollectionState == "not_connected" {
			summary.StaleSources++
			continue
		}
		if provider.LastSuccessAt == nil || time.Since(provider.LastSuccessAt.UTC()) > 15*time.Minute {
			if provider.CollectionState != "ok" || provider.LastSuccessAt == nil {
				summary.StaleSources++
			} else if time.Since(provider.LastSuccessAt.UTC()) > 15*time.Minute {
				summary.StaleSources++
			}
		}
	}
	return summary
}
