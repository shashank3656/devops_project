package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A solved incident already holds the steps of a runbook. The draft is made of what was written down, and each step
// names the record that it comes from. Nothing is saved until a person has read it and presses Save.

const (
	runbookDraftFewest = 2
	runbookDraftMost   = 15
	aPerson            = "a person"
)

type draftSource struct {
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`
	Title string    `json:"title"`
	Text  string    `json:"text"`
}

type draftStep struct {
	Text   string `json:"text"`
	Source int    `json:"source"` // the place in the list of sources
}

type runbookDraft struct {
	Title string      `json:"title"`
	Steps []draftStep `json:"steps"`
}

// peopleWords finds the names of people. Short names could be ordinary words, so they are matched only with an @.
func peopleWords(names []string) *regexp.Regexp {
	parts := []string{}
	for _, name := range names {
		if name = strings.TrimSpace(name); name == "" || strings.EqualFold(name, "admin") || strings.EqualFold(name, "system") {
			continue
		}
		at := "@?"
		if len(name) < 4 {
			at = "@"
		}
		parts = append(parts, at+regexp.QuoteMeta(name))
	}
	if len(parts) == 0 {
		return nil
	}
	slices.SortFunc(parts, func(a, b string) int { return len(b) - len(a) })
	return regexp.MustCompile(`(?i)(^|[^\w.-])(?:` + strings.Join(parts, "|") + `)($|[^\w-])`)
}

func withoutPeople(text string, names *regexp.Regexp) string {
	text = costAIEmailPattern.ReplaceAllString(maskSecrets(text), aPerson)
	if names == nil {
		return text
	}
	// Twice, because two names next to each other share the space between them.
	return names.ReplaceAllString(names.ReplaceAllString(text, "${1}"+aPerson+"${2}"), "${1}"+aPerson+"${2}")
}

// draftSources keeps the records that say what somebody did or found.
func draftSources(timeline []incidentTimelineEntry, names *regexp.Regexp) []draftSource {
	out := []draftSource{}
	for _, e := range timeline {
		if !slices.Contains([]string{"change", "note", "audit", "resolve", "rollback", "gate"}, e.Kind) {
			continue
		}
		if e.Kind == "audit" && strings.TrimSpace(e.Detail) == "" {
			continue
		}
		one := draftSource{At: e.At, Kind: e.Kind, Title: cutText(withoutPeople(e.Title, names), 200), Text: cutText(strings.Join(strings.Fields(withoutPeople(e.Detail, names)), " "), 500)}
		if !slices.ContainsFunc(out, func(s draftSource) bool { return s.Title == one.Title && s.Text == one.Text }) {
			out = append(out, one)
		}
	}
	return out
}

// recordedSteps lists what was written down, in its order. It is used without a model.
func recordedSteps(sources []draftSource) []draftStep {
	out := []draftStep{}
	for i, s := range sources {
		if len(out) == runbookDraftMost {
			break
		}
		text := firstNonEmpty(s.Text, s.Title)
		if s.Kind != "note" && s.Text != "" {
			text = s.Title + ": " + s.Text
		}
		out = append(out, draftStep{text, i})
	}
	return out
}

func checkRunbookDraft(d *runbookDraft, sources int) error {
	if strings.TrimSpace(d.Title) == "" || len(d.Title) > 200 || len(d.Steps) == 0 || len(d.Steps) > runbookDraftMost {
		return errors.New("a part is missing or too long")
	}
	for _, s := range d.Steps {
		if strings.TrimSpace(s.Text) == "" || len(s.Text) > 500 || strings.Contains(s.Text, "\n") || s.Source < 0 || s.Source >= sources {
			return errors.New("a step is empty, too long, or has no source")
		}
	}
	return nil
}

func namesOfPeople() ([]string, error) {
	out := []string{}
	err := eachRow(`SELECT username FROM users`, nil, func(scan func(...any) error) error {
		name := ""
		if err := scan(&name); err != nil {
			return err
		}
		out = append(out, name)
		return nil
	})
	return out, err
}

// handleRunbookDraft: GET makes a draft, POST saves it or throws it away.
func handleRunbookDraft(w http.ResponseWriter, r *http.Request, userID int, item requestIncident) {
	if !devopsUserIsManager(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only a DevOps manager can write runbooks.", nil)
		return
	}
	project := valueOf(item.ProjectID)
	if project <= 0 {
		writeAPIError(w, r, http.StatusConflict, "This incident has no project, and a runbook needs one. Set the project first.", nil)
		return
	}
	if incidentIsActive(item.Status) {
		writeAPIError(w, r, http.StatusConflict, "Finish the incident first. Then the draft holds every step.", nil)
		return
	}
	switch r.Method {
	case http.MethodGet:
		serveRunbookDraft(w, r, userID, item, project)
	case http.MethodPost:
		saveRunbookDraft(w, r, userID, item, project)
	default:
		writeMethodNotAllowed(w, r, http.MethodGet, http.MethodPost)
	}
}

func serveRunbookDraft(w http.ResponseWriter, r *http.Request, userID int, item requestIncident, project int) {
	names, err := namesOfPeople()
	if err != nil {
		// Without the names they can't be taken out, so there is no draft.
		writeAPIError(w, r, http.StatusInternalServerError, "The draft could not be made. Try again.", err)
		return
	}
	hide := peopleWords(names)
	sources := draftSources(incidentPageTimeline(item, nil), hide)
	service := incidentServiceKey(item)
	books := []map[string]any{}
	for _, book := range matchRunbooksForService(&project, service) {
		if service != "" && strings.EqualFold(strings.TrimSpace(book.Service), service) {
			books = append(books, map[string]any{"id": book.ID, "title": book.Title, "content": book.Content})
		}
	}
	answer := map[string]any{"status": "ok", "sources": sources, "existing": books, "service": service}
	if len(sources) < runbookDraftFewest {
		answer["too_few"] = true
		_ = writeJSONResponse(w, http.StatusOK, answer)
		return
	}
	draft := runbookDraft{Title: cutText("Runbook: "+withoutPeople(firstNonEmpty(item.Summary, service, "incident"), hide), 200), Steps: recordedSteps(sources)}
	if copilotModelReady() {
		better := runbookDraft{}
		numbered := make([]map[string]any, len(sources))
		for i, s := range sources {
			numbered[i] = map[string]any{"source": i, "kind": s.Kind, "title": s.Title, "text": s.Text}
		}
		raw, err := json.Marshal(numbered)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The draft could not be made. Try again.", err)
			return
		}
		outcome := askModelForm(aiReliability, userID, "runbook draft", fmt.Sprintf(`Write a runbook that helps the next person solve the same problem. "data" lists what people did and found during one incident, in order. Use only that. Leave out what did not help. Each step is one action in one sentence and names the number of the record it comes from. At most %d steps. Form: {"title":"","steps":[{"text":"","source":0}]}.`, runbookDraftMost),
			map[string]any{"incident": withoutPeople(item.Summary, hide), "service": service}, []modelData{{"what was recorded", string(raw)}}, &better, func() error { return checkRunbookDraft(&better, len(sources)) })
		if answer["note"] = aiNote(outcome); outcome == assistantOutcomeAnswered {
			draft, answer["ai"] = better, true
		}
	} else {
		answer["note"] = "No AI model is connected, so these are the recorded steps in their order."
	}
	answer["draft"] = draft
	_ = writeJSONResponse(w, http.StatusOK, answer)
}

func saveRunbookDraft(w http.ResponseWriter, r *http.Request, userID int, item requestIncident, project int) {
	var body struct {
		ThrowAway bool   `json:"throw_away"`
		Title     string `json:"title"`
		Content   string `json:"content"`
		RunbookID int    `json:"runbook_id"` // empty makes a new one
		Changed   bool   `json:"changed"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The runbook could not be read.", nil)
		return
	}
	record := strconv.Itoa(item.ID)
	if body.ThrowAway {
		countHelperChoice(helperRunbook, "thrown_away", record, project, userID)
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
		return
	}
	if strings.TrimSpace(body.Title) == "" || len(body.Title) > 200 || strings.TrimSpace(body.Content) == "" {
		writeAPIError(w, r, http.StatusBadRequest, "Give the runbook a title and at least one step.", nil)
		return
	}
	if len(findSecrets(body.Content)) > 0 {
		writeAPIError(w, r, http.StatusBadRequest, "The text holds a password or a key. Take it out first.", nil)
		return
	}
	var book *projectRunbook
	var err error
	action := "project_runbook_create"
	if body.RunbookID > 0 {
		old := matchRunbooksForService(&project, incidentServiceKey(item))
		at := slices.IndexFunc(old, func(b projectRunbook) bool { return b.ID == body.RunbookID })
		if at < 0 {
			writeAPIError(w, r, http.StatusNotFound, "This runbook was not found.", nil)
			return
		}
		action = "project_runbook_update"
		book, err = updateProjectRunbook(body.RunbookID, old[at].Service, body.Title, body.Content, old[at].LinkURL)
	} else {
		book, err = createProjectRunbook(project, incidentServiceKey(item), body.Title, body.Content, "", &userID)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The runbook could not be saved. Try again.", err)
		return
	}
	AppendAuditLog(&userID, action, "project_runbook", strconv.Itoa(book.ID), "From incident "+firstNonEmpty(item.IncidentNumber, formatIncidentNumber(item.ID)))
	choice := "saved"
	if body.Changed {
		choice = "changed"
	}
	countHelperChoice(helperRunbook, choice, record, project, userID)
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "id": book.ID})
}
