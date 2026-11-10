package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	relevanceRelevantProviderOutage  = "relevant_provider_outage"
	relevanceConfirmedResourceImpact = "confirmed_resource_impact"
	relevanceSuppressed              = "suppressed"
	relevanceScopeUnknown            = "scope_unknown"

	scopeConfidenceKnown     = "known"
	scopeConfidenceAmbiguous = "ambiguous"
	scopeConfidenceMissing   = "missing"
	scopeConfidenceGlobal    = "global"
)

type externalStatusScope struct {
	Regions             []string
	Components          []string
	AllServicesInRegion bool
	IncludeGlobal       bool
	AccountSpecific     bool
	ConfirmedResources  bool
}

type externalStatusEventScope struct {
	Regions    []string
	Components []string
	Confidence string
	IsGlobal   bool
	AccountRef string
}

type externalStatusMatchResult struct {
	Relevance string
	Reason    string
}

func normalizeExternalStatusToken(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func normalizeExternalStatusTokenList(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		token := normalizeExternalStatusToken(value)
		if token == "" || seen[token] {
			continue
		}
		seen[token] = true
		out = append(out, token)
	}
	return out
}

func impactSeverityRank(impact string) int {
	switch strings.ToLower(strings.TrimSpace(impact)) {
	case "critical":
		return 4
	case "major":
		return 3
	case "partial_outage", "partial", "degraded", "minor":
		return 2
	case "maintenance":
		return 1
	default:
		return 0
	}
}

// externalStatusShouldApplyLifecycle refuses out-of-order updates that would
// regress or reopen an incident incorrectly.
func externalStatusShouldApplyLifecycle(previousStatus string, previousUpdated *time.Time, nextStatus string, nextUpdated *time.Time) bool {
	prev := strings.ToLower(strings.TrimSpace(previousStatus))
	next := strings.ToLower(strings.TrimSpace(nextStatus))
	if previousUpdated != nil && nextUpdated != nil && nextUpdated.Before(*previousUpdated) {
		return false
	}
	if prev == "resolved" && next != "resolved" {
		if nextUpdated == nil {
			return false
		}
		if previousUpdated != nil && !nextUpdated.After(*previousUpdated) {
			return false
		}
	}
	return true
}

func tokenSetsIntersect(left, right []string) bool {
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	set := map[string]bool{}
	for _, item := range left {
		set[item] = true
	}
	for _, item := range right {
		if set[item] {
			return true
		}
	}
	return false
}

func matchExternalStatusEvent(sub externalStatusScope, event externalStatusEventScope) externalStatusMatchResult {
	subRegions := normalizeExternalStatusTokenList(sub.Regions)
	subComponents := normalizeExternalStatusTokenList(sub.Components)
	eventRegions := normalizeExternalStatusTokenList(event.Regions)
	eventComponents := normalizeExternalStatusTokenList(event.Components)

	confidence := normalizeExternalStatusToken(event.Confidence)
	if confidence == "" {
		if event.IsGlobal {
			confidence = scopeConfidenceGlobal
		} else if len(eventRegions) == 0 {
			confidence = scopeConfidenceMissing
		} else {
			confidence = scopeConfidenceKnown
		}
	}

	if event.AccountRef != "" && sub.AccountSpecific {
		// Caller must already have filtered to the authorised account.
	}

	if confidence == scopeConfidenceMissing || confidence == scopeConfidenceAmbiguous {
		return externalStatusMatchResult{
			Relevance: relevanceScopeUnknown,
			Reason:    "Region is missing or ambiguous. This is Scope unknown, not a regional match.",
		}
	}

	if event.IsGlobal || confidence == scopeConfidenceGlobal {
		if !sub.IncludeGlobal {
			return externalStatusMatchResult{Relevance: relevanceSuppressed, Reason: "Global event ignored because global-event monitoring is off."}
		}
		if len(subComponents) > 0 && !tokenSetsIntersect(subComponents, eventComponents) {
			return externalStatusMatchResult{Relevance: relevanceSuppressed, Reason: "Global event does not affect a selected component."}
		}
		relevance := relevanceRelevantProviderOutage
		if sub.ConfirmedResources {
			relevance = relevanceConfirmedResourceImpact
		}
		return externalStatusMatchResult{Relevance: relevance, Reason: "Global incident affecting a selected component."}
	}

	if len(subRegions) > 0 && !tokenSetsIntersect(subRegions, eventRegions) {
		return externalStatusMatchResult{Relevance: relevanceSuppressed, Reason: "Region does not match selected regions."}
	}

	if !sub.AllServicesInRegion && len(subComponents) > 0 && !tokenSetsIntersect(subComponents, eventComponents) {
		return externalStatusMatchResult{Relevance: relevanceSuppressed, Reason: "Service/component does not match the selected list."}
	}

	relevance := relevanceRelevantProviderOutage
	reason := "Matches selected region and service. Application impact is unconfirmed."
	if sub.ConfirmedResources {
		relevance = relevanceConfirmedResourceImpact
		reason = "Provider account/resource evidence identifies affected resources."
	}
	return externalStatusMatchResult{Relevance: relevance, Reason: reason}
}

func externalStatusImpactRank(impact string) int {
	switch normalizeExternalStatusToken(impact) {
	case "critical", "major":
		return 4
	case "partial_outage", "partial", "degraded":
		return 3
	case "minor":
		return 2
	case "maintenance":
		// Maintenance is gated by notify_maintenance, not severity threshold.
		return 1
	case "none", "operational", "resolved":
		return 0
	default:
		return 0
	}
}

func externalStatusMeetsThreshold(impact, threshold string) bool {
	want := normalizeExternalStatusToken(threshold)
	if want == "" || want == "maintenance" {
		want = "degraded"
	}
	return externalStatusImpactRank(impact) >= externalStatusImpactRank(want)
}

func containsStringFold(values []string, want string) bool {
	want = strings.ToLower(strings.TrimSpace(want))
	for _, value := range values {
		if strings.ToLower(strings.TrimSpace(value)) == want {
			return true
		}
	}
	return false
}

func validateExternalStatusSubscriptionInput(providerKind string, regions []string, includeGlobal, globalOnlyConfirmed, notifyEnabled bool, channels []string, recipientsText string, useInheritedEmail bool, slackDestination, teamsDestination, severityThreshold string) error {
	kind := strings.ToLower(strings.TrimSpace(providerKind))
	cleanRegions := normalizeExternalStatusTokenList(regions)
	if (kind == "aws" || kind == "azure") && len(cleanRegions) == 0 {
		if !includeGlobal || !globalOnlyConfirmed {
			return fmt.Errorf("Select at least one region, or enable global events and confirm global-only monitoring.")
		}
	}
	threshold := normalizeExternalStatusToken(severityThreshold)
	if threshold == "maintenance" {
		threshold = "degraded"
	}
	if threshold != "" && threshold != "major" && threshold != "degraded" && threshold != "minor" {
		return fmt.Errorf("Severity threshold must be major, degraded, or minor. Maintenance is configured separately.")
	}
	if !notifyEnabled {
		return nil
	}
	if len(channels) == 0 {
		return fmt.Errorf("Choose at least one notification channel, or turn notifications off.")
	}
	settings, _ := loadOpsNotificationSettings()
	for _, channel := range channels {
		switch strings.ToLower(strings.TrimSpace(channel)) {
		case "email":
			emails := parseExternalStatusRecipientEmails(recipientsText)
			if len(emails) == 0 && !useInheritedEmail {
				return fmt.Errorf("Add email recipients, or choose the inherited project notification destination.")
			}
			if useInheritedEmail && !settings.EmailEnabled {
				return fmt.Errorf("Inherited email delivery is unavailable until email is enabled in notification settings.")
			}
			for _, email := range emails {
				if !strings.Contains(email, "@") || strings.Contains(email, " ") {
					return fmt.Errorf("Enter valid email addresses, separated by commas.")
				}
			}
		case "slack", "chat":
			if strings.TrimSpace(slackDestination) != "ops_slack" || !settings.SlackEnabled || settings.effectiveSlackWebhookURL() == "" {
				return fmt.Errorf("Choose a connected Slack destination in Notification settings.")
			}
		case "teams":
			if strings.TrimSpace(teamsDestination) != "ops_teams" || !settings.TeamsEnabled || settings.effectiveTeamsWebhookURL() == "" {
				return fmt.Errorf("Choose a connected Teams destination in Notification settings.")
			}
		}
	}
	return nil
}
