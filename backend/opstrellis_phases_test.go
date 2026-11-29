package main

import (
	"testing"
	"time"
)

func TestEscalationLevelsDue(t *testing.T) {
	cases := []struct {
		age  time.Duration
		want int
	}{{0, 1}, {14 * time.Minute, 1}, {15 * time.Minute, 2}, {30 * time.Minute, 3}}
	for _, c := range cases {
		if got := escalationLevelsDue(c.age, 15); len(got) != c.want {
			t.Errorf("age %v: got %v want %d levels", c.age, got, c.want)
		}
	}
}

func TestChangeClashBlocks(t *testing.T) {
	if !changeClashBlocks("production", "normal") {
		t.Error("production should block")
	}
	if changeClashBlocks("dev", "normal") {
		t.Error("dev should only warn")
	}
	if changeClashBlocks("production", "emergency") {
		t.Error("emergency should only warn")
	}
}

func TestDecideAutoRollback(t *testing.T) {
	yes, nonprodOnly := true, true
	change := changeRequestRecord{Environment: "dev"}
	if got := decideAutoRollback(&serviceMapEntry{}, change); got.Action != "skipped" {
		t.Errorf("not opted in: %v", got)
	}
	if got := decideAutoRollback(&serviceMapEntry{AutoRollback: &yes, AutoRollbackNonprodOnly: &nonprodOnly}, changeRequestRecord{Environment: "production"}); got.Action != "skipped" {
		t.Errorf("prod with nonprod_only: %v", got)
	}
}

func TestNormalizeDependsOn(t *testing.T) {
	got := normalizeDependsOn([]string{" api ", "api", "", "db"})
	if len(got) != 2 {
		t.Errorf("got %v", got)
	}
}

func TestActualSpendVariance(t *testing.T) {
	check := requestCostCheck{EstimateLow: 100, EstimateHigh: 200}
	if actualSpendVariance(150, check) != "within" || actualSpendVariance(400, check) != "above" || actualSpendVariance(10, check) != "below" {
		t.Error("unexpected variance")
	}
	if actualSpendVariance(10, requestCostCheck{}) != "unknown" {
		t.Error("no estimate should be unknown")
	}
}

func TestPreviewTTLDefault(t *testing.T) {
	t.Setenv("PREVIEW_TTL_HOURS", "")
	if previewTTL() != 72*time.Hour {
		t.Error("default ttl")
	}
	t.Setenv("PREVIEW_TTL_HOURS", "24")
	if previewTTL() != 24*time.Hour {
		t.Error("env ttl")
	}
}
