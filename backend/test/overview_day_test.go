package main

import (
	"testing"
	"time"
)

func TestOverviewDayKeepsToWhatTheViewerMayRead(t *testing.T) {
	mine, other := 10, 11
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	end := now.Add(-time.Hour)
	incidents := []requestIncident{
		{ID: 1, ProjectID: &mine, Environment: "dev", Status: "open", Severity: "high", Summary: "Checkout is slow", CreatedAt: now.Add(-2 * time.Hour)},
		{ID: 2, ProjectID: &mine, Environment: "dev", Status: "resolved", CreatedAt: now.Add(-3 * time.Hour)},
		{ID: 3, ProjectID: &mine, Environment: "dev", Status: "closed", CreatedAt: now.Add(-3 * time.Hour)},
		{ID: 4, ProjectID: &other, Environment: "dev", Status: "open", CreatedAt: now},
		{ID: 5, ProjectID: &mine, Environment: "prod", Status: "open", CreatedAt: now},
	}
	started := now.Add(-150 * time.Minute)
	changes := []changeRequestRecord{
		{ID: 7, ProjectID: &mine, Environment: "dev", Service: " orders ", CreatedAt: now.Add(-90 * time.Hour), WatchStartedAt: &started},
		{ID: 8, ProjectID: &other, Environment: "dev", CreatedAt: now},
	}
	bars, lines := dayRecords(incidents, map[int]*time.Time{1: &end, 2: &end}, changes, workspaceActor("viewer", 10, []string{"dev"}))
	if len(bars) != 3 || bars[0].ID != 1 || bars[1].ID != 2 || bars[2].ID != 3 {
		t.Fatalf("wrong incidents: %+v", bars)
	}
	if !bars[0].Open || bars[0].EndedAt != nil {
		t.Fatalf("an open incident has no end: %+v", bars[0])
	}
	if bars[1].Open || bars[1].EndedAt == nil || bars[2].EndedAt != nil {
		t.Fatalf("an end that was not recorded stays unknown: %+v", bars)
	}
	if len(lines) != 1 || lines[0].Service != "orders" || !lines[0].At.Equal(started) {
		t.Fatalf("a release is placed when it went out, not when it was written: %+v", lines)
	}
}
