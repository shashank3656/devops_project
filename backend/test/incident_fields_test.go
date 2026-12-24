package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIncidentFieldRulesExplainWhatIsWrong(t *testing.T) {
	bad := []struct{ field, value, want string }{
		{"request_id", "4", "cannot be edited"},
		{"summary", "  ", "cannot be empty"},
		{"severity", "urgent", "P1 to P4"},
		{"status", "resolved", "Use Resolve"},
		{"status", "closed", "Use Resolve"},
		{"status", "monitoring", "from the list"},
		{"escalation_level", "ceo", "from the list"},
		{"owner_user_id", "abc", "not valid"},
		{"conference_url", "javascript:alert(1)", "https://"},
		{"conference_url", "meet.example.com", "https://"},
		{"summary", strings.Repeat("x", 501), "too long"},
	}
	for _, c := range bad {
		if got := checkIncidentField(c.field, c.value); !strings.Contains(got, c.want) {
			t.Errorf("%s=%q: got %q, want it to mention %q", c.field, c.value, got, c.want)
		}
	}
	for field, value := range map[string]string{"severity": "p2", "status": "in_progress", "owner_user_id": "", "notes": "", "conference_url": "https://meet.example.com/a", "major": "true"} {
		if got := checkIncidentField(field, value); got != "" {
			t.Errorf("%s=%q should be allowed, got %q", field, value, got)
		}
	}
}

func TestIncidentEditsNeverOverwriteSomeoneElse(t *testing.T) {
	stored := map[string]string{"severity": "high", "summary": "Checkout is slow", "owner_user_id": "7", "status": "open"}

	next, conflicts := planIncidentFields(stored, map[string]incidentFieldChange{"severity": {From: "p2", To: "p1"}})
	if len(conflicts) != 0 || next["severity"] != "critical" {
		t.Fatalf("an edit based on the stored value should save: %v %v", next, conflicts)
	}
	next, conflicts = planIncidentFields(stored, map[string]incidentFieldChange{"severity": {From: "p3", To: "p1"}, "summary": {From: "Checkout is slow", To: "Checkout is down"}})
	if len(conflicts) != 1 || conflicts[0].Field != "severity" || conflicts[0].Current != "high" {
		t.Fatalf("an edit based on an old value must be reported: %v %v", next, conflicts)
	}
	next, conflicts = planIncidentFields(stored, map[string]incidentFieldChange{"owner_user_id": {From: "3", To: "7"}, "status": {From: "new", To: "new"}})
	if len(next) != 0 || len(conflicts) != 0 {
		t.Fatalf("a change that is already in place is neither saved nor a conflict: %v %v", next, conflicts)
	}
}

func TestIncidentOwnerStaysInTheAssignmentGroup(t *testing.T) {
	members := map[string]map[string]bool{"1": {"7": true}, "2": {"8": true}}
	next := map[string]string{"owner_user_id": "8"}
	if got := applyIncidentAssignment(map[string]string{"team_id": "1", "owner_user_id": "7"}, next, members); !strings.Contains(got, "from the assignment group") {
		t.Fatalf("got %q", got)
	}
	if got := applyIncidentAssignment(map[string]string{}, map[string]string{"owner_user_id": "8"}, members); !strings.Contains(got, "before an owner") {
		t.Fatalf("got %q", got)
	}
	next = map[string]string{"team_id": "2"}
	if got := applyIncidentAssignment(map[string]string{"team_id": "1", "owner_user_id": "7"}, next, members); got != "" {
		t.Fatalf("got %q", got)
	}
	if owner, changed := next["owner_user_id"]; !changed || owner != "" {
		t.Fatalf("an owner outside the new group is cleared: %v", next)
	}
	next = map[string]string{"category": "network"}
	_ = applyIncidentAssignment(map[string]string{"category": "software", "subcategory": "os"}, next, members)
	if sub, changed := next["subcategory"]; !changed || sub != "" {
		t.Fatalf("a new category clears the old subcategory: %v", next)
	}
	if got := applyIncidentAssignment(map[string]string{"status": "draft"}, map[string]string{"status": "open"}, members); !strings.Contains(got, "summary") {
		t.Fatalf("a draft without a summary cannot be submitted, got %q", got)
	}
}

func TestIncidentHistoryNamesTheChangeWithoutCopyingText(t *testing.T) {
	before := map[string]string{"severity": "high", "owner_user_id": "7", "notes": "old secret", "status": "open"}
	after := map[string]string{"severity": "critical", "owner_user_id": "", "notes": "token=abc", "status": "investigating"}
	got := describeIncidentFields(before, after, map[string]string{"owner_user_id:7": "priya"})
	if got != "Description changed; Owner: priya → none; Priority: P2 → P1; State: New → In progress" {
		t.Fatalf("got %q", got)
	}
	if name := incidentPersonName("priya.k@example.com"); name != "priya.k" {
		t.Fatalf("an address was shown: %q", name)
	}
}

func TestIncidentAuditWording(t *testing.T) {
	if title, detail := incidentAuditWording("request_incident_resolve", "resolved"); title != "Resolved" || detail != "" {
		t.Fatalf("got %q %q", title, detail)
	}
	if title, _ := incidentAuditWording("request_incident_similar_dismiss", "similar incident 4"); title != "" {
		t.Fatalf("hiding a match is not part of the incident story: %q", title)
	}
	if title, detail := incidentAuditWording("auto_rollback_blocked", "freeze"); title != "Auto rollback blocked" || detail != "freeze" {
		t.Fatalf("got %q %q", title, detail)
	}
}

func TestIncidentTimelineRecoveryNoteHasNoGuessedAuthor(t *testing.T) {
	item := requestIncident{ID: 4, Status: "open", Summary: "Slow", StatusNote: "Looking into it", OwnerUsername: "priya", CreatedAt: time.Now().Add(-time.Hour), UpdatedAt: time.Now()}
	for _, entry := range buildIncidentTimeline(item, nil) {
		if entry.Actor == "priya" {
			t.Fatalf("the owner did not necessarily do this: %+v", entry)
		}
	}
}

func TestIncidentReleasesAroundTheIncident(t *testing.T) {
	start := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	linked := 9
	item := requestIncident{Service: "checkout", Environment: "prod", Status: "resolved", CreatedAt: start, UpdatedAt: start.Add(2 * time.Hour), SuspectedChangeID: &linked}
	change := func(id int, service string, after time.Duration, released bool) changeRequestRecord {
		at := start.Add(after)
		out := changeRequestRecord{ID: id, Service: service, Environment: "prod", CreatedAt: at, Title: "Update"}
		if released {
			out.WatchStartedAt = &at
		}
		return out
	}
	got := incidentReleaseEntries(item, []changeRequestRecord{
		change(1, "checkout", -time.Hour, true), change(2, "checkout", time.Hour, false), change(3, "search", -time.Hour, true),
		change(4, "checkout", -30*time.Hour, true), change(5, "checkout", 5*time.Hour, true), change(9, "checkout", -time.Minute, true),
	})
	if len(got) != 2 || !strings.HasPrefix(got[0].Title, "Released") || !strings.HasPrefix(got[1].Title, "Change opened") {
		t.Fatalf("got %+v", got)
	}
}

func TestIncidentRunbooksForTheServiceComeFirst(t *testing.T) {
	got := rankIncidentRunbooks([]projectRunbook{{ID: 1, Service: "search"}, {ID: 2, Service: "Checkout"}}, "checkout")
	if got[0].ID != 2 || len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestReviewVersionCheck(t *testing.T) {
	at := time.Date(2026, 3, 1, 12, 0, 0, 123456000, time.UTC)
	stored := sql.NullTime{Time: at, Valid: true}
	for _, c := range []struct {
		stored sql.NullTime
		seen   string
		same   bool
	}{{stored, at.Format(time.RFC3339Nano), true}, {stored, "", false}, {stored, at.Add(time.Second).Format(time.RFC3339Nano), false}, {sql.NullTime{}, "", true}, {sql.NullTime{}, at.Format(time.RFC3339Nano), false}} {
		if got := samePostmortemVersion(c.stored, c.seen); got != c.same {
			t.Errorf("%v seen %q: got %v", c.stored, c.seen, got)
		}
	}
}

// Runs against a real Postgres when TEST_DATABASE_URL is set, as in the pull request checks.
func TestIncidentEditsAgainstPostgres(t *testing.T) {
	address := os.Getenv("TEST_DATABASE_URL")
	if address == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	// Everything lives in its own schema, so tables in the database are never touched.
	admin, err := sql.Open("postgres", address)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`DROP SCHEMA IF EXISTS incident_fields_test CASCADE; CREATE SCHEMA incident_fields_test`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = admin.Exec(`DROP SCHEMA IF EXISTS incident_fields_test CASCADE`)
		_ = admin.Close()
	}()
	joiner := "?"
	if strings.Contains(address, "?") {
		joiner = "&"
	}
	db, err := sql.Open("postgres", address+joiner+"search_path=incident_fields_test")
	if err != nil {
		t.Fatal(err)
	}
	previous := DB
	DB = db
	defer func() { DB = previous; _ = db.Close() }()
	for _, statement := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT)`,
		`CREATE TABLE request_incidents (id INTEGER PRIMARY KEY, summary TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '', severity VARCHAR(20) NOT NULL DEFAULT 'medium',
			status VARCHAR(30) NOT NULL DEFAULT 'open', escalation_level VARCHAR(30) NOT NULL DEFAULT 'monitoring', team_id INTEGER, owner_user_id INTEGER,
			major BOOLEAN NOT NULL DEFAULT FALSE, status_note TEXT NOT NULL DEFAULT '', updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE incident_itsm (incident_id INTEGER PRIMARY KEY, caller_user_id INTEGER, category VARCHAR(80) NOT NULL DEFAULT '', subcategory VARCHAR(80) NOT NULL DEFAULT '',
			parent_incident_id INTEGER, conference_url TEXT NOT NULL DEFAULT '', conference_notes TEXT NOT NULL DEFAULT '', updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE incident_postmortems (id SERIAL PRIMARY KEY, incident_id INTEGER NOT NULL UNIQUE, request_id INTEGER, project_id INTEGER, status VARCHAR(20) NOT NULL DEFAULT 'draft',
			impact_summary TEXT NOT NULL DEFAULT '', root_cause TEXT NOT NULL DEFAULT '', detection_summary TEXT NOT NULL DEFAULT '', mitigation_summary TEXT NOT NULL DEFAULT '',
			corrective_actions TEXT NOT NULL DEFAULT '', follow_up_owner_user_id INTEGER, review_notes TEXT NOT NULL DEFAULT '', updated_by INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`INSERT INTO users VALUES (7, 'priya')`,
		`INSERT INTO request_incidents (id, summary, severity) VALUES (1, 'Slow', 'high')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	read := func() map[string]string {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		values, err := readIncidentFieldsForUpdate(context.Background(), tx, 1)
		if err != nil {
			t.Fatal(err)
		}
		return values
	}
	assignment := incidentAssignment{members: map[string]map[string]bool{"3": {"7": true}}}

	_, after, _, reason, err := saveIncidentFields(1, map[string]incidentFieldChange{
		"team_id": {To: "3"}, "owner_user_id": {To: "7"}, "major": {From: "false", To: "true"}, "category": {To: "network"}, "conference_url": {To: "https://meet.example.com"},
	}, assignment)
	if err != nil || reason != "" || len(after) != 5 {
		t.Fatalf("save failed: %v %q %v", err, reason, after)
	}
	got := read()
	if got["team_id"] != "3" || got["owner_user_id"] != "7" || got["major"] != "true" || got["category"] != "network" || got["conference_url"] == "" || got["summary"] != "Slow" {
		t.Fatalf("stored %v", got)
	}
	if _, _, _, _, err = saveIncidentFields(1, map[string]incidentFieldChange{"owner_user_id": {From: "7", To: ""}}, assignment); err != nil || read()["owner_user_id"] != "" {
		t.Fatalf("an owner can be cleared: %v", err)
	}

	// Many people save the same field from the same starting point. Exactly one wins.
	var wg sync.WaitGroup
	var lock sync.Mutex
	saved, refused := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, _, conflicts, _, err := saveIncidentFields(1, map[string]incidentFieldChange{"summary": {From: "Slow", To: "Slow, seen by " + string(rune('A'+n))}}, assignment)
			lock.Lock()
			defer lock.Unlock()
			if err == nil {
				saved++
			} else if errors.Is(err, errIncidentFieldsConflict) && len(conflicts) == 1 {
				refused++
			}
		}(i)
	}
	wg.Wait()
	if saved != 1 || refused != 7 {
		t.Fatalf("saved %d, refused %d; want 1 and 7", saved, refused)
	}

	// A review for an incident with no request, saved by two people from the same version.
	none := ""
	first, err := upsertIncidentPostmortem(requestIncident{ID: 1}, "draft", "Impact", "", "", "", "", nil, "", 7, &none)
	if err != nil || first == nil {
		t.Fatalf("review: %v", err)
	}
	version := first.UpdatedAt.Format(time.RFC3339Nano)
	if _, err = upsertIncidentPostmortem(requestIncident{ID: 1}, "draft", "Second", "", "", "", "", nil, "", 7, &version); err != nil {
		t.Fatalf("second save: %v", err)
	}
	if _, err = upsertIncidentPostmortem(requestIncident{ID: 1}, "draft", "Stale", "", "", "", "", nil, "", 7, &version); !errors.Is(err, errPostmortemChanged) {
		t.Fatalf("a stale review must be refused, got %v", err)
	}
	if _, err = upsertIncidentPostmortem(requestIncident{ID: 1}, "draft", "Stale", "", "", "", "", nil, "", 7, &none); !errors.Is(err, errPostmortemChanged) {
		t.Fatalf("a review started elsewhere must be noticed, got %v", err)
	}
}
