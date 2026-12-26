package main

import (
	"errors"
	"net"
	"os"
	"strings"
	"time"
)

type copilotMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type copilotRequest struct {
	Query   string                 `json:"query"`
	Path    string                 `json:"path"`
	Title   string                 `json:"title"`
	Portal  string                 `json:"portal"`
	Context map[string]interface{} `json:"context"`
	Record  *assistantRef          `json:"record"`
	History []assistantTurn        `json:"history"`
}

func copilotAPIKey() string {
	return firstNonEmpty(strings.TrimSpace(os.Getenv("COPILOT_API_KEY")), strings.TrimSpace(os.Getenv("OPENAI_API_KEY")))
}

func copilotModelReady() bool { return copilotAPIKey() != "" }

// callCopilotModel sends one request without the settings of an area. Features use modelFor or askModelForm.
func callCopilotModel(systemPrompt, content string) (string, string) {
	answer, outcome, _ := sendToModel(systemPrompt, content, 12*time.Second)
	return answer, outcome
}

func copilotFailure(err error) string {
	var slow net.Error
	if errors.As(err, &slow) && slow.Timeout() {
		return assistantOutcomeTimeout
	}
	return assistantOutcomeFailed
}
