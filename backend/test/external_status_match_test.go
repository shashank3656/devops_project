package main

import (
	"testing"
	"time"
)

func TestMatchExternalStatusSelectedRegionAndService(t *testing.T) {
	result := matchExternalStatusEvent(externalStatusScope{
		Regions:    []string{"ap-south-1", "ap-south-2"},
		Components: []string{"rds", "ec2"},
	}, externalStatusEventScope{
		Regions:    []string{"ap-south-1"},
		Components: []string{"rds"},
		Confidence: scopeConfidenceKnown,
	})
	if result.Relevance != relevanceRelevantProviderOutage {
		t.Fatalf("relevance = %s", result.Relevance)
	}
}

func TestMatchExternalStatusUnselectedRegionSuppressed(t *testing.T) {
	result := matchExternalStatusEvent(externalStatusScope{
		Regions:    []string{"ap-south-1"},
		Components: []string{"rds"},
	}, externalStatusEventScope{
		Regions:    []string{"us-east-1"},
		Components: []string{"rds"},
		Confidence: scopeConfidenceKnown,
	})
	if result.Relevance != relevanceSuppressed {
		t.Fatalf("relevance = %s", result.Relevance)
	}
}

func TestMatchExternalStatusRegionMatchServiceMismatchSuppressed(t *testing.T) {
	result := matchExternalStatusEvent(externalStatusScope{
		Regions:             []string{"ap-south-1"},
		Components:          []string{"rds"},
		AllServicesInRegion: false,
	}, externalStatusEventScope{
		Regions:    []string{"ap-south-1"},
		Components: []string{"s3"},
		Confidence: scopeConfidenceKnown,
	})
	if result.Relevance != relevanceSuppressed {
		t.Fatalf("relevance = %s", result.Relevance)
	}
}

func TestMatchExternalStatusGlobalRespectsPolicy(t *testing.T) {
	off := matchExternalStatusEvent(externalStatusScope{
		Components:    []string{"Actions"},
		IncludeGlobal: false,
	}, externalStatusEventScope{
		Components: []string{"Actions"},
		IsGlobal:   true,
		Confidence: scopeConfidenceGlobal,
	})
	if off.Relevance != relevanceSuppressed {
		t.Fatalf("global off relevance = %s", off.Relevance)
	}
	on := matchExternalStatusEvent(externalStatusScope{
		Components:    []string{"Actions"},
		IncludeGlobal: true,
	}, externalStatusEventScope{
		Components: []string{"Actions"},
		IsGlobal:   true,
		Confidence: scopeConfidenceGlobal,
	})
	if on.Relevance != relevanceRelevantProviderOutage {
		t.Fatalf("global on relevance = %s", on.Relevance)
	}
}

func TestMatchExternalStatusMissingRegionIsScopeUnknown(t *testing.T) {
	result := matchExternalStatusEvent(externalStatusScope{
		Regions:    []string{"ap-south-1"},
		Components: []string{"rds"},
	}, externalStatusEventScope{
		Components: []string{"rds"},
		Confidence: scopeConfidenceMissing,
	})
	if result.Relevance != relevanceScopeUnknown {
		t.Fatalf("relevance = %s", result.Relevance)
	}
}

func TestMatchExternalStatusConfirmedResourceImpact(t *testing.T) {
	result := matchExternalStatusEvent(externalStatusScope{
		Regions:            []string{"ap-south-1"},
		Components:         []string{"rds"},
		ConfirmedResources: true,
	}, externalStatusEventScope{
		Regions:    []string{"ap-south-1"},
		Components: []string{"rds"},
		Confidence: scopeConfidenceKnown,
	})
	if result.Relevance != relevanceConfirmedResourceImpact {
		t.Fatalf("relevance = %s", result.Relevance)
	}
}

func TestExtractAWSRegionCodesUsesStructuredIdentifiers(t *testing.T) {
	got := extractAWSRegionCodes("Amazon RDS (ap-south-1) Informational message")
	if len(got) != 1 || got[0] != "ap-south-1" {
		t.Fatalf("regions = %#v", got)
	}
}

func TestExternalStatusURLRejectsPrivateHosts(t *testing.T) {
	denied := []string{
		"http://example.com/status",
		"https://127.0.0.1/status",
		"https://localhost/status",
		"https://169.254.169.254/latest/meta-data",
	}
	for _, raw := range denied {
		if err := externalStatusURLAllowed(raw); err == nil {
			t.Fatalf("expected deny for %s", raw)
		}
	}
}

func TestSanitizeExternalStatusTextOmitsSecrets(t *testing.T) {
	out := sanitizeExternalStatusText("reset token abc")
	if out == "reset token abc" {
		t.Fatal("secret wording must be omitted")
	}
}

func TestExternalStatusShouldApplyLifecycleRejectsOutOfOrderReopen(t *testing.T) {
	newer := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	older := newer.Add(-10 * time.Minute)
	if externalStatusShouldApplyLifecycle("resolved", &newer, "investigating", &older) {
		t.Fatal("older investigating must not reopen resolved")
	}
	if !externalStatusShouldApplyLifecycle("investigating", &older, "resolved", &newer) {
		t.Fatal("newer resolved must apply")
	}
	if externalStatusShouldApplyLifecycle("resolved", &newer, "investigating", nil) {
		t.Fatal("missing timestamp must not reopen resolved")
	}
}

func TestMatchExternalStatusMultiRegionIntersection(t *testing.T) {
	result := matchExternalStatusEvent(externalStatusScope{
		Regions:    []string{"ap-south-1"},
		Components: []string{"rds"},
	}, externalStatusEventScope{
		Regions:    []string{"us-east-1", "ap-south-1"},
		Components: []string{"rds"},
		Confidence: scopeConfidenceKnown,
	})
	if result.Relevance != relevanceRelevantProviderOutage {
		t.Fatalf("relevance = %s", result.Relevance)
	}
}

func TestParseGenericIncidentJSON(t *testing.T) {
	raw := []byte(`{"incidents":[{"id":"1","title":"API latency","status":"investigating","impact":"minor","regions":["ap-south-1"],"components":["api"]}]}`)
	events, err := parseGenericIncidentJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Title != "API latency" {
		t.Fatalf("events = %#v", events)
	}
	if len(events[0].Regions) != 1 || events[0].Regions[0] != "ap-south-1" {
		t.Fatalf("regions = %#v", events[0].Regions)
	}
}

func TestLooksLikeGenericIncidentJSON(t *testing.T) {
	if !looksLikeGenericIncidentJSON([]byte(`{"events":[]}`)) {
		t.Fatal("expected events key to qualify")
	}
	if looksLikeGenericIncidentJSON([]byte(`{"hello":true}`)) {
		t.Fatal("unrelated json must not qualify")
	}
}
