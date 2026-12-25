package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// deliveryDB remembers which events were claimed, as the real table does.
type deliveryDB struct {
	emptyConn
	mu     *sync.Mutex
	seen   map[string]bool
	logged *int
	done   chan string
	broken bool
}

func (d deliveryDB) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d deliveryDB) Driver() driver.Driver                        { return nil }
func (d deliveryDB) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case strings.Contains(query, "INSERT INTO github_webhook_deliveries"):
		if d.broken {
			return nil, errors.New("database is down")
		}
		key := args[0].Value.(string)
		if d.seen[key] {
			return driver.RowsAffected(0), nil
		}
		d.seen[key] = true
		return driver.RowsAffected(1), nil
	case strings.Contains(query, "INSERT INTO github_logs"):
		*d.logged++
	case strings.Contains(query, "SET done_at"):
		d.done <- args[0].Value.(string)
	}
	return driver.RowsAffected(1), nil
}

func useDeliveryDB(t *testing.T, broken bool) deliveryDB {
	t.Helper()
	fake := deliveryDB{mu: &sync.Mutex{}, seen: map[string]bool{}, logged: new(int), done: make(chan string, 10), broken: broken}
	before := DB
	DB = sql.OpenDB(fake)
	t.Cleanup(func() { DB = before })
	return fake
}

func signGitHub(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func sendGitHub(event, signature, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/github", strings.NewReader(body))
	req.Header.Set("X-GitHub-Event", event)
	if signature != "" {
		req.Header.Set("X-Hub-Signature-256", signature)
	}
	rec := httptest.NewRecorder()
	githubWebhookHandler(rec, req)
	return rec
}

func TestGitHubWebhookRefusesWhatGitHubDidNotSign(t *testing.T) {
	const body = `{"zen":"hello"}`
	good := signGitHub("right", body)
	big := `{"a":"` + strings.Repeat("x", githubWebhookMaxBytes) + `"}`
	cases := []struct {
		name, secret, signature, body string
		want                          int
	}{
		{"no signature", "right", "", body, 401},
		{"wrong secret", "right", signGitHub("wrong", body), body, 401},
		{"body changed after signing", "right", good, body + " ", 401},
		{"old sha1 style", "right", strings.TrimPrefix(good, "sha256="), body, 401},
		{"our secret is not set", "", signGitHub("", body), body, 401},
		{"our secret is only spaces", "  ", signGitHub("  ", body), body, 401},
		{"too large", "right", signGitHub("right", big), big, 413},
		{"signed, not JSON", "right", signGitHub("right", "payload=1"), "payload=1", 400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("GITHUB_WEBHOOK_SECRET", c.secret)
			fake := useDeliveryDB(t, false)
			rec := sendGitHub("push", c.signature, c.body)
			if rec.Code != c.want {
				t.Fatalf("got %d, want %d: %s", rec.Code, c.want, rec.Body)
			}
			if *fake.logged != 0 || len(fake.seen) != 0 {
				t.Fatal("a refused event was saved")
			}
		})
	}
}

func TestGitHubWebhookHandlesASignedEventOnce(t *testing.T) {
	t.Setenv("GITHUB_WEBHOOK_SECRET", "right")
	fake := useDeliveryDB(t, false)
	const body = `{"ref":"refs/heads/main"}`
	first := sendGitHub("push", signGitHub("right", body), body)
	if first.Code != 200 || strings.Contains(first.Body.String(), "duplicate") {
		t.Fatalf("first: %d %s", first.Code, first.Body)
	}
	select {
	case <-fake.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the event was never marked as handled")
	}
	// The event name is not signed, so changing it must not make the same body new.
	for _, event := range []string{"push", "pull_request"} {
		again := sendGitHub(event, signGitHub("right", body), body)
		if again.Code != 200 || !strings.Contains(again.Body.String(), "duplicate") {
			t.Fatalf("again as %s: %d %s", event, again.Code, again.Body)
		}
	}
	if *fake.logged != 1 {
		t.Fatalf("saved %d times, want 1", *fake.logged)
	}
}

func TestGitHubWebhookPingAndDatabaseFailure(t *testing.T) {
	t.Setenv("GITHUB_WEBHOOK_SECRET", "right")
	const body = `{"zen":"hello"}`
	useDeliveryDB(t, true)
	if rec := sendGitHub("ping", signGitHub("right", body), body); rec.Code != 200 {
		t.Errorf("ping: %d", rec.Code)
	}
	if rec := sendGitHub("push", signGitHub("right", body), body); rec.Code != 503 {
		t.Errorf("GitHub must see a failure when the event cannot be saved, got %d", rec.Code)
	}
}
