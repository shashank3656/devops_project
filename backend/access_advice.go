package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Help for the person who decides about an access request: the facts, a suggestion and a reply they can edit. Fixed
// rules make the suggestion, and they read only the length of the reason, never its words. So nobody can write
// themselves access. The AI may only word the reply.

const (
	adviceApprove = "approve"
	adviceLess    = "less"
	adviceAsk     = "ask"
	adviceReview  = "review"

	accessQuestion    = "question"
	accessAnswer      = "answer"
	accessReplyMost   = 1000
	accessReasonShort = 12
	accessServices    = 3
)

type accessFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type accessAdvice struct {
	Kind    string       `json:"kind"`
	Reasons []string     `json:"reasons"`
	Reply   string       `json:"reply"`
	Facts   []accessFact `json:"facts"`
}

func accessTime(minutes int) string {
	switch {
	case minutes <= 0:
		return "Unknown"
	case minutes%(24*60) == 0:
		return countOf(minutes/(24*60), "day", "days")
	case minutes%60 == 0:
		return countOf(minutes/60, "hour", "hours")
	}
	return countOf(minutes, "minute", "minutes")
}

func sameAccess(role, scope string, item iamEvaluation) bool {
	return role != "" && strings.EqualFold(role, item.RoleName) && strings.EqualFold(scope, item.NormalizedScope)
}

// adviseAccess gives the same answer for the same request and history.
func adviseAccess(item iamRequest, grants []iamGrant, past []*iamRequest, now time.Time) accessAdvice {
	eval := item.Evaluation
	in := eval.Input
	limit := iamDurationCap(eval.Risk)
	environment := strings.ToLower(strings.TrimSpace(in.Environment))
	out := accessAdvice{Reasons: []string{}}
	fact := func(label, value string) {
		out.Facts = append(out.Facts, accessFact{label, firstNonEmpty(value, "Unknown")})
	}

	until, has := time.Time{}, false
	for _, g := range grants {
		if g.RequesterID == item.RequesterID && sameAccess(g.RoleName, g.Scope, eval) && strings.EqualFold(g.Status, "ACTIVE") && (g.ExpiresAt.IsZero() || g.ExpiresAt.After(now)) {
			has, until = true, g.ExpiresAt
		}
	}
	yes, no := 0, 0
	for _, p := range past {
		if p.ID == item.ID || !sameAccess(p.Evaluation.RoleName, p.Evaluation.NormalizedScope, eval) {
			continue
		}
		switch p.Status {
		case "REJECTED":
			no++
		case "ACTIVE", "PROVISIONING", "AWAITING_PIM_ACTIVATION", "PROVISION_FAILED":
			yes++
		}
	}
	answered := slices.ContainsFunc(item.Timeline, func(e iamAuditEvent) bool { return e.Action == accessAnswer })

	fact("Risk", strings.ToLower(eval.Risk))
	fact("Environment", environment)
	fact("Asked for", accessTime(in.DurationMinutes))
	fact("Usual limit for this risk", accessTime(limit))
	switch {
	case has && until.IsZero():
		fact("Has it already", "Yes, with no end date")
	case has:
		fact("Has it already", "Yes, until "+until.UTC().Format("2 Jan 2006, 15:04")+" UTC")
	default:
		fact("Has it already", "No access of this kind is recorded here")
	}
	fact("Same requests before", fmt.Sprintf("%d approved, %d rejected", yes, no))
	fact("Ticket", firstNonEmpty(in.TicketRef, "None"))

	say := func(kind, reply string, reasons ...string) accessAdvice {
		out.Kind, out.Reply, out.Reasons = kind, reply, append(out.Reasons, reasons...)
		return out
	}
	what := firstNonEmpty(eval.RoleName, "this access")
	switch {
	case !slices.Contains([]string{"LOW", "MEDIUM"}, eval.Risk):
		return say(adviceReview, "", "The risk is "+strings.ToLower(firstNonEmpty(eval.Risk, "unknown"))+". A full review is needed.")
	case environment == "" || isProductionName(environment):
		return say(adviceReview, "", "It is for "+firstNonEmpty(environment, "an unknown environment")+". A full review is needed.")
	case has && !answered:
		return say(adviceAsk, "You already have "+what+". What do you need it for this time?", "The person already has this access.")
	case len(strings.TrimSpace(in.Justification)) < accessReasonShort && !answered:
		return say(adviceAsk, "What do you need "+what+" for, and until when?", "The reason is missing or very short.")
	case in.DurationMinutes <= 0:
		return say(adviceAsk, "How long do you need "+what+"?", "The length is unknown.")
	case in.DurationMinutes > limit:
		return say(adviceLess, fmt.Sprintf("Please ask again for %s or less. That is the usual limit for this kind of access.", accessTime(limit)), fmt.Sprintf("%s is longer than the usual %s.", accessTime(in.DurationMinutes), accessTime(limit)))
	case len(in.Services) > accessServices:
		return say(adviceLess, "Please ask only for the services that you need now.", fmt.Sprintf("It covers %d services at once.", len(in.Services)))
	case no > yes:
		return say(adviceAsk, "Requests like this were rejected before. What is different this time?", fmt.Sprintf("The same access was rejected %d and approved %d times.", no, yes))
	}
	reasons := []string{"The risk is " + strings.ToLower(eval.Risk) + " and it is not for a live environment.", "It ends after " + accessTime(in.DurationMinutes) + "."}
	if yes > 0 {
		reasons = append(reasons, "The same access was approved "+countOf(yes, "time", "times")+" before.")
	}
	return say(adviceApprove, "Approved: "+what+" for "+accessTime(in.DurationMinutes)+".", reasons...)
}

// followedAdvice says whether a decision matches the suggestion. A full review has no suggestion to follow.
func followedAdvice(kind, decision string) string {
	approved := strings.EqualFold(strings.TrimSpace(decision), "approved")
	switch kind {
	case adviceApprove, adviceLess, adviceAsk:
		if kind == adviceApprove && approved || kind == adviceLess && !approved {
			return "followed"
		}
		return "not_followed"
	}
	return ""
}

func loadAccessAdvice(item iamRequest) (accessAdvice, error) {
	now := time.Now().UTC()
	grants, err := iamListGrants(item.RequesterID, false, now)
	if err != nil {
		return accessAdvice{}, err
	}
	past, err := iamListRequests(true, nil, "", 0)
	if err != nil {
		return accessAdvice{}, err
	}
	return adviseAccess(item, grants, past, now), nil
}

type accessReply struct {
	Reply string `json:"reply"`
}

func checkAccessReply(a *accessReply, kind string) error {
	text := strings.ToLower(a.Reply)
	if strings.TrimSpace(a.Reply) == "" || len(a.Reply) > accessReplyMost || kind != adviceApprove && strings.Contains(text, "approved") {
		return errors.New("empty, too long, or it promises access")
	}
	return nil
}

// requestToDecide loads a waiting request for somebody who may decide about it.
func requestToDecide(w http.ResponseWriter, r *http.Request, id string, userID int) *iamRequest {
	item, err := iamFetchRequest(id)
	switch {
	case err != nil:
		writeAPIError(w, r, http.StatusInternalServerError, "The access request could not be loaded.", err)
	case item == nil || !iamDevopsApprover(userID):
		writeAPIError(w, r, http.StatusNotFound, "This request was not found.", nil)
	case item.RequesterID == userID:
		writeAPIError(w, r, http.StatusForbidden, "This is your own request. Somebody else decides about it.", nil)
	case item.Status != "PENDING_DEVOPS_APPROVAL":
		writeAPIError(w, r, http.StatusConflict, "This request is not waiting for a decision.", nil)
	default:
		return item
	}
	return nil
}

func iamAdvice(w http.ResponseWriter, r *http.Request, id string, userID int) {
	item := requestToDecide(w, r, id, userID)
	if item == nil {
		return
	}
	advice, err := loadAccessAdvice(*item)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The facts could not be loaded.", err)
		return
	}
	answer := map[string]any{"advice": advice, "talk": accessTalk(*item)}
	if r.URL.Query().Get("ai") == "true" && advice.Reply != "" {
		better := accessReply{}
		outcome := askModelForm(aiSecurity, userID, "access reply", `Word a short, friendly reply to a person who asked for access. "facts" holds the decision, its reasons and a plain reply. Keep the same decision and the same meaning. Never promise more. "data" holds the reason that the person gave. Form: {"reply":""}.`,
			map[string]any{"decision": advice.Kind, "reasons": advice.Reasons, "plain_reply": advice.Reply}, []modelData{{"the reason of the person", cutText(item.Evaluation.Input.Justification, 2000)}}, &better, func() error { return checkAccessReply(&better, advice.Kind) })
		if answer["note"] = aiNote(outcome); outcome == assistantOutcomeAnswered {
			advice.Reply = better.Reply
			answer["advice"] = advice
		}
	}
	writeIAM(w, http.StatusOK, answer)
}

type accessLine struct {
	Kind string    `json:"kind"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// accessTalk is what the two sides wrote to each other.
func accessTalk(item iamRequest) []accessLine {
	out := []accessLine{}
	for _, e := range item.Timeline {
		if e.Action == accessQuestion || e.Action == accessAnswer {
			out = append(out, accessLine{e.Action, e.Detail, e.At})
		}
	}
	return out
}

func readAccessText(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct {
		Text string `json:"text"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body) != nil || strings.TrimSpace(body.Text) == "" || len(body.Text) > accessReplyMost {
		writeAPIError(w, r, http.StatusBadRequest, fmt.Sprintf("Write 1 to %d characters.", accessReplyMost), nil)
		return "", false
	}
	if iamContainsSecretPaste(body.Text) || len(findSecrets(body.Text)) > 0 {
		writeAPIError(w, r, http.StatusBadRequest, "The text holds a password or a key. Take it out first.", nil)
		return "", false
	}
	return strings.TrimSpace(body.Text), true
}

func iamAsk(w http.ResponseWriter, r *http.Request, id string, userID int) {
	if requestToDecide(w, r, id, userID) == nil {
		return
	}
	text, ok := readAccessText(w, r)
	if !ok {
		return
	}
	item, err := addAccessLine(id, userID, accessQuestion, text)
	if err != nil {
		writeIAMMutationError(w, r, err, "The question could not be sent.")
		return
	}
	answer := map[string]any{"status": "ok", "told": true}
	if err := InsertUserNotification(item.RequesterID, nil, nil, "access_question", "A question about your access request "+item.AccessNumber+": "+text); err != nil {
		answer["told"] = false // The question is saved and shown on their page.
	}
	countHelperChoice(helperAccess, "asked", id, 0, userID)
	writeIAM(w, http.StatusOK, answer)
}

func iamAnswer(w http.ResponseWriter, r *http.Request, id string, userID int) {
	item, err := iamFetchRequest(id)
	if err != nil || item == nil || item.RequesterID != userID {
		writeAPIError(w, r, http.StatusNotFound, "This request was not found.", err)
		return
	}
	text, ok := readAccessText(w, r)
	if !ok {
		return
	}
	if item, err = addAccessLine(id, userID, accessAnswer, text); err != nil {
		writeIAMMutationError(w, r, err, "The answer could not be sent.")
		return
	}
	writeIAM(w, http.StatusOK, item)
}

func addAccessLine(id string, userID int, kind, text string) (*iamRequest, error) {
	return iamMutateRequest(id, func(item *iamRequest, _ *iamMutation) error {
		if item.Status != "PENDING_DEVOPS_APPROVAL" {
			return newIAMHTTPError(http.StatusConflict, "This request is not waiting for a decision.")
		}
		item.UpdatedAt = time.Now().UTC()
		item.Timeline = append(item.Timeline, newIAMAuditEvent(userID, kind, item.ID, text))
		return nil
	})
}
