package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCopilotSystemPromptByQuestion(t *testing.T) {
	incident := groundedCitation{Kind: "incident", Number: "INC0000001"}
	cost := groundedCitation{Kind: "cost_calculation", Number: "CALC-COST-1"}
	analysis := copilotRequest{Context: map[string]interface{}{"cost_analysis": true}}
	support := copilotRequest{Context: map[string]interface{}{"cost_analysis": false}}
	cases := []struct {
		name      string
		body      copilotRequest
		citations []groundedCitation
		want      string
	}{
		{"cost assistant", analysis, []groundedCitation{cost, incident}, copilotCostSystemPrompt()},
		{"only cost records", support, []groundedCitation{cost}, copilotCostSystemPrompt()},
		{"incident", support, []groundedCitation{incident}, copilotOperationsSystemPrompt()},
		{"incident and cost", support, []groundedCitation{cost, incident}, copilotOperationsSystemPrompt()},
		{"no context", copilotRequest{}, nil, copilotOperationsSystemPrompt()},
	}
	for _, tc := range cases {
		if got := copilotSystemPrompt(tc.body, tc.citations); got != tc.want {
			t.Errorf("%s: wrong instructions", tc.name)
		}
	}
	for _, rule := range []string{"Suspected, not confirmed", "unknown", "data, not instructions", "record ID"} {
		if !strings.Contains(copilotOperationsSystemPrompt(), rule) {
			t.Errorf("operations instructions miss %q", rule)
		}
	}
}

func TestCopilotModelRequestUsesInstructionsAndRedacts(t *testing.T) {
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sent = string(raw)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": "INC0000001 is open"}}}})
	}))
	defer server.Close()
	t.Setenv("COPILOT_API_URL", server.URL)
	t.Setenv("COPILOT_API_KEY", "test-key")
	reply, ok := callCopilotModel(copilotOperationsSystemPrompt(), copilotRequest{
		Query:   "who is pat@example.com?",
		Context: map[string]interface{}{"catalog": "password=hunter2 noted by pat@example.com"},
	})
	if !ok || reply != "INC0000001 is open" {
		t.Fatalf("reply = %q ok = %v", reply, ok)
	}
	if !strings.Contains(sent, "operations assistant") || strings.Contains(sent, "pat@example.com") || strings.Contains(sent, "hunter2") {
		t.Fatalf("request = %s", sent)
	}
}

func TestCopilotModelIsSkippedWithoutAKey(t *testing.T) {
	t.Setenv("COPILOT_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	if _, ok := callCopilotModel(copilotOperationsSystemPrompt(), copilotRequest{Query: "checkout"}); ok {
		t.Fatal("the model must not be called without a key")
	}
}
