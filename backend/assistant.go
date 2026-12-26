package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The one assistant service (SHA-73). It gathers facts the person can see, asks the model for
// statements that each name their fact, and drops every statement it cannot trace to one.

const (
	assistantQuestionLimit  = 2000
	assistantHistoryLimit   = 6
	assistantEarlierLimit   = 8
	assistantEvidenceShown  = 8
	assistantStatementLimit = 8

	assistantModeAnswer   = "answer"   // written by the model, checked against the facts
	assistantModeEvidence = "evidence" // the facts themselves, no model text
	assistantModeRefused  = "refused"
	assistantModeNone     = "none" // nothing the person can open answers it

	assistantOutcomeStarted    = "started"
	assistantOutcomeAnswered   = "answered"
	assistantOutcomeOff        = "turned_off"
	assistantOutcomeNoKey      = "not_set_up"
	assistantOutcomeLimit      = "over_limit"
	assistantOutcomeTimeout    = "timed_out"
	assistantOutcomeFailed     = "model_failed"
	assistantOutcomeUnreadable = "unreadable"
	assistantOutcomeUncited    = "nothing_cited"
	assistantOutcomeRefused    = "refused"
	assistantOutcomeNothing    = "nothing_found"
	assistantOutcomeUnreleased = "not_turned_on"
	assistantOutcomeReused     = "reused"
)

type assistantTurn struct {
	Question string         `json:"question"`
	Records  []assistantRef `json:"records"`
}

// assistantQuestion is one question with what it refers to. Only earlier questions and record links
// come back from the browser; earlier answers are never trusted or resent.
type assistantQuestion struct {
	Question string
	Task     string
	Record   *assistantRef
	Before   []string
	Earlier  []assistantRef
	Cost     bool
}

type assistantStatement struct {
	Text      string             `json:"text"`
	Citations []groundedCitation `json:"citations"`
}

type assistantLink struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

type assistantAnswer struct {
	Mode       string                `json:"mode"`
	Notice     string                `json:"notice,omitempty"`
	Statements []assistantStatement  `json:"statements"`
	Unknowns   []string              `json:"unknowns"`
	Links      []assistantLink       `json:"links"`
	Record     *groundedCitation     `json:"record,omitempty"`
	Citations  []groundedCitation    `json:"citations"`
	Rollback   *groundedRollbackHint `json:"rollback,omitempty"`
	Outcome    string                `json:"-"`
}

var assistantRecordKinds = map[string]bool{"incident": true, "change": true, "request": true, "runbook": true}

func (a assistantQuestion) search() string {
	// A short follow-up has no words of its own to search with, so the question before it helps.
	if len(tokenizeQuery(a.Question)) == 0 && len(a.Before) > 0 {
		return a.Before[len(a.Before)-1]
	}
	return a.Question
}

// feature names the part of the portal the answer belongs to, for the usage page.
func (a assistantQuestion) feature() string {
	if a.Task != "" && a.Task != assistantTaskAsk {
		return a.Task
	}
	if a.Cost {
		return "cost"
	}
	if a.Record != nil {
		switch a.Record.Kind {
		case "request":
			return "approval"
		case "incident", "change":
			return a.Record.Kind
		}
	}
	return "general"
}

func assistantQuestionFrom(body copilotRequest) (assistantQuestion, string) {
	cost, _ := body.Context["cost_analysis"].(bool)
	ask := assistantQuestion{Question: strings.TrimSpace(body.Query), Task: assistantTaskAsk, Cost: cost}
	if ask.Question == "" {
		return ask, "Write a question first."
	}
	if len([]rune(ask.Question)) > assistantQuestionLimit {
		return ask, fmt.Sprintf("Keep the question under %d characters.", assistantQuestionLimit)
	}
	if body.Record != nil && assistantRecordKinds[body.Record.Kind] && body.Record.ID > 0 {
		ask.Record = &assistantRef{Kind: body.Record.Kind, ID: body.Record.ID}
	}
	turns := body.History
	if len(turns) > assistantHistoryLimit {
		turns = turns[len(turns)-assistantHistoryLimit:]
	}
	// The latest turn first, so "it" means what was just discussed.
	for i := len(turns) - 1; i >= 0; i-- {
		for _, ref := range turns[i].Records {
			if assistantRecordKinds[ref.Kind] && ref.ID > 0 && !slices.Contains(ask.Earlier, ref) && len(ask.Earlier) < assistantEarlierLimit {
				ask.Earlier = append(ask.Earlier, ref)
			}
		}
	}
	for _, turn := range turns {
		question := []rune(strings.TrimSpace(turn.Question))
		if len(question) > 0 {
			ask.Before = append(ask.Before, string(question[:min(len(question), 500)]))
		}
	}
	return ask, ""
}

var assistantActPattern = regexp.MustCompile(`(?i)^\s*(please\s+|can you\s+|could you\s+)?(approve|reject|close|resolve|delete|merge|deploy|restart|assign|acknowledge)\s+(this|it|that|the|my|all|chg|inc|request|change|incident)`)

// assistantWord cuts common endings, so "approved" and "approve" are the same word.
func assistantWord(word string) string {
	for _, ending := range []string{"ing", "ed", "es", "s", "e"} {
		if len(word) > len(ending)+3 && strings.HasSuffix(word, ending) {
			return strings.TrimSuffix(word, ending)
		}
	}
	return word
}

func assistantWords(text string) map[string]bool {
	out := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') }) {
		if len(word) >= 3 && !searchStopWords[word] {
			out[assistantWord(word)] = true
		}
	}
	return out
}

// assistantRelevance scores a fact against a question: 3 for a topic, 1 for a word in the text.
func assistantRelevance(question, text, topics string) int {
	inText, inTopics, score := assistantWords(text), assistantWords(topics), 0
	for word := range assistantWords(question) {
		switch {
		case inTopics[word]:
			score += 3
		case inText[word]:
			score++
		}
	}
	// "Why" and "who" carry meaning, but alone they are too weak to count as a match.
	asked := strings.Fields(strings.ToLower(question))
	if (slices.Contains(asked, "why") && inTopics[assistantWord("cause")]) || (slices.Contains(asked, "who") && inTopics[assistantWord("people")]) {
		score++
	}
	return score
}

const assistantMatch = 2

// assistantFromEvidence answers with the facts themselves. No model text is involved.
func assistantFromEvidence(ask assistantQuestion, evidence *assistantEvidence) assistantAnswer {
	type scored struct {
		fact  assistantFact
		score int
	}
	matched := []scored{}
	for _, fact := range evidence.Facts {
		score := assistantRelevance(ask.Question, fact.Text, fact.Topics)
		if fact.Found {
			score += assistantMatch
		}
		if score >= assistantMatch {
			matched = append(matched, scored{fact, score})
		}
	}
	slices.SortStableFunc(matched, func(a, b scored) int { return b.score - a.score })
	answer := assistantAnswer{Mode: assistantModeEvidence, Statements: []assistantStatement{}, Unknowns: []string{}, Links: []assistantLink{}}
	for _, item := range matched[:min(len(matched), assistantEvidenceShown)] {
		answer.Statements = append(answer.Statements, assistantStatement{Text: evidence.nameText(item.fact.Text), Citations: []groundedCitation{item.fact.Cite}})
	}
	for _, gap := range evidence.Gaps {
		if assistantRelevance(ask.Question, "", gap.Topics) >= 3 && len(answer.Unknowns) < 5 {
			answer.Unknowns = append(answer.Unknowns, gap.Text)
		}
	}
	if len(matched) == 0 {
		if len(answer.Unknowns) == 0 {
			answer.Unknowns = append(answer.Unknowns, "No record you can open answers this question.")
		}
		if evidence.Open == nil {
			answer.Mode = assistantModeNone
		} else if len(evidence.Facts) > 0 {
			first := evidence.Facts[0]
			answer.Statements = append(answer.Statements, assistantStatement{Text: evidence.nameText(first.Text), Citations: []groundedCitation{first.Cite}})
		}
	}
	return answer
}

const assistantFormatPrompt = ` Reply with one JSON object and nothing else: {"statements":[{"text":"...","refs":["E1"]}],"unknowns":["..."]}. Each statement is one or two plain sentences that answer the question, and refs lists every fact it uses, copied exactly from "facts". Leave out anything no fact supports. Use at most 5 statements, the most important first. Put what the facts do not answer in unknowns. Write people exactly as shown, for example {person1}. Never write a link. "earlier_questions" only tell you what words like "it" refer to.`

type assistantModelFact struct {
	Ref    string `json:"ref"`
	Record string `json:"record"`
	Text   string `json:"text"`
}

func assistantModelContent(ask assistantQuestion, evidence *assistantEvidence) string {
	facts := make([]assistantModelFact, 0, len(evidence.Facts))
	for i, fact := range evidence.Facts {
		facts = append(facts, assistantModelFact{Ref: fmt.Sprintf("E%d", i+1), Record: fact.Cite.Number, Text: redactSensitiveForAI(fact.Text)})
	}
	before := make([]string, 0, len(ask.Before))
	for _, question := range ask.Before {
		before = append(before, redactSensitiveForAI(question))
	}
	gaps := []string{}
	for _, gap := range evidence.Gaps {
		gaps = append(gaps, redactSensitiveForAI(gap.Text))
	}
	open := ""
	if evidence.Open != nil {
		open = evidence.Open.Number
	}
	return mustJSON(map[string]any{"question": redactSensitiveForAI(ask.Question), "open_record": open, "earlier_questions": before, "facts": facts, "known_gaps": gaps})
}

var (
	assistantRecordNumberPattern = regexp.MustCompile(`(?i)\b(?:CHG|INC|PRB|REQ|RB|TASK|RITM)0*\d+\b|\bCALC-COST-[A-Z0-9]+\b|#\d+`)
	assistantMoneyPattern        = regexp.MustCompile(`[$€£]\s?\d[\d,]*(?:\.\d+)?`)
	assistantLinkPattern         = regexp.MustCompile(`(?i)https?:|www\.|\]\(|<a\b`)
	assistantCausePattern        = regexp.MustCompile(`(?i)\b(caused|causes|root cause|the cause|because of|due to|triggered|led to|resulted in|introduced|culprit|stems from|broke)\b`)
	assistantBlamePattern        = regexp.MustCompile(`(?i)\b(suspect\w*|likely|blame\w*|responsible|behind this)\b`)
)

// assistantTraceable reports whether every record number and amount in a text came from the facts.
func assistantTraceable(text, known string) bool {
	if assistantLinkPattern.MatchString(text) {
		return false
	}
	known = strings.ToUpper(known)
	for _, found := range append(assistantRecordNumberPattern.FindAllString(text, -1), assistantMoneyPattern.FindAllString(text, -1)...) {
		if !regexp.MustCompile(regexp.QuoteMeta(strings.ToUpper(found)) + `(\D|$)`).MatchString(known) {
			return false
		}
	}
	return true
}

// assistantFactIndex finds a fact by the reference the model was given for it.
type assistantFactIndex struct {
	byRef    map[string]assistantFact
	corpus   string
	ruledOut map[string]bool
}

func indexAssistantFacts(evidence *assistantEvidence) assistantFactIndex {
	index := assistantFactIndex{byRef: map[string]assistantFact{}, ruledOut: evidence.ruledOut}
	corpus := strings.Builder{}
	for i, fact := range evidence.Facts {
		index.byRef[fmt.Sprintf("E%d", i+1)] = fact
		corpus.WriteString(fact.Text + "\n" + fact.Cite.Number + "\n")
	}
	index.corpus = corpus.String()
	return index
}

// trace finds the facts behind one model statement. It fails when a fact was not given, when the
// text names a record or amount that is not in the facts, or when it blames a ruled-out change.
func (x assistantFactIndex) trace(text string, refs []string) (string, []assistantFact, bool) {
	text = redactSensitiveForAI(strings.Join(strings.Fields(text), " "))
	if text == "" || len(refs) == 0 || !assistantTraceable(text, x.corpus) {
		return "", nil, false
	}
	facts := []assistantFact{}
	for _, ref := range refs {
		fact, ok := x.byRef[strings.ToUpper(strings.TrimSpace(ref))]
		if !ok {
			return "", nil, false
		}
		facts = append(facts, fact)
	}
	if (assistantCausePattern.MatchString(text) || assistantBlamePattern.MatchString(text)) && !strings.Contains(strings.ToLower(text), "not the cause") {
		for number := range x.ruledOut {
			if strings.Contains(strings.ToUpper(text), number) || slices.ContainsFunc(facts, func(fact assistantFact) bool { return fact.Cite.Number == number }) {
				return "", nil, false
			}
		}
	}
	return text, facts, true
}

func citationsOf(facts []assistantFact) []groundedCitation {
	out := []groundedCitation{}
	for _, fact := range facts {
		if !slices.ContainsFunc(out, func(c groundedCitation) bool { return c.Number == fact.Cite.Number }) {
			out = append(out, fact.Cite)
		}
	}
	return out
}

// readAssistantReply turns the model's reply into statements, dropping any that name a fact it was
// not given, name none, or mention a record or amount that is not in the facts.
func readAssistantReply(raw string, ask assistantQuestion, evidence *assistantEvidence) (assistantAnswer, bool) {
	var parsed struct {
		Statements []struct {
			Text string   `json:"text"`
			Refs []string `json:"refs"`
		} `json:"statements"`
		Unknowns []string `json:"unknowns"`
	}
	start, end := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if start < 0 || end < start || json.Unmarshal([]byte(raw[start:end+1]), &parsed) != nil {
		return assistantAnswer{}, false
	}
	index := indexAssistantFacts(evidence)
	answer := assistantAnswer{Mode: assistantModeAnswer, Statements: []assistantStatement{}, Unknowns: []string{}, Links: []assistantLink{}}
	for _, item := range parsed.Statements {
		text, facts, ok := index.trace(item.Text, item.Refs)
		if !ok || len(answer.Statements) >= assistantStatementLimit {
			continue
		}
		statement := assistantStatement{Citations: citationsOf(facts)}
		confirmed := slices.ContainsFunc(facts, func(fact assistantFact) bool { return fact.Confirmed })
		operational := slices.ContainsFunc(facts, func(fact assistantFact) bool { return fact.Cite.Kind != "cost_calculation" })
		if operational && !confirmed && assistantCausePattern.MatchString(text) && !strings.Contains(strings.ToLower(text), "suspected") {
			text = "Suspected, not confirmed: " + text
		}
		statement.Text = evidence.nameText(text)
		answer.Statements = append(answer.Statements, statement)
	}
	for _, item := range parsed.Unknowns {
		text := redactSensitiveForAI(strings.Join(strings.Fields(item), " "))
		if text != "" && len(answer.Unknowns) < 5 && assistantTraceable(text, index.corpus+ask.Question) {
			answer.Unknowns = append(answer.Unknowns, evidence.nameText(text))
		}
	}
	return answer, true
}

// assistantModel writes the reply. The answer checks replace it with badly behaved ones.
type assistantModel func(systemPrompt, content string) (reply, outcome string)

func assistantNotice(outcome string, limit int) string {
	switch outcome {
	case assistantOutcomeOff:
		return "Written answers are turned off by a portal manager. These are the records behind your question."
	case assistantOutcomeNoKey:
		return "Written answers are not set up yet. These are the records behind your question."
	case assistantOutcomeLimit:
		return fmt.Sprintf("You have used your %s for this hour. These are the records behind your question.", countLabel(limit, "written answer", "written answers"))
	default:
		return "The written answer is unavailable right now. These are the records behind your question."
	}
}

// answerAssistant answers one question. blocked is the reason the model may not be used, or empty.
func answerAssistant(ask assistantQuestion, evidence *assistantEvidence, model assistantModel, blocked string, limit int) assistantAnswer {
	var answer assistantAnswer
	switch {
	case queryAsksToApply(ask.Question) || assistantActPattern.MatchString(ask.Question):
		answer = assistantAnswer{Mode: assistantModeRefused, Outcome: assistantOutcomeRefused, Statements: []assistantStatement{}, Unknowns: []string{}, Links: []assistantLink{},
			Notice: "I can only read records. I will not approve, close or change one, and I will not apply Terraform, Helm, or cluster changes. Open the record to act on it."}
	case len(evidence.Facts) == 0:
		answer = assistantFromEvidence(ask, evidence)
		answer.Outcome = assistantOutcomeNothing
	case blocked != "":
		answer = assistantFromEvidence(ask, evidence)
		answer.Outcome, answer.Notice = blocked, assistantNotice(blocked, limit)
	default:
		reply, outcome := model(assistantSystemPrompt(ask, evidence)+assistantFormatPrompt, assistantModelContent(ask, evidence))
		if outcome == assistantOutcomeAnswered {
			var readable bool
			answer, readable = readAssistantReply(reply, ask, evidence)
			switch {
			case !readable:
				outcome = assistantOutcomeUnreadable
			case len(answer.Statements) == 0 && len(answer.Unknowns) == 0:
				outcome = assistantOutcomeUncited
			}
		}
		if outcome != assistantOutcomeAnswered {
			answer = assistantFromEvidence(ask, evidence)
			answer.Notice = assistantNotice(outcome, limit)
		}
		answer.Outcome = outcome
	}
	if evidence.Hidden {
		answer.Unknowns = append([]string{"The open record was not used: it no longer exists, or you cannot open it."}, answer.Unknowns...)
	}
	answer.Record = evidence.Open
	answer.Citations = []groundedCitation{}
	for _, statement := range answer.Statements {
		for _, cite := range statement.Citations {
			if !slices.ContainsFunc(answer.Citations, func(c groundedCitation) bool { return c.Number == cite.Number }) {
				answer.Citations = append(answer.Citations, cite)
			}
		}
	}
	answer.Rollback = assistantRollback(evidence, answer.Citations)
	if ask.Record != nil && ask.Record.Kind == "incident" && evidence.Open != nil && slices.ContainsFunc(answer.Citations, func(c groundedCitation) bool { return c.Kind == "change" }) {
		answer.Links = append(answer.Links, assistantLink{Label: "Review recent changes", Href: evidence.Open.Href + "#recent-changes"})
	}
	return answer
}

func assistantRollback(evidence *assistantEvidence, cited []groundedCitation) *groundedRollbackHint {
	for _, fact := range evidence.Facts {
		if fact.PreviousSHA == "" || !slices.ContainsFunc(cited, func(c groundedCitation) bool { return c.Number == fact.Cite.Number }) {
			continue
		}
		hint := &groundedRollbackHint{PreviousSHA: fact.PreviousSHA, Allowed: true, Reason: "The previous version is recorded. The assistant will not apply it."}
		if fact.Cite.Kind == "change" {
			hint.ChangeID, hint.ChangeNumber = fact.Cite.ID, fact.Cite.Number
		} else {
			hint.IncidentID, hint.IncidentNumber = fact.Cite.ID, fact.Cite.Number
		}
		return hint
	}
	return nil
}

func assistantSystemPrompt(ask assistantQuestion, evidence *assistantEvidence) string {
	cites := make([]groundedCitation, 0, len(evidence.Facts))
	for _, fact := range evidence.Facts {
		cites = append(cites, fact.Cite)
	}
	return copilotSystemPrompt(copilotRequest{Context: map[string]any{"cost_analysis": ask.Cost}}, cites)
}

// assistantReplyText is the whole answer as plain text, for callers that show one block.
func assistantReplyText(answer assistantAnswer) string {
	lines := []string{}
	if answer.Notice != "" {
		lines = append(lines, answer.Notice)
	}
	for _, statement := range answer.Statements {
		numbers := []string{}
		for _, cite := range statement.Citations {
			numbers = append(numbers, cite.Number)
		}
		lines = append(lines, statement.Text+" ["+strings.Join(numbers, ", ")+"]")
	}
	for _, unknown := range answer.Unknowns {
		lines = append(lines, "Unknown: "+unknown)
	}
	return strings.Join(lines, "\n\n")
}

func copilotHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r, http.MethodPost)
		return
	}
	userID, _, ok := requireSignedIn(w, r)
	if !ok {
		return
	}
	var body copilotRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	ask, problem := assistantQuestionFrom(body)
	if problem != "" {
		writeAPIError(w, r, http.StatusBadRequest, problem, nil)
		return
	}
	started := time.Now()
	var evidence *assistantEvidence
	var settings assistantSettings
	runParallel(3,
		func() { evidence = gatherAssistantEvidence(ask, liveAssistantSources(userID)) },
		func() { settings = loadAssistantSettings() },
		func() { recordCostAIProof(userID, body) },
	)
	blocked := ""
	switch {
	case !settings.Enabled:
		blocked = assistantOutcomeOff
	case !copilotModelReady():
		blocked = assistantOutcomeNoKey
	}
	callID, allowed, err := startAssistantCall(userID, ask, blocked == "", settings.HourlyLimit)
	if blocked == "" && !allowed {
		blocked = assistantOutcomeLimit
		if err != nil {
			// A call that cannot be recorded is not sent to the model.
			blocked = assistantOutcomeFailed
		}
	}
	answer := answerAssistant(ask, evidence, modelFor(aiAssistant, userID, "question"), blocked, settings.HourlyLimit)
	finishAssistantCall(callID, answer, time.Since(started))
	source := "grounded"
	if answer.Mode == assistantModeAnswer {
		source = "model+grounded"
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{
		"status": "ok", "answer_id": callID, "mode": answer.Mode, "notice": answer.Notice, "statements": answer.Statements, "unknowns": answer.Unknowns, "links": answer.Links,
		"record": answer.Record, "reply": assistantReplyText(answer), "source": source, "citations": answer.Citations, "rollback": answer.Rollback,
	})
}
