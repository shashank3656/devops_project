package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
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

// callCopilotModel sends one request to the configured model and says how it went.
func callCopilotModel(systemPrompt, content string) (string, string) {
	apiKey := copilotAPIKey()
	if apiKey == "" {
		return "", assistantOutcomeNoKey
	}
	endpoint := firstNonEmpty(strings.TrimSpace(os.Getenv("COPILOT_API_URL")), "https://api.openai.com/v1/chat/completions")
	raw, _ := json.Marshal(map[string]interface{}{
		"model":       firstNonEmpty(strings.TrimSpace(os.Getenv("COPILOT_MODEL")), "gpt-4o-mini"),
		"messages":    []copilotMessage{{Role: "system", Content: systemPrompt}, {Role: "user", Content: content}},
		"temperature": 0.2,
	})
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", assistantOutcomeFailed
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", copilotFailure(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return "", assistantOutcomeFailed
	}
	var parsed struct {
		Choices []struct {
			Message copilotMessage `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&parsed); err != nil {
		return "", copilotFailure(err)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", assistantOutcomeUnreadable
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), assistantOutcomeAnswered
}

func copilotFailure(err error) string {
	var slow net.Error
	if errors.As(err, &slow) && slow.Timeout() {
		return assistantOutcomeTimeout
	}
	return assistantOutcomeFailed
}
