package main

import (
	"encoding/json"
	"io"
	"net"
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

func TestCopilotModelRequestUsesInstructionsAndHidesPeople(t *testing.T) {
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sent = string(raw)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": `{"statements":[{"text":"{person1} owns it.","refs":["E1"]}]}`}}}})
	}))
	defer server.Close()
	t.Setenv("COPILOT_API_URL", server.URL)
	t.Setenv("COPILOT_API_KEY", "test-key")
	evidence := &assistantEvidence{}
	evidence.add(groundedCitation{Kind: "incident", ID: 1, Number: "INC0000001"}, "owner", "Owner: "+evidence.person("pat.smith@example.com")+". "+assistantText("password=hunter2 noted by sam@example.com"))
	answer := answerAssistant(assistantQuestion{Question: "who is pat@example.com?"}, evidence, callCopilotModel, "", 30)
	if answer.Mode != assistantModeAnswer || len(answer.Statements) != 1 || answer.Statements[0].Text != "pat.smith owns it." {
		t.Fatalf("answer = %+v", answer)
	}
	for _, private := range []string{"pat.smith", "example.com", "hunter2"} {
		if strings.Contains(sent, private) {
			t.Errorf("the request holds %q: %s", private, sent)
		}
	}
	if !strings.Contains(sent, "operations assistant") {
		t.Errorf("the instructions are missing: %s", sent)
	}
}

func TestCopilotModelFailuresAreNamed(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("COPILOT_API_KEY", "")
	if _, outcome := callCopilotModel("", ""); outcome != assistantOutcomeNoKey {
		t.Fatalf("without a key: %s", outcome)
	}
	replies := map[string]string{`{"choices":[]}`: assistantOutcomeUnreadable, `not json`: assistantOutcomeFailed}
	body, status := "", http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	t.Setenv("COPILOT_API_URL", server.URL)
	t.Setenv("COPILOT_API_KEY", "test-key")
	for reply, want := range replies {
		body = reply
		if _, outcome := callCopilotModel("", ""); outcome != want {
			t.Errorf("%q: %s, want %s", reply, outcome, want)
		}
	}
	status = http.StatusTooManyRequests
	if _, outcome := callCopilotModel("", ""); outcome != assistantOutcomeFailed {
		t.Errorf("a refused call: %s", outcome)
	}
	if copilotFailure(&net.DNSError{IsTimeout: true}) != assistantOutcomeTimeout {
		t.Error("a timeout must be named")
	}
}
