package main

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// "Why did it break?" lists at most three things that happened just before an incident, each with its proof. It never
// says that one of them is the cause. A person confirms that.

type likelyCause struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Why     string `json:"why"`
	Link    string `json:"link"`
	Minutes *int   `json:"minutes_before"` // empty means unknown
	Fit     string `json:"fit"`            // strong, some, weak
	Check   string `json:"check"`
	score   int
}

const causesShown = 3

func causeFit(score int) string {
	switch {
	case score >= 80:
		return "strong"
	case score >= 50:
		return "some"
	}
	return "weak"
}

func bestCauses(found []likelyCause) []likelyCause {
	slices.SortStableFunc(found, func(a, b likelyCause) int { return cmp.Compare(b.score, a.score) })
	out := append([]likelyCause{}, found[:min(len(found), causesShown)]...)
	for i := range out {
		out[i].Fit = causeFit(out[i].score)
	}
	return out
}

// near gives more points to what happened shortly before the incident.
func near(minutes int) int {
	switch {
	case minutes <= 30:
		return 30
	case minutes <= 120:
		return 15
	}
	return 0
}

func changeCauses(changes []incidentRecentChange) []likelyCause {
	out := []likelyCause{}
	for _, c := range changes {
		if c.RuledOut {
			continue
		}
		minutes := c.MinutesBefore
		one := likelyCause{Kind: "release", Title: c.ChangeNumber + " " + c.Title, Why: "This change went to the same service " + c.RelativeBefore + ".", Link: fmt.Sprintf("/changes/%d", c.ID), Minutes: &minutes,
			Check: "Compare the errors before and after this change. If they start with it, think about going back.", score: 40 + near(minutes)}
		if c.LikelyCause {
			one.score += 20
		}
		out = append(out, one)
	}
	return out
}

type causeRow struct {
	Title, Link string
	At          time.Time
}

func readCauseRows(query string, args ...any) ([]causeRow, error) {
	rows, cancel, err := queryRowsWithTimeout(query, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []causeRow{}
	for rows.Next() {
		var c causeRow
		if err := rows.Scan(&c.Title, &c.Link, &c.At); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

type causeSource struct {
	name, kind, why, check string
	base                   int
	query                  string
}

var causeSources = []causeSource{
	{"services it needs", "dependency", "A service that this one needs had an open incident at that time.", "Look at that incident first. This one may end with it.", 60, `
		SELECT i.incident_number || ' ' || i.summary, '/incidents/' || i.id, i.created_at FROM request_incidents i
		WHERE i.project_id = $1 AND i.id <> $4 AND i.created_at BETWEEN $2::timestamp - INTERVAL '24 hours' AND $2::timestamp + INTERVAL '30 minutes' AND i.status NOT IN ('resolved','closed')
		  AND LOWER(i.service) IN (SELECT LOWER(UNNEST(depends_on)) FROM service_map WHERE project_id = $1 AND LOWER(service) = LOWER($3)) ORDER BY i.id DESC LIMIT 5`},
	{"outside providers", "provider", "A provider reported a problem at that time.", "Read the page of the provider and check whether you use this part.", 45, `
		SELECT p.display_name || ': ' || x.title, '/external-status', COALESCE(x.started_at, x.created_at) FROM external_status_incidents x JOIN external_status_providers p ON p.id = x.provider_id
		WHERE EXISTS (SELECT 1 FROM external_status_subscriptions s WHERE s.provider_id = p.id AND s.project_id = $1) AND x.kind = 'incident'
		  AND COALESCE(x.started_at, x.created_at) BETWEEN $2::timestamp - INTERVAL '6 hours' AND $2::timestamp + INTERVAL '15 minutes' AND COALESCE(x.resolved_at, 'infinity') > $2::timestamp - INTERVAL '15 minutes' AND $3::text IS NOT NULL AND $4::int > 0 ORDER BY 3 DESC LIMIT 5`},
	{"Kubernetes failures", "kubernetes", "Kubernetes reported this failure for the same service shortly before.", "Open the failure and read the end of its log.", 50, `
		SELECT COALESCE(NULLIF(workload, ''), pod_name) || ': ' || LEFT(exit_reason, 150), '/k8s-failures/' || id, created_at FROM k8s_failure_records
		WHERE project_id = $1 AND created_at BETWEEN $2::timestamp - INTERVAL '3 hours' AND $2::timestamp + INTERVAL '10 minutes' AND $3 <> '' AND (LOWER(workload) LIKE '%' || LOWER($3) || '%' OR LOWER(pod_name) LIKE '%' || LOWER($3) || '%') AND $4::int > 0 ORDER BY id DESC LIMIT 5`},
	{"cloud resources", "cloud", "This cloud resource of the service was removed shortly before.", "Ask who removed it, and whether the service still needs it.", 45, `
		SELECT r.display_name || ' (' || r.service_type || ')', '/cloud-resources/' || r.id, r.gone_at FROM cloud_resources r JOIN cloud_accounts a ON a.id = r.cloud_account_ref
		WHERE a.project_id = $1 AND r.gone_at BETWEEN $2::timestamp - INTERVAL '36 hours' AND $2::timestamp + INTERVAL '24 hours' AND LOWER(r.service_name) = LOWER($3) AND $3 <> '' AND $4::int > 0 ORDER BY r.gone_at DESC LIMIT 5`},
}

func findCauses(incident requestIncident) ([]likelyCause, []string) {
	found, missed := []likelyCause{}, []string{}
	changes, err := listIncidentRecentChanges(incident)
	if err != nil {
		missed = append(missed, "changes")
	}
	found = append(found, changeCauses(changes)...)
	if incident.ProjectID == nil || *incident.ProjectID <= 0 {
		return bestCauses(found), append(missed, "everything that needs a project, because this incident has none")
	}
	start := incidentStartTime(incident).UTC()
	for _, source := range causeSources {
		rows, err := readCauseRows(source.query, *incident.ProjectID, start, incidentServiceKey(incident), incident.ID)
		if err != nil {
			missed = append(missed, source.name)
			continue
		}
		for _, row := range rows {
			one := likelyCause{Kind: source.kind, Title: strings.TrimSpace(row.Title), Why: source.why, Link: row.Link, Check: source.check, score: source.base}
			if minutes := int(start.Sub(row.At).Minutes()); minutes >= 0 {
				one.Minutes = &minutes
				one.score += near(minutes)
			}
			found = append(found, one)
		}
	}
	return bestCauses(found), missed
}

type causeWords struct {
	Summary string `json:"summary"`
	First   string `json:"first_check"`
}

func checkCauseWords(w *causeWords) error {
	text := strings.ToLower(w.Summary + " " + w.First)
	if strings.TrimSpace(w.Summary) == "" || strings.TrimSpace(w.First) == "" || len(text) > 1500 {
		return errors.New("empty or too long")
	}
	for _, sure := range []string{"caused by", "was caused", "the cause is", "root cause", "because of the"} {
		if strings.Contains(text, sure) {
			return errors.New("the answer sounds certain")
		}
	}
	return nil
}

func handleIncidentWhy(w http.ResponseWriter, r *http.Request, userID int, incident requestIncident) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	causes, missed := findCauses(incident)
	answer := map[string]any{"status": "ok", "causes": causes, "not_checked": missed, "confirmed": incident.CausedBy}
	if incident.ProjectID != nil {
		answer["logs"] = logsAddress(logPattern(*incident.ProjectID), incidentServiceKey(incident), incident.CreatedAt)
		answer["project_id"] = *incident.ProjectID
		answer["may_set_logs"] = devopsUserIsManager(userID)
	}
	if r.URL.Query().Get("ai") == "true" && len(causes) > 0 {
		var words causeWords
		outcome := askModelForm(aiReliability, userID, "likely causes", `An incident is open. "facts" lists things that happened shortly before it. Say in two or three sentences what stands out, and which one check to do first. Nothing is proven, so use words like "may" and never say what the cause is. Form: {"summary":"","first_check":""}.`,
			map[string]any{"incident": incident.Summary, "service": incidentServiceKey(incident), "before": causes, "not_checked": missed}, nil, &words, func() error { return checkCauseWords(&words) })
		answer["ai_note"] = aiNote(outcome)
		if outcome == assistantOutcomeAnswered {
			answer["ai"] = words
		}
	}
	_ = writeJSONResponse(w, http.StatusOK, answer)
}
