package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// adminWebhooksHandler and devopsOutboundWebhooksHandler serve the webhooks OpsTrellis sends to other tools:
// GET and POST on the list, PATCH and DELETE on /:id, and POST on /:id/test.
func adminWebhooksHandler(w http.ResponseWriter, r *http.Request) {
	serveOutboundWebhooks(w, r, "/api/admin/webhooks", requireAdmin)
}

func devopsOutboundWebhooksHandler(w http.ResponseWriter, r *http.Request) {
	serveOutboundWebhooks(w, r, "/api/devops/outbound-webhooks", requireDevopsManager)
}

func serveOutboundWebhooks(w http.ResponseWriter, r *http.Request, prefix string, allowed func(http.ResponseWriter, *http.Request) (int, bool)) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := allowed(w, r)
	if !ok {
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/")
	if path == "" {
		serveOutboundWebhookList(w, r, userID)
		return
	}
	idText, action, _ := strings.Cut(path, "/")
	id, err := strconv.Atoi(idText)
	if err != nil || id <= 0 || (action != "" && action != "test") {
		writeAPIError(w, r, http.StatusBadRequest, "invalid webhook id", nil)
		return
	}
	saved, err := findOutboundWebhook(id)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to read the webhook", err)
		return
	}
	if saved == nil {
		writeAPIError(w, r, http.StatusNotFound, "webhook not found", nil)
		return
	}
	if action == "test" {
		testOutboundWebhook(w, r, userID, id)
		return
	}
	switch r.Method {
	case http.MethodDelete:
		if err := DeleteOutboundWebhook(id); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to delete the webhook", err)
			return
		}
		AppendAuditLog(auditActor(userID), "outbound_webhook_delete", "outbound_webhook", strconv.Itoa(id), webhookHost(saved.URL))
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"message": "webhook deleted", "status": "ok"})
	case http.MethodPatch, http.MethodPut:
		updateOutboundWebhookFrom(w, r, userID, saved)
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveOutboundWebhookList(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		list, err := GetOutboundWebhooks()
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to list webhooks", err)
			return
		}
		if list == nil {
			list = []OutboundWebhook{}
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"webhooks": list, "events": outboundWebhookEvents, "status": "ok"})
	case http.MethodPost:
		var body struct {
			URL    string `json:"url"`
			Secret string `json:"secret"`
			Events string `json:"events"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return
		}
		if strings.TrimSpace(body.Events) == "" {
			body.Events = "approved,pr_created,rejected,assigned"
		}
		events, err := checkWebhookEvents(body.Events)
		if err == nil {
			err = checkWebhookAddress(body.URL)
		}
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
			return
		}
		webhook, err := CreateOutboundWebhook(body.URL, body.Secret, events)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to save the webhook", err)
			return
		}
		AppendAuditLog(auditActor(userID), "outbound_webhook_create", "outbound_webhook", strconv.Itoa(webhook.ID), webhookHost(webhook.URL)+" "+events)
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"webhook": webhook, "status": "ok"})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func updateOutboundWebhookFrom(w http.ResponseWriter, r *http.Request, userID int, saved *OutboundWebhook) {
	var body struct {
		URL     string `json:"url"`
		Secret  string `json:"secret"`
		Events  string `json:"events"`
		Enabled *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	address, events, enabled := saved.URL, saved.Events, saved.Enabled
	var err error
	if text := strings.TrimSpace(body.URL); text != "" && text != saved.URL {
		address, err = text, checkWebhookAddress(text)
	}
	if err == nil && strings.TrimSpace(body.Events) != "" {
		events, err = checkWebhookEvents(body.Events)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	if err := UpdateOutboundWebhook(saved.ID, address, strings.TrimSpace(body.Secret), events, enabled); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to save the webhook", err)
		return
	}
	AppendAuditLog(auditActor(userID), "outbound_webhook_update", "outbound_webhook", strconv.Itoa(saved.ID), fmt.Sprintf("%s %s enabled=%t", webhookHost(address), events, enabled))
	updated, err := findOutboundWebhook(saved.ID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to read the webhook", err)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"webhook": updated, "status": "ok"})
}

// testOutboundWebhook sends one made-up event now and says what the other side answered.
func testOutboundWebhook(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	webhook, err := getOutboundWebhook(id)
	if err != nil || webhook == nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The webhook could not be read. Save its secret again.", err)
		return
	}
	err = postWebhook(WebhookJob{URL: webhook.URL, Event: webhookTestEvent, Secret: webhook.Secret, Payload: map[string]any{
		"event": webhookTestEvent, "message": "This is a test from OpsTrellis. Nothing happened.", "sent_at": time.Now().UTC().Format(time.RFC3339)}})
	AppendAuditLog(auditActor(userID), "outbound_webhook_test", "outbound_webhook", strconv.Itoa(id), fmt.Sprintf("%s delivered=%t", webhookHost(webhook.URL), err == nil))
	if err != nil {
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"delivered": false, "message": webhookProblem(err), "status": "ok"})
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"delivered": true, "message": "The test was delivered.", "status": "ok"})
}

// webhookProblem says in plain words why a call failed. It leaves the address out, because it can hold a key.
func webhookProblem(err error) string {
	text := err.Error()
	switch {
	case strings.Contains(text, errWebhookAddress.Error()):
		return errWebhookAddress.Error()
	case strings.HasPrefix(text, "status "):
		return "The other side answered with " + text + "."
	case strings.Contains(text, "Timeout") || strings.Contains(text, "deadline"):
		return "The other side did not answer in time."
	}
	return "The other side could not be reached. Check the address."
}

func webhookHost(address string) string {
	if parsed, err := url.Parse(address); err == nil {
		return parsed.Hostname()
	}
	return ""
}
