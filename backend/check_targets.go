package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A target is something a person may check. Reading what any visitor sees needs the person's word.
// Active tests need proof of ownership, and production also needs two approvals from other people.
// The server decides this. The page only shows it.

const (
	checkRead       = "read"
	checkActive     = "active"
	checkProduction = "production"

	targetProofDays    = 90
	targetApprovalDays = 7
	targetAgent        = "OpsTrellis-Check/1.0 (security check started by the site owner)"
)

type checkTarget struct {
	ID          int        `json:"id"`
	ProjectID   int        `json:"project_id"`
	ServiceID   int        `json:"service_id"`
	Environment string     `json:"environment"`
	Address     string     `json:"address"`
	Host        string     `json:"host"`
	Owner       string     `json:"owner"`
	Token       string     `json:"token"`
	Proof       string     `json:"proof"` // "", dns, file or repository
	ProofRepo   int        `json:"proof_repo_id"`
	ProofAt     *time.Time `json:"proof_at"`
	ProofUntil  *time.Time `json:"proof_until"`
	Hosts       []string   `json:"hosts"`
	Paths       []string   `json:"paths"`
	Blocked     []string   `json:"blocked_paths"`
	Speed       int        `json:"speed"`       // requests a second
	WindowFrom  int        `json:"window_from"` // hour in UTC. The same hour twice means any time.
	WindowTo    int        `json:"window_to"`
	CreatedBy   int        `json:"created_by"`
}

func (t checkTarget) production() bool { return isProductionName(t.Environment) }

func isProductionName(env string) bool {
	env = strings.ToLower(strings.TrimSpace(env))
	return env == "prod" || env == "production" || env == "live"
}

func (t checkTarget) proven(now time.Time) bool {
	return t.Proof != "" && t.ProofUntil != nil && now.Before(*t.ProofUntil)
}

func (t checkTarget) inWindow(now time.Time) bool {
	hour := now.UTC().Hour()
	if t.WindowFrom == t.WindowTo {
		return true
	}
	if t.WindowFrom < t.WindowTo {
		return hour >= t.WindowFrom && hour < t.WindowTo
	}
	return hour >= t.WindowFrom || hour < t.WindowTo
}

// checkProblem says why a check is not allowed. An empty text means it may start.
func checkProblem(t checkTarget, level string, confirmed bool, approvals int, now time.Time) string {
	switch level {
	case checkRead:
		if !confirmed {
			return "Confirm that you may check this site."
		}
		return ""
	case checkActive:
		if t.production() || t.Environment == "" {
			return "This target is not marked as a test environment. Active tests run on a test site. Production needs its own approval."
		}
	case checkProduction:
	default:
		return "This kind of check does not exist."
	}
	if !t.proven(now) {
		return "Prove that you own this site first. A proof counts for 90 days."
	}
	if !t.inWindow(now) {
		return fmt.Sprintf("This target may be tested between %02d:00 and %02d:00 UTC only.", t.WindowFrom, t.WindowTo)
	}
	if level == checkProduction && approvals < 2 {
		return "A production test needs two approvals from people other than the person who asked."
	}
	return ""
}

// allowedPath applies the scope. Blocked paths win over allowed paths.
func (t checkTarget) allowedPath(p string) bool {
	p = path.Clean("/" + p)
	inside := func(list []string) bool {
		return slices.ContainsFunc(list, func(prefix string) bool {
			prefix = path.Clean("/" + strings.TrimSuffix(prefix, "*"))
			return prefix == "/" || p == prefix || strings.HasPrefix(p, prefix+"/")
		})
	}
	return !inside(t.Blocked) && (len(t.Paths) == 0 || inside(t.Paths))
}

var errPrivateTarget = errors.New("This address is private, local or belongs to the hosting provider. Only public addresses can be checked.")

// The ranges below are not covered by isPublicIP, and none of them holds a public website.
var notPublicRanges = func() []*net.IPNet {
	out := []*net.IPNet{}
	for _, text := range []string{"192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "2001:db8::/32", "2002::/16", "100::/64"} {
		if _, block, err := net.ParseCIDR(text); err == nil {
			out = append(out, block)
		}
	}
	return out
}()

func isCheckableIP(ip net.IP) bool {
	return ip != nil && isPublicIP(ip) && !slices.ContainsFunc(notPublicRanges, func(block *net.IPNet) bool { return block.Contains(ip) })
}

// cleanTargetAddress accepts a public web address and returns its clean form.
func cleanTargetAddress(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" || parsed.User != nil || len(raw) > 500 {
		return "", "", errors.New("Enter a web address like https://shop.example.com.")
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if port := parsed.Port(); port != "" && port != "80" && port != "443" {
		return "", "", errors.New("Only the usual web ports 80 and 443 can be checked.")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isCheckableIP(ip) {
			return "", "", errPrivateTarget
		}
	} else if !strings.Contains(host, ".") || slices.ContainsFunc([]string{".local", ".internal", ".localhost", ".svc", ".lan", ".home", ".corp", ".arpa"}, func(end string) bool { return strings.HasSuffix(host, end) }) {
		return "", "", errPrivateTarget
	}
	parsed.Host = strings.ToLower(strings.TrimSuffix(parsed.Host, "."))
	parsed.Fragment, parsed.RawQuery = "", ""
	if parsed.Path == "" {
		parsed.Path = "/"
	}
	return parsed.String(), host, nil
}

// publicOnlyClient checks the address at the moment of the connection, so a name that starts to point
// inside later, and every redirect, is checked as well. mayVisit decides about each redirect.
func publicOnlyClient(allowed func(net.IP) bool, mayVisit func(*url.URL) bool, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, resolved string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(resolved)
		if err != nil || !allowed(net.ParseIP(host)) {
			return errPrivateTarget
		}
		return nil
	}}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: nil, DialContext: dialer.DialContext, TLSHandshakeTimeout: 10 * time.Second,
			MaxConnsPerHost: 2, ResponseHeaderTimeout: 15 * time.Second, MaxResponseHeaderBytes: 256 << 10,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !mayVisit(req.URL) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

const targetFilePath = "/.well-known/opstrellis-check.txt"

// proveTarget looks for the proof again. Both ways need a value that only this target has.
var proveTarget = func(ctx context.Context, t checkTarget, way string) error {
	switch way {
	case "dns":
		records, err := net.DefaultResolver.LookupTXT(ctx, "_opstrellis-check."+t.Host)
		if err != nil || !slices.Contains(records, t.Token) {
			return fmt.Errorf("The DNS record was not found yet. Add a TXT record named _opstrellis-check.%s with the value shown. A new record can take some minutes.", t.Host)
		}
	case "file":
		parsed, err := url.Parse(t.Address)
		if err != nil {
			return err
		}
		client := publicOnlyClient(isCheckableIP, func(next *url.URL) bool { return strings.EqualFold(next.Hostname(), t.Host) }, 20*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.Scheme+"://"+parsed.Host+targetFilePath, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", targetAgent)
		resp, err := client.Do(req)
		if err != nil {
			return errors.New("The site did not answer. Check the address and try again.")
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != t.Token {
			return fmt.Errorf("The file was not found yet. Put the value shown in %s%s and try again.", parsed.Host, targetFilePath)
		}
	case "repository":
		return proveTargetByRepository(t)
	default:
		return errors.New("Choose a way to prove ownership.")
	}
	return nil
}

// proveTargetByRepository accepts a connected repository that belongs to the same project and says in its
// own files that it deploys to this host.
func proveTargetByRepository(t checkTarget) error {
	if t.ProofRepo <= 0 {
		return errors.New("Choose a connected repository of this project.")
	}
	var provider, owner, name, branch string
	if err := queryRowContext(`SELECT COALESCE(NULLIF(provider,''),'github'), owner, name, branch FROM vuln_repositories WHERE id = $1 AND project_id = $2 AND access_state = 'reachable'`, t.ProofRepo, t.ProjectID).Scan(&provider, &owner, &name, &branch); err != nil {
		return errors.New("This repository is not connected to the same project.")
	}
	content, ok, err := fetchVulnRepoFile(provider, owner, name, ".opstrellis-check", branch)
	if err != nil || !ok || !slices.Contains(strings.Fields(content), t.Token) {
		return errors.New("Add a file named .opstrellis-check with the value shown to the main branch of the repository, and try again.")
	}
	return nil
}

// ---- records ----

const checkTargetColumns = `t.id, t.project_id, COALESCE(t.service_id,0), t.environment, t.address, t.host, t.owner_team, t.token, t.proof, COALESCE(t.proof_repo_id,0), t.proof_at, t.proof_until, t.hosts, t.paths, t.blocked_paths, t.speed, t.window_from, t.window_to, t.created_by`

func scanCheckTarget(scan func(...any) error) (checkTarget, error) {
	var t checkTarget
	var hosts, paths, blocked string
	err := scan(&t.ID, &t.ProjectID, &t.ServiceID, &t.Environment, &t.Address, &t.Host, &t.Owner, &t.Token, &t.Proof, &t.ProofRepo, &t.ProofAt, &t.ProofUntil, &hosts, &paths, &blocked, &t.Speed, &t.WindowFrom, &t.WindowTo, &t.CreatedBy)
	t.Hosts, t.Paths, t.Blocked = splitLines(hosts), splitLines(paths), splitLines(blocked)
	return t, err
}

func splitLines(text string) []string {
	out := []string{}
	for _, line := range strings.FieldsFunc(text, func(c rune) bool { return c == '\n' || c == ',' }) {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func loadCheckTarget(userID, id int) (checkTarget, error) {
	t, err := scanCheckTarget(queryRowContext(`SELECT `+checkTargetColumns+` FROM check_targets t WHERE t.id = $1 AND t.removed_at IS NULL`, id).Scan)
	if err == nil && userID > 0 && !vulnProjectVisibleToUser(userID, t.ProjectID) {
		return checkTarget{}, sql.ErrNoRows
	}
	return t, err
}

func listCheckTargets(userID int) ([]checkTarget, error) {
	seeAll, ids, err := visibleServiceProjectIDs(userID)
	if err != nil {
		return nil, err
	}
	where, args := vulnProjectFilter(seeAll, ids, "t.project_id", nil)
	rows, cancel, err := queryRowsWithTimeout(`SELECT `+checkTargetColumns+` FROM check_targets t WHERE t.removed_at IS NULL `+where+` ORDER BY t.host, t.id LIMIT 300`, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []checkTarget{}
	for rows.Next() {
		t, err := scanCheckTarget(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// saveCheckTarget finds the target of this project for the address, or adds it.
func saveCheckTarget(userID, projectID int, address, environment string) (checkTarget, error) {
	clean, host, err := cleanTargetAddress(address)
	if err != nil {
		return checkTarget{}, err
	}
	if projectID <= 0 {
		return checkTarget{}, errors.New("Choose a project.")
	}
	id := 0
	err = queryRowContext(`
		INSERT INTO check_targets (project_id, environment, address, host, token, created_by) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (project_id, address) DO UPDATE SET removed_at = NULL, environment = CASE WHEN EXCLUDED.environment = '' THEN check_targets.environment ELSE EXCLUDED.environment END
		RETURNING id`, projectID, strings.ToLower(strings.TrimSpace(environment)), clean, host, "opstrellis-check-"+randomHex(20), userID).Scan(&id)
	if err != nil {
		return checkTarget{}, err
	}
	return loadCheckTarget(0, id)
}

func noteCheckRule(targetID, projectID, userID int, action, outcome, reason string) {
	saveOrLog("The check record", `INSERT INTO check_rule_events (target_id, project_id, user_id, action, outcome, reason) VALUES ($1,$2,$3,$4,$5,$6)`, nullIfZero(targetID), nullIfZero(projectID), userID, action, outcome, reason)
}

// countTargetApprovals counts different people who approved an open request, never the person who asked.
func countTargetApprovals(targetID int) (int, error) {
	n := 0
	err := queryRowContext(`
		SELECT COUNT(DISTINCT v.user_id) FROM check_approval_votes v JOIN check_approvals a ON a.id = v.approval_id
		WHERE a.target_id = $1 AND a.state = 'open' AND a.expires_at > CURRENT_TIMESTAMP AND v.approved AND v.user_id <> a.requested_by
		  AND a.id = (SELECT MAX(id) FROM check_approvals WHERE target_id = $1 AND state = 'open' AND expires_at > CURRENT_TIMESTAMP)`, targetID).Scan(&n)
	return n, err
}

// mayStartCheck is asked before every start. For an active test the proof is looked up again. A refusal is recorded.
func mayStartCheck(ctx context.Context, t checkTarget, userID int, level string, confirmed bool) string {
	approvals := 0
	if level == checkProduction {
		n, err := countTargetApprovals(t.ID)
		if err != nil {
			return "The approvals could not be read, so the check was not started."
		}
		approvals = n
	}
	problem := checkProblem(t, level, confirmed, approvals, time.Now())
	if problem == "" && level != checkRead {
		if err := proveTarget(ctx, t, t.Proof); err != nil {
			problem = "The proof of ownership is gone. " + err.Error()
			saveOrLog("The ended proof", `UPDATE check_targets SET proof = '', proof_until = NULL WHERE id = $1`, t.ID)
		}
	}
	outcome := "allowed"
	if problem != "" {
		outcome = "refused"
	}
	noteCheckRule(t.ID, t.ProjectID, userID, "start "+level+" check", outcome, problem)
	return problem
}

// checkTargetsHandler: /api/devops/check-targets, and /{id}, /{id}/prove, /{id}/approvals, /{id}/events.
func checkTargetsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/check-targets"), "/"), "/")
	id, _ := strconv.Atoi(parts[0])
	if id == 0 {
		switch r.Method {
		case http.MethodGet:
			items, err := listCheckTargets(userID)
			if err != nil {
				writeAPIError(w, r, http.StatusInternalServerError, "The sites could not be read.", err)
				return
			}
			_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "targets": items})
		case http.MethodPost:
			var body struct {
				ProjectID   int    `json:"project_id"`
				Address     string `json:"address"`
				Environment string `json:"environment"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || !visibleProjectNumber(userID, body.ProjectID) {
				writeAPIError(w, r, http.StatusBadRequest, "Choose a project that you can see.", nil)
				return
			}
			t, err := saveCheckTarget(userID, body.ProjectID, body.Address, body.Environment)
			if err != nil {
				noteCheckRule(0, body.ProjectID, userID, "add site", "refused", err.Error())
				writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
				return
			}
			_ = writeJSONResponse(w, http.StatusCreated, map[string]any{"status": "ok", "target": t})
		default:
			writeMethodNotAllowed(w, r)
		}
		return
	}
	t, err := loadCheckTarget(userID, id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "This site was not found.", nil)
		return
	}
	step := ""
	if len(parts) > 1 {
		step = parts[1]
	}
	if r.Method != http.MethodGet && step != "approvals" {
		if _, ok := requireDevopsManager(w, r); !ok {
			return
		}
	}
	switch {
	case step == "" && r.Method == http.MethodGet:
		approvals, err := listTargetApprovals(t.ID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The approvals could not be read.", err)
			return
		}
		events, err := listCheckRuleEvents(t.ID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The record of this site could not be read.", err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "target": t, "proven": t.proven(time.Now()), "approvals": approvals, "events": events, "file_path": targetFilePath})
	case step == "" && r.Method == http.MethodPut:
		var body checkTarget
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Speed < 1 || body.Speed > 10 || body.WindowFrom < 0 || body.WindowFrom > 23 || body.WindowTo < 0 || body.WindowTo > 23 {
			writeAPIError(w, r, http.StatusBadRequest, "The speed must be 1 to 10 requests a second, and hours must be 0 to 23.", nil)
			return
		}
		for _, host := range body.Hosts {
			if host != t.Host && !strings.HasSuffix(host, "."+t.Host) {
				writeAPIError(w, r, http.StatusBadRequest, "An extra host must end with "+t.Host+".", nil)
				return
			}
		}
		if _, err := execContext(`UPDATE check_targets SET environment=$2, owner_team=$3, hosts=$4, paths=$5, blocked_paths=$6, speed=$7, window_from=$8, window_to=$9, service_id=$10 WHERE id=$1`,
			t.ID, strings.ToLower(strings.TrimSpace(body.Environment)), strings.TrimSpace(body.Owner), strings.Join(body.Hosts, "\n"), strings.Join(body.Paths, "\n"), strings.Join(body.Blocked, "\n"), body.Speed, body.WindowFrom, body.WindowTo, nullIfZero(body.ServiceID)); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The limits could not be saved.", err)
			return
		}
		noteCheckRule(t.ID, t.ProjectID, userID, "change limits", "allowed", "")
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
	case step == "" && r.Method == http.MethodDelete:
		if _, err := execContext(`UPDATE check_targets SET removed_at = CURRENT_TIMESTAMP, proof = '', proof_until = NULL WHERE id = $1`, t.ID); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The site could not be removed.", err)
			return
		}
		noteCheckRule(t.ID, t.ProjectID, userID, "remove site", "allowed", "")
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
	case step == "prove" && r.Method == http.MethodPost:
		var body struct {
			Way    string `json:"way"`
			RepoID int    `json:"repo_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		t.ProofRepo = body.RepoID
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := proveTarget(ctx, t, body.Way); err != nil {
			noteCheckRule(t.ID, t.ProjectID, userID, "prove by "+body.Way, "refused", err.Error())
			writeAPIError(w, r, http.StatusConflict, err.Error(), nil)
			return
		}
		if _, err := execContext(`UPDATE check_targets SET proof=$2, proof_repo_id=$3, proof_at=CURRENT_TIMESTAMP, proof_until=CURRENT_TIMESTAMP + $4 * INTERVAL '1 day' WHERE id=$1`, t.ID, body.Way, nullIfZero(body.RepoID), targetProofDays); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The proof could not be saved.", err)
			return
		}
		noteCheckRule(t.ID, t.ProjectID, userID, "prove by "+body.Way, "allowed", "")
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
	case step == "api-file":
		apiFileHandler(w, r, userID, t)
	case step == "approvals" && r.Method == http.MethodPost:
		handleTargetApproval(w, r, userID, t)
	default:
		writeAPIError(w, r, http.StatusNotFound, "not found", nil)
	}
}

func visibleProjectNumber(userID, projectID int) bool {
	return projectID > 0 && vulnProjectVisibleToUser(userID, projectID)
}

// handleTargetApproval: {"reason"} asks for a production test, {"approval_id","approve"} answers one.
func handleTargetApproval(w http.ResponseWriter, r *http.Request, userID int, t checkTarget) {
	if _, ok := requireDevopsManager(w, r); !ok {
		return
	}
	var body struct {
		Reason     string `json:"reason"`
		ApprovalID int    `json:"approval_id"`
		Approve    bool   `json:"approve"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	if body.ApprovalID == 0 {
		if strings.TrimSpace(body.Reason) == "" {
			writeAPIError(w, r, http.StatusBadRequest, "Say why production must be tested.", nil)
			return
		}
		if _, err := execContext(`INSERT INTO check_approvals (target_id, requested_by, reason, expires_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP + $4 * INTERVAL '1 day')`, t.ID, userID, strings.TrimSpace(body.Reason), targetApprovalDays); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The request could not be saved.", err)
			return
		}
		noteCheckRule(t.ID, t.ProjectID, userID, "ask for a production test", "allowed", body.Reason)
		_ = writeJSONResponse(w, http.StatusCreated, map[string]any{"status": "ok"})
		return
	}
	requestedBy := 0
	if err := queryRowContext(`SELECT requested_by FROM check_approvals WHERE id=$1 AND target_id=$2 AND state='open' AND expires_at > CURRENT_TIMESTAMP`, body.ApprovalID, t.ID).Scan(&requestedBy); err != nil {
		writeAPIError(w, r, http.StatusNotFound, "This request is not open any more.", nil)
		return
	}
	if requestedBy == userID {
		noteCheckRule(t.ID, t.ProjectID, userID, "approve a production test", "refused", "own request")
		writeAPIError(w, r, http.StatusForbidden, "You asked for this test, so another person must decide.", nil)
		return
	}
	_, err := execContext(`INSERT INTO check_approval_votes (approval_id, user_id, approved) VALUES ($1,$2,$3) ON CONFLICT (approval_id, user_id) DO UPDATE SET approved = EXCLUDED.approved`, body.ApprovalID, userID, body.Approve)
	if err == nil && !body.Approve {
		_, err = execContext(`UPDATE check_approvals SET state='refused' WHERE id=$1`, body.ApprovalID)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Your answer could not be saved.", err)
		return
	}
	noteCheckRule(t.ID, t.ProjectID, userID, "approve a production test", map[bool]string{true: "allowed", false: "refused"}[body.Approve], "")
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}

type targetApproval struct {
	ID          int       `json:"id"`
	RequestedBy int       `json:"requested_by"`
	Requester   string    `json:"requester"`
	Reason      string    `json:"reason"`
	State       string    `json:"state"`
	Approvals   int       `json:"approvals"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func listTargetApprovals(targetID int) ([]targetApproval, error) {
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT a.id, a.requested_by, COALESCE(u.username,''), a.reason, CASE WHEN a.state='open' AND a.expires_at < CURRENT_TIMESTAMP THEN 'ended' ELSE a.state END,
		       (SELECT COUNT(*) FROM check_approval_votes v WHERE v.approval_id=a.id AND v.approved), a.created_at, a.expires_at
		FROM check_approvals a LEFT JOIN users u ON u.id=a.requested_by WHERE a.target_id=$1 ORDER BY a.id DESC LIMIT 20`, targetID)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []targetApproval{}
	for rows.Next() {
		var a targetApproval
		if err := rows.Scan(&a.ID, &a.RequestedBy, &a.Requester, &a.Reason, &a.State, &a.Approvals, &a.CreatedAt, &a.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

type checkRuleEvent struct {
	Person  string    `json:"person"`
	Action  string    `json:"action"`
	Outcome string    `json:"outcome"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

func listCheckRuleEvents(targetID int) ([]checkRuleEvent, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT COALESCE(u.username,''), e.action, e.outcome, e.reason, e.created_at FROM check_rule_events e LEFT JOIN users u ON u.id=e.user_id WHERE e.target_id=$1 ORDER BY e.id DESC LIMIT 50`, targetID)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []checkRuleEvent{}
	for rows.Next() {
		var e checkRuleEvent
		if err := rows.Scan(&e.Person, &e.Action, &e.Outcome, &e.Reason, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
