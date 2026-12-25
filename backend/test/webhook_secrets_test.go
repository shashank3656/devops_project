package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPipelineWebhookNeedsItsSecret(t *testing.T) {
	before := CIWebhookSecret
	defer func() { CIWebhookSecret = before }()
	for _, c := range []struct {
		name, ours, theirs string
		want               int
	}{
		{"not set on our side", "", "", 401},
		{"not set, but sent", "", "anything", 401},
		{"missing", "right", "", 401},
		{"wrong", "right", "wrong", 401},
		{"right", "right", "right", 400},
	} {
		CIWebhookSecret = c.ours
		req := httptest.NewRequest(http.MethodPost, "/api/webhooks/ci", strings.NewReader("not json"))
		req.Header.Set("X-CI-Secret", c.theirs)
		rec := httptest.NewRecorder()
		ciWebhookHandler(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, rec.Code, c.want)
		}
	}
}

func jiraToken(secret, header string, exp time.Time) string {
	enc := base64.RawURLEncoding.EncodeToString
	signed := enc([]byte(header)) + "." + enc([]byte(`{"exp":`+strconv.FormatInt(exp.Unix(), 10)+`}`))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signed))
	return "Bearer " + signed + "." + enc(mac.Sum(nil))
}

func TestJiraWebhookToken(t *testing.T) {
	now := time.Now()
	const alg = `{"alg":"HS256","typ":"JWT"}`
	good := jiraToken("right", alg, now.Add(time.Minute))
	for _, c := range []struct {
		name, secret, header string
		want                 bool
	}{
		{"signed", "right", good, true},
		{"wrong secret", "wrong", good, false},
		{"our secret is not set", "", jiraToken("", alg, now.Add(time.Minute)), false},
		{"ended", "right", jiraToken("right", alg, now.Add(-time.Hour)), false},
		{"no algorithm", "right", jiraToken("right", `{"alg":"none"}`, now.Add(time.Minute)), false},
		{"missing", "right", "", false},
		{"cut short", "right", good[:len(good)-4], false},
	} {
		if got := jiraWebhookTokenOK(c.secret, c.header, now); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestWorkloadRepositoryList(t *testing.T) {
	github := map[string]any{"repository": "Acme/infra", "ref": "refs/heads/main"}
	pull := map[string]any{"repository": "acme/infra", "ref": "refs/pull/4/merge"}
	gitlab := map[string]any{"project_path": "acme/app", "ref": "main", "ref_type": "branch"}
	tag := map[string]any{"project_path": "acme/app", "ref": "main", "ref_type": "tag"}
	for _, c := range []struct {
		name, list, provider string
		claims               map[string]any
		want                 bool
	}{
		{"empty list", "", "github", github, false},
		{"on the list", "acme/infra", "github", github, true},
		{"another repository", "acme/infra2, other/infra", "github", github, false},
		{"right branch", "github:acme/infra@main", "github", github, true},
		{"pull request, branch required", "github:acme/infra@main", "github", pull, false},
		{"same name, other provider", "github:acme/app", "gitlab", gitlab, false},
		{"gitlab branch", "gitlab:acme/app@main", "gitlab", gitlab, true},
		{"gitlab tag named like the branch", "gitlab:acme/app@main", "gitlab", tag, false},
		{"empty branch", "acme/infra@", "github", github, false},
		{"no repository in the token", ",", "github", map[string]any{}, false},
	} {
		if got := workloadRepositoryAllowed(c.list, c.provider, c.claims); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
