package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Webhook secrets are saved with the same encryption as the Jira secrets.
func sealWebhookSecret(secret string) (string, error) { return encryptJiraSecret(secret) }

// openWebhookSecret also reads plain text, which an older copy of the API can still save during a release.
func openWebhookSecret(stored string) (string, error) {
	if !strings.HasPrefix(stored, jiraSecretEncPrefix) && !isStoreSealed(stored) {
		return strings.TrimSpace(stored), nil
	}
	return decryptJiraSecret(stored)
}

// readableWebhookSecret is for lists of secrets: one that cannot be opened matches nothing.
func readableWebhookSecret(stored string) string {
	secret, err := openWebhookSecret(stored)
	if err != nil {
		log.Printf("[Webhooks] a saved secret could not be opened: %v", err)
		return ""
	}
	return strings.TrimSpace(secret)
}

// sealSavedWebhookSecrets encrypts secrets that were saved as plain text, and takes them out of the retry records.
func sealSavedWebhookSecrets(tx *sql.Tx) error {
	for _, table := range []string{"inbound_webhook_sources", "outbound_webhooks"} {
		if _, err := tx.Exec(`ALTER TABLE ` + table + ` ALTER COLUMN secret TYPE TEXT`); err != nil {
			return err
		}
		saved, err := readIDsAndText(tx, `SELECT id, secret FROM `+table+` WHERE COALESCE(secret, '') <> ''`)
		if err != nil {
			return err
		}
		for id, secret := range saved {
			sealed, err := sealWebhookSecret(secret)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE `+table+` SET secret = $2 WHERE id = $1`, id, sealed); err != nil {
				return err
			}
		}
	}
	failures, err := readIDsAndText(tx, `SELECT id, payload FROM ops_delivery_failures WHERE job_type = 'webhook'`)
	if err != nil {
		return err
	}
	for id, payload := range failures {
		clean, changed := withoutWebhookSecret(payload, func(address string) int {
			var webhookID int
			if err := tx.QueryRow(`SELECT id FROM outbound_webhooks WHERE url = $1 ORDER BY id LIMIT 1`, address).Scan(&webhookID); err != nil {
				return 0
			}
			return webhookID
		})
		if !changed {
			continue
		}
		if _, err := tx.Exec(`UPDATE ops_delivery_failures SET payload = $2 WHERE id = $1`, id, clean); err != nil {
			return err
		}
	}
	return nil
}

func readIDsAndText(tx *sql.Tx, query string) (map[int]string, error) {
	rows, err := tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[int]string{}
	for rows.Next() {
		var id int
		var text string
		if err := rows.Scan(&id, &text); err != nil {
			return nil, err
		}
		out[id] = text
	}
	return out, rows.Err()
}

// withoutWebhookSecret replaces the secret in an old retry record with the number of its webhook.
func withoutWebhookSecret(payload string, webhookFor func(address string) int) (string, bool) {
	var job map[string]any
	if json.Unmarshal([]byte(payload), &job) != nil {
		return payload, false
	}
	if _, has := job["secret"]; !has {
		return payload, false
	}
	delete(job, "secret")
	address, _ := job["url"].(string)
	if id := webhookFor(address); id > 0 {
		job["webhook_id"] = id
	}
	clean, err := json.Marshal(job)
	if err != nil {
		return "{}", true
	}
	return string(clean), true
}

var errWebhookAddress = errors.New("Use a public address that starts with https:// or http://. An address inside our own network is refused.")

// webhookInternalHosts lists internal hosts that the owner of the server allowed on purpose.
func webhookInternalHosts() []string {
	hosts := strings.FieldsFunc(strings.ToLower(os.Getenv("WEBHOOK_ALLOWED_INTERNAL_HOSTS")), func(r rune) bool { return r == ',' || r == ' ' })
	// The addresses in the server settings were chosen by the same owner.
	for _, raw := range []string{WebhookApproveURL, OpsNotificationWebhookURL, SlackWebhookURL, TeamsWebhookURL} {
		if parsed, err := url.Parse(strings.TrimSpace(raw)); err == nil && parsed.Hostname() != "" {
			hosts = append(hosts, strings.ToLower(parsed.Hostname()))
		}
	}
	return hosts
}

// checkWebhookAddress refuses an address that is clearly inside our network. The connection itself is checked
// again when it opens, because a name can point somewhere else later.
func checkWebhookAddress(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" || parsed.User != nil {
		return errWebhookAddress
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if slices.Contains(webhookInternalHosts(), host) {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isPublicIP(ip) {
			return errWebhookAddress
		}
		return nil
	}
	if !strings.Contains(host, ".") {
		return errWebhookAddress
	}
	for _, ending := range []string{".local", ".internal", ".localhost", ".svc", ".cluster.local"} {
		if strings.HasSuffix(host, ending) {
			return errWebhookAddress
		}
	}
	return nil
}

// withoutAddress leaves the address out of an error, because a webhook address often holds a key.
func withoutAddress(err error) error {
	if problem, ok := errors.AsType[*url.Error](err); ok {
		return problem.Err
	}
	return err
}

func isPublicIP(ip net.IP) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		return v4[0] != 0 && (v4[0] != 100 || v4[1]&0xc0 != 64) // 100.64.0.0/10 is shared inside providers.
	}
	return true
}

// webhookClient opens connections to public addresses only, also after a redirect.
var webhookClient = &http.Client{
	Timeout: defaultHTTPTimeout,
	Transport: &http.Transport{
		TLSHandshakeTimeout: defaultHTTPTimeout,
		MaxIdleConns:        20,
		IdleConnTimeout:     time.Minute,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			dialer := &net.Dialer{Timeout: defaultHTTPTimeout}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(webhookInternalHosts(), strings.ToLower(host)) {
				dialer.Control = func(_, resolved string, _ syscall.RawConn) error {
					ip, _, err := net.SplitHostPort(resolved)
					if err != nil || !isPublicIP(net.ParseIP(ip)) {
						return errWebhookAddress
					}
					return nil
				}
			}
			return dialer.DialContext(ctx, network, address)
		},
	},
}

type webhookEventChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Hint  string `json:"hint"`
}

// outboundWebhookEvents are the events OpsTrellis really sends.
var outboundWebhookEvents = []webhookEventChoice{
	{"approved", "Request approved", "A request was approved."},
	{"rejected", "Request rejected", "A request was turned down."},
	{"pr_created", "Pull request opened", "A pull request was opened for a request."},
	{"assigned", "Request assigned", "A request got an owner."},
	{"change.created", "Change created", "A new change was recorded."},
	{"change.updated", "Change updated", "A change moved to another state."},
	{"incident.opened", "Incident opened", "An alert opened an incident."},
	{"incident.updated", "Incident updated", "An alert arrived again for an open incident."},
	{"incident.owner_paged", "Incident owners paged", "The owners of an incident were paged."},
	{"watch.ended", "Release watch ended", "The watch after a release ended."},
	{"watch.failed", "Release watch failed", "The watch after a release found a problem."},
}

const webhookTestEvent = "test"

func checkWebhookEvents(events string) (string, error) {
	out := []string{}
	for _, name := range strings.Split(events, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if !slices.ContainsFunc(outboundWebhookEvents, func(e webhookEventChoice) bool { return e.ID == name }) {
			return "", fmt.Errorf("%q is not an event. Choose from the list", name)
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return "", errors.New("Choose at least one event.")
	}
	return strings.Join(out, ","), nil
}
