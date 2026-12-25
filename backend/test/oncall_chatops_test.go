package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunChatOpsCommandHelp(t *testing.T) {
	got := runChatOpsCommand("", chatOpsCaller{})
	if !strings.Contains(got, "approve") || !strings.Contains(got, "freeze") {
		t.Fatalf("unexpected help text: %s", got)
	}
}

func TestRunChatOpsCommandUnknown(t *testing.T) {
	got := runChatOpsCommand("not-a-command", chatOpsCaller{})
	if !strings.Contains(got, "Commands:") {
		t.Fatalf("unexpected reply: %s", got)
	}
}

func TestRunChatOpsRollbackHint(t *testing.T) {
	got := runChatOpsCommand("rollback 42", chatOpsCaller{})
	if !strings.Contains(got, "42") {
		t.Fatalf("expected request id in rollback reply, got %s", got)
	}
}

func slackMessage(secret, body string, at time.Time) *http.Request {
	stamp := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + stamp + ":" + body))
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/slack", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Slack-Request-Timestamp", stamp)
	req.Header.Set("X-Slack-Signature", "v0="+hex.EncodeToString(mac.Sum(nil)))
	return req
}

func answer(handler http.HandlerFunc, req *http.Request) (int, string) {
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec.Code, rec.Body.String()
}

func TestChatCommandsNeedASignature(t *testing.T) {
	const body = "text=oncall&user_id=U1"
	now := time.Now()
	altered := slackMessage("right", body, now)
	altered.Body = httptest.NewRequest(http.MethodPost, "/", strings.NewReader("text=unfreeze&user_id=U1")).Body
	cases := []struct {
		name, secret, pipeline string
		req                    *http.Request
		want                   int
	}{
		{"signed", "right", "", slackMessage("right", body, now), 200},
		{"wrong secret", "right", "", slackMessage("wrong", body, now), 401},
		{"old message sent again", "right", "", slackMessage("right", body, now.Add(-6*time.Minute)), 401},
		{"changed after signing", "right", "", altered, 401},
		{"no secret set", "", "", slackMessage("", body, now), 401},
		{"only the pipeline secret set", "", "right", slackMessage("right", body, now), 401},
	}
	for _, c := range cases {
		t.Setenv("SLACK_SIGNING_SECRET", c.secret)
		t.Setenv("CHATOPS_SECRET", "")
		t.Setenv("CI_WEBHOOK_SECRET", c.pipeline)
		if code, text := answer(slackCommandsHandler, c.req); code != c.want {
			t.Errorf("%s: got %d %s", c.name, code, text)
		}
	}
}

func TestTeamsSignature(t *testing.T) {
	key := []byte("teams key")
	const body = `{"text":"oncall"}`
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(body))
	secret := base64.StdEncoding.EncodeToString(key)
	header := http.Header{"Authorization": {"HMAC " + base64.StdEncoding.EncodeToString(mac.Sum(nil))}}
	if !teamsSignatureOK(secret, header, []byte(body)) {
		t.Fatal("a signed message was refused")
	}
	if teamsSignatureOK(secret, header, []byte(body+" ")) || teamsSignatureOK("", header, []byte(body)) || teamsSignatureOK(secret, http.Header{}, []byte(body)) {
		t.Fatal("an unsigned or altered message was accepted")
	}
}

func TestSharedSecretCannotChangeAnything(t *testing.T) {
	t.Setenv("CHATOPS_SECRET", "shared")
	t.Setenv("CHATOPS_USERS", "U1=alice")
	for _, command := range []string{"approve 1 ok", "freeze prod now", "unfreeze 1", "ack INC1"} {
		req := httptest.NewRequest(http.MethodPost, "/api/webhooks/teams", strings.NewReader(`{"text":"`+command+`","from":{"id":"U1"}}`))
		req.Header.Set("X-ChatOps-Secret", "shared")
		code, text := answer(teamsCommandsHandler, req)
		if code != 200 || !strings.Contains(text, "not linked") {
			t.Errorf("%s: %d %s", command, code, text)
		}
	}
}

func TestChatUserList(t *testing.T) {
	const list = " U1=alice, 29:x=bob ,broken"
	for id, want := range map[string]string{"U1": "alice", "29:x": "bob", "U": "", "": "", "broken": ""} {
		if got := chatOpsLinkedUsername(list, id); got != want {
			t.Errorf("%q: got %q", id, got)
		}
	}
}
