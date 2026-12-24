package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Knowledge articles come from a known-error problem, which publishes one directly, or from a
// finished incident (SHA-87), which makes a draft that a reviewer edits and then publishes.

const (
	knowledgeTitleLimit = 300
	knowledgeBodyLimit  = 20000
	knowledgeMatchLimit = 2
)

func migrateKnowledgeFromIncidents() {
	if DB == nil {
		return
	}
	for _, stmt := range []string{
		`ALTER TABLE knowledge_articles ADD COLUMN IF NOT EXISTS incident_id INTEGER`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_knowledge_articles_incident ON knowledge_articles(incident_id) WHERE incident_id IS NOT NULL`,
	} {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("knowledge_articles", err)
		}
	}
}

// visibleKnowledge leaves out articles about incidents the person cannot open, and other people's
// drafts they could not work on.
func visibleKnowledge(subject authzSubject, items []knowledgeArticle) []knowledgeArticle {
	return slices.DeleteFunc(slices.Clone(items), func(item knowledgeArticle) bool {
		if item.IncidentID == nil {
			return false
		}
		// An article whose incident is gone has no project to check, so only full readers see it.
		if item.incident == nil {
			return !subject.readsEveryRecord()
		}
		if !item.Published {
			return !incidentInScope(subject, *item.incident, authzWrite)
		}
		return !incidentInScope(subject, *item.incident, authzRead)
	})
}

type knowledgeMatch struct {
	ID            int    `json:"id"`
	ArticleNumber string `json:"article_number"`
	Title         string `json:"title"`
	Why           string `json:"why"`
}

// matchKnowledge finds published articles about an incident like this one, by the same rules as
// similar incidents. Articles from problems already appear as known errors.
func matchKnowledge(open requestIncident, items []knowledgeArticle) []knowledgeMatch {
	type scored struct {
		match knowledgeMatch
		score int
	}
	found := []scored{}
	for _, item := range items {
		if !item.Published || item.incident == nil || item.incident.ID == open.ID {
			continue
		}
		if score, why := scoreSimilar(incidentSimilarSubject(open), incidentSimilarSubject(*item.incident)); score > 0 {
			found = append(found, scored{knowledgeMatch{ID: item.ID, ArticleNumber: item.ArticleNumber, Title: item.Title, Why: why}, score})
		}
	}
	slices.SortStableFunc(found, func(a, b scored) int { return b.score - a.score })
	out := []knowledgeMatch{}
	for _, item := range found[:min(len(found), knowledgeMatchLimit)] {
		out = append(out, item.match)
	}
	return out
}

// knowledgeDraft turns the review facts into an article. Names stay out, because an article is
// read long after, by people who were not there.
func knowledgeDraft(incident requestIncident, review *briefDraft, saved *incidentPostmortemRecord) (title, body string) {
	part := func(key string) string {
		lines := []string{}
		for _, section := range review.partsByRules() {
			if section.Key == key {
				for _, statement := range section.Statements {
					lines = append(lines, "- "+assistantPersonPattern.ReplaceAllString(statement.Text, "someone"))
				}
			}
		}
		return strings.Join(lines, "\n")
	}
	number := firstNonEmpty(incident.IncidentNumber, formatIncidentNumber(incident.ID))
	cause := part("suspected")
	if saved != nil && strings.EqualFold(saved.Status, "completed") && strings.TrimSpace(saved.RootCause) != "" {
		cause = redactSensitiveForAI(strings.TrimSpace(saved.RootCause))
	} else if cause != "" {
		cause = "Not confirmed.\n" + cause
	}
	symptom := firstNonEmpty(assistantText(incident.Summary), "Not recorded.")
	where := strings.Join(nonEmptyStrings(incidentServiceKey(incident), incidentEnvironmentKey(incident)), " in ")
	title = symptom
	if service := incidentServiceKey(incident); service != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(service)) {
		title = service + ": " + title
	}
	body = strings.Join([]string{
		"## Symptom", symptom, "Seen on: " + firstNonEmpty(where, "not recorded") + ".", "",
		"## Impact", part("impact"), "",
		"## What helped", firstNonEmpty(part("helped"), "Not recorded. Add the steps that fixed it before publishing."), "",
		"## Cause", cause, "",
		"Source incident: " + number,
	}, "\n")
	return string([]rune(title)[:min(len([]rune(title)), knowledgeTitleLimit)]), body
}

// handleIncidentKnowledge serves /api/devops/incidents/:id/knowledge. Access to the incident is
// checked by the caller.
func handleIncidentKnowledge(w http.ResponseWriter, r *http.Request, userID int, incident requestIncident) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r, http.MethodPost)
		return
	}
	if !canReviewIncidents(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only a reviewer can write an article about an incident.", nil)
		return
	}
	if incidentIsActive(incident.Status) || strings.EqualFold(incident.Status, "draft") {
		writeAPIError(w, r, http.StatusConflict, "Finish the incident before writing an article about it.", nil)
		return
	}
	draft := gatherBrief(assistantRef{Kind: "review", ID: incident.ID}, liveAssistantSources(userID))
	if draft == nil {
		writeAPIError(w, r, http.StatusNotFound, "incident not found", nil)
		return
	}
	saved, err := getIncidentPostmortem(incident.ID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The review could not be read. Try again.", err)
		return
	}
	title, body := knowledgeDraft(incident, draft, saved)
	id, created := 0, false
	// Pressing the button twice opens the same article.
	err = queryRowContext(`
		INSERT INTO knowledge_articles AS k (title, body, incident_id, published, created_by) VALUES ($1, $2, $3, FALSE, $4)
		ON CONFLICT (incident_id) WHERE incident_id IS NOT NULL DO UPDATE SET incident_id = k.incident_id
		RETURNING id, (xmax = 0)
	`, title, body, incident.ID, userID).Scan(&id, &created)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The article could not be drafted. Try again.", err)
		return
	}
	if created {
		_, _ = execContext(`UPDATE knowledge_articles SET article_number = $2 WHERE id = $1`, id, formatKBNumber(id))
		AppendAuditLog(&userID, "knowledge_draft", "knowledge_article", strconv.Itoa(id), incident.IncidentNumber)
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "article_id": id, "created": created})
}

func devopsKnowledgeHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	items, err := listKnowledgeArticles()
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to list knowledge articles", err)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"articles": visibleKnowledge(authzSubjectForUser(userID), items), "status": "ok"})
}

var errKnowledgeInvalid = errors.New("knowledge article is invalid")

func devopsKnowledgeDetailHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	id, err := strconv.Atoi(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/knowledge/"), "/"))
	if err != nil || id <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid article id", err)
		return
	}
	subject := authzSubjectForUser(userID)
	read := func() *knowledgeArticle {
		item, err := getKnowledgeArticle(id)
		if err != nil || len(visibleKnowledge(subject, []knowledgeArticle{*item})) == 0 {
			writeAPIError(w, r, http.StatusNotFound, "knowledge article not found", err)
			return nil
		}
		// An article from a problem is changed on the problem, as before.
		item.CanEdit = item.incident != nil && incidentInScope(subject, *item.incident, authzWrite) && canReviewIncidents(userID)
		return item
	}
	item := read()
	if item == nil {
		return
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPatch:
		if !item.CanEdit {
			writeAPIError(w, r, http.StatusForbidden, "Only a reviewer of the incident can change this article.", nil)
			return
		}
		var body struct {
			Title     *string `json:"title"`
			Body      *string `json:"body"`
			Published *bool   `json:"published"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
			return
		}
		title, text, published := item.Title, item.Body, item.Published
		if body.Title != nil {
			title = strings.TrimSpace(*body.Title)
		}
		if body.Body != nil {
			text = strings.TrimSpace(*body.Body)
		}
		if body.Published != nil {
			published = *body.Published
		}
		if title == "" || text == "" || len([]rune(title)) > knowledgeTitleLimit || len([]rune(text)) > knowledgeBodyLimit {
			writeAPIError(w, r, http.StatusBadRequest, "Write a title of up to 300 characters and a text of up to 20,000.", errKnowledgeInvalid)
			return
		}
		if _, err := execContext(`UPDATE knowledge_articles SET title = $2, body = $3, published = $4, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, id, title, text, published); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The article could not be saved. Try again.", err)
			return
		}
		action := "knowledge_edit"
		if published != item.Published {
			action = "knowledge_publish"
			if !published {
				action = "knowledge_unpublish"
			}
		}
		AppendAuditLog(&userID, action, "knowledge_article", strconv.Itoa(id), item.ArticleNumber)
		if item = read(); item == nil {
			return
		}
	default:
		writeMethodNotAllowed(w, r, http.MethodGet, http.MethodPatch)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"article": item, "status": "ok"})
}
