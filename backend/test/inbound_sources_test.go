package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCreateInboundSourceRequiresSecret(t *testing.T) {
	_, err := createInboundWebhookSource("change", "checkout-ci", "  ", nil)
	if err == nil || !strings.Contains(err.Error(), "X-CI-Secret") {
		t.Fatalf("empty secret error = %v", err)
	}
}

func TestInboundSourceJSONOmitsSecret(t *testing.T) {
	raw, err := json.Marshal(inboundWebhookSource{ID: 1, Kind: "change", Name: "checkout-ci", HasSecret: true, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"secret"`) {
		t.Fatalf("secret leaked in json: %s", raw)
	}
}

func TestGenerateInboundWebhookSecret(t *testing.T) {
	first, err := generateInboundWebhookSecret()
	if err != nil {
		t.Fatal(err)
	}
	second, err := generateInboundWebhookSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 || len(second) != 64 {
		t.Fatalf("secret length first=%d second=%d", len(first), len(second))
	}
	if first == second {
		t.Fatal("generated secrets were identical")
	}
}

func TestInboundSourceKeepsSeveralUses(t *testing.T) {
	for raw, want := range map[string]string{
		"change":                  "change",
		"change, Grafana,grafana": "change,grafana",
		"change,nonsense":         "",
		"change,":                 "",
		"":                        "",
	} {
		if got := normalizeInboundSourceKinds(raw); got != want {
			t.Errorf("uses %q = %q, want %q", raw, got, want)
		}
	}
	every := normalizeInboundSourceKinds("change," + inboundAlertKinds)
	if every == "" || len(every) > 160 {
		t.Fatalf("every use together = %q, which must fit the column", every)
	}
}

func TestAlertSecretCannotSignAChange(t *testing.T) {
	if got := inboundKindsAccepted("change"); got != "change" {
		t.Fatalf("a change accepts %q", got)
	}
	if got := inboundKindsAccepted("grafana"); got != inboundAlertKinds || strings.Contains(got, "change") {
		t.Fatalf("a Grafana alert accepts %q", got)
	}
	if got := inboundKindsAccepted("nonsense"); got != "" {
		t.Fatalf("an unknown kind accepts %q", got)
	}
}
