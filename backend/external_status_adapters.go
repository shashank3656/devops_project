package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type externalStatusCollectedEvent struct {
	ExternalID string
	Title      string
	Status     string
	Impact     string
	Kind       string
	SourceURL  string
	Regions    []string
	Components []string
	Confidence string
	IsGlobal   bool
	StartedAt  *time.Time
	UpdatedAt  *time.Time
	ResolvedAt *time.Time
	Updates    []externalStatusCollectedUpdate
}

type externalStatusCollectedUpdate struct {
	ExternalID string
	Status     string
	Body       string
	ObservedAt time.Time
}

type externalStatusCollectResult struct {
	Events       []externalStatusCollectedEvent
	CoverageNote string
}

var awsRegionCodePattern = regexp.MustCompile(`(?i)\b([a-z]{2}(?:-[a-z]+)+-\d)\b`)

func defaultExternalStatusURL(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "github":
		return "https://www.githubstatus.com/api/v2/summary.json"
	case "cloudflare":
		return "https://www.cloudflarestatus.com/api/v2/summary.json"
	case "aws":
		return "https://status.aws.amazon.com/rss/all.rss"
	case "azure":
		return ""
	default:
		return ""
	}
}

func normalizeExternalStatusURL(kind, statusURL string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	url := strings.TrimSpace(statusURL)
	if url == "" {
		return defaultExternalStatusURL(kind)
	}
	lower := strings.ToLower(strings.TrimRight(url, "/"))
	switch {
	case kind == "cloudflare" && (lower == "https://www.cloudflarestatus.com/api" || lower == "https://cloudflarestatus.com/api"):
		return "https://www.cloudflarestatus.com/api/v2/summary.json"
	case kind == "cloudflare" && strings.HasSuffix(lower, "/api/v2"):
		return "https://www.cloudflarestatus.com/api/v2/summary.json"
	case kind == "cloudflare" && strings.HasSuffix(lower, "/api/v2/components.json"):
		return "https://www.cloudflarestatus.com/api/v2/summary.json"
	case kind == "github" && (lower == "https://www.githubstatus.com/api" || lower == "https://githubstatus.com/api"):
		return "https://www.githubstatus.com/api/v2/summary.json"
	default:
		return url
	}
}

func coverageNoteForProvider(kind, integrationType string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	integrationType = strings.ToLower(strings.TrimSpace(integrationType))
	switch kind {
	case "github":
		return "GitHub Status API exposes incidents, components, and maintenance. Filter by component identifiers. This does not confirm impact on your repositories."
	case "cloudflare":
		return "Cloudflare Status API (Statuspage) exposes product components, PoP regions, incidents, and maintenance. Filter by component or region group. This does not confirm impact on your zones."
	case "aws":
		if integrationType == "eventbridge" || integrationType == "account_health" {
			return "AWS Health account events provide targeted region and service context. Global events are matched by affected scope, not the delivery region."
		}
		return "AWS public status feeds describe regional service issues only. They are broader than account-specific Health events and never mark your internal service as down by themselves."
	case "azure":
		if integrationType == "service_health_webhook" {
			return "Azure Service Health webhooks support subscription, region, and service relevance."
		}
		return "Azure public status primarily covers broad incidents. It is not equivalent to personalised Service Health coverage."
	default:
		return "A website URL alone does not guarantee machine-readable incident or region data. Only supported API/feed formats are collected."
	}
}

func collectExternalStatusProvider(ctx context.Context, kind, integrationType, statusURL string) (externalStatusCollectResult, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	integrationType = strings.ToLower(strings.TrimSpace(integrationType))
	url := normalizeExternalStatusURL(kind, statusURL)
	note := coverageNoteForProvider(kind, integrationType)
	if url == "" {
		return externalStatusCollectResult{CoverageNote: note}, fmt.Errorf("no status URL configured")
	}
	body, contentType, err := fetchExternalStatusURL(ctx, url)
	if err != nil {
		return externalStatusCollectResult{CoverageNote: note}, err
	}
	switch {
	case kind == "github" || kind == "cloudflare" || (strings.Contains(contentType, "json") && looksLikeStatuspageSummary(body)):
		events, parseErr := parseStatuspageSummary(body)
		return externalStatusCollectResult{Events: events, CoverageNote: note}, parseErr
	case kind == "aws" || strings.Contains(contentType, "xml") || strings.Contains(contentType, "rss") || strings.Contains(contentType, "atom"):
		events, parseErr := parseAWSPublicRSS(body)
		return externalStatusCollectResult{Events: events, CoverageNote: note}, parseErr
	case kind == "azure":
		events, parseErr := parseAzurePublicFallback(body)
		return externalStatusCollectResult{Events: events, CoverageNote: note}, parseErr
	default:
		if looksLikeStatuspageSummary(body) {
			events, parseErr := parseStatuspageSummary(body)
			return externalStatusCollectResult{Events: events, CoverageNote: note}, parseErr
		}
		if looksLikeRSSOrAtom(body) || strings.Contains(contentType, "xml") {
			events, parseErr := parseGenericRSSAtom(body)
			return externalStatusCollectResult{Events: events, CoverageNote: note}, parseErr
		}
		if looksLikeGenericIncidentJSON(body) {
			events, parseErr := parseGenericIncidentJSON(body)
			return externalStatusCollectResult{Events: events, CoverageNote: note}, parseErr
		}
		return externalStatusCollectResult{CoverageNote: note}, fmt.Errorf("this status page needs an adapter")
	}
}

func looksLikeStatuspageSummary(body []byte) bool {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	_, hasPage := probe["page"]
	_, hasStatus := probe["status"]
	_, hasIncidents := probe["incidents"]
	_, hasComponents := probe["components"]
	_, hasMaintenance := probe["scheduled_maintenances"]
	// Require Statuspage-shaped envelope, not any JSON array named incidents.
	return (hasPage || hasStatus || hasMaintenance) && (hasIncidents || hasComponents)
}

func parseStatuspageSummary(body []byte) ([]externalStatusCollectedEvent, error) {
	var payload struct {
		Incidents []struct {
			ID              string `json:"id"`
			Name            string `json:"name"`
			Status          string `json:"status"`
			Impact          string `json:"impact"`
			Shortlink       string `json:"shortlink"`
			CreatedAt       string `json:"created_at"`
			UpdatedAt       string `json:"updated_at"`
			ResolvedAt      string `json:"resolved_at"`
			IncidentUpdates []struct {
				ID        string `json:"id"`
				Status    string `json:"status"`
				Body      string `json:"body"`
				CreatedAt string `json:"created_at"`
				UpdatedAt string `json:"updated_at"`
			} `json:"incident_updates"`
			Components []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"components"`
		} `json:"incidents"`
		ScheduledMaintenances []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Status     string `json:"status"`
			Impact     string `json:"impact"`
			Shortlink  string `json:"shortlink"`
			CreatedAt  string `json:"created_at"`
			UpdatedAt  string `json:"updated_at"`
			Components []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"components"`
		} `json:"scheduled_maintenances"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	out := []externalStatusCollectedEvent{}
	for _, item := range payload.Incidents {
		components := make([]string, 0, len(item.Components))
		for _, component := range item.Components {
			if name := strings.TrimSpace(component.Name); name != "" {
				components = append(components, name)
			}
			if id := strings.TrimSpace(component.ID); id != "" {
				components = append(components, id)
			}
		}
		event := externalStatusCollectedEvent{
			ExternalID: firstNonEmpty(item.ID, item.Name),
			Title:      sanitizeExternalStatusText(item.Name),
			Status:     normalizeExternalIncidentStatus(item.Status),
			Impact:     normalizeExternalImpact(item.Impact),
			Kind:       "incident",
			SourceURL:  strings.TrimSpace(item.Shortlink),
			Components: components,
			Confidence: scopeConfidenceGlobal,
			IsGlobal:   true,
			StartedAt:  parseExternalStatusTime(item.CreatedAt),
			UpdatedAt:  parseExternalStatusTime(item.UpdatedAt),
			ResolvedAt: parseExternalStatusTime(item.ResolvedAt),
		}
		for _, update := range item.IncidentUpdates {
			event.Updates = append(event.Updates, externalStatusCollectedUpdate{
				ExternalID: firstNonEmpty(update.ID, update.CreatedAt),
				Status:     normalizeExternalIncidentStatus(update.Status),
				Body:       sanitizeExternalStatusText(update.Body),
				ObservedAt: valueOrNow(parseExternalStatusTime(firstNonEmpty(update.UpdatedAt, update.CreatedAt))),
			})
		}
		out = append(out, event)
	}
	for _, item := range payload.ScheduledMaintenances {
		components := make([]string, 0, len(item.Components))
		for _, component := range item.Components {
			if name := strings.TrimSpace(component.Name); name != "" {
				components = append(components, name)
			}
		}
		out = append(out, externalStatusCollectedEvent{
			ExternalID: firstNonEmpty(item.ID, item.Name),
			Title:      sanitizeExternalStatusText(item.Name),
			Status:     normalizeExternalIncidentStatus(item.Status),
			Impact:     "maintenance",
			Kind:       "maintenance",
			SourceURL:  strings.TrimSpace(item.Shortlink),
			Components: components,
			Confidence: scopeConfidenceGlobal,
			IsGlobal:   true,
			StartedAt:  parseExternalStatusTime(item.CreatedAt),
			UpdatedAt:  parseExternalStatusTime(item.UpdatedAt),
		})
	}
	return out, nil
}

type rssFeed struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	Entries []rssItem `xml:"entry"`
}

type rssItem struct {
	Title       string   `xml:"title"`
	Link        string   `xml:"link"`
	GUID        string   `xml:"guid"`
	Description string   `xml:"description"`
	PubDate     string   `xml:"pubDate"`
	Updated     string   `xml:"updated"`
	Category    []string `xml:"category"`
	ID          string   `xml:"id"`
}

func parseAWSPublicRSS(body []byte) ([]externalStatusCollectedEvent, error) {
	var feed rssFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}
	items := feed.Channel.Items
	if len(items) == 0 {
		items = feed.Entries
	}
	out := []externalStatusCollectedEvent{}
	for _, item := range items {
		title := sanitizeExternalStatusText(item.Title)
		text := title + " " + item.Description + " " + strings.Join(item.Category, " ")
		regions := extractAWSRegionCodes(text)
		components := extractAWSServiceHints(text)
		confidence := scopeConfidenceKnown
		isGlobal := false
		if len(regions) == 0 {
			if strings.Contains(strings.ToLower(text), "global") {
				isGlobal = true
				confidence = scopeConfidenceGlobal
			} else {
				confidence = scopeConfidenceMissing
			}
		}
		started := parseExternalStatusTime(firstNonEmpty(item.PubDate, item.Updated))
		out = append(out, externalStatusCollectedEvent{
			ExternalID: firstNonEmpty(item.GUID, item.ID, item.Link, title),
			Title:      title,
			Status:     inferExternalStatusFromText(text),
			Impact:     inferExternalImpactFromText(text),
			Kind:       "incident",
			SourceURL:  strings.TrimSpace(item.Link),
			Regions:    regions,
			Components: components,
			Confidence: confidence,
			IsGlobal:   isGlobal,
			StartedAt:  started,
			UpdatedAt:  started,
			Updates: []externalStatusCollectedUpdate{{
				ExternalID: "source",
				Status:     inferExternalStatusFromText(text),
				Body:       sanitizeExternalStatusText(item.Description),
				ObservedAt: valueOrNow(started),
			}},
		})
	}
	return out, nil
}

func extractAWSRegionCodes(text string) []string {
	matches := awsRegionCodePattern.FindAllString(text, -1)
	return normalizeExternalStatusTokenList(matches)
}

func extractAWSServiceHints(text string) []string {
	lower := strings.ToLower(text)
	candidates := []string{"ec2", "rds", "eks", "s3", "lambda", "elb", "vpc", "iam", "cloudwatch", "ecs", "dynamodb", "sqs", "sns"}
	out := []string{}
	for _, service := range candidates {
		if strings.Contains(lower, service) {
			out = append(out, service)
		}
	}
	return out
}

func parseAzurePublicFallback(body []byte) ([]externalStatusCollectedEvent, error) {
	// Public Azure status payloads vary; if JSON Statuspage-like, reuse that parser.
	if looksLikeStatuspageSummary(body) {
		return parseStatuspageSummary(body)
	}
	var probe map[string]any
	if err := json.Unmarshal(body, &probe); err != nil {
		return nil, fmt.Errorf("azure public status is not machine-readable for this URL; prefer Service Health webhook")
	}
	return []externalStatusCollectedEvent{}, nil
}

func normalizeExternalIncidentStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "investigating", "identified", "monitoring", "scheduled", "in_progress", "verifying":
		return strings.ToLower(strings.TrimSpace(value))
	case "resolved", "completed", "postmortem":
		return "resolved"
	default:
		if strings.TrimSpace(value) == "" {
			return "investigating"
		}
		return strings.ToLower(strings.TrimSpace(value))
	}
}

func normalizeExternalImpact(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "critical", "major", "minor", "none", "maintenance", "operational":
		return strings.ToLower(strings.TrimSpace(value))
	case "partial_outage", "partial":
		return "partial_outage"
	case "degraded_performance", "degraded":
		return "degraded"
	default:
		return "unknown"
	}
}

func inferExternalStatusFromText(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "resolved"):
		return "resolved"
	case strings.Contains(lower, "monitoring"):
		return "monitoring"
	case strings.Contains(lower, "identified"):
		return "identified"
	default:
		return "investigating"
	}
}

func inferExternalImpactFromText(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "service disruption"), strings.Contains(lower, "outage"):
		return "major"
	case strings.Contains(lower, "degradation"), strings.Contains(lower, "elevated"):
		return "degraded"
	case strings.Contains(lower, "maintenance"):
		return "maintenance"
	default:
		return "unknown"
	}
}

func parseExternalStatusTime(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	formats := []string{time.RFC3339, time.RFC3339Nano, time.RFC1123Z, time.RFC1123, "2006-01-02T15:04:05.000Z", "2006-01-02 15:04:05"}
	for _, format := range formats {
		if parsed, err := time.Parse(format, value); err == nil {
			utc := parsed.UTC()
			return &utc
		}
	}
	return nil
}

func valueOrNow(value *time.Time) time.Time {
	if value == nil {
		return time.Now().UTC()
	}
	return value.UTC()
}

func detectExternalStatusFormat(ctx context.Context, statusURL string) (map[string]any, error) {
	return detectExternalStatusFormatEnhanced(ctx, statusURL)
}
