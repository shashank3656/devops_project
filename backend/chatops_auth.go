package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const chatOpsMaxBytes = 1 << 20

// chatOpsCaller is who sent a chat command. UserID is 0 unless Slack or Teams signed the
// message and the sender is linked to a portal person. Then only read commands work.
type chatOpsCaller struct {
	UserID int
	Name   string
}

// slackSignatureOK checks Slack's own signature. Messages older than five minutes are refused.
func slackSignatureOK(secret string, headers http.Header, body []byte, now time.Time) bool {
	stamp := strings.TrimSpace(headers.Get("X-Slack-Request-Timestamp"))
	sent, err := strconv.ParseInt(stamp, 10, 64)
	if secret == "" || err != nil {
		return false
	}
	if age := now.Sub(time.Unix(sent, 0)); age > 5*time.Minute || age < -5*time.Minute {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("v0:" + stamp + ":"))
	_, _ = mac.Write(body)
	return hmac.Equal([]byte("v0="+hex.EncodeToString(mac.Sum(nil))), []byte(headers.Get("X-Slack-Signature")))
}

// teamsSignatureOK checks a Teams outgoing webhook. Teams gives its token in base64.
func teamsSignatureOK(secret string, headers http.Header, body []byte) bool {
	key, err := base64.StdEncoding.DecodeString(secret)
	got, found := strings.CutPrefix(strings.TrimSpace(headers.Get("Authorization")), "HMAC ")
	if err != nil || len(key) == 0 || !found {
		return false
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(body)
	return hmac.Equal([]byte(base64.StdEncoding.EncodeToString(mac.Sum(nil))), []byte(strings.TrimSpace(got)))
}

// chatOpsSharedSecretOK accepts CHATOPS_SECRET in a header. It proves the tool, not the person.
func chatOpsSharedSecretOK(headers http.Header) bool {
	secret := strings.TrimSpace(os.Getenv("CHATOPS_SECRET"))
	return secret != "" && secretEqual(strings.TrimSpace(headers.Get("X-ChatOps-Secret")), secret)
}

// chatOpsLinkedUsername reads CHATOPS_USERS, a list such as "U012ABCDEF=alice,29:1xyz=bob".
func chatOpsLinkedUsername(list, chatID string) string {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return ""
	}
	for _, pair := range strings.Split(list, ",") {
		id, name, found := strings.Cut(pair, "=")
		if found && strings.TrimSpace(id) == chatID {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

func chatOpsPerson(chatID string) chatOpsCaller {
	name := chatOpsLinkedUsername(os.Getenv("CHATOPS_USERS"), chatID)
	if name == "" || DB == nil {
		return chatOpsCaller{}
	}
	var id int
	if err := DB.QueryRow(`SELECT id FROM users WHERE username = $1`, name).Scan(&id); err != nil || id <= 0 {
		return chatOpsCaller{}
	}
	return chatOpsCaller{UserID: id, Name: name}
}

// readChatOpsCommand returns the command and its sender. It answers the request itself on failure.
func readChatOpsCommand(w http.ResponseWriter, r *http.Request, platform string) (string, chatOpsCaller, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chatOpsMaxBytes))
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid body", err)
		return "", chatOpsCaller{}, false
	}
	signed := false
	if platform == "slack" {
		signed = slackSignatureOK(strings.TrimSpace(os.Getenv("SLACK_SIGNING_SECRET")), r.Header, body, time.Now())
	} else {
		signed = teamsSignatureOK(strings.TrimSpace(os.Getenv("TEAMS_OUTGOING_SECRET")), r.Header, body)
	}
	if !signed && !chatOpsSharedSecretOK(r.Header) {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", nil)
		return "", chatOpsCaller{}, false
	}
	var message struct {
		Text    string `json:"text"`
		Message string `json:"message"`
		From    struct {
			ID          string `json:"id"`
			AADObjectID string `json:"aadObjectId"`
		} `json:"from"`
	}
	text, sender := "", ""
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		form, formErr := url.ParseQuery(string(body))
		if formErr != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid form", formErr)
			return "", chatOpsCaller{}, false
		}
		text, sender = form.Get("text"), form.Get("user_id")
	} else {
		if err := json.Unmarshal(body, &message); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return "", chatOpsCaller{}, false
		}
		text = firstNonEmpty(message.Text, message.Message)
		sender = firstNonEmpty(message.From.AADObjectID, message.From.ID)
	}
	caller := chatOpsCaller{}
	if signed {
		caller = chatOpsPerson(sender)
	}
	return strings.TrimSpace(text), caller, true
}
