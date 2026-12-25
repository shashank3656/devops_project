package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
)

// githubWebhookMaxBytes is well above a normal pull request or push event.
const githubWebhookMaxBytes = 5 << 20

func githubWebhookSecret() string {
	return strings.TrimSpace(os.Getenv("GITHUB_WEBHOOK_SECRET"))
}

// readGitHubWebhook returns the body only when GitHub signed it with our secret.
// Without a secret every event is refused. It answers the request itself on failure.
func readGitHubWebhook(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	secret := githubWebhookSecret()
	signature := strings.TrimSpace(r.Header.Get("X-Hub-Signature-256"))
	if secret == "" {
		log.Printf("[github-webhook] refused: GITHUB_WEBHOOK_SECRET is not set")
	}
	if secret == "" || !strings.HasPrefix(signature, "sha256=") {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid webhook signature", nil)
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, githubWebhookMaxBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeAPIError(w, r, http.StatusRequestEntityTooLarge, "webhook body is too large", nil)
			return nil, false
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid body", err)
		return nil, false
	}
	if !verifyInboundHMAC(secret, body, signature) {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid webhook signature", nil)
		return nil, false
	}
	return body, true
}

func migrateGitHubWebhookDeliveries() {
	if DB == nil {
		return
	}
	if _, err := DB.Exec(`CREATE TABLE IF NOT EXISTS github_webhook_deliveries (
		body_hash CHAR(64) PRIMARY KEY,
		delivery_id VARCHAR(80) NOT NULL DEFAULT '',
		received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		done_at TIMESTAMPTZ
	)`); err != nil {
		log.Printf("[github-webhook] deliveries table: %v", err)
	}
}

// claimGitHubDelivery returns true for an event that has not been handled. The signed
// body is the key, because the delivery id is a header that GitHub does not sign. An
// event cut off by a restart can be sent again after ten minutes.
func claimGitHubDelivery(body []byte, deliveryID string) (key string, fresh bool, err error) {
	sum := sha256.Sum256(body)
	key = hex.EncodeToString(sum[:])
	if len(deliveryID) > 80 {
		deliveryID = deliveryID[:80]
	}
	result, err := DB.Exec(`
		INSERT INTO github_webhook_deliveries AS d (body_hash, delivery_id) VALUES ($1, $2)
		ON CONFLICT (body_hash) DO UPDATE SET received_at = NOW(), delivery_id = EXCLUDED.delivery_id
		WHERE d.done_at IS NULL AND d.received_at < NOW() - INTERVAL '10 minutes'`, key, deliveryID)
	if err != nil {
		return key, false, err
	}
	changed, err := result.RowsAffected()
	return key, changed > 0, err
}

func finishGitHubDelivery(key string) {
	if _, err := DB.Exec(`UPDATE github_webhook_deliveries SET done_at = NOW() WHERE body_hash = $1`, key); err != nil {
		log.Printf("[github-webhook] mark handled: %v", err)
	}
	if _, err := DB.Exec(`DELETE FROM github_webhook_deliveries WHERE received_at < NOW() - INTERVAL '30 days'`); err != nil {
		log.Printf("[github-webhook] clear old deliveries: %v", err)
	}
}
