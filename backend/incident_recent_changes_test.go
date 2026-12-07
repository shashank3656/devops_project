package main

import (
	"testing"
	"time"
)

func TestFormatRelativeBefore(t *testing.T) {
	cases := []struct {
		minutes int
		want    string
	}{
		{0, "just before"},
		{1, "1 min before"},
		{42, "42 min before"},
		{60, "1 hr before"},
		{90, "1 hr 30 min before"},
		{150, "2 hr 30 min before"},
		{24 * 60, "1 day before"},
	}
	for _, tc := range cases {
		if got := formatRelativeBefore(tc.minutes); got != tc.want {
			t.Fatalf("formatRelativeBefore(%d)=%q want %q", tc.minutes, got, tc.want)
		}
	}
}

func TestBuildIncidentRecentChangesFlagsLikelyCause(t *testing.T) {
	start := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	incident := requestIncident{
		ID:          9,
		Service:     "checkout",
		Environment: "prod",
		CreatedAt:   start,
	}
	watchUntil := start.Add(30 * time.Minute)
	candidates := []changeRequestRecord{
		{
			ID:           1,
			ChangeNumber: "CHG0000001",
			Service:      "checkout",
			Environment:  "prod",
			Title:        "Old deploy",
			Status:       "resolved",
			Author:       "ada",
			CreatedAt:    start.Add(-5 * time.Hour),
		},
		{
			ID:           2,
			ChangeNumber: "CHG0000002",
			Service:      "checkout",
			Environment:  "prod",
			Title:        "Likely cause",
			Status:       "monitoring",
			Author:       "grace",
			CreatedAt:    start.Add(-20 * time.Minute),
			WatchMinutes: 120,
			WatchUntil:   &watchUntil,
			PreviousSHA:  "abc1234",
		},
		{
			ID:           3,
			ChangeNumber: "CHG0000003",
			Service:      "billing",
			Environment:  "prod",
			Title:        "Other service",
			Status:       "monitoring",
			CreatedAt:    start.Add(-10 * time.Minute),
			WatchUntil:   &watchUntil,
		},
	}

	out := buildIncidentRecentChanges(incident, candidates, start)
	if len(out) != 2 {
		t.Fatalf("expected 2 recent changes, got %d", len(out))
	}
	if out[0].ID != 2 || !out[0].LikelyCause {
		t.Fatalf("expected CHG 2 flagged as likely cause, got %#v", out[0])
	}
	if out[0].RelativeBefore != "20 min before" {
		t.Fatalf("relative = %q", out[0].RelativeBefore)
	}
	if out[1].LikelyCause {
		t.Fatalf("only one likely cause should be flagged")
	}
}
