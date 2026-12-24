package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAssistantQuestionKeepsOnlySafeReferences(t *testing.T) {
	turns := []assistantTurn{}
	for i := 1; i <= 9; i++ {
		turns = append(turns, assistantTurn{Question: strings.Repeat("x", 600), Records: []assistantRef{{Kind: "change", ID: i}, {Kind: "change", ID: i}, {Kind: "user", ID: 1}, {Kind: "incident", ID: -1}}})
	}
	ask, problem := assistantQuestionFrom(copilotRequest{Query: " why? ", Record: &assistantRef{Kind: "secret", ID: 1}, History: turns})
	if problem != "" || ask.Record != nil || ask.Question != "why?" {
		t.Fatalf("got %+v %q", ask, problem)
	}
	if len(ask.Before) != assistantHistoryLimit || len(ask.Before[0]) != 500 || len(ask.Earlier) != assistantHistoryLimit || ask.Earlier[0].ID != 9 {
		t.Fatalf("history was not limited, or the latest record is not first: %+v", ask.Earlier)
	}
	for _, query := range []string{"  ", strings.Repeat("x", assistantQuestionLimit+1)} {
		if _, problem := assistantQuestionFrom(copilotRequest{Query: query}); problem == "" {
			t.Errorf("a question of %d characters should be refused", len(query))
		}
	}
}

func TestAssistantNeverActs(t *testing.T) {
	never := func(string, string) (string, string) {
		t.Error("the model must not be asked to act")
		return "", assistantOutcomeFailed
	}
	evidence := &assistantEvidence{}
	evidence.add(groundedCitation{Kind: "incident", ID: 1, Number: "INC0000001"}, "", "Open")
	for _, question := range []string{"approve this request", "Please close the incident", "can you delete this", "terraform apply prod", "Resolve INC0000030"} {
		if answer := answerAssistant(assistantQuestion{Question: question}, evidence, never, "", 30); answer.Mode != assistantModeRefused || len(answer.Statements) != 0 {
			t.Errorf("%q: %+v", question, answer)
		}
	}
	for _, question := range []string{"Who approved this?", "What should I check before approving?", "Did they close it?"} {
		if assistantActPattern.MatchString(question) {
			t.Errorf("%q only asks", question)
		}
	}
}

func TestAssistantSaysWhyThereIsNoWrittenAnswer(t *testing.T) {
	ask := assistantQuestion{Question: "Who owns this?", Record: &assistantRef{Kind: "incident", ID: 30}}
	evidence := func() *assistantEvidence {
		return gatherAssistantEvidence(ask, evalSources(assistantOneProjectAllEnvironments()))
	}
	never := func(string, string) (string, string) {
		t.Error("the model must not be called")
		return "", assistantOutcomeFailed
	}
	for blocked, want := range map[string]string{assistantOutcomeOff: "turned off", assistantOutcomeNoKey: "not set up", assistantOutcomeLimit: "your 5 written answers"} {
		answer := answerAssistant(ask, evidence(), never, blocked, 5)
		if answer.Mode != assistantModeEvidence || !strings.Contains(answer.Notice, want) || len(answer.Statements) == 0 {
			t.Errorf("%s: %+v", blocked, answer)
		}
	}
	for reply, outcome := range map[string]string{"": assistantOutcomeTimeout, "Sure! It is fine.": assistantOutcomeUnreadable, `{"statements":[{"text":"It is fine","refs":["E99"]}]}`: assistantOutcomeUncited} {
		answer := answerAssistant(ask, evidence(), func(string, string) (string, string) {
			if reply == "" {
				return "", assistantOutcomeTimeout
			}
			return reply, assistantOutcomeAnswered
		}, "", 5)
		if answer.Outcome != outcome || answer.Mode != assistantModeEvidence || !strings.Contains(answer.Notice, "unavailable right now") || strings.Contains(assistantReplyText(answer), "It is fine") {
			t.Errorf("%q: %+v", reply, answer)
		}
	}
}

func assistantOneProjectAllEnvironments() authzSubject {
	subject := assistantOneProjectSubject()
	subject.Grants[0].Environments = []string{"dev", "prod"}
	return subject
}

func TestAssistantRoutesNeedASession(t *testing.T) {
	for path, handler := range map[string]http.HandlerFunc{"/api/copilot": copilotHandler, "/api/copilot/feedback": assistantFeedbackHandler, "/api/copilot/brief": assistantBriefHandler, "/api/devops/assistant": assistantAdminHandler} {
		recorder := httptest.NewRecorder()
		method := http.MethodPost
		if path == "/api/devops/assistant" {
			method = http.MethodGet
		}
		handler(recorder, httptest.NewRequest(method, path, strings.NewReader("{}")))
		if recorder.Code != http.StatusUnauthorized && recorder.Code != http.StatusServiceUnavailable {
			t.Errorf("%s without a session: %d", path, recorder.Code)
		}
	}
}

// useTestSchema points DB at an empty schema of its own, so tables in the database are never touched.
// It needs a real Postgres in TEST_DATABASE_URL, as in the pull request checks.
func useTestSchema(t *testing.T, name string) {
	t.Helper()
	address := os.Getenv("TEST_DATABASE_URL")
	if address == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	admin, err := sql.Open("postgres", address)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`DROP SCHEMA IF EXISTS ` + name + ` CASCADE; CREATE SCHEMA ` + name); err != nil {
		t.Fatal(err)
	}
	joiner := "?"
	if strings.Contains(address, "?") {
		joiner = "&"
	}
	db, err := sql.Open("postgres", address+joiner+"search_path="+name)
	if err != nil {
		t.Fatal(err)
	}
	previous := DB
	DB = db
	t.Cleanup(func() {
		DB = previous
		_ = db.Close()
		_, _ = admin.Exec(`DROP SCHEMA IF EXISTS ` + name + ` CASCADE`)
		_ = admin.Close()
	})
}

func TestAssistantCallsAgainstPostgres(t *testing.T) {
	useTestSchema(t, "assistant_calls_test")
	migrateAssistantSchema()
	migrateAssistantSchema() // running it again changes nothing

	settings := loadAssistantSettings()
	if !settings.Enabled || settings.HourlyLimit != assistantDefaultHourlyLimit {
		t.Fatalf("settings before anyone saves them: %+v", settings)
	}
	for _, limit := range []int{12, 5} {
		if err := saveAssistantSettings(1, assistantSettings{Enabled: false, HourlyLimit: limit}); err != nil {
			t.Fatal(err)
		}
	}
	if settings = loadAssistantSettings(); settings.Enabled || settings.HourlyLimit != 5 {
		t.Fatalf("saved settings: %+v", settings)
	}

	// Twenty questions sent together may use the model exactly five times.
	ask := assistantQuestion{Question: "private question text", Task: "ask", Record: &assistantRef{Kind: "incident", ID: 30}}
	var wg sync.WaitGroup
	var lock sync.Mutex
	allowed, first := 0, 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, ok, err := startAssistantCall(7, ask, true, settings.HourlyLimit)
			if err != nil {
				t.Error(err)
			}
			lock.Lock()
			defer lock.Unlock()
			if ok {
				allowed++
				first = id
			}
		}()
	}
	wg.Wait()
	if allowed != 5 {
		t.Fatalf("%d calls were allowed, want 5", allowed)
	}
	if _, ok, err := startAssistantCall(8, ask, true, settings.HourlyLimit); err != nil || !ok {
		t.Fatalf("another person has their own limit: %v %v", ok, err)
	}

	// A refused question gives its place back.
	finishAssistantCall(first, assistantAnswer{Outcome: assistantOutcomeRefused}, time.Second)
	id, ok, err := startAssistantCall(7, ask, true, settings.HourlyLimit)
	if err != nil || !ok {
		t.Fatalf("the refused question still counts: %v %v", ok, err)
	}
	finishAssistantCall(id, assistantAnswer{Outcome: assistantOutcomeAnswered, Citations: []groundedCitation{{Number: "CHG0000020"}}}, 1500*time.Millisecond)

	if saved, err := saveAssistantFeedback(8, id, "useful", ""); err != nil || saved {
		t.Fatalf("someone else rated this answer: %v %v", saved, err)
	}
	for _, rating := range []string{"useful", "not_right"} {
		if saved, err := saveAssistantFeedback(7, id, rating, "Wrong change"); err != nil || !saved {
			t.Fatalf("feedback: %v %v", saved, err)
		}
	}
	weeks, err := listAssistantWeeks()
	if err != nil || len(weeks) != 1 {
		t.Fatalf("weeks: %+v %v", weeks, err)
	}
	if got := weeks[0]; got.Feature != "incident" || got.Questions != 22 || got.Written != 1 || got.People != 2 || got.Useful != 0 || got.NotRight != 1 {
		t.Fatalf("this week: %+v", got)
	}
	complaints, err := listAssistantComplaints()
	if err != nil || len(complaints) != 1 || complaints[0].Reason != "Wrong change" {
		t.Fatalf("complaints: %+v %v", complaints, err)
	}

	var row string
	if err := DB.QueryRowContext(context.Background(), `SELECT row_to_json(c)::text FROM assistant_calls c WHERE id = $1`, id).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(row, "CHG0000020") || !strings.Contains(row, "1500") || strings.Contains(row, "private question text") {
		t.Fatalf("stored call: %s", row)
	}
}
