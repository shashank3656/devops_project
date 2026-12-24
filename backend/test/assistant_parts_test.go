package main

import (
	"strings"
	"testing"
	"time"
)

func sectionText(sections []briefSection, key string) string {
	return briefText(assistantBrief{Sections: sections}, key)
}

func TestReviewDraftByRules(t *testing.T) {
	draft := briefFor(t, "review", 30, nil)
	brief := draft.byRules()
	for _, section := range brief.Sections {
		for _, statement := range section.Statements {
			if len(statement.Citations) == 0 || statement.Citations[0].Href == "" {
				t.Errorf("%s has no link: %s", section.Key, statement.Text)
			}
		}
	}
	for key, want := range map[string]string{"impact": impactUnknown, "timeline": "Acknowledged after 4 minutes.", "suspected": "Suspected", "actions": "CHG0000020"} {
		if got := briefText(brief, key); !strings.Contains(got, want) {
			t.Errorf("%s: missing %q in %s", key, want, got)
		}
	}
	// Nobody who worked on it is named, and nothing from a project out of reach is used.
	if all := briefText(brief, ""); strings.Contains(all, "sam.p") || strings.Contains(all, evalSecret) {
		t.Errorf("named a person or a hidden record:\n%s", all)
	}
}

func TestStatedImpact(t *testing.T) {
	for note, want := range map[string]string{
		"Card payments failed for 40 customers. Looking now.": "Card payments failed for 40 customers",
		"Users were unable to log in":                         "Users were unable to log in",
		"Customer impact unknown so far.":                     "",
		"How many customers are affected?":                    "",
		"Restarted the pool.":                                 "",
	} {
		if got := statedImpact(requestIncident{Notes: note}, nil); got != want {
			t.Errorf("%q gave %q, want %q", note, got, want)
		}
	}
}

func TestReviewDraftChecksTheModel(t *testing.T) {
	draft := briefFor(t, "review", 30, nil)
	change := refTo(t, draft, "CHG0000020")
	owner := refTo(t, draft, "Owner:")
	raw := `{"impact":[{"text":"500 customers were hit.","refs":["` + change + `"]}],
		"slowed":[{"text":"{person1} caused the delay.","refs":["` + owner + `"]},{"text":"It took 99 hours.","refs":["` + owner + `"]}],
		"actions":[{"text":"Add a test for CHG0000020 before release.","refs":["` + change + `"]}]}`
	brief, ok := draft.read(raw)
	if !ok {
		t.Fatal("a usable statement was refused")
	}
	if got := briefText(brief, "impact"); got != impactUnknown {
		t.Errorf("the model changed the impact: %s", got)
	}
	if got := briefText(brief, "slowed"); strings.Contains(got, "delay") || strings.Contains(got, "99") {
		t.Errorf("kept blame or an invented number: %s", got)
	}
	if got := briefText(brief, "actions"); got != "Add a test for CHG0000020 before release." {
		t.Errorf("actions: %s", got)
	}
	if _, ok := draft.read(`{"actions":[{"text":"Buy more servers","refs":["E999"]}]}`); ok {
		t.Error("a reply with nothing to trace counted as written")
	}
	if strings.Contains(draft.content(), "sam.p") {
		t.Error("a name was sent to the model")
	}
}

func TestReviewTemplateLeavesImpactUnknown(t *testing.T) {
	if got := buildIncidentReview(requestIncident{ID: 3, Summary: "checkout 5xx", Status: "open"}).ImpactSummary; !strings.HasPrefix(got, impactUnknown) {
		t.Errorf("impact: %s", got)
	}
}

func handoverSample() handoverView {
	collected := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	return handoverView{ID: 5, TeamName: "Payments", CollectedAt: &collected,
		Items: []handoverItemView{
			{SourceType: "change", SourceID: 9, SourceRef: "CHG0000009", Title: "Upgrade the queue", State: "scheduled", Section: "upcoming_risk", Href: "/changes/9"},
			{SourceType: "incident", SourceID: 8, SourceRef: "INC0000008", Title: "Refunds are slow", State: "open", OwnerName: "dana.lee@example.com", Section: "open_work", Href: "/incidents/8"},
			{SourceType: "incident", SourceID: 7, SourceRef: "INC0000007", Title: "Checkout is down", State: "investigating", OwnerName: "Unknown", Critical: true, Section: "open_work", Href: "/incidents/7"},
		},
		Actions: []handoverActionView{{Title: "Renew the certificate", Status: "open", Carried: true}, {Title: "Old task", Status: "done"}},
		Delta:   &handoverDeltaView{Removed: []handoverItemView{{SourceRef: "INC0000006", Title: "Login errors", Href: "/incidents/6"}}, Changed: []handoverDeltaChange{{SourceRef: "INC0000008", Title: "Refunds are slow", Before: "open · Unknown", After: "mitigating · dana.lee@example.com"}}},
	}
}

func TestHandoverDraft(t *testing.T) {
	sections := handoverSuggestion(handoverSample()).byRules().Sections
	open := sectionText(sections, "open")
	if !strings.HasPrefix(open, "Critical: Checkout is down.") || !strings.Contains(open, "No owner is recorded.") || !strings.Contains(open, "Owner: dana.lee.") {
		t.Errorf("open work:\n%s", open)
	}
	for key, want := range map[string]string{"changed": "No longer open: Login errors.\nRefunds are slow changed: now mitigating.", "risks": "Upgrade the queue. State: scheduled.", "actions": "Carried over and not finished: Renew the certificate."} {
		if got := sectionText(sections, key); !strings.Contains(got, want) {
			t.Errorf("%s: missing %q in\n%s", key, want, got)
		}
	}
	if all := sectionText(sections, ""); strings.Contains(all, "@example.com") || strings.Contains(all, "Old task") {
		t.Errorf("showed an address or finished work:\n%s", all)
	}
}

func TestPartialHandoverIsNeverQuiet(t *testing.T) {
	row := handoverView{ID: 5, TeamName: "Payments", CollectedAt: &time.Time{}, MissingSections: []string{"Open incidents could not be read."}}
	brief := handoverSuggestion(row).byRules()
	all := briefText(brief, "")
	if brief.Sections[0].Key != "missing" || !strings.Contains(all, "Open incidents could not be read") || strings.Contains(all, "no open work") {
		t.Errorf("partial pack:\n%s", all)
	}
	row.MissingSections = nil
	if got := briefText(handoverSuggestion(row).byRules(), "open"); !strings.Contains(got, "no open work was found") {
		t.Errorf("a complete, empty pack: %s", got)
	}
}

func TestAwaySummary(t *testing.T) {
	mine, other := 10, 11
	since := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	later, before := since.Add(time.Hour), since.Add(-time.Hour)
	facts := awayFacts{Since: since,
		Incidents: []requestIncident{
			{ID: 1, ProjectID: &mine, Summary: "Checkout is down", Status: "open", Severity: "p1", Environment: "prod", CreatedAt: later, UpdatedAt: later},
			{ID: 2, ProjectID: &other, Summary: evalSecret, Status: "open", Environment: "prod", CreatedAt: later, UpdatedAt: later},
			{ID: 3, ProjectID: &mine, Summary: "Old news", Status: "open", Environment: "prod", CreatedAt: before, UpdatedAt: before},
		},
		Changes: []changeRequestRecord{{ID: 4, ProjectID: &mine, Service: "checkout", Environment: "prod", Title: "Bigger pool", Status: "closed", CreatedAt: later}},
	}
	draft, changed := awaySuggestion(facts, briefSubject(), 0)
	text := briefText(draft.byRules(), "")
	if !changed || !strings.Contains(text, "Checkout is down") || !strings.Contains(text, "checkout was released to prod") || strings.Contains(text, evalSecret) || strings.Contains(text, "Old news") {
		t.Errorf("changed %v:\n%s", changed, text)
	}
	if _, changed := awaySuggestion(facts, briefSubject(), other); changed {
		t.Error("the project scope was ignored")
	}
	draft, changed = awaySuggestion(awayFacts{Since: since}, briefSubject(), 0)
	if text := briefText(draft.byRules(), ""); changed || strings.Count(text, "\n") != 0 || !strings.Contains(text, "Nothing changed") {
		t.Errorf("quiet: %v %q", changed, text)
	}
	draft, _ = awaySuggestion(awayFacts{Since: since, Failed: []string{"incidents"}}, briefSubject(), 0)
	if text := briefText(draft.byRules(), ""); strings.Contains(text, "Nothing changed") || !strings.Contains(text, "could not be loaded: incidents") {
		t.Errorf("a failed source read as quiet: %q", text)
	}
}

func TestKnowledgeAccessAndMatches(t *testing.T) {
	mine, other := 10, 11
	at := func(project *int, summary string) *requestIncident {
		return &requestIncident{ID: 70 + *project, ProjectID: project, Service: "checkout", Environment: "prod", Summary: summary, Category: "software"}
	}
	id := 1
	items := []knowledgeArticle{
		{ID: 1, Title: "From a problem", Published: true},
		{ID: 2, Title: "Card payments fail", Published: true, IncidentID: &id, incident: at(&mine, "Card payments fail")},
		{ID: 3, Title: "Hidden", Published: true, IncidentID: &id, incident: at(&other, "Card payments fail")},
		{ID: 4, Title: "Draft", IncidentID: &id, incident: at(&mine, "Card payments fail")},
		{ID: 5, Title: "Incident deleted", Published: true, IncidentID: &id},
	}
	seen := visibleKnowledge(briefSubject(), items)
	if len(seen) != 2 || seen[0].ID != 1 || seen[1].ID != 2 {
		t.Fatalf("a viewer sees %+v", seen)
	}
	open := requestIncident{ID: 1, Service: "checkout", Environment: "prod", Summary: "Card payments are failing", Category: "software"}
	if found := matchKnowledge(open, items); len(found) != 2 || found[0].Why == "" {
		t.Errorf("matches: %+v", found)
	}
	if found := matchKnowledge(requestIncident{ID: 1, Service: "search", Summary: "Slow results"}, items); len(found) != 0 {
		t.Errorf("an unrelated incident matched %+v", found)
	}
}

func TestKnowledgeDraftNamesNobody(t *testing.T) {
	draft := briefFor(t, "review", 34, nil)
	title, body := knowledgeDraft(requestIncident{ID: 34, IncidentNumber: "INC0000034", Service: "checkout", Environment: "prod", Summary: "Pool ran out"}, draft, nil)
	if title != "checkout: Pool ran out" || !strings.Contains(body, "Source incident: INC0000034") || strings.Contains(body, "{person") || !strings.Contains(body, "Not confirmed.") {
		t.Errorf("%s\n%s", title, body)
	}
}
