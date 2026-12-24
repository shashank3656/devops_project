package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Drafts made of named parts: the post-incident review (SHA-87), the shift handover, and what
// changed while a person was away (SHA-84). Rules write every part from the records. When written
// summaries are on, a model may word a part again, and code checks each statement against its facts.

const (
	assistantTaskReview   = "review_draft"
	assistantTaskHandover = "handover_draft"
	assistantTaskAway     = "away_summary"

	partStatementLimit = 5
	slowAcknowledge    = 15 * time.Minute
)

type briefPart struct {
	Key   string
	Title string
	Ask   string // what a model is asked to write here; empty keeps the part to rules
	Rules []assistantStatement
	Fixed bool // always shown exactly as the rules wrote it
}

func (d *briefDraft) partsPrompt() string {
	shape, asks := map[string]any{}, []string{}
	for _, part := range d.Parts {
		if part.Ask != "" && !part.Fixed {
			shape[part.Key] = []map[string]any{{"text": "...", "refs": []string{"E1"}}}
			asks = append(asks, part.Key+": "+part.Ask)
		}
	}
	return d.Intro + briefPromptRules + " Never name a person as the cause of anything. Shape: " + mustJSON(shape) +
		". Write at most 4 statements of one plain sentence in each list, and leave a list empty when no fact fits it. " + strings.Join(asks, " ")
}

func (d *briefDraft) partsByRules() []briefSection {
	out := []briefSection{}
	for _, part := range d.Parts {
		// A copy, so the names put in later never reach what a model is given.
		statements := append([]assistantStatement{}, part.Rules...)
		out = append(out, briefSection{Key: part.Key, Title: part.Title, Statements: statements})
	}
	return out
}

// readParts keeps the statements that can be traced to their facts. A part with none falls back to rules.
func (d *briefDraft) readParts(raw string) ([]briefSection, bool) {
	var reply map[string][]briefItem
	if json.Unmarshal([]byte(raw), &reply) != nil {
		return nil, false
	}
	index := indexAssistantFacts(d.Evidence)
	written := false
	out := d.partsByRules()
	for i, part := range d.Parts {
		if part.Fixed || part.Ask == "" {
			continue
		}
		statements := []assistantStatement{}
		for _, item := range reply[part.Key] {
			text, facts, ok := index.trace(item.Text, item.Refs)
			if !ok || !numbersMatch(text, facts) || len(statements) >= partStatementLimit {
				continue
			}
			blames := assistantCausePattern.MatchString(text) || assistantBlamePattern.MatchString(text)
			confirmed := slices.ContainsFunc(facts, func(fact assistantFact) bool { return fact.Confirmed })
			if blames && (!confirmed || personMarker.MatchString(text)) {
				continue
			}
			statements = append(statements, cited(text, citationsOf(facts)...))
		}
		if len(statements) > 0 {
			written = true
			out[i].Statements = statements
		}
	}
	return out, written
}

// ---- post-incident review

var (
	statedImpactPattern  = regexp.MustCompile(`(?i)\b(impact(ed)?|affected|outage for|unable to|could ?n[o']t|can ?n[o']t|failed for)\b`)
	statedImpactSubject  = regexp.MustCompile(`(?i)\b(users?|customers?|clients?|people|orders?|payments?|checkouts?|logins?|visitors?|sessions?|requests?)\b`)
	unknownImpactPattern = regexp.MustCompile(`(?i)\b(unknown|not known|unclear|no idea|which|what|how many)\b|\?`)
	helpedPattern        = regexp.MustCompile(`(?i)\b(rolled back|roll(ing)? back|rollback|restarted|scaled|reverted|fixed|recovered|resolved|raised the|disabled|failed over)\b`)
	textSentence         = regexp.MustCompile(`[^.!?\n]+[.!?]*`)
)

const impactUnknown = "Unknown. No record states the impact."

// statedImpact returns the sentence in which somebody wrote down who was affected, or nothing.
func statedImpact(incident requestIncident, timeline []incidentTimelineEntry) string {
	texts := []string{incident.StatusNote, incident.Notes}
	for _, entry := range timeline {
		if entry.Kind == "note" {
			texts = append(texts, entry.Detail)
		}
	}
	for _, text := range texts {
		for _, sentence := range textSentence.FindAllString(text, -1) {
			if statedImpactPattern.MatchString(sentence) && statedImpactSubject.MatchString(sentence) && !unknownImpactPattern.MatchString(sentence) {
				if safe := assistantText(sentence); safe != assistantWithheldText {
					return strings.TrimSuffix(safe, ".")
				}
			}
		}
	}
	return ""
}

func durationWords(span time.Duration) string {
	if minutes := int(span / time.Minute); minutes < 60 {
		return countLabel(max(minutes, 1), "minute", "minutes")
	}
	hours, minutes := int(span/time.Hour), int(span%time.Hour/time.Minute)
	if hours >= 48 {
		return countLabel(hours/24, "day", "days")
	}
	if minutes == 0 {
		return countLabel(hours, "hour", "hours")
	}
	return countLabel(hours, "hour", "hours") + " " + countLabel(minutes, "minute", "minutes")
}

func incidentReviewSuggestion(item requestIncident, catalog groundedCatalog, sources assistantSources, related assistantRelated) *briefDraft {
	evidence := &assistantEvidence{}
	evidence.addIncident(item, catalog, sources, related)
	open := incidentCitation(item)
	evidence.Open = &open
	place := open
	place.Href += "#timeline"
	service := firstNonEmpty(open.Service, "this service")
	draft := &briefDraft{Task: assistantTaskReview, Evidence: evidence,
		Intro: "You draft a blameless post-incident review for a person to correct. Describe what happened to the system, never who is at fault."}
	say := func(list *[]assistantStatement, cite groundedCitation, text string) {
		if len(*list) < partStatementLimit {
			*list = append(*list, cited(text, cite))
		}
	}
	readable := func(entry incidentTimelineEntry) bool {
		text := entry.Title + " " + entry.Detail
		return assistantText(text) != assistantWithheldText && !namesHiddenRecord(text, catalog, sources.Subject)
	}

	impact := []assistantStatement{}
	seen := []incidentTimelineEntry{}
	for _, entry := range related.timeline {
		if readable(entry) {
			seen = append(seen, entry)
		}
	}
	shown := item
	if namesHiddenRecord(item.Notes+" "+item.StatusNote, catalog, sources.Subject) {
		shown.Notes, shown.StatusNote = "", ""
	}
	if stated := statedImpact(shown, seen); stated != "" {
		say(&impact, open, "The records say: “"+stated+"”.")
	} else {
		say(&impact, open, impactUnknown)
	}

	timeline, slowed, helped, actions := []assistantStatement{}, []assistantStatement{}, []assistantStatement{}, []assistantStatement{}
	say(&timeline, place, "Started at "+assistantTime(item.CreatedAt)+".")
	pages, acknowledged, finished := 0, time.Duration(0), time.Duration(0)
	for _, entry := range seen {
		after := entry.At.Sub(item.CreatedAt)
		switch {
		case entry.Kind == "page":
			pages++
		case entry.Kind == "ack" && acknowledged == 0 && after > 0:
			acknowledged = after
		case finished == 0 && after > 0 && (entry.Kind == "resolve" || entry.Title == incidentAuditTitles["request_incident_close"]):
			finished = after
		}
	}
	if acknowledged > 0 {
		say(&timeline, place, "Acknowledged after "+durationWords(acknowledged)+".")
	} else {
		say(&timeline, place, "No acknowledgement is recorded.")
	}
	if pages > 0 {
		say(&timeline, place, "On-call was paged "+countLabel(pages, "time", "times")+".")
	}
	if finished > 0 {
		say(&timeline, place, "Finished after "+durationWords(finished)+".")
	} else if !incidentIsActive(item.Status) {
		say(&timeline, place, "The time it finished is not recorded.")
	}

	suspected := []assistantStatement{}
	for _, fact := range evidence.Facts {
		if fact.Confirmed && fact.Cite.Number == open.Number {
			say(&suspected, fact.Cite, fact.Text)
		}
	}
	if evidence.Suspect != nil {
		say(&suspected, evidence.Suspect.Cite, evidence.Suspect.Text)
	}
	if len(suspected) == 0 {
		say(&suspected, open, "No cause and no suspected change is recorded.")
	}

	if note := assistantText(recoveryNoteText(shown)); note != "" && note != assistantWithheldText && !incidentIsActive(item.Status) {
		say(&helped, open, "Recovery note: “"+strings.TrimSuffix(note, ".")+"”.")
	}
	for _, entry := range seen {
		if entry.Kind == "note" && helpedPattern.MatchString(entry.Detail) && !noteWorsePattern.MatchString(entry.Detail) && strings.TrimSpace(entry.Detail) != strings.TrimSpace(item.StatusNote) {
			say(&helped, place, "Note at "+assistantTime(entry.At)+": “"+strings.TrimSuffix(assistantText(entry.Detail), ".")+"”.")
		}
	}

	if acknowledged > slowAcknowledge {
		say(&slowed, place, "It took "+durationWords(acknowledged)+" for anyone to acknowledge it.")
		say(&actions, place, "Check the paging rule for "+service+".")
	}
	if strings.TrimSpace(item.OwnerUsername) == "" {
		say(&slowed, open, "No owner is recorded on the incident.")
	}
	if first, _ := conflictingNotes(slices.DeleteFunc(slices.Clone(seen), func(entry incidentTimelineEntry) bool { return entry.Kind != "note" })); first != nil {
		say(&slowed, place, "Notes written close together disagreed about whether it had recovered.")
		say(&actions, place, "Agree one signal that shows "+service+" has recovered.")
	}
	if open.Service != "" && !slices.ContainsFunc(evidence.Facts, func(fact assistantFact) bool { return fact.Cite.Kind == "runbook" }) {
		say(&slowed, open, "No runbook you can open covers "+service+".")
		say(&actions, open, "Write a runbook for "+service+".")
	}
	if len(evidence.ruledOut) > 0 {
		say(&slowed, open, countLabel(len(evidence.ruledOut), "change was", "changes were")+" checked and marked as not the cause.")
	}
	if evidence.Suspect != nil {
		say(&actions, evidence.Suspect.Cite, "Check whether a test before release would have caught "+evidence.Suspect.Cite.Number+".")
	}
	for _, fact := range evidence.Facts {
		if fact.Cite.Kind == "incident" && fact.Cite.Number != open.Number && strings.HasPrefix(fact.Text, "Similar past incident") && item.ProblemID == nil {
			say(&actions, fact.Cite, "Open a problem record, because this looks like "+fact.Cite.Number+".")
			break
		}
	}
	draft.Parts = []briefPart{
		// The impact is never left to a model: it is stated in a record, or it is unknown.
		{Key: "impact", Title: "Impact", Rules: impact, Fixed: true},
		{Key: "timeline", Title: "Timeline", Rules: timeline, Fixed: true},
		{Key: "suspected", Title: "What is suspected", Rules: suspected, Fixed: true},
		{Key: "helped", Title: "What helped", Ask: "what was done that made it better.", Rules: helped},
		{Key: "slowed", Title: "What slowed people down", Ask: "what cost time, about tools, alerts and documents, never about a person.", Rules: slowed},
		{Key: "actions", Title: "Suggested actions", Ask: "one improvement each, starting with a verb, that follows from a fact.", Rules: actions},
	}
	return draft
}

// ---- shift handover

func handoverCitation(row handoverView, tab string) groundedCitation {
	return groundedCitation{Kind: "handover", ID: row.ID, Number: "Handover", Title: assistantText(row.TeamName), Href: fmt.Sprintf("/on-call/handovers/%d#%s", row.ID, tab)}
}

func handoverSuggestion(row handoverView) *briefDraft {
	evidence := &assistantEvidence{}
	home := handoverCitation(row, "summary")
	evidence.Open = &home
	draft := &briefDraft{Task: assistantTaskHandover, Evidence: evidence,
		Intro: "You draft a shift handover for the person ending their shift to correct. The next person has one minute."}
	open, risks, changed, actions, missing := []assistantStatement{}, []assistantStatement{}, []assistantStatement{}, []assistantStatement{}, []assistantStatement{}
	say := func(list *[]assistantStatement, cite groundedCitation, text string) {
		evidence.add(cite, "", text)
		if len(*list) < partStatementLimit {
			*list = append(*list, cited(text, cite))
		}
	}
	itemCite := func(kind string, id int, ref, title, href string) groundedCitation {
		return groundedCitation{Kind: kind, ID: id, Number: firstNonEmpty(strings.TrimSpace(ref), "Record"), Title: assistantText(title), Href: firstNonEmpty(href, home.Href)}
	}
	rest := map[string]int{}
	items := slices.Clone(row.Items)
	slices.SortStableFunc(items, func(a, b handoverItemView) int {
		if a.Critical == b.Critical {
			return 0
		}
		if a.Critical {
			return -1
		}
		return 1
	})
	for _, item := range items {
		cite := itemCite(item.SourceType, item.SourceID, item.SourceRef, item.Title, item.Href)
		text := strings.TrimSuffix(assistantText(item.Title), ".") + ". State: " + firstNonEmpty(assistantText(item.State), "unknown") + "."
		if item.Critical {
			text = "Critical: " + text
		}
		if owner := evidence.person(item.OwnerName); owner != "" && !strings.EqualFold(item.OwnerName, "unknown") {
			text += " Owner: " + owner + "."
		} else {
			text += " No owner is recorded."
		}
		if item.Deadline != nil {
			text += " Due " + assistantTime(*item.Deadline) + "."
		}
		list := &open
		if item.Section == "upcoming_risk" {
			list = &risks
		}
		if len(*list) >= partStatementLimit-1 {
			rest[item.Section]++
			evidence.add(cite, "", text)
			continue
		}
		say(list, cite, text)
	}
	for section, count := range rest {
		if section == "upcoming_risk" {
			say(&risks, handoverCitation(row, "risk"), countLabel(count, "more item is", "more items are")+" listed under Planned changes.")
		} else {
			say(&open, handoverCitation(row, "open"), countLabel(count, "more item is", "more items are")+" listed under Unresolved incidents.")
		}
	}
	if row.Delta != nil {
		for _, item := range row.Delta.Added {
			say(&changed, itemCite(item.SourceType, item.SourceID, item.SourceRef, item.Title, item.Href), "New since the facts were collected: "+strings.TrimSuffix(assistantText(item.Title), ".")+".")
		}
		for _, item := range row.Delta.Removed {
			say(&changed, itemCite(item.SourceType, item.SourceID, item.SourceRef, item.Title, item.Href), "No longer open: "+strings.TrimSuffix(assistantText(item.Title), ".")+".")
		}
		for _, item := range row.Delta.Changed {
			state := func(value string) string {
				before, _, _ := strings.Cut(value, " · ")
				return firstNonEmpty(assistantText(before), "unknown")
			}
			text := strings.TrimSuffix(assistantText(item.Title), ".") + " changed: now " + state(item.After) + "."
			if state(item.Before) == state(item.After) {
				text = strings.TrimSuffix(assistantText(item.Title), ".") + " has a new owner or title."
			}
			say(&changed, itemCite("handover", row.ID, item.SourceRef, item.Title, handoverCitation(row, "changed").Href), text)
		}
	}
	for _, action := range row.Actions {
		if strings.EqualFold(action.Status, "done") || strings.EqualFold(action.Status, "cancelled") {
			continue
		}
		text := "Not finished: " + strings.TrimSuffix(assistantText(action.Title), ".") + "."
		if action.Carried {
			text = "Carried over and not finished: " + strings.TrimSuffix(assistantText(action.Title), ".") + "."
		}
		say(&actions, handoverCitation(row, "actions"), text)
	}
	for _, source := range row.MissingSections {
		missing = append(missing, cited("Not checked: "+strings.TrimSuffix(assistantText(source), ".")+".", home))
	}
	if row.CollectedAt == nil {
		missing = append(missing, cited("The facts for this shift have not been collected yet.", home))
	}
	// A pack with gaps is never described as quiet.
	if len(missing) == 0 {
		if len(open) == 0 {
			open = append(open, cited("Every source was read and no open work was found.", home))
		}
		if len(risks) == 0 {
			risks = append(risks, cited("Every source was read and nothing is planned for the next shift.", home))
		}
	}
	draft.Parts = []briefPart{
		{Key: "open", Title: "Open work", Ask: "what is still open, most serious first.", Rules: open},
		{Key: "changed", Title: "What changed", Ask: "what is new or finished since the facts were collected.", Rules: changed},
		{Key: "risks", Title: "Risks for the next shift", Ask: "planned work that could cause trouble next.", Rules: risks},
		{Key: "actions", Title: "Unfinished actions", Ask: "what somebody still has to do.", Rules: actions},
	}
	if len(missing) > 0 {
		draft.Parts = append([]briefPart{{Key: "missing", Title: "Could not be read", Rules: missing, Fixed: true}}, draft.Parts...)
	}
	return draft
}

// ---- since you were last here

type awayFacts struct {
	Since     time.Time
	Incidents []requestIncident
	Changes   []changeRequestRecord
	Failed    []string // sources that could not be read
}

func awaySuggestion(facts awayFacts, subject authzSubject, projectID int) (*briefDraft, bool) {
	evidence := &assistantEvidence{}
	home := groundedCitation{Kind: "overview", ID: projectID, Number: "Overview", Href: "/dashboard"}
	evidence.Open = &home
	draft := &briefDraft{Task: assistantTaskAway, Evidence: evidence, Intro: "You tell someone what changed while they were away, most important first."}
	mine := func(id *int) bool { return projectID <= 0 || id != nil && *id == projectID }
	news := []assistantStatement{}
	count := 0
	say := func(cite groundedCitation, text string) {
		count++
		evidence.add(cite, "", text)
		if len(news) < partStatementLimit {
			news = append(news, cited(text, cite))
		}
	}
	for _, finished := range []bool{false, true} {
		for _, item := range filterIncidentsInScope(facts.Incidents, subject) {
			if !mine(item.ProjectID) || strings.EqualFold(item.Status, "draft") || incidentIsActive(item.Status) == finished {
				continue
			}
			cite := incidentCitation(item)
			switch {
			case item.CreatedAt.After(facts.Since) && !finished:
				say(cite, "New incident, "+firstNonEmpty(item.Severity, "no priority")+", still open: "+cite.Title+".")
			case item.CreatedAt.After(facts.Since):
				say(cite, "Started and finished while you were away: "+cite.Title+".")
			case item.UpdatedAt.After(facts.Since) && finished:
				say(cite, "Updated and now "+strings.ToLower(item.Status)+": "+cite.Title+".")
			case item.UpdatedAt.After(facts.Since):
				say(cite, "Updated and still open: "+cite.Title+".")
			}
		}
	}
	for _, item := range filterChangesInScope(facts.Changes, subject) {
		if deployed := changeDeployedAt(item); mine(item.ProjectID) && deployed.After(facts.Since) {
			cite := changeCitation(item)
			say(cite, firstNonEmpty(assistantText(item.Service), "A service")+" was released to "+firstNonEmpty(assistantText(item.Environment), "an unrecorded environment")+": "+firstNonEmpty(cite.Title, "no title")+". Status: "+strings.ReplaceAll(firstNonEmpty(item.Status, "unknown"), "_", " ")+".")
		}
	}
	changed := count > 0
	title := "Since " + assistantTime(facts.Since)
	if count > len(news) {
		news = append(news[:partStatementLimit-1], cited(countLabel(count-partStatementLimit+1, "more record", "more records")+" changed.", groundedCitation{Kind: "activity", Number: "Activity", Href: "/activity"}))
	}
	if !changed && len(facts.Failed) == 0 {
		news = append(news, cited("Nothing changed in incidents or releases you can see.", home))
	}
	draft.Parts = []briefPart{{Key: "news", Title: title, Ask: "what changed, at most 4 statements.", Rules: news}}
	if len(facts.Failed) > 0 {
		draft.Parts = append(draft.Parts, briefPart{Key: "missing", Title: "Could not be read", Fixed: true,
			Rules: []assistantStatement{cited("This may be incomplete. These could not be loaded: "+joinWords(facts.Failed)+".", home)}})
	}
	return draft, changed
}
