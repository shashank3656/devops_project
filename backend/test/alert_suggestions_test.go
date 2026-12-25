package main

import (
	"strings"
	"testing"
	"time"
)

var alertDay = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

// alertRun is one alert a day, each lasting the given minutes. Zero means the end was not recorded.
func alertRun(serviceID int, fingerprint string, firstID int, minutes ...int) []alertPast {
	mine := 10
	out := []alertPast{}
	for i, lasted := range minutes {
		item := alertPast{EpisodeID: firstID + i, ServiceID: serviceID, Service: "orders", ProjectID: &mine, Environment: "dev", Fingerprint: fingerprint,
			Title: "High latency", Status: "resolved", StartedAt: alertDay.AddDate(0, 0, i*2)}
		if lasted > 0 {
			end := item.StartedAt.Add(time.Duration(lasted) * time.Minute)
			item.RecoveredAt = &end
		}
		out = append(out, item)
	}
	return out
}

func withIncident(item *alertPast, id int, status string, acted bool) {
	item.IncidentID, item.Acted = id, acted
	item.Incident = &requestIncident{ID: id, ProjectID: item.ProjectID, Environment: item.Environment, Status: status}
}

func oneSuggestion(t *testing.T, history []alertPast) alertSuggestion {
	t.Helper()
	all := suggestAlertChanges(history, nil, workspaceActor("editor", 10, []string{"dev"}))
	if len(all.Items) != 1 {
		t.Fatalf("want one suggestion, got %+v", all)
	}
	return all.Items[0]
}

func TestAlertSuggestionShowsItsEvidence(t *testing.T) {
	history := alertRun(1, "a", 40, 2, 3, 4, 2, 45, 0)
	withIncident(&history[0], 7, "closed", false)
	withIncident(&history[4], 8, "resolved", true)
	got := oneSuggestion(t, history)
	if got.Change != alertChangeWait || got.WaitMinutes != 5 || got.ID != 40 {
		t.Fatalf("the shortest wait that works is offered: %+v", got)
	}
	if got.Fired != 6 || got.Quieted != 4 || got.Missed != 0 || got.RecoveredAlone != 5 || got.Incidents != 2 || got.Acted != 1 || got.Unknown != 1 || got.Days != 11 {
		t.Fatalf("wrong counts: %+v", got)
	}
	if len(got.Past) != 6 || got.Past[0].Minutes != nil || got.Past[0].Quiet || got.Past[1].Outcome != "acted" || got.Past[5].Outcome != "alone" || !got.Past[5].Quiet {
		t.Fatalf("each past alert says what happened, newest first: %+v", got.Past)
	}
	if !strings.Contains(got.Text, "4 of the last 6 alerts") || !strings.Contains(got.Text, "5 minutes later") {
		t.Fatalf("the cost and the gain are both stated: %s", got.Text)
	}
}

func TestAlertSuggestionNeverHidesARealIncident(t *testing.T) {
	for name, change := range map[string]func(*alertPast){
		"somebody acted":       func(p *alertPast) { withIncident(p, 7, "closed", true) },
		"it is still open":     func(p *alertPast) { withIncident(p, 7, "investigating", false) },
		"it was a major one":   func(p *alertPast) { withIncident(p, 7, "closed", false); p.Major = true },
		"its incident is gone": func(p *alertPast) { p.IncidentID = 7 },
	} {
		history := alertRun(1, "a", 1, 2, 3, 2, 2, 2, 2, 2, 2, 2, 2, 2)
		change(&history[1])
		if all := suggestAlertChanges(history, nil, authzSubject{ReadAll: true}); len(all.Items) != 0 || all.KeptAsIs != 1 {
			t.Errorf("%s: a change that hides it was offered: %+v", name, all.Items)
		}
	}
	// A shorter wait is still offered when only a longer one would hide it.
	history := alertRun(1, "a", 1, 2, 2, 2, 2, 8)
	withIncident(&history[4], 7, "closed", true)
	if got := oneSuggestion(t, history); got.WaitMinutes != 5 {
		t.Fatalf("want a wait of 5 minutes: %+v", got)
	}
}

func TestAlertSuggestionNeedsHistory(t *testing.T) {
	few := alertRun(1, "few", 1, 2, 2, 2, 2)
	sudden := alertRun(1, "sudden", 20, 2, 2, 2, 2, 2, 2)
	for i := range sudden {
		sudden[i].StartedAt = alertDay.Add(time.Duration(i) * time.Hour)
	}
	unknown := alertRun(1, "unknown", 40, 0, 0, 0, 0, 0, 0)
	all := suggestAlertChanges(append(append(few, sudden...), unknown...), nil, authzSubject{ReadAll: true})
	if len(all.Items) != 0 || all.TooLittle != 2 || all.KeptAsIs != 1 || all.Alerts != 3 {
		t.Fatalf("too little history, or no known length, gives no suggestion: %+v", all)
	}
}

func TestAlertThatNeverNeededAnyoneBecomesANotice(t *testing.T) {
	history := alertRun(1, "a", 1, 90, 90, 90, 90, 90, 90, 90, 90, 90, 90)
	for i := range history {
		withIncident(&history[i], 100+i, "closed", false)
	}
	if got := oneSuggestion(t, history); got.Change != alertChangeNotice || got.Quieted != 10 || got.Acted != 0 {
		t.Fatalf("want a notice: %+v", got)
	}
}

func TestRejectedAlertSuggestionIsRemembered(t *testing.T) {
	history := alertRun(1, "a", 1, 2, 2, 2, 2, 2)
	said := []alertDecision{{ServiceID: 1, Fingerprint: "a", Change: alertChangeWait, Reason: "We need to know at once", By: "sample.person", At: alertDay}}
	all := suggestAlertChanges(history, said, workspaceActor("viewer", 10, []string{"dev"}))
	if len(all.Items) != 0 || len(all.Rejected) != 1 || all.Rejected[0].Rejected.Reason != "We need to know at once" {
		t.Fatalf("a rejected suggestion keeps its reason: %+v", all)
	}
	if all.Rejected[0].CanDecide {
		t.Fatal("a person who may only read cannot decide")
	}
	said[0].ServiceID = 2
	if again := suggestAlertChanges(history, said, authzSubject{}); len(again.Items) != 1 {
		t.Fatal("another service's decision does not count")
	}
}

func TestAlertHistoryKeepsToTheProject(t *testing.T) {
	viewer := workspaceActor("viewer", 10, []string{"dev"})
	item := alertRun(1, "a", 1, 2)[0]
	if !alertInScope(viewer, item, authzRead) || alertInScope(viewer, item, authzWrite) {
		t.Fatal("a viewer reads their own project and changes nothing")
	}
	other := 11
	item.ProjectID = &other
	if alertInScope(viewer, item, authzRead) {
		t.Fatal("another project's alerts are hidden")
	}
	item.ProjectID = nil
	if alertInScope(viewer, item, authzRead) {
		t.Fatal("an alert with no project is hidden from a project viewer")
	}
}

func TestAlertRecoveryTimeIsNotItsStartTime(t *testing.T) {
	events, err := parseAlertWebhookJSON([]byte(`{"version":"4","status":"resolved","alerts":[{"status":"resolved","labels":{"alertname":"High latency","service":"orders"},"startsAt":"2026-12-01T08:00:00Z","endsAt":"2026-12-01T08:07:00Z"}]}`))
	if err != nil || len(events) != 1 {
		t.Fatal(err)
	}
	if got := incomingAlertTime(events[0], false); !got.Equal(alertDay.Add(7 * time.Minute)) {
		t.Fatalf("recovered at %v", got)
	}
	if got := incomingAlertTime(events[0], true); !got.Equal(alertDay) {
		t.Fatalf("fired at %v", got)
	}
	events[0].EndsAt = time.Time{}
	if got := incomingAlertTime(events[0], false); !got.IsZero() {
		t.Fatal("a recovery with no end uses the time it was received")
	}
}

func TestAlertSuggestionWordingIsChecked(t *testing.T) {
	draft := alertSuggestionDraft(oneSuggestion(t, alertRun(1, "a", 40, 2, 3, 4, 2, 45)))
	if brief, ok := draft.read(`{"why":[{"text":"Waiting 5 more minutes would have kept 4 of 5 alerts quiet.","refs":["E1"]},{"text":"It would have kept 9 alerts quiet.","refs":["E1"]}]}`); !ok || len(brief.Sections[0].Statements) != 1 {
		t.Fatalf("a number that is not in the evidence is dropped: %+v", brief)
	}
	if _, ok := draft.read(`{"why":[{"text":"It would have kept 9 alerts quiet.","refs":["E1"]}]}`); ok {
		t.Fatal("nothing usable falls back to the rules")
	}
	if rules := draft.byRules(); len(rules.Sections[0].Statements) != 3 {
		t.Fatalf("the rules always have an answer: %+v", rules)
	}
}
