package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

// The page for each role shows a few numbers that matter to that role. Each number comes from one query on what the
// person may see. A number that can't be read is empty, and the page says "Unknown".

type roleNumber struct {
	Label  string `json:"label"`
	Value  *int   `json:"value"`
	Before *int   `json:"before"` // the seven days before that
	Link   string `json:"link"`
	Bad    bool   `json:"bad"` // more is worse
	Money  bool   `json:"money"`
	Unit   string `json:"unit"`
}

type roleView struct {
	ID      string       `json:"id"`
	Label   string       `json:"label"`
	Numbers []roleNumber `json:"numbers"`
	Next    []roleStep   `json:"next"`
}

type roleStep struct {
	Text string `json:"text"`
	Link string `json:"link"`
}

const inProjects = `project_id = ANY(string_to_array($1, ',')::int[])`

// countBoth reads a number now and the same number for the week before, in one query with two answers.
func countBoth(query, projects string) (*int, *int) {
	now, before := 0, 0
	if err := queryRowContext(query, projects).Scan(&now, &before); err != nil {
		return nil, nil
	}
	return &now, &before
}

func countOne(query, projects string) *int {
	n := 0
	if err := queryRowContext(query, projects).Scan(&n); err != nil {
		return nil
	}
	return &n
}

func weekly(column string) (string, string) {
	return `COUNT(*) FILTER (WHERE ` + column + ` > CURRENT_TIMESTAMP - INTERVAL '7 days')`, `COUNT(*) FILTER (WHERE ` + column + ` <= CURRENT_TIMESTAMP - INTERVAL '7 days' AND ` + column + ` > CURRENT_TIMESTAMP - INTERVAL '14 days')`
}

func perWeek(table, column, where, projects string) (*int, *int) {
	now, before := weekly(column)
	return countBoth(`SELECT `+now+`, `+before+` FROM `+table+` WHERE `+inProjects+` AND `+where, projects)
}

func buildRoleViews(userID int, grants sectionGrants) []roleView {
	projects := joinNumbers(visibleProjectIDsForUser(userID))
	releases, releasesBefore := perWeek("change_requests", "updated_at", "status IN ('implemented','resolved','closed','monitoring')", projects)
	failed, failedBefore := perWeek("change_requests", "updated_at", "status = 'failed'", projects)
	incidents, incidentsBefore := perWeek("request_incidents", "created_at", "TRUE", projects)
	openIncidents := countOne(`SELECT COUNT(*) FROM request_incidents WHERE `+inProjects+` AND status NOT IN ('resolved','closed')`, projects)
	noOwner := countOne(`SELECT COUNT(*) FROM request_incidents WHERE `+inProjects+` AND status NOT IN ('resolved','closed') AND owner_user_id IS NULL`, projects)
	waiting := countOne(`SELECT COUNT(*) FROM flow_runs WHERE `+inProjects+` AND state = 'waiting'`, projects)
	runs, runsBefore := perWeek("flow_runs", "created_at", "state = 'done'", projects)
	failures, failuresBefore := perWeek("k8s_failure_records", "created_at", "TRUE", projects)

	release := roleNumber{Label: "Releases this week", Value: releases, Before: releasesBefore, Link: "/promotions"}
	broken := roleNumber{Label: "Failed releases this week", Value: failed, Before: failedBefore, Link: "/changes", Bad: true}
	opened := roleNumber{Label: "New incidents this week", Value: incidents, Before: incidentsBefore, Link: "/incidents", Bad: true}
	open := roleNumber{Label: "Open incidents", Value: openIncidents, Link: "/incidents", Bad: true}
	unowned := roleNumber{Label: "Open incidents without an owner", Value: noOwner, Link: "/incidents", Bad: true}
	flowsWaiting := roleNumber{Label: "Workflows that wait for approval", Value: waiting, Link: "/workflows", Bad: true}
	flowsDone := roleNumber{Label: "Workflows finished this week", Value: runs, Before: runsBefore, Link: "/workflows"}

	var urgent, late, fixed, fixedBefore, possible, proven, paid *int
	if grants.Security {
		urgent = countOne(`SELECT COUNT(*) FROM vuln_findings WHERE `+inProjects+` AND lifecycle IN ('open','acknowledged','in_remediation') AND priority IN ('urgent','high')`, projects)
		late = countOne(`SELECT COUNT(*) FROM vuln_findings WHERE `+inProjects+` AND lifecycle IN ('open','acknowledged','in_remediation') AND due_at < CURRENT_TIMESTAMP`, projects)
		now, before := weekly("e.created_at")
		fixed, fixedBefore = countBoth(`SELECT `+now+`, `+before+` FROM vuln_finding_events e JOIN vuln_findings f ON f.id = e.finding_id WHERE f.`+inProjects+` AND e.kind IN ('verified')`, projects)
	}
	currency := "USD"
	if grants.Cost {
		accounts := listVisibleCostCloudAccounts(userID)
		if savings, err := loadSavings(accounts, 0); err == nil && len(accounts) > 0 {
			a, b := int(bestSavings(savings, possibleSaving)), int(bestSavings(savings, func(s savingView) *float64 { return s.Proven }))
			possible, proven = &a, &b
		}
		if lines, unit, err := loadBill(accountIDs(accounts), time.Now().UTC().AddDate(0, 0, -40)); err == nil {
			if bill := summarizeBill(lines, unit, time.Now().UTC()); bill.Known {
				total := int(bill.Total)
				paid, currency = &total, bill.Currency
			}
		}
	}
	serious := roleNumber{Label: "Serious weaknesses open", Value: urgent, Link: "/security/check", Bad: true}
	overdue := roleNumber{Label: "Weaknesses past their date", Value: late, Link: "/security/vulnerabilities", Bad: true}
	closed := roleNumber{Label: "Weaknesses fixed this week", Value: fixed, Before: fixedBefore, Link: "/security/vulnerabilities"}
	bill := roleNumber{Label: "Cloud bill, last 30 days", Value: paid, Link: "/cost/cut", Bad: true, Money: true, Unit: currency}
	could := roleNumber{Label: "Possible savings a month", Value: possible, Link: "/cost/cut", Money: true, Unit: currency}
	saved := roleNumber{Label: "Savings proven on the bill, a month", Value: proven, Link: "/cost/cut", Money: true, Unit: currency}
	k8s := roleNumber{Label: "Kubernetes failures this week", Value: failures, Before: failuresBefore, Link: "/k8s-failures", Bad: true}

	views := []roleView{
		{ID: "management", Label: "Management", Numbers: []roleNumber{opened, broken, serious, bill, saved, flowsDone}},
		{ID: "leads", Label: "Engineering leads", Numbers: []roleNumber{release, broken, unowned, serious, flowsWaiting}},
		{ID: "devops", Label: "DevOps", Numbers: []roleNumber{release, broken, k8s, flowsWaiting, could}},
		{ID: "sre", Label: "Reliability", Numbers: []roleNumber{open, unowned, opened, k8s, flowsWaiting}},
		{ID: "security", Label: "Security", Numbers: []roleNumber{serious, overdue, closed}},
		{ID: "finance", Label: "Finance", Numbers: []roleNumber{bill, could, saved}},
	}
	views = slices.DeleteFunc(views, func(v roleView) bool {
		return (v.ID == "security" && !grants.Security) || (v.ID == "finance" && !grants.Cost)
	})
	for i := range views {
		views[i].Numbers = slices.DeleteFunc(views[i].Numbers, func(n roleNumber) bool {
			hidden := !grants.Security && strings.HasPrefix(n.Link, "/security") || !grants.Cost && strings.HasPrefix(n.Link, "/cost")
			return hidden
		})
		views[i].Next = nextRoleSteps(views[i].Numbers)
	}
	return views
}

// nextRoleSteps names at most three things to do now, taken from the numbers themselves.
func nextRoleSteps(numbers []roleNumber) []roleStep {
	words := map[string]string{
		"Workflows that wait for approval": "Approve or refuse %d waiting workflows.", "Open incidents without an owner": "Give %d open incidents an owner.", "Weaknesses past their date": "Plan %d weaknesses that are past their date.",
		"Serious weaknesses open": "Look at %d serious weaknesses.", "Failed releases this week": "Find out why %d releases failed.",
	}
	out := []roleStep{}
	for _, n := range numbers {
		if text, ok := words[n.Label]; ok && n.Value != nil && *n.Value > 0 && len(out) < 3 {
			out = append(out, roleStep{fmt.Sprintf(text, *n.Value), n.Link})
		}
	}
	return out
}

// weeklyBrief is short: this week next to the week before, and what to do now. Without any known number there is none.
func weeklyBrief(view roleView) string {
	parts := []string{}
	for _, n := range view.Numbers {
		if n.Value == nil {
			continue
		}
		text := fmt.Sprintf("%s: %d", n.Label, *n.Value)
		if n.Money {
			text += " " + n.Unit
		}
		if n.Before != nil {
			text += fmt.Sprintf(" (the week before: %d)", *n.Before)
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return ""
	}
	text := strings.Join(parts, ". ") + "."
	for _, step := range view.Next {
		text += " " + step.Text
	}
	return text
}

// sendWeeklyBrief sends each manager one brief on Monday morning, with only what that manager may see.
func sendWeeklyBrief(now time.Time) {
	if now.Weekday() != time.Monday || now.Hour() != 7 || now.Minute() > 4 {
		return
	}
	for _, id := range maintenanceDevopsManagerIDs() {
		user, err := GetUserByID(id)
		if err != nil || user == nil {
			continue
		}
		views := buildRoleViews(id, sectionGrantsForUser(user))
		at := slices.IndexFunc(views, func(v roleView) bool { return v.ID == "management" })
		if at < 0 {
			continue
		}
		if text := weeklyBrief(views[at]); text != "" {
			if err := dispatchOpsNotification(fmt.Sprintf("weekly-brief|%d|%s", id, now.Format(time.DateOnly)), "weekly_brief", "Your week in short", text+" Open Team overview for more.", nil, nil, []int{id}, nil); err != nil {
				log.Printf("[Brief] the weekly brief was not sent: %v", err)
			}
		}
	}
}

func roleHomeHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	user, err := GetUserByID(userID)
	if err != nil || user == nil {
		writeAPIError(w, r, http.StatusUnauthorized, "user not found", err)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "roles": buildRoleViews(userID, sectionGrantsForUser(user))})
}

// ---- connections that belong to the server itself ----

func localAddress(address string) bool {
	return address == "" || strings.Contains(address, "://localhost") || strings.Contains(address, "://127.0.0.1")
}

// addressProblem says which address is still a local one on a live site. Jira and sign-in can't send people back to it.
func liveAddressProblem() string {
	if !isProductionRuntime() {
		return ""
	}
	missing := []string{}
	if localAddress(jiraOAuthRedirectURL()) {
		missing = append(missing, "NEXT_PUBLIC_API_URL (the address of the API)")
	}
	if localAddress(DevOpsFrontendURL) {
		missing = append(missing, "DEVOPS_FRONTEND_URL (the address of this portal)")
	}
	if len(missing) == 0 {
		return ""
	}
	return "Set " + strings.Join(missing, " and ") + " on the server. Until then, Jira and links in messages point to a local address."
}

func serverConnectionFamily() integrationFamily {
	settings := &integrationAction{Label: "Open Assistant settings", Href: "/assistant-settings"}
	yes := func(ok bool, detail, missing string) (string, string) {
		if ok {
			return "ok", detail
		}
		return "not_connected", missing
	}
	connectors := []integrationConnector{}
	add := func(id, name string, ok bool, good, missing string, action *integrationAction) {
		state, detail := yes(ok, good, missing)
		connectors = append(connectors, integrationConnector{ID: id, Name: name, State: state, Source: "Server", Detail: detail, Action: action})
	}
	add("ai-model", "AI model", copilotModelReady(), "A model is connected.", "No model is connected. Fixed rules still work. The owner sets COPILOT_API_KEY on the server.", settings)
	add("github-app", "GitHub App", gitHubAppReady(), "The app is set up.", "The app is not set up. The owner sets the GITHUB_APP values on the server.", &integrationAction{Label: "Open settings", Href: "/security/check/setup"})
	add("secret-key", "Key for saved secrets", masterKeyReady(), "Saved secrets are locked with their own key.", "The owner sets SECRET_MASTER_KEY on the server before anyone saves a secret.", nil)
	add("email", "Email", strings.TrimSpace(os.Getenv("SMTP_HOST")) != "", "Email is set up.", "No email is sent. The owner sets SMTP_HOST on the server.", nil)
	problem := liveAddressProblem()
	add("addresses", "Addresses of this site", problem == "", "The addresses are set.", problem, nil)
	states := []string{}
	for _, c := range connectors {
		states = append(states, c.State)
	}
	return integrationFamily{ID: "server", Label: "OpsTrellis server", Source: "Server", State: integrationFamilyState(states...), Connectors: connectors}
}

func cloudReadFamily(userID int) integrationFamily {
	action := &integrationAction{Label: "Open Cut my cloud cost", Href: "/cost/cut"}
	out := integrationFamily{ID: "cloud-read", Label: "Cloud accounts", Source: "AWS", State: "not_connected", Action: action, Connectors: []integrationConnector{}}
	views, err := loadCutAccounts(userID, listVisibleCostCloudAccounts(userID))
	if err != nil {
		out.State, out.Detail = "failed", "The accounts could not be loaded."
		return out
	}
	states := []string{}
	for _, v := range views {
		c := integrationConnector{ID: fmt.Sprintf("cloud-%d", v.ID), Name: v.Name, Source: "AWS", LastSuccessAt: v.ReadAt, Action: action, State: integrationCollectionState(v.ReadAt != nil, v.State == "failed", false, v.ReadAt, 48), Detail: v.Problem}
		states = append(states, c.State)
		out.Connectors = append(out.Connectors, c)
	}
	if len(states) > 0 {
		out.State = integrationFamilyState(states...)
	} else {
		out.Detail = "Not connected."
	}
	return out
}
