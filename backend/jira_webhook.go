package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

func jiraWebhookHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid body", err)
		return
	}
	cloudID := strings.TrimSpace(r.Header.Get("X-Atlassian-Cloud-Id"))
	if cloudID == "" {
		var peek struct {
			CloudID string `json:"cloudId"`
		}
		_ = json.Unmarshal(body, &peek)
		cloudID = peek.CloudID
	}
	if cloudID == "" {
		writeAPIError(w, r, http.StatusBadRequest, "missing Jira site identifier", nil)
		return
	}
	conn, err := findJiraConnectionByCloud(cloudID)
	if err != nil || !conn.Enabled {
		writeAPIError(w, r, http.StatusUnauthorized, "unknown Jira connection", nil)
		return
	}
	if !jiraWebhookSignatureOK(r, body, conn.ID) {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid webhook signature", nil)
		return
	}
	var payload struct {
		WebhookEvent string `json:"webhookEvent"`
		Timestamp    int64  `json:"timestamp"`
		Issue        struct {
			ID  string `json:"id"`
			Key string `json:"key"`
		} `json:"issue"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Issue.ID == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid Jira webhook payload", err)
		return
	}
	eventID := strings.TrimSpace(r.Header.Get("X-Atlassian-Webhook-Identifier"))
	if eventID == "" {
		eventID = payload.WebhookEvent + ":" + cloudID + ":" + payload.Issue.ID + ":" + strings.TrimSpace(r.Header.Get("X-Atlassian-Webhook-Retry"))
	}
	if jiraEventAlreadyProcessed(eventID) {
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "duplicate": true})
		return
	}
	if !jiraIssueIsLinked(cloudID, payload.Issue.ID) {
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "ignored": true, "note": "Unlinked issues are not imported."})
		return
	}
	if jiraWebhookIsStale(payload.Timestamp, jiraIssueRemoteUpdated(cloudID, payload.Issue.ID)) {
		_ = markJiraEventProcessed(eventID)
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "ignored": true, "note": "Older Jira event was skipped."})
		return
	}
	if err := queueJiraEvent(conn.ID, cloudID, payload.Issue.ID); err != nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "the event was not saved. Send it again", err)
		return
	}
	// It is marked only after it was queued. If this fails, Jira sends it again and the queue keeps one refresh.
	if err := markJiraEventProcessed(eventID); err != nil {
		log.Printf("[Jira] event %s was queued but not marked: %v", eventID, err)
	}
	insertJiraAudit(conn.ID, 0, "webhook", "", 0, cloudID, payload.Issue.ID, "queued", payload.WebhookEvent)
	_ = writeJSONResponse(w, http.StatusAccepted, map[string]any{"status": "ok"})
}

var queueJiraEvent = func(connectionID int, cloudID, issueID string) error { // replaceable in tests
	_, err := enqueueJiraIssueRefresh(connectionID, 0, cloudID, issueID, "jira_webhook")
	return err
}

func jiraWebhookIsStale(eventUnixMilli int64, remoteUpdated time.Time) bool {
	if eventUnixMilli <= 0 || remoteUpdated.IsZero() {
		return false
	}
	return time.UnixMilli(eventUnixMilli).Before(remoteUpdated)
}

// jiraWebhookSignatureOK accepts the two ways Jira signs an event: a bearer token made with
// our OAuth client secret, or an HMAC made with a secret saved for the connection.
func jiraWebhookSignatureOK(r *http.Request, body []byte, connectionID int) bool {
	if jiraWebhookTokenOK(jiraOAuthClientSecret(), r.Header.Get("Authorization"), time.Now()) {
		return true
	}
	secretEnc := ""
	_ = DB.QueryRow(`SELECT webhook_secret_enc FROM jira_connection_secrets WHERE connection_id = $1`, connectionID).Scan(&secretEnc)
	secret, err := decryptJiraSecret(secretEnc)
	if err != nil {
		return false
	}
	return verifyInboundHMAC(secret, body, strings.ToLower(firstNonEmptyHeader(r.Header, "X-Hub-Signature", "X-Hub-Signature-256")))
}

// jiraWebhookTokenOK checks an HS256 token and its end time.
func jiraWebhookTokenOK(secret, header string, now time.Time) bool {
	token, found := strings.CutPrefix(strings.TrimSpace(header), "Bearer ")
	parts := strings.Split(strings.TrimSpace(token), ".")
	if strings.TrimSpace(secret) == "" || !found || len(parts) != 3 {
		return false
	}
	var head struct {
		Alg string `json:"alg"`
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	for i, target := range []any{&head, &claims} {
		raw, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil || json.Unmarshal(raw, target) != nil {
			return false
		}
	}
	if head.Alg != "HS256" || claims.Exp <= 0 || now.After(time.Unix(claims.Exp, 0).Add(time.Minute)) {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(parts[2])
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	return err == nil && hmac.Equal(mac.Sum(nil), got)
}

func jiraEventAlreadyProcessed(eventID string) bool {
	if strings.TrimSpace(eventID) == "" || DB == nil {
		return false
	}
	var n int
	_ = DB.QueryRow(`SELECT COUNT(*) FROM jira_processed_events WHERE event_id = $1`, eventID).Scan(&n)
	return n > 0
}

func markJiraEventProcessed(eventID string) error {
	if strings.TrimSpace(eventID) == "" || DB == nil {
		return nil
	}
	_, err := DB.Exec(`INSERT INTO jira_processed_events (event_id) VALUES ($1) ON CONFLICT (event_id) DO NOTHING`, eventID)
	return err
}
