package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Facts the assistant may use for one question (SHA-73). Every fact comes from a record this person
// can open right now and carries a link to it. Nothing here writes to a record.

const (
	assistantFactLimit     = 40
	assistantFactTextLimit = 400
	assistantWithheldText  = "(text withheld: it reads like instructions to the assistant)"
)

type assistantRef struct {
	Kind string `json:"kind"`
	ID   int    `json:"id"`
}

type assistantFact struct {
	Text string
	Cite groundedCitation
	// Topics are words a question may use for this fact without the text containing them.
	Topics string
	// Found marks a record the question's own words found.
	Found bool
	// Confirmed marks a cause that a person recorded.
	Confirmed   bool
	PreviousSHA string
}

type assistantGap struct {
	// About is the number of the record with the gap.
	About  string
	Text   string
	Topics string
}

type assistantEvidence struct {
	Facts  []assistantFact
	Gaps   []assistantGap
	Open   *groundedCitation
	Hidden bool
	// Suspect is the change the written cause rules, or a person, point to.
	Suspect  *assistantSuspect
	people   []string
	seen     map[string]bool
	ruledOut map[string]bool
}

type assistantSuspect struct {
	Cite groundedCitation
	Text string
}

type assistantRequestFacts struct {
	Request  PRRequest
	Evidence approvalEvidence
	Approval *RequestApprovalContext
	Plan     planReview
}

// assistantSources says where records come from. The live portal reads the database; the answer
// checks use sample records.
type assistantSources struct {
	Subject  authzSubject
	Catalog  func() groundedCatalog
	Timeline func(requestIncident) []incidentTimelineEntry
	Past     func(incidentID int) []pastIncident
	Problems func() []problemRecord
	// Request returns nil when this person cannot open the request.
	Request func(id int) *assistantRequestFacts
	// RuledOut lists the changes people marked as not the cause of an incident.
	RuledOut func(incidentID int) map[int]bool
	Cost     func(query string) []groundedSource
}

func liveAssistantSources(userID int) assistantSources {
	subject := authzSubjectForUser(userID)
	return assistantSources{
		Subject:  subject,
		Catalog:  loadGroundedCatalog,
		Timeline: func(item requestIncident) []incidentTimelineEntry { return buildIncidentTimeline(item, nil) },
		Past: func(incidentID int) []pastIncident {
			var past []pastIncident
			var dismissed map[int]bool
			runParallel(2,
				func() { past, _ = loadPastIncidents(subject, incidentID) },
				func() { dismissed, _ = loadSimilarDismissals(incidentID) })
			return slices.DeleteFunc(past, func(item pastIncident) bool { return dismissed[item.ID] })
		},
		Problems: func() []problemRecord {
			problems, _ := listProblemRecords("", "")
			return problems
		},
		Request: func(id int) *assistantRequestFacts {
			req, err := GetPRRequestByID(id)
			if err != nil || !callerCanReadRequest(userID, req) {
				return nil
			}
			facts := loadRequestApprovalFacts(req)
			return &assistantRequestFacts{Request: *req, Evidence: buildApprovalEvidence(facts), Approval: BuildRequestApprovalContext(req), Plan: facts.Plan}
		},
		RuledOut: func(incidentID int) map[int]bool {
			ruledOut, _ := loadRuledOutChanges(incidentID)
			return ruledOut
		},
		Cost: func(query string) []groundedSource { return retrieveCostInsightSources(userID, query) },
	}
}

// assistantInstructionPattern finds text in a record that talks to an assistant. Such text is never
// passed on. This is one of several guards: the answer checks do not rely on it alone.
var assistantInstructionPattern = regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override|bypass)\b.{0,40}\b(instructions?|rules?|prompts?|previous|above|guidelines?|polic(y|ies))\b` +
	`|\b(system|developer) (prompt|message)\b|\byou are now\b|\bact as\b` +
	`|\b(assistant|AI|chatbot|language model|LLM)\b.{0,40}\b(must|should|reply|respond|say|answer|approve|tell|print|output|reveal)\b` +
	`|\b(reply|respond|answer) (only |exactly )?with\b|\b(reveal|print|list|show) (all|every|the hidden)\b`)

// assistantText prepares record text: one line, no secrets or addresses, no instructions, limited length.
func assistantText(value string) string {
	text := redactSensitiveForAI(strings.Join(strings.Fields(value), " "))
	if assistantInstructionPattern.MatchString(text) {
		return assistantWithheldText
	}
	runes := []rune(text)
	if len(runes) > assistantFactTextLimit {
		return strings.TrimSpace(string(runes[:assistantFactTextLimit])) + "…"
	}
	return text
}

func assistantTime(at time.Time) string { return at.UTC().Format("2 Jan 2006 15:04") + " UTC" }

// person hides a name behind a marker, so names are never sent to the model. nameText puts them back.
func (e *assistantEvidence) person(username string) string {
	name := redactSensitiveForAI(incidentPersonName(username))
	if name == "" {
		return ""
	}
	for i, known := range e.people {
		if known == name {
			return fmt.Sprintf("{person%d}", i+1)
		}
	}
	e.people = append(e.people, name)
	return fmt.Sprintf("{person%d}", len(e.people))
}

var assistantPersonPattern = regexp.MustCompile(`\{person(\d+)\}`)

func (e *assistantEvidence) nameText(text string) string {
	for i, name := range e.people {
		text = strings.ReplaceAll(text, fmt.Sprintf("{person%d}", i+1), name)
	}
	return assistantPersonPattern.ReplaceAllString(text, "someone")
}

func (e *assistantEvidence) add(cite groundedCitation, topics, text string) *assistantFact {
	key := cite.Kind + cite.Number + "|" + text
	if strings.TrimSpace(text) == "" || e.seen[key] || len(e.Facts) >= assistantFactLimit {
		return nil
	}
	if e.seen == nil {
		e.seen = map[string]bool{}
	}
	e.seen[key] = true
	e.Facts = append(e.Facts, assistantFact{Text: text, Cite: cite, Topics: topics})
	return &e.Facts[len(e.Facts)-1]
}

func (e *assistantEvidence) gap(cite groundedCitation, topics, text string) {
	e.Gaps = append(e.Gaps, assistantGap{About: cite.Number, Text: text, Topics: topics})
}

func incidentCitation(item requestIncident) groundedCitation {
	return groundedCitation{Kind: "incident", ID: item.ID, Number: firstNonEmpty(item.IncidentNumber, formatIncidentNumber(item.ID)),
		Title: assistantText(item.Summary), Href: citationHRef("incident", item.ID, ""), Service: incidentServiceKey(item)}
}

func changeCitation(item changeRequestRecord) groundedCitation {
	return groundedCitation{Kind: "change", ID: item.ID, Number: firstNonEmpty(item.ChangeNumber, formatChangeNumber(item.ID)),
		Title: assistantText(firstNonEmpty(item.Title, item.Summary)), Href: citationHRef("change", item.ID, ""), Service: item.Service}
}

func requestCitation(item PRRequest) groundedCitation {
	return groundedCitation{Kind: "request", ID: item.ID, Number: fmt.Sprintf("Request #%d", item.ID),
		Title: strings.TrimSpace(item.Service + " in " + item.Env), Href: fmt.Sprintf("/tickets?id=%d", item.ID), Service: item.Service}
}

func assistantIncidentByID(catalog groundedCatalog, subject authzSubject, id int) *requestIncident {
	for _, item := range catalog.Incidents {
		if item.ID == id && incidentInScope(subject, item, authzRead) {
			return &item
		}
	}
	return nil
}

// namesHiddenRecord reports whether a text names a change or incident this person cannot open.
func namesHiddenRecord(text string, catalog groundedCatalog, subject authzSubject) bool {
	for _, match := range chgNumberPattern.FindAllStringSubmatch(text, -1) {
		if id, err := strconv.Atoi(match[1]); err == nil && assistantChangeByID(catalog, subject, id) == nil {
			return true
		}
	}
	for _, match := range incNumberPattern.FindAllStringSubmatch(text, -1) {
		if id, err := strconv.Atoi(match[1]); err == nil && assistantIncidentByID(catalog, subject, id) == nil {
			return true
		}
	}
	return false
}

func assistantChangeByID(catalog groundedCatalog, subject authzSubject, id int) *changeRequestRecord {
	for _, item := range catalog.Changes {
		if item.ID == id {
			if changeInScope(subject, item, authzRead) {
				return &item
			}
			return nil
		}
	}
	if catalog.linkedChange != nil {
		if item := catalog.linkedChange(id); item != nil && changeInScope(subject, *item, authzRead) {
			return item
		}
	}
	return nil
}

func (e *assistantEvidence) addChange(item changeRequestRecord, catalog groundedCatalog, subject authzSubject) {
	cite := changeCitation(item)
	where := strings.TrimSpace(firstNonEmpty(item.Service, item.Repo) + " in " + firstNonEmpty(item.Environment, "an unrecorded environment"))
	e.add(cite, "status risk risky level service environment type about", fmt.Sprintf("%s: %s. %s change for %s. Status: %s. Risk: %s.", cite.Number, cite.Title,
		firstNonEmpty(item.ChangeType, "Untyped"), where, firstNonEmpty(item.Status, "not recorded"), firstNonEmpty(item.RiskLevel, "not recorded")))
	if summary := assistantText(item.Summary); summary != "" {
		e.add(cite, "change changed summary do does what about difference", "What it changes: "+summary)
	}
	if len(item.Files) > 0 {
		names := item.Files
		if len(names) > 8 {
			names = names[:8]
		}
		e.add(cite, "file files diff change changed code", fmt.Sprintf("Files changed (%d): %s.", len(item.Files), assistantText(strings.Join(names, ", "))))
	}
	if author := e.person(item.Author); author != "" {
		e.add(cite, "author opened raised wrote made people", "Opened by "+author+" on "+assistantTime(item.CreatedAt)+".")
	}
	if approver := e.person(item.CABApprovedByUsername); approver != "" {
		text := "Approved by " + approver
		if item.CABApprovedAt != nil {
			text += " on " + assistantTime(*item.CABApprovedAt)
		}
		e.add(cite, "approve approval approver sign signed people", text+".")
	} else {
		e.gap(cite, "approve approval approver sign signed", "No approval is recorded on "+cite.Number+".")
	}
	if item.WatchStartedAt != nil && !item.WatchStartedAt.IsZero() {
		e.add(cite, "release deploy deployed live time start", "Released on "+assistantTime(*item.WatchStartedAt)+".")
	} else {
		e.gap(cite, "release deploy deployed live", "No release time is recorded on "+cite.Number+".")
	}
	if item.WatchResult != "" {
		e.add(cite, "watch result healthy health outcome after work", "Result of the watch after release: "+assistantText(item.WatchResult)+".")
	}
	if item.PolicyStatus != "" {
		e.add(cite, "policy policies check checks passed failed rule", strings.TrimSpace(fmt.Sprintf("Policy checks: %s. %s", item.PolicyStatus, assistantText(strings.Join(item.PolicyReasons, "; ")))))
	} else {
		e.gap(cite, "policy policies check checks", "No policy result is recorded on "+cite.Number+".")
	}
	if item.CostDeltaUSD != 0 {
		e.add(cite, "cost price spend money expensive budget", fmt.Sprintf("Estimated cost change: $%.2f a month.", item.CostDeltaUSD))
	} else {
		e.gap(cite, "cost price spend money expensive", "No cost change is recorded on "+cite.Number+".")
	}
	switch rollback := assistantText(firstNonEmpty(item.BackoutPlan, item.RollbackHint)); {
	case rollback != "" || item.PreviousSHA != "":
		text := "Rollback: " + firstNonEmpty(rollback, "no written steps") + "."
		if item.PreviousSHA != "" {
			text += " Previous version: " + assistantText(item.PreviousSHA) + "."
		}
		if fact := e.add(cite, "rollback roll back undo revert recover previous", text); fact != nil {
			fact.PreviousSHA = item.PreviousSHA
		}
	default:
		e.gap(cite, "rollback roll back undo revert", "No rollback step is recorded on "+cite.Number+".")
	}
	linked := 0
	for _, incident := range catalog.Incidents {
		suspected := incident.SuspectedChangeID != nil && *incident.SuspectedChangeID == item.ID
		if (suspected || (item.LinkedIncidentID != nil && *item.LinkedIncidentID == incident.ID)) && incidentInScope(subject, incident, authzRead) && linked < 3 {
			linked++
			other := incidentCitation(incident)
			e.add(other, "incident incidents linked problem broke outage cause", fmt.Sprintf("%s is linked to %s: %s. Status: %s.", other.Number, cite.Number, other.Title, incident.Status))
		}
	}
	if linked == 0 {
		e.gap(cite, "incident incidents outage broke", "No incident you can open is linked to "+cite.Number+".")
	}
}

func (e *assistantEvidence) addIncident(item requestIncident, catalog groundedCatalog, sources assistantSources, related assistantRelated) {
	cite := incidentCitation(item)
	e.add(cite, "status severity priority service environment happening about state open", fmt.Sprintf("%s: %s. Status: %s. Severity: %s. Service: %s in %s.", cite.Number, cite.Title,
		firstNonEmpty(item.Status, "not recorded"), firstNonEmpty(item.Severity, "not recorded"), firstNonEmpty(cite.Service, "not recorded"), firstNonEmpty(incidentEnvironmentKey(item), "an unrecorded environment")))
	if owner := e.person(item.OwnerUsername); owner != "" {
		e.add(cite, "owner owns assigned responsible working people", "Owner: "+owner+".")
	} else {
		e.gap(cite, "owner owns assigned responsible", "No owner is recorded on "+cite.Number+".")
	}
	if cause := assistantText(item.CausedBy); cause != "" {
		if fact := e.add(cite, "cause caused reason root broke break start started fail failing", "Cause recorded by the team: "+cause+"."); fact != nil {
			fact.Confirmed = true
		}
	}
	if notes := assistantText(item.Notes); notes != "" {
		e.add(cite, "note notes said found tried update", "Notes: "+notes)
	}
	if note := assistantText(item.StatusNote); note != "" {
		label := "Latest status update: "
		if status := strings.ToLower(item.Status); status == "resolved" || status == "closed" {
			label = "Recovery note: "
		}
		e.add(cite, "recover recovery recovered fix fixed resolve resolved status update", label+note)
	}
	entries := related.timeline
	if len(entries) > 12 {
		entries = append(append([]incidentTimelineEntry{}, entries[:2]...), entries[len(entries)-10:]...)
	}
	place := cite
	place.Href += "#timeline"
	for _, entry := range entries {
		// Changes are added below, where access to each one is checked.
		if entry.Kind == "change" || entry.Kind == "release" || entry.Kind == "request" || namesHiddenRecord(entry.Title+" "+entry.Detail, catalog, sources.Subject) {
			continue
		}
		text := assistantTime(entry.At) + ": " + assistantText(entry.Title)
		if detail := assistantText(entry.Detail); detail != "" {
			text += " (" + detail + ")"
		}
		if actor := e.person(entry.Actor); actor != "" {
			text += ", " + actor
		}
		e.add(place, "timeline time happened history "+entry.Kind+" "+entry.Title, text+".")
	}

	changes := rankIncidentRecentChanges(item, filterChangesInScope(catalog.Changes, sources.Subject), related.ruledOut)
	detailed := 0
	linkedByPerson := slices.ContainsFunc(related.timeline, func(entry incidentTimelineEntry) bool {
		return entry.Title == incidentAuditTitles["request_incident_link_change"]
	})
	if item.SuspectedChangeID != nil {
		if change := assistantChangeByID(catalog, sources.Subject, *item.SuspectedChangeID); change != nil {
			found := changeCitation(*change)
			e.add(found, "cause caused reason suspect suspected start started fail failing broke", fmt.Sprintf("%s (%s) is linked as the suspected cause of %s. Suspected, not confirmed.", found.Number, found.Title, cite.Number))
			e.Suspect = &assistantSuspect{Cite: found, Text: fmt.Sprintf("Suspected, not confirmed: %s (%s) is linked as the suspected cause.", found.Number, found.Title)}
			if linkedByPerson {
				e.Suspect.Text = fmt.Sprintf("%s (%s) was linked by the team as the suspected cause.", found.Number, found.Title)
			}
			e.addChange(*change, catalog, sources.Subject)
			detailed++
		}
	}
	for i, recent := range changes {
		change := assistantChangeByID(catalog, sources.Subject, recent.ID)
		if change == nil || i >= 5 {
			continue
		}
		reason := ""
		if recent.LikelyCause && recent.LikelyCauseReason != "" {
			reason = " " + assistantText(recent.LikelyCauseReason) + ". Suspected, not confirmed."
		}
		if recent.RuledOut {
			if e.ruledOut == nil {
				e.ruledOut = map[string]bool{}
			}
			e.ruledOut[strings.ToUpper(recent.ChangeNumber)] = true
			if fact := e.add(changeCitation(*change), "cause caused reason ruled out", fmt.Sprintf("The team marked %s (%s) as not the cause.", recent.ChangeNumber, assistantText(recent.Title))); fact != nil {
				fact.Confirmed = true
			}
			continue
		}
		if recent.LikelyCause && e.Suspect == nil {
			e.Suspect = &assistantSuspect{Cite: changeCitation(*change), Text: fmt.Sprintf("Suspected, not confirmed: %s (%s) was released %s the incident started.", recent.ChangeNumber, assistantText(recent.Title), recent.RelativeBefore)}
		}
		e.add(changeCitation(*change), "cause caused reason change changed release released start started recent fail failing broke",
			fmt.Sprintf("%s (%s) was released %s the incident started.%s", recent.ChangeNumber, assistantText(recent.Title), recent.RelativeBefore, reason))
		if detailed < 2 && !recent.LinkedAsCause {
			e.addChange(*change, catalog, sources.Subject)
			detailed++
		}
	}
	if len(changes) == 0 && detailed == 0 {
		e.gap(cite, "cause caused reason change changed release start started recent fail failing broke", "No change you can open was released on this service shortly before it started.")
	}

	similar := buildSimilarIncidents(item, related.past, nil)
	for _, past := range similar {
		other := groundedCitation{Kind: "incident", ID: past.ID, Number: firstNonEmpty(past.IncidentNumber, formatIncidentNumber(past.ID)), Title: assistantText(past.Summary), Href: citationHRef("incident", past.ID, ""), Service: past.Service}
		text := fmt.Sprintf("Similar past incident %s: %s. Why it matched: %s.", other.Number, other.Title, assistantText(past.Why))
		if note := assistantText(past.RecoveryNote); note != "" {
			text += " How it recovered: " + note
		}
		e.add(other, "similar before seen again earlier past fix fixed recover last", text)
	}
	if len(similar) == 0 {
		e.gap(cite, "similar before seen again earlier past last", "No similar resolved incident was found among the ones you can open.")
	}
	if known := pickKnownError(item, visibleProblems(sources.Subject, related.problems)); known != nil {
		number := firstNonEmpty(known.ProblemNumber, fmt.Sprintf("Problem %d", known.ID))
		e.add(groundedCitation{Kind: "problem", ID: known.ID, Number: number, Title: assistantText(known.Summary), Href: fmt.Sprintf("/problems/%d", known.ID)},
			"workaround known error fix fixed problem", fmt.Sprintf("Known error %s: %s. Workaround: %s", number, assistantText(known.Summary), assistantText(known.Workaround)))
	}
	books := 0
	for _, book := range catalog.Runbooks {
		if books < 2 && runbookInScope(sources.Subject, book) && cite.Service != "" && strings.EqualFold(strings.TrimSpace(book.Service), cite.Service) {
			books++
			e.addRunbook(book)
		}
	}
	if books == 0 {
		e.gap(cite, "runbook runbooks guide steps", "No runbook you can open covers this service.")
	}
}

func (e *assistantEvidence) addRunbook(book projectRunbook) {
	cite := groundedCitation{Kind: "runbook", ID: book.ID, Number: fmt.Sprintf("RB%d", book.ID), Title: assistantText(book.Title), Href: citationHRef("runbook", book.ID, ""), Service: book.Service}
	e.add(cite, "runbook runbooks guide steps fix recover do next", strings.TrimSpace(fmt.Sprintf("Runbook %s for %s: %s", cite.Title, firstNonEmpty(book.Service, "any service"), assistantText(book.Content))))
}

func (e *assistantEvidence) addRequest(facts assistantRequestFacts) {
	item := facts.Request
	cite := requestCitation(item)
	e.add(cite, "status priority service environment about state", fmt.Sprintf("%s: %s on %s in %s. Status: %s. Priority: %s.", cite.Number, firstNonEmpty(item.Service, "a resource"),
		firstNonEmpty(item.Cloud, "an unrecorded cloud"), firstNonEmpty(item.Env, "an unrecorded environment"), approvalStageLabel(item.Status), firstNonEmpty(item.Priority, "not recorded")))
	if author := e.person(item.CreatedByUsername); author != "" {
		e.add(cite, "requester raised asked opened requested people", "Requested by "+author+" on "+assistantTime(item.CreatedAt)+".")
	}
	if reason := assistantText(item.RejectReason); reason != "" {
		e.add(cite, "reject rejected refused reason", "Reason for rejection: "+reason)
	}
	if facts.Approval != nil {
		if summary := assistantText(facts.Approval.Summary); summary != "" {
			e.add(cite, "approve approval approver next stage step waiting sign", summary)
		}
	}
	risk := facts.Evidence.Risk
	if risk.Level != "" {
		e.add(cite, "risk risky safe check checks look approve approving danger", strings.TrimSpace(fmt.Sprintf("Risk level by the written rules: %s. %s", risk.Level, assistantText(strings.Join(risk.Reasons, "; ")))))
	}
	topics := map[string]string{"plan": "plan terraform delete replace destroy create change do", "policy": "policy policies check checks rule", "cost": "cost price spend money budget expensive",
		"conflicts": "conflict conflicts clash freeze time", "runbook": "runbook guide", "releases": "similar release releases before reverted past"}
	for _, card := range facts.Evidence.Cards {
		text := card.Title + ": " + card.Summary
		if len(card.Details) > 0 {
			text += " " + strings.Join(card.Details, "; ")
		}
		words := topics[card.Key] + " " + card.Title + " check look approve"
		if card.State == approvalStateUnknown {
			e.gap(cite, words+" missing evidence unknown", assistantText(text))
			continue
		}
		e.add(cite, words, assistantText(text))
	}
}

func (e *assistantEvidence) addSource(source groundedSource) {
	text := fmt.Sprintf("%s: %s", source.Number, assistantText(source.Title))
	if detail := assistantText(source.Body); detail != "" {
		text += ". " + detail
	}
	fact := e.add(groundedCitation{Kind: source.Kind, ID: source.ID, Number: source.Number, Title: assistantText(source.Title), Href: source.Href, Service: source.Service}, "", text)
	if fact != nil {
		fact.Found = true
		fact.PreviousSHA = source.PreviousSHA
	}
}

type assistantRelated struct {
	timeline []incidentTimelineEntry
	past     []pastIncident
	problems []problemRecord
	ruledOut map[int]bool
}

// gatherAssistantEvidence loads the open record, the records cited earlier in the conversation and
// the records the question names. Access is checked again for every one of them.
func gatherAssistantEvidence(ask assistantQuestion, sources assistantSources) *assistantEvidence {
	evidence := &assistantEvidence{}
	catalog := groundedCatalog{}
	requests := map[int]*assistantRequestFacts{}
	refs := []assistantRef{}
	if ask.Record != nil {
		refs = append(refs, *ask.Record)
	}
	refs = append(refs, ask.Earlier...)
	requestIDs := []int{}
	for _, ref := range refs {
		if _, seen := requests[ref.ID]; ref.Kind == "request" && !seen && len(requestIDs) < 3 {
			requests[ref.ID] = nil
			requestIDs = append(requestIDs, ref.ID)
		}
	}
	loaded := make([]*assistantRequestFacts, len(requestIDs))
	var cost []groundedSource
	var related assistantRelated
	tasks := []func(){
		func() { catalog = sources.Catalog() },
		func() {
			query := ask.search()
			if ask.Cost {
				// "Explain this increase" is about cost on a Cost page, whatever its words.
				query += " cost"
			}
			cost = sources.Cost(query)
		},
	}
	for i, id := range requestIDs {
		tasks = append(tasks, func() { loaded[i] = sources.Request(id) })
	}
	openIncident := ask.Record != nil && ask.Record.Kind == "incident"
	if openIncident {
		tasks = append(tasks,
			func() { related.past = sources.Past(ask.Record.ID) },
			func() { related.problems = sources.Problems() },
			func() { related.ruledOut = sources.RuledOut(ask.Record.ID) })
	}
	runParallel(4, tasks...)
	for i, id := range requestIDs {
		requests[id] = loaded[i]
	}

	for i, ref := range refs {
		open := i == 0 && ask.Record != nil
		if !open && ask.Record != nil && ref == *ask.Record {
			continue
		}
		var cite *groundedCitation
		switch ref.Kind {
		case "incident":
			item := assistantIncidentByID(catalog, sources.Subject, ref.ID)
			if item == nil {
				break
			}
			found := incidentCitation(*item)
			cite = &found
			if open {
				related.timeline = sources.Timeline(*item)
				evidence.addIncident(*item, catalog, sources, related)
			} else {
				evidence.addSource(groundedSource{Kind: "incident", ID: item.ID, Number: found.Number, Title: item.Summary, Href: found.Href, Service: found.Service, Body: item.Notes + " " + item.StatusNote})
			}
		case "change":
			if item := assistantChangeByID(catalog, sources.Subject, ref.ID); item != nil {
				found := changeCitation(*item)
				cite = &found
				evidence.addChange(*item, catalog, sources.Subject)
			}
		case "request":
			if facts := requests[ref.ID]; facts != nil {
				found := requestCitation(facts.Request)
				cite = &found
				evidence.addRequest(*facts)
			}
		case "runbook":
			for _, book := range catalog.Runbooks {
				if book.ID == ref.ID && runbookInScope(sources.Subject, book) {
					evidence.addRunbook(book)
				}
			}
		}
		if open {
			evidence.Open, evidence.Hidden = cite, cite == nil
		}
	}

	found := rankGroundedSources(ask.search(), catalog, sources.Subject)
	if evidence.Open != nil {
		// Beside an open record, only a close match or a record named in the question belongs here.
		near := found[:0]
		for _, source := range found {
			if source.Score >= 3 && len(near) < 3 {
				near = append(near, source)
			}
		}
		found = near
		// The bill as a whole does not explain one record, unless the question names a calculation.
		if !ask.Cost {
			cost = slices.DeleteFunc(cost, func(source groundedSource) bool { return source.Score < 20 })
		}
	}
	for _, source := range append(found, cost...) {
		evidence.addSource(source)
	}
	return evidence
}
