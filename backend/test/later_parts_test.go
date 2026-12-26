package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAttackRoutesNeedADoorAndASecondStep(t *testing.T) {
	door := problemView{ID: 1, ProjectID: 1, Title: "Login form", Part: "web", Severity: "high", Status: vulnLifeOpen, Internet: "yes"}
	inside := problemView{ID: 2, ProjectID: 1, Title: "SQL", Part: "code", Severity: "critical", Status: vulnLifeOpen, Internet: "unknown"}
	key := problemView{ID: 3, ProjectID: 1, Title: "AWS key", Part: "secret", Severity: "critical", Status: vulnLifeOpen, Internet: "yes"}
	got := findRoutes([]problemView{door, inside, key})
	if len(got) != 1 || len(got[0].Steps) != 3 || got[0].Steps[0].ID != 1 || got[0].Steps[2].ID != 3 || !strings.Contains(got[0].Words, "possible, not proven") {
		t.Fatalf("%+v", got)
	}
	other, dev, fixed, small := inside, inside, inside, inside
	other.ProjectID, dev.DevOnly, fixed.Status, small.Severity = 2, true, vulnLifeFixed, "low"
	for name, items := range map[string][]problemView{"no door": {inside, key}, "another project": {door, other}, "only for development": {door, dev}, "fixed": {door, fixed}, "small": {door, small}, "one problem": {door}} {
		if got := findRoutes(items); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTerraformDifferences(t *testing.T) {
	code := []codeResource{
		{Kind: "server", ID: "i-1", Address: "aws_instance.web", Type: "t3.small"}, {Kind: "server", ID: "i-gone", Address: "aws_instance.old"},
		{Kind: "disk", ID: "vol-1", Part: true}, {Kind: "database", ID: "arn:db", Address: "aws_db_instance.main", Type: "db.t3.micro"}, {Kind: "disk", ID: "vol-2", Address: "aws_ebs_volume.data", SizeGB: 10}, {Kind: "bucket", ID: "b"}}
	live := []liveResource{
		{Number: 1, Kind: "server", ID: "i-1", Type: "t3.large"}, {Kind: "server", ID: "i-gone", Gone: true}, {Kind: "disk", ID: "vol-1", SizeGB: 8}, {Kind: "database", ID: "ARN:db", Type: "db.t3.micro postgres"},
		{Kind: "disk", ID: "vol-2", SizeGB: 20}, {Kind: "server", ID: "i-hand", Name: "made by hand"}, {Kind: "server", ID: "i-group", Group: true}, {Kind: "snapshot", ID: "snap-1"}}
	words := []string{}
	for _, d := range compareTerraform(code, live) {
		words = append(words, d.State+" "+d.ID)
	}
	if got := strings.Join(words, "|"); got != "missing i-gone|changed i-1|changed vol-2|not_in_code i-hand" {
		t.Error(got)
	}
}

func TestOnlyProvenFactsGiveAYes(t *testing.T) {
	controls := []auditControl{
		{ID: "a", State: controlProven, Proof: "3 of 3.", claim: "Everyone does.", keywords: []string{"mfa"}},
		{ID: "b", State: controlGap, Proof: "Only 1 of 4.", keywords: []string{"backup"}},
		{ID: "c", State: controlUnknown, Proof: "No record.", keywords: []string{"incident"}},
	}
	got := answerQuestions("1. Do you use MFA?\n\n- Are backups made?\nHow do you handle an incident?\nWhere is your office?\nok", controls)
	if len(got) != 4 || got[0].Question != "Do you use MFA?" || got[0].Answer != "Yes. Everyone does." || !strings.HasPrefix(got[1].Answer, "Not fully. Only 1 of 4.") {
		t.Fatalf("%+v", got)
	}
	for _, one := range got[2:] {
		if one.State != controlUnknown || strings.HasPrefix(one.Answer, "Yes") {
			t.Errorf("a claim without proof: %+v", one)
		}
	}
	c := auditControl{}
	if c.share(0, 0, "x", nil); c.State != controlUnknown {
		t.Error("nothing counted must be unknown")
	}
}

func TestPolicyRulesKnowTimeAndRisk(t *testing.T) {
	rego := "deny[msg] {\n input.environment == \"prod\"\n input.risk != \"low\"\n input.hour >= 18\n msg := \"No risky release after 18:00\"\n}"
	input := func(hour, risk string) map[string]any {
		return map[string]any{"environment": "prod", "hour": hour, "risk": risk}
	}
	if got := evaluateRegoDeny(rego, input("19", "high")); len(got) != 1 {
		t.Errorf("late and risky: %v", got)
	}
	for _, fine := range []map[string]any{input("9", "high"), input("19", "low"), {"environment": "prod", "risk": "high"}} {
		if got := evaluateRegoDeny(rego, fine); len(got) != 0 {
			t.Errorf("%v: %v", fine, got)
		}
	}
}

func fakeLinear(t *testing.T) *[]string {
	t.Helper()
	asked := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body.Variables)
		*asked = append(*asked, string(raw))
		switch {
		case r.Header.Get("Authorization") != "test-value":
			w.WriteHeader(http.StatusUnauthorized)
		case strings.Contains(body.Query, "issueCreate"):
			_, _ = w.Write([]byte(`{"data":{"issueCreate":{"success":true,"issue":{"id":"id-1","identifier":"SHOP-7","url":"https://linear.app/shop/issue/SHOP-7"}}}}`))
		default:
			_, _ = w.Write([]byte(`{"data":{"issueArchive":{"success":true}}}`))
		}
	}))
	before := linearAddress
	linearAddress = server.URL
	t.Cleanup(func() { linearAddress = before; server.Close() })
	t.Setenv("LINEAR_API_KEY", "test-value")
	t.Setenv("LINEAR_TEAM_ID", "team-1")
	return asked
}

func TestTicketsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "flow_tickets_test")
	asked := fakeLinear(t)
	person := addPerson(t, "ticket.one", "ticket-one-pass-1", "devops")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Ticket shop', 'TICKETSHOP') RETURNING id`)
	event := platformEvent{ID: 5, Kind: eventRelease, ProjectID: project, Service: "shop", Title: "Release failed: prices", Link: "/changes/4", RecordID: 4}
	if _, _, err := makeFlowTicket(event, 0); err == nil {
		t.Error("a ticket without a person")
	}
	words, id, err := makeFlowTicket(event, person)
	if err != nil || id == 0 || !strings.Contains(words, "SHOP-7") || !strings.Contains((*asked)[0], "team-1") {
		t.Fatalf("%q %d %v %v", words, id, err, *asked)
	}
	if words, again, err := makeFlowTicket(event, person); err != nil || again != 0 || !strings.Contains(words, "already a ticket") || len(*asked) != 1 {
		t.Errorf("a second ticket: %q %v", words, err)
	}
	if err := takeBackTicket(id, person); err != nil || readOne[int](t, `SELECT COUNT(*) FROM flow_tickets`) != 0 {
		t.Errorf("the ticket was not taken back: %v", err)
	}
	t.Setenv("LINEAR_API_KEY", "wrong")
	if _, _, err := makeFlowTicket(event, person); err == nil || readOne[int](t, `SELECT COUNT(*) FROM flow_tickets`) != 0 {
		t.Error("a refused ticket must not block the next try")
	}
	t.Setenv("LINEAR_API_KEY", "")
	if _, _, err := makeFlowTicket(event, person); err == nil || !strings.Contains(err.Error(), "No ticket tool") {
		t.Errorf("%v", err)
	}
}

func TestAuditFactsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "audit_facts")
	for _, c := range listAuditControls() {
		if c.Proof == "This could not be counted." || c.State == "" {
			t.Errorf("%s can't be counted", c.ID)
		}
		if (c.State == controlProven) != (c.ID == "activity_record") {
			t.Errorf("%s in an empty portal: %s", c.ID, c.State)
		}
	}
	person := addPerson(t, "audit.old", "audit-old-pass-1", "devops")
	accountFact := func() string {
		for _, c := range listAuditControls() {
			if c.ID == "unused_accounts" {
				return c.State
			}
		}
		return ""
	}
	mustExec(t, `UPDATE users SET verified = TRUE WHERE id = $1`, person)
	if got := accountFact(); got != controlUnknown {
		t.Errorf("an account whose last use is not recorded: %s", got)
	}
	peopleSeen.Lock()
	peopleSeen.people = nil // Other tests use the same numbers.
	peopleSeen.Unlock()
	token, err := signSessionToken(person)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateToken(token); err != nil {
		t.Fatal(err)
	}
	if got := accountFact(); got != controlProven {
		t.Errorf("the only account was used today: %s", got)
	}
	if readOne[int](t, `SELECT COUNT(*) FROM users WHERE id = $1 AND last_seen_at IS NOT NULL`, person) != 1 {
		t.Error("the last use was not saved")
	}
	mustExec(t, `UPDATE users SET last_seen_at = $2 WHERE id = $1`, person, time.Now().AddDate(0, 0, -100))
	unused, _, err := listUnusedAccounts()
	if err != nil || len(unused) != 1 || unused[0].Username != "audit.old" {
		t.Errorf("%+v %v", unused, err)
	}
	if got := accountFact(); got != controlGap {
		t.Errorf("an account without use for 100 days: %s", got)
	}
	if status, _ := postJSON(auditControlsHandler, http.MethodGet, "/api/devops/evidence/controls", token, "192.0.2.4", nil); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("a person without rights: %d", status)
	}
}

func TestTerraformCompareAgainstPostgres(t *testing.T) {
	useFullSchema(t, "terraform_compare")
	boss := addPerson(t, "terra.boss", "terra-boss-pass-1", "admin")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Terra shop', 'TERRASHOP') RETURNING id`)
	account := readOne[int](t, `INSERT INTO cloud_accounts (provider, account_id, display_name, project_id, status) VALUES ('aws', '111122223333', 'Shop', $1, 'connected') RETURNING id`, project)
	token, err := signSessionToken(boss)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(id int) (int, map[string]any) {
		return postJSON(terraformCompareHandler, http.MethodPost, "/api/devops/terraform-compare", token, "192.0.2.5", map[string]any{"account_id": id, "items": []codeResource{{Kind: "server", ID: "i-1", Address: "aws_instance.web"}}})
	}
	if status, _ := ask(account); status != http.StatusConflict {
		t.Errorf("an account that was never read: %d", status)
	}
	mustExec(t, `INSERT INTO cloud_reads (cloud_account_id, state, created_by, finished_at) VALUES ($1, 'done', $2, NOW())`, account, boss)
	if status, body := ask(account); status != http.StatusOK || body["total"] != float64(1) {
		t.Errorf("%d %v", status, body)
	}
	if status, _ := ask(account + 100); status != http.StatusNotFound {
		t.Errorf("another account: %d", status)
	}
}
