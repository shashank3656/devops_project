package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	similarIncidentLimit      = 3
	similarIncidentCandidates = 500
)

// similarIncident is a past incident that looks like the open one, why it matched, and how it was fixed.
type similarIncident struct {
	ID               int    `json:"id"`
	IncidentNumber   string `json:"incident_number"`
	Summary          string `json:"summary"`
	Service          string `json:"service,omitempty"`
	Environment      string `json:"environment,omitempty"`
	Why              string `json:"why"`
	RecoveryNote     string `json:"recovery_note,omitempty"`
	ChangeID         *int   `json:"change_id,omitempty"`
	ChangeNumber     string `json:"change_number,omitempty"`
	MinutesToResolve *int   `json:"minutes_to_resolve,omitempty"`
	StartedAt        string `json:"started_at"`
}

type similarKnownError struct {
	ID            int    `json:"id"`
	ProblemNumber string `json:"problem_number"`
	Summary       string `json:"summary"`
	Workaround    string `json:"workaround"`
	Why           string `json:"why"`
}

type pastIncident struct {
	requestIncident
	ResolvedAt *time.Time
}

func migrateSimilarIncidentSchema() {
	if DB == nil {
		return
	}
	if _, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS incident_similar_dismissals (
			incident_id INTEGER NOT NULL REFERENCES request_incidents(id) ON DELETE CASCADE,
			similar_incident_id INTEGER NOT NULL REFERENCES request_incidents(id) ON DELETE CASCADE,
			dismissed_by INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (incident_id, similar_incident_id)
		)
	`); err != nil {
		logSchemaMigrationWarning("incident_similar", err)
	}
}

var similarStopWords = map[string]bool{
	"about": true, "after": true, "alert": true, "alerts": true, "from": true, "have": true, "high": true, "incident": true,
	"into": true, "issue": true, "issues": true, "more": true, "none": true, "not": true, "past": true, "problem": true,
	"prod": true, "production": true, "requests": true, "request": true, "service": true, "seen": true, "since": true, "some": true, "test": true,
	"than": true, "that": true, "their": true, "there": true, "they": true, "this": true, "users": true, "user": true,
	"when": true, "while": true, "with": true, "and": true, "the": true, "for": true, "are": true, "was": true, "has": true, "all": true,
}

// summaryWords returns the words worth comparing. The service name is left out because it is compared on its own.
func summaryWords(summary, service string) map[string]bool {
	split := func(text string) []string {
		return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	skip := map[string]bool{}
	for _, word := range split(service) {
		skip[word] = true
	}
	words := map[string]bool{}
	for _, word := range split(summary) {
		if len([]rune(word)) < 3 || similarStopWords[word] || skip[word] || strings.IndexFunc(word, unicode.IsLetter) < 0 {
			continue
		}
		if len(word) > 4 && strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss") {
			word = strings.TrimSuffix(word, "s")
		}
		words[word] = true
	}
	return words
}

func sharedWords(a, b map[string]bool) []string {
	shared := []string{}
	for word := range a {
		if b[word] {
			shared = append(shared, word)
		}
	}
	sort.Strings(shared)
	return shared
}

type similarSubject struct {
	Fingerprint, Source, Service, Category, Environment, Summary string
}

func incidentSimilarSubject(item requestIncident) similarSubject {
	return similarSubject{
		Fingerprint: item.Fingerprint, Source: item.AlertSource, Service: incidentServiceKey(item), Category: item.Category,
		Environment: firstNonEmpty(item.Environment, item.RequestEnv), Summary: item.Summary,
	}
}

// scoreSimilar compares by rules only: the same alert, then the same service and category, then shared words.
// It returns 0 when the match is too weak to be worth showing.
func scoreSimilar(open, past similarSubject) (int, string) {
	same := func(a, b string) bool {
		return strings.TrimSpace(a) != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	shared := sharedWords(summaryWords(open.Summary, open.Service), summaryWords(past.Summary, past.Service))
	score := min(len(shared), 5) * 10
	if same(open.Environment, past.Environment) {
		score += 5
	}
	words := ""
	if len(shared) > 0 {
		words = "shared words: " + strings.Join(shared[:min(len(shared), 4)], ", ")
	}
	service := same(open.Service, past.Service)
	switch {
	case same(open.Fingerprint, past.Fingerprint) && strings.EqualFold(strings.TrimSpace(open.Source), strings.TrimSpace(past.Source)):
		return score + 300, "Same alert"
	case service && same(open.Category, past.Category):
		return score + 200, strings.Join(nonEmptyStrings("Same service and category", words), "; ")
	case service && len(shared) >= 1:
		return score + 100, "Same service; " + words
	case len(shared) >= 3:
		return score, "S" + words[1:]
	default:
		return 0, ""
	}
}

func recoveryNoteText(item requestIncident) string {
	for _, note := range []string{item.StatusNote, item.Notes} {
		note = strings.TrimSpace(note)
		if note != "" && !strings.EqualFold(note, "Closed.") && !strings.EqualFold(note, "Resolved.") {
			return truncateWorkspaceText(note, 400)
		}
	}
	return ""
}

func buildSimilarIncidents(open requestIncident, past []pastIncident, dismissed map[int]bool) []similarIncident {
	type match struct {
		item  pastIncident
		score int
		why   string
	}
	matches := []match{}
	subject := incidentSimilarSubject(open)
	for _, item := range past {
		if item.ID == open.ID || dismissed[item.ID] || (item.CreatedAt.After(open.CreatedAt) && !open.CreatedAt.IsZero()) {
			continue
		}
		if score, why := scoreSimilar(subject, incidentSimilarSubject(item.requestIncident)); score > 0 {
			matches = append(matches, match{item, score, why})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].item.CreatedAt.After(matches[j].item.CreatedAt)
	})
	out := []similarIncident{}
	for _, found := range matches[:min(len(matches), similarIncidentLimit)] {
		item := found.item
		row := similarIncident{
			ID: item.ID, IncidentNumber: firstNonEmpty(item.IncidentNumber, formatIncidentNumber(item.ID)), Summary: item.Summary,
			Service: incidentServiceKey(item.requestIncident), Environment: firstNonEmpty(item.Environment, item.RequestEnv),
			Why: found.why, RecoveryNote: recoveryNoteText(item.requestIncident), StartedAt: item.CreatedAt.UTC().Format(time.RFC3339),
			ChangeID: item.SuspectedChangeID, ChangeNumber: item.SuspectedChangeNumber,
		}
		if item.ResolvedAt != nil && !item.ResolvedAt.Before(item.CreatedAt) {
			minutes := int(item.ResolvedAt.Sub(item.CreatedAt) / time.Minute)
			row.MinutesToResolve = &minutes
		}
		out = append(out, row)
	}
	return out
}

// pickKnownError returns the best known error with a workaround, or nil. A problem linked to the incident wins.
func pickKnownError(open requestIncident, problems []problemRecord) *similarKnownError {
	var best *similarKnownError
	bestScore := 0
	for _, problem := range problems {
		if !problem.KnownError || strings.TrimSpace(problem.Workaround) == "" {
			continue
		}
		// A problem record keeps no alert source, so the open incident's source stands in for it.
		score, why := scoreSimilar(incidentSimilarSubject(open), similarSubject{
			Fingerprint: problem.Fingerprint, Source: open.AlertSource, Service: problem.Service, Category: problem.Category,
			Environment: problem.Environment, Summary: problem.Summary,
		})
		if open.ProblemID != nil && *open.ProblemID == problem.ID {
			score, why = 1000, "Linked to this incident"
		}
		if score > bestScore {
			bestScore = score
			best = &similarKnownError{ID: problem.ID, ProblemNumber: problem.ProblemNumber, Summary: problem.Summary, Workaround: problem.Workaround, Why: why}
		}
	}
	return best
}

// loadPastIncidents returns recent resolved incidents the person can see.
func loadPastIncidents(subject authzSubject, excludeID int) ([]pastIncident, error) {
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT i.id, COALESCE(i.incident_number,''), i.project_id, i.owner_user_id, COALESCE(NULLIF(i.service,''), r.service, ''),
		       COALESCE(NULLIF(i.environment,''), r.env, ''), COALESCE(i.fingerprint,''), COALESCE(i.alert_source,''), COALESCE(i.summary,''),
		       COALESCE(i.status_note,''), COALESCE(i.notes,''), i.suspected_change_id, COALESCE(c.change_number,''), COALESCE(m.category,''),
		       i.created_at, m.sla_resolved_at
		FROM request_incidents i
		LEFT JOIN pr_requests r ON r.id = i.request_id
		LEFT JOIN change_requests c ON c.id = i.suspected_change_id
		LEFT JOIN incident_itsm m ON m.incident_id = i.id
		WHERE LOWER(COALESCE(i.status,'')) IN ('resolved', 'closed') AND i.id <> $1
		ORDER BY i.created_at DESC LIMIT $2
	`, excludeID, similarIncidentCandidates)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []pastIncident{}
	for rows.Next() {
		var item pastIncident
		var project, owner, change sql.NullInt64
		var resolved sql.NullTime
		if err := rows.Scan(&item.ID, &item.IncidentNumber, &project, &owner, &item.Service, &item.Environment, &item.Fingerprint,
			&item.AlertSource, &item.Summary, &item.StatusNote, &item.Notes, &change, &item.SuspectedChangeNumber, &item.Category,
			&item.CreatedAt, &resolved); err != nil {
			return nil, err
		}
		item.ProjectID, item.OwnerUserID, item.SuspectedChangeID = nullIntPointer(project), nullIntPointer(owner), nullIntPointer(change)
		if resolved.Valid {
			item.ResolvedAt = &resolved.Time
		}
		if incidentInScope(subject, item.requestIncident, authzRead) {
			out = append(out, item)
		}
	}
	return out, rows.Err()
}

func nullIntPointer(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	out := int(value.Int64)
	return &out
}

func loadSimilarDismissals(incidentID int) (map[int]bool, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT similar_incident_id FROM incident_similar_dismissals WHERE incident_id = $1`, incidentID)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := map[int]bool{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// visibleProblems applies the incident access rule to problem records, which have no rule of their own.
func visibleProblems(subject authzSubject, problems []problemRecord) []problemRecord {
	return slices.DeleteFunc(problems, func(problem problemRecord) bool {
		return !incidentInScope(subject, requestIncident{ID: problem.ID, ProjectID: problem.ProjectID, Environment: problem.Environment}, authzRead)
	})
}

// handleSimilarIncidents serves GET /similar, and POST or DELETE /similar/{id}/not-relevant.
func handleSimilarIncidents(w http.ResponseWriter, r *http.Request, subject authzSubject, incident requestIncident, rest []string) {
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			writeMethodNotAllowed(w, r, http.MethodGet)
			return
		}
		writeSimilarIncidents(w, r, subject, incident)
		return
	}
	otherID, err := strconv.Atoi(rest[0])
	if err != nil || otherID <= 0 || otherID == incident.ID || len(rest) != 2 || rest[1] != "not-relevant" {
		writeAPIError(w, r, http.StatusNotFound, "not found", err)
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeMethodNotAllowed(w, r, http.MethodPost, http.MethodDelete)
		return
	}
	other, err := getRequestIncidentByID(otherID)
	if err != nil || other == nil || !incidentInScope(subject, *other, authzRead) {
		writeAPIError(w, r, http.StatusNotFound, "incident not found", err)
		return
	}
	action := "request_incident_similar_dismiss"
	if r.Method == http.MethodPost {
		_, err = execContext(`
			INSERT INTO incident_similar_dismissals (incident_id, similar_incident_id, dismissed_by) VALUES ($1, $2, $3)
			ON CONFLICT (incident_id, similar_incident_id) DO NOTHING
		`, incident.ID, otherID, subject.UserID)
	} else {
		action = "request_incident_similar_restore"
		_, err = execContext(`DELETE FROM incident_similar_dismissals WHERE incident_id = $1 AND similar_incident_id = $2`, incident.ID, otherID)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The match could not be updated. Try again.", err)
		return
	}
	AppendAuditLog(&subject.UserID, action, "request_incident", strconv.Itoa(incident.ID), fmt.Sprintf("similar incident %d", otherID))
	writeSimilarIncidents(w, r, subject, incident)
}

func writeSimilarIncidents(w http.ResponseWriter, r *http.Request, subject authzSubject, incident requestIncident) {
	var past []pastIncident
	var problems []problemRecord
	var dismissed map[int]bool
	var articles []knowledgeArticle
	var pastErr, problemErr, dismissErr, articleErr error
	runParallel(4,
		func() { past, pastErr = loadPastIncidents(subject, incident.ID) },
		func() { problems, problemErr = listProblemRecords("", "") },
		func() { dismissed, dismissErr = loadSimilarDismissals(incident.ID) },
		func() { articles, articleErr = listKnowledgeArticles() },
	)
	for _, err := range []error{pastErr, problemErr, dismissErr, articleErr} {
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Similar incidents could not be loaded.", err)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":      "ok",
		"similar":     buildSimilarIncidents(incident, past, dismissed),
		"known_error": pickKnownError(incident, visibleProblems(subject, problems)),
		"articles":    matchKnowledge(incident, visibleKnowledge(subject, articles)),
		"can_dismiss": incidentInScope(subject, incident, authzWrite),
	})
}
