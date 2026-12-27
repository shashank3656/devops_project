package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Facts for an audit, counted from the records. They help with SOC 2 and ISO 27001. They do not make a company
// certified, and what is not known is never shown as fulfilled.

const (
	controlProven  = "proven"
	controlGap     = "gap"
	controlUnknown = "unknown"

	unusedAccountDays = 90
)

type auditControl struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	State    string   `json:"state"`
	Proof    string   `json:"proof"`
	Link     string   `json:"link"`
	SOC2     string   `json:"soc2"`
	ISO      string   `json:"iso"`
	keywords []string // words of a customer question that this answers
	claim    string   // the sentence we may say when it is proven
}

// share judges "good of all". Nothing counted means unknown, not perfect.
func (c *auditControl) share(good, all int, what string, err error) {
	switch {
	case err != nil:
		log.Printf("[Audit] %s could not be counted: %v", c.ID, err)
		c.State, c.Proof = controlUnknown, "This could not be counted."
	case all == 0:
		c.State, c.Proof = controlUnknown, "There is no record of this yet."
	case good >= all:
		c.State, c.Proof = controlProven, fmt.Sprintf("%d of %d %s.", good, all, what)
	default:
		c.State, c.Proof = controlGap, fmt.Sprintf("Only %d of %d %s.", good, all, what)
	}
}

func listAuditControls() []auditControl {
	counted := func(c auditControl, what, query string, args ...any) auditControl {
		good, all := 0, 0
		c.share(good, all, what, errors.New("not read"))
		err := queryRowContext(query, args...).Scan(&good, &all)
		c.share(good, all, what, err)
		return c
	}
	out := []auditControl{
		counted(auditControl{ID: "two_step", Title: "Two-step sign-in", Link: "/team", SOC2: "CC6.1", ISO: "A.8.5", keywords: []string{"mfa", "2fa", "two-step", "two step", "multi-factor", "multi factor", "two-factor", "two factor"}, claim: "Everyone signs in with a second step."},
			"accounts of staff use a second step", `SELECT COUNT(*) FILTER (WHERE COALESCE(totp_enabled, FALSE)), COUNT(*) FROM users WHERE COALESCE(verified, FALSE) AND (role IN ('admin', 'devops') OR user_type = 'devops_user')`),
		counted(auditControl{ID: "change_approval", Title: "Live changes are approved", Link: "/changes", SOC2: "CC8.1", ISO: "A.8.32", keywords: []string{"change management", "change control", "approve", "approval", "release process", "segregation", "separation of duties"}, claim: "A person approves each change to the live system."},
			"live changes of the last 90 days have a recorded approval", `SELECT COUNT(*) FILTER (WHERE cab_approved_by IS NOT NULL), COUNT(*) FROM change_requests WHERE LOWER(environment) IN ('prod', 'production', 'live') AND created_at > CURRENT_TIMESTAMP - INTERVAL '90 days'`),
		counted(auditControl{ID: "activity_record", Title: "The activity record can only grow", Link: "/activity", SOC2: "CC7.2", ISO: "A.8.15", keywords: []string{"audit log", "audit trail", "logging", "log of", "tamper"}, claim: "Important actions are recorded with person and time, and the record can't be changed or deleted."},
			"protection of the record is on", `SELECT COUNT(*) FILTER (WHERE tgenabled <> 'D'), 1 FROM pg_trigger WHERE tgname = 'keep_activity_record' AND NOT tgisinternal AND tgrelid = 'admin_audit_log'::regclass`),
		counted(auditControl{ID: "weakness_checks", Title: "Code is checked for weaknesses", Link: "/security/check", SOC2: "CC7.1", ISO: "A.8.8", keywords: []string{"vulnerab", "scan", "patch", "dependenc", "static analysis", "penetration"}, claim: "Code and packages are checked for known weaknesses at least every 30 days. These are automatic checks, not a penetration test by people."},
			"repositories were checked in the last 30 days", `SELECT COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM vuln_scan_jobs j WHERE j.repo_id = r.id AND j.state IN ('succeeded', 'partial') AND j.created_at > CURRENT_TIMESTAMP - INTERVAL '30 days')), COUNT(*) FROM vuln_repositories r WHERE r.provider <> 'web'`),
		counted(auditControl{ID: "weakness_time", Title: "Serious weaknesses are fixed in time", Link: "/security/check", SOC2: "CC7.1", ISO: "A.8.8", keywords: []string{"remediat", "fix time", "how quickly", "how fast"}, claim: "Serious weaknesses have a due date, and none is late."},
			"open serious weaknesses have a due date that has not passed", `SELECT COUNT(*) FILTER (WHERE f.due_at >= CURRENT_TIMESTAMP), COUNT(*) FROM vuln_findings f JOIN vuln_advisories a ON a.id = f.advisory_id WHERE f.lifecycle IN ('open', 'acknowledged', 'in_remediation') AND a.severity IN ('critical', 'high')`),
		counted(auditControl{ID: "incidents", Title: "Incidents are followed to the end", Link: "/incidents", SOC2: "CC7.4", ISO: "A.5.26", keywords: []string{"incident", "breach", "outage"}, claim: "Incidents are recorded and followed until they are solved."},
			"incidents older than 7 days are solved", `SELECT COUNT(*) FILTER (WHERE LOWER(status) IN ('resolved', 'closed', 'cancelled')), COUNT(*) FROM request_incidents WHERE created_at BETWEEN CURRENT_TIMESTAMP - INTERVAL '365 days' AND CURRENT_TIMESTAMP - INTERVAL '7 days'`),
		counted(auditControl{ID: "unused_accounts", Title: "No unused accounts", Link: "/team", SOC2: "CC6.2", ISO: "A.5.18", keywords: []string{"access review", "leaver", "offboard", "terminat", "unused account", "inactive", "access rights"}, claim: "No account stays open after 90 days without use."},
			"accounts were used in the last 90 days", `SELECT COUNT(*) FILTER (WHERE last_seen_at > CURRENT_TIMESTAMP - $1 * INTERVAL '1 day'), COUNT(*) FROM users WHERE COALESCE(verified, FALSE) AND last_seen_at IS NOT NULL`, unusedAccountDays),
		counted(auditControl{ID: "backups", Title: "Databases have backups", Link: "/cloud-resources", SOC2: "A1.2", ISO: "A.8.13", keywords: []string{"backup", "back up"}, claim: "Each known cloud database has automatic backups."},
			"known cloud databases have automatic backups", `SELECT COUNT(*) FILTER (WHERE COALESCE(facts_json, '{}')::jsonb ->> 'backup_days' NOT IN ('', '0')), COUNT(*) FROM cloud_resources WHERE service_type = 'database' AND gone_at IS NULL AND cloud_account_ref IS NOT NULL`),
		counted(auditControl{ID: "restore_tests", Title: "Backups are tested", Link: "/service-map", SOC2: "A1.3", ISO: "A.8.13", keywords: []string{"disaster recovery", "restore", "recovery test", "test your backup", "backups tested"}, claim: "Each known cloud database was restored as a test in the last 180 days."},
			"known cloud databases passed a restore test in the last 180 days", `SELECT COUNT(*) FILTER (WHERE COALESCE((SELECT t.worked AND t.tested_on > CURRENT_DATE - $1::int FROM restore_tests t WHERE t.resource_ref = r.id ORDER BY t.tested_on DESC, t.id DESC LIMIT 1), FALSE)), COUNT(*) FROM cloud_resources r WHERE r.service_type = 'database' AND r.gone_at IS NULL AND r.cloud_account_ref IS NOT NULL`, restoreTestDays),
		counted(auditControl{ID: "owners", Title: "Services have an owner", Link: "/service-map", SOC2: "CC1.3", ISO: "A.5.9", keywords: []string{"asset", "inventory", "owner", "responsib"}, claim: "Each service has a named owner."},
			"services have an owner", `SELECT COUNT(*) FILTER (WHERE COALESCE(NULLIF(support_team, ''), team, '') <> ''), COUNT(*) FROM service_map`),
	}
	for i := range out {
		if c := &out[i]; c.ID == "activity_record" {
			c.Proof = map[string]string{controlProven: "The database refuses to change or delete a record.", controlGap: "The protection in the database is off."}[c.State]
			c.Proof = firstNonEmpty(c.Proof, "This could not be counted.")
		}
		// An account whose last use nobody recorded is not known to be unused, and not known to be in use.
		if c := &out[i]; c.ID == "unused_accounts" && c.State == controlProven {
			quiet := 0
			if err := queryRowContext(`SELECT COUNT(*) FROM users WHERE COALESCE(verified, FALSE) AND last_seen_at IS NULL`).Scan(&quiet); err != nil || quiet > 0 {
				c.State, c.Proof = controlUnknown, "The last use of some accounts is not known yet. It is recorded since December 2026."
			}
		}
	}
	return out
}

type unusedAccount struct {
	ID       int       `json:"id"`
	Username string    `json:"username"`
	LastSeen time.Time `json:"last_seen_at"`
}

func listUnusedAccounts() ([]unusedAccount, int, error) {
	out, unknown := []unusedAccount{}, 0
	err := eachRow(`SELECT id, username, last_seen_at FROM users WHERE last_seen_at < CURRENT_TIMESTAMP - $1 * INTERVAL '1 day' ORDER BY last_seen_at LIMIT 200`, []any{unusedAccountDays}, func(scan func(...any) error) error {
		var one unusedAccount
		if err := scan(&one.ID, &one.Username, &one.LastSeen); err != nil {
			return err
		}
		one.Username, _, _ = strings.Cut(one.Username, "@")
		out = append(out, one)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return out, unknown, queryRowContext(`SELECT COUNT(*) FROM users WHERE last_seen_at IS NULL`).Scan(&unknown)
}

type questionAnswer struct {
	Question string `json:"question"`
	State    string `json:"state"`
	Answer   string `json:"answer"`
	Proof    string `json:"proof"`
	Link     string `json:"link"`
}

const mostQuestions = 100

// answerQuestions drafts answers for a customer. Only a proven fact gives a "Yes".
func answerQuestions(text string, controls []auditControl) []questionAnswer {
	out := []questionAnswer{}
	for _, line := range strings.Split(text, "\n") {
		question := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "0123456789.)-*• \t"))
		if len(question) < 5 || len(out) >= mostQuestions {
			continue
		}
		one := questionAnswer{Question: cutText(question, 500), State: controlUnknown, Answer: "We have no record that answers this. A person must write it."}
		best, longest := -1, 0
		for i, c := range controls {
			for _, word := range c.keywords {
				if len(word) > longest && strings.Contains(strings.ToLower(question), word) {
					best, longest = i, len(word)
				}
			}
		}
		if best >= 0 {
			c := controls[best]
			one.State, one.Proof, one.Link = c.State, c.Proof, c.Link
			switch c.State {
			case controlProven:
				one.Answer = "Yes. " + c.claim
			case controlGap:
				one.Answer = "Not fully. " + c.Proof + " Fix this first, or say openly what is missing."
			}
		}
		out = append(out, one)
	}
	return out
}

// auditControlsHandler: GET /api/devops/evidence/controls, and POST with questions. It counts across all projects,
// so only a manager who sees every project may open it.
func auditControlsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if !devopsUserIsManager(userID) || !callerSeesEveryProject(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only a manager who sees every project can open this.", nil)
		return
	}
	switch r.Method {
	case http.MethodGet:
		unused, unknown, err := listUnusedAccounts()
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The accounts could not be loaded.", err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "controls": listAuditControls(), "unused_accounts": unused, "never_seen": unknown})
	case http.MethodPost:
		var body struct {
			Questions string `json:"questions"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 100_000)).Decode(&body) != nil || strings.TrimSpace(body.Questions) == "" {
			writeAPIError(w, r, http.StatusBadRequest, "Write at least one question.", nil)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "answers": answerQuestions(body.Questions, listAuditControls())})
	default:
		writeMethodNotAllowed(w, r)
	}
}

var peopleSeen = struct {
	sync.Mutex
	day    string
	people []int
}{}

// noteSeen saves once a day that a person used the portal, so an unused account can be found.
func noteSeen(userID int) {
	if DB == nil {
		return
	}
	today := time.Now().UTC().Format(time.DateOnly)
	peopleSeen.Lock()
	if peopleSeen.day != today {
		peopleSeen.day, peopleSeen.people = today, nil
	}
	known := slices.Contains(peopleSeen.people, userID)
	if !known {
		peopleSeen.people = append(peopleSeen.people, userID)
	}
	peopleSeen.Unlock()
	if !known {
		saveOrLog("The last use of an account", `UPDATE users SET last_seen_at = CURRENT_TIMESTAMP WHERE id = $1`, userID)
	}
}
