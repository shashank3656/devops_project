package main

import (
	"fmt"
	"strings"
)

// Longer tokens first so "production" wins over "prod" and "development" over "dev".
var knownEnvironmentTokens = []string{
	"development",
	"production",
	"nonprod",
	"staging",
	"stage",
	"prod",
	"uat",
	"dev",
	"qa",
	"test",
}

// splitGluedEnvironmentName detects values like "devprod" / "devuat" that were
// accidentally formed by concatenating two known environment names without a separator.
// A single known token (including "test") is left alone.
func splitGluedEnvironmentName(value string) []string {
	raw := strings.ToLower(strings.TrimSpace(value))
	if raw == "" {
		return nil
	}
	for _, token := range knownEnvironmentTokens {
		if raw == token {
			return []string{canonicalEnvironmentKey(token)}
		}
	}
	parts := make([]string, 0, 3)
	rest := raw
	for rest != "" {
		matched := ""
		for _, token := range knownEnvironmentTokens {
			if strings.HasPrefix(rest, token) {
				matched = token
				break
			}
		}
		if matched == "" {
			return nil
		}
		parts = append(parts, canonicalEnvironmentKey(matched))
		rest = rest[len(matched):]
	}
	if len(parts) < 2 {
		return nil
	}
	return parts
}

// expandProjectEnvironments splits glued multi-env blobs into distinct catalog entries.
func expandProjectEnvironments(items []string) []string {
	expanded := make([]string, 0, len(items)+2)
	for _, item := range items {
		trimmed := strings.TrimSpace(strings.ToLower(item))
		if trimmed == "" {
			continue
		}
		if parts := splitGluedEnvironmentName(trimmed); len(parts) > 1 {
			expanded = append(expanded, parts...)
			continue
		}
		expanded = append(expanded, trimmed)
	}
	return uniqueSortedStrings(expanded)
}

// validateSingleEnvironment rejects glued multi-env values for request/change fields
// that must record exactly one environment.
func validateSingleEnvironment(value string) (string, error) {
	trimmed := strings.TrimSpace(strings.ToLower(value))
	if trimmed == "" {
		return "", fmt.Errorf("environment is required")
	}
	if parts := splitGluedEnvironmentName(trimmed); len(parts) > 1 {
		return "", fmt.Errorf("environment %q looks like multiple environments joined together (%s). Choose one of: %s", value, strings.Join(parts, ", "), strings.Join(parts, ", "))
	}
	return trimmed, nil
}
