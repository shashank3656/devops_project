package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// One list for problems in code, pages, settings, saved keys and packages.

type problemView struct {
	ID        int        `json:"id"`
	ProjectID int        `json:"project_id"`
	Place     string     `json:"place"`
	Service   string     `json:"service"`
	Kind      string     `json:"kind"`
	Part      string     `json:"part"`
	Rule      string     `json:"rule"`
	Title     string     `json:"title"`
	Severity  string     `json:"severity"`
	State     string     `json:"state"`  // proven, review or likely_false
	Status    string     `json:"status"` // the lifecycle that all findings share
	File      string     `json:"file"`
	Line      int        `json:"line"`
	Proof     string     `json:"proof"`
	Why       string     `json:"why"`
	Fix       string     `json:"fix"`
	CWE       string     `json:"cwe"`
	Tool      string     `json:"tool"`
	Owner     string     `json:"owner"`
	DueAt     *time.Time `json:"due_at"`
	FirstSeen time.Time  `json:"first_seen_at"`
	LastSeen  time.Time  `json:"last_seen_at"`
	SourceURL string     `json:"source_url"`
	Attacked  bool       `json:"used_in_attacks"`
	Internet  string     `json:"internet"` // yes or unknown
	Live      string     `json:"live"`     // yes, no or unknown
	HasFix    string     `json:"has_fix"`  // yes or unknown
	Overdue   bool       `json:"overdue"`
	Rank      int        `json:"rank"`
	Reasons   []string   `json:"reasons"`
	AI        *problemAI `json:"ai"`
	Helpful   int        `json:"helpful"`
	Wrong     int        `json:"wrong"`
	LastCheck int        `json:"last_check_id"`
	RepoID    int        `json:"-"`
	TargetID  int        `json:"target_id"`
	Package   string     `json:"package"`       // only for a problem of a package
	FixedIn   string     `json:"fixed_version"` // the first version without the weakness, when it is known
	Direct    bool       `json:"direct"`        // the app asks for this package itself
	DevOnly   bool       `json:"dev_only"`      // the package is only used to develop or build the app
	// Incident is the linked incident, when the person may see it.
	Incident   *problemIncident `json:"incident"`
	falseAlarm bool
}

type problemIncident struct {
	ID     int    `json:"id"`
	Number string `json:"number"`
	Open   bool   `json:"open"`
}

type problemAI struct {
	Explanation string    `json:"explanation"`
	Impact      string    `json:"impact"`
	Fix         string    `json:"fix"`
	CodeChange  string    `json:"code_change"`
	FalseAlarm  bool      `json:"likely_false_alarm"`
	FalseReason string    `json:"false_alarm_reason"`
	At          time.Time `json:"at,omitzero"`
}

type problemFilter struct {
	ID, CheckID, ProjectID, RepoID int
	Status                         string // open or all
}

var severityOrder = map[string]int{"critical": 4, "high": 3, "medium": 2, "low": 1}

// rankProblems sorts by fixed rules in a fixed order. The AI has no part in it.
// A place that is open to the internet counts for serious problems only, so a missing page header never
// comes before a stolen password.
func rankProblems(items []problemView) {
	yes := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	slices.SortFunc(items, func(a, b problemView) int {
		key := func(p problemView) []int {
			serious := severityOrder[p.Severity] >= 3
			return []int{yes(p.Status != vulnLifeFixed && p.Status != vulnLifeFalsePos && p.Status != vulnLifeAccepted), yes(p.Attacked && !p.DevOnly), yes(serious && p.Internet == "yes"), severityOrder[p.Severity], yes(p.Live == "yes"), yes(p.HasFix == "yes"), yes(p.Overdue)}
		}
		if order := slices.Compare(key(b), key(a)); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	for i := range items {
		p := &items[i]
		p.Rank, p.Reasons = i+1, []string{}
		add := func(ok bool, text string) {
			if ok {
				p.Reasons = append(p.Reasons, text)
			}
		}
		add(p.Attacked, "This weakness is used in real attacks")
		add(p.DevOnly, "This package is only used to develop or build the app")
		add(p.Internet == "yes", "It can be reached from the internet")
		p.Reasons = append(p.Reasons, "Seriousness: "+strings.ToLower(severityLabel(p.Severity)))
		add(p.Live == "yes", "It is on the live site")
		add(p.HasFix == "yes", "A fix is known")
		add(p.Overdue, "It is past its due date")
		add(p.Internet == "unknown", "Unknown: whether it can be reached from the internet")
		add(p.Live == "unknown" && !p.DevOnly, "Unknown: whether it is on the live site")
	}
}

func listProblems(userID int, filter problemFilter) ([]problemView, error) {
	seeAll, ids, err := visibleServiceProjectIDs(userID)
	if err != nil {
		return nil, err
	}
	where, args := vulnProjectFilter(seeAll, ids, "COALESCE(NULLIF(f.project_id,0), r.project_id)", nil)
	add := func(text string, value any) {
		args = append(args, value)
		where += fmt.Sprintf(text, len(args))
	}
	if filter.ID > 0 {
		add(" AND f.id = $%d", filter.ID)
	}
	if filter.ProjectID > 0 {
		add(" AND COALESCE(NULLIF(f.project_id,0), r.project_id) = $%d", filter.ProjectID)
	}
	if filter.RepoID > 0 {
		add(" AND f.repo_id = $%d", filter.RepoID)
	}
	if filter.CheckID > 0 {
		// The package check of the same run belongs to the result as well.
		add(" AND (d.last_check_id = $%[1]d OR (d.finding_id IS NULL AND f.last_scan_id = (SELECT package_scan_id FROM app_checks WHERE id = $%[1]d)))", filter.CheckID)
	}
	if filter.Status != "all" {
		where += " AND f.lifecycle NOT IN ('fixed','withdrawn','false_positive')"
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT f.id, COALESCE(NULLIF(f.project_id,0), r.project_id, 0), CASE WHEN r.provider = 'web' THEN r.name ELSE r.owner || '/' || r.name END, COALESCE(s.service,''),
		       COALESCE(d.kind,'package'), COALESCE(d.part,'packages'), COALESCE(d.rule,f.canonical_id), COALESCE(d.title, f.package_name || ' ' || f.installed_version || ': ' || a.title), COALESCE(d.severity,a.severity),
		       COALESCE(d.state, CASE WHEN f.confidence = 'confirmed' THEN 'proven' ELSE 'review' END), f.lifecycle, COALESCE(d.file,f.path), COALESCE(d.line,0),
		       COALESCE(d.proof, f.package_name || ' ' || f.installed_version || ' is listed in this file'), COALESCE(d.why, a.summary), COALESCE(d.fix, CASE WHEN f.first_fixed_version <> '' THEN 'Update ' || f.package_name || ' to version ' || f.first_fixed_version || ' or later.' ELSE 'No fixed version is known yet.' END),
		       COALESCE(d.cwe,''), COALESCE(d.tool,'Package check'), f.owner, f.due_at, f.first_seen_at, f.last_seen_at, a.source_url, a.kev,
		       r.provider = 'web' OR COALESCE(d.rule LIKE 'secret.%' AND d.state = 'proven', FALSE),
		       COALESCE(NULLIF(LOWER(t.environment),''), NULLIF(LOWER(s.environment),''), ''),
		       d.fix IS NOT NULL OR f.first_fixed_version <> '', ai.answer_json, COALESCE(ai.false_alarm,FALSE), ai.created_at,
		       (SELECT COUNT(*) FROM check_finding_feedback b WHERE b.finding_id = f.id AND b.helpful), (SELECT COUNT(*) FROM check_finding_feedback b WHERE b.finding_id = f.id AND NOT b.helpful),
		       COALESCE(d.last_check_id,0), f.repo_id, COALESCE(t.id,0),
		       CASE WHEN d.finding_id IS NULL THEN f.package_name ELSE '' END, CASE WHEN d.finding_id IS NULL THEN f.first_fixed_version ELSE '' END, d.finding_id IS NULL AND COALESCE(f.dev,FALSE), COALESCE(f.direct,FALSE),
		       COALESCE(i.id,0), COALESCE(i.project_id,0), COALESCE(i.incident_number,''), COALESCE(LOWER(i.status),'') NOT IN ('resolved','closed','cancelled')
		FROM vuln_findings f
		JOIN vuln_advisories a ON a.id = f.advisory_id
		JOIN vuln_repositories r ON r.id = f.repo_id
		LEFT JOIN check_finding_details d ON d.finding_id = f.id
		LEFT JOIN check_finding_ai ai ON ai.finding_id = f.id
		LEFT JOIN check_targets t ON r.provider = 'web' AND r.owner = 'site-' || t.id
		LEFT JOIN service_map s ON s.id = COALESCE(f.service_id, t.service_id)
		LEFT JOIN request_incidents i ON i.id = f.linked_incident_id
		WHERE f.confidence IN ('confirmed','potential','needs_verification') `+where+`
		ORDER BY f.lifecycle IN ('fixed','false_positive','withdrawn'), a.kev DESC, CASE COALESCE(d.severity,a.severity) WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END, f.id DESC LIMIT 2000`, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []problemView{}
	now := time.Now()
	for rows.Next() {
		var p problemView
		var internet, hasFix bool
		var environment string
		var answer *string
		var answered *time.Time
		var incident problemIncident
		var incidentProject int
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.Place, &p.Service, &p.Kind, &p.Part, &p.Rule, &p.Title, &p.Severity, &p.State, &p.Status, &p.File, &p.Line, &p.Proof, &p.Why, &p.Fix, &p.CWE, &p.Tool, &p.Owner, &p.DueAt, &p.FirstSeen, &p.LastSeen, &p.SourceURL,
			&p.Attacked, &internet, &environment, &hasFix, &answer, &p.falseAlarm, &answered, &p.Helpful, &p.Wrong, &p.LastCheck, &p.RepoID, &p.TargetID, &p.Package, &p.FixedIn, &p.DevOnly, &p.Direct, &incident.ID, &incidentProject, &incident.Number, &incident.Open); err != nil {
			return nil, err
		}
		if incident.ID > 0 && (seeAll || slices.Contains(ids, incidentProject)) {
			incident.Number = firstNonEmpty(incident.Number, formatIncidentNumber(incident.ID))
			p.Incident = &incident
		}
		p.Internet = map[bool]string{true: "yes", false: "unknown"}[internet]
		p.HasFix = map[bool]string{true: "yes", false: "unknown"}[hasFix]
		p.Live = "unknown"
		if environment != "" && !p.DevOnly {
			p.Live = map[bool]string{true: "yes", false: "no"}[isProductionName(environment)]
		}
		p.Overdue = p.DueAt != nil && p.DueAt.Before(now)
		if answer != nil {
			ai := problemAI{}
			if json.Unmarshal([]byte(*answer), &ai) == nil {
				if answered != nil {
					ai.At = *answered
				}
				p.AI = &ai
			}
		}
		if p.falseAlarm && p.State == findingReview {
			p.State = "likely_false"
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rankProblems(out)
	return out, nil
}

// linkProblemsToIncident records the new incident on the problems it was opened for. A problem that the person
// can't see is left out, and a problem that already has an open incident keeps it.
func linkProblemsToIncident(userID int, problemIDs []int, incident requestIncident) {
	if len(problemIDs) == 0 {
		return
	}
	items, err := listProblems(userID, problemFilter{Status: "all"})
	if err != nil {
		log.Printf("[Checks] incident %d was not linked to its problems: %v", incident.ID, err)
		return
	}
	number := firstNonEmpty(incident.IncidentNumber, formatIncidentNumber(incident.ID))
	for _, p := range items {
		if !slices.Contains(problemIDs, p.ID) || (p.Incident != nil && p.Incident.Open) {
			continue
		}
		if _, err := execContext(`UPDATE vuln_findings SET linked_incident_id = $2 WHERE id = $1`, p.ID, incident.ID); err != nil {
			log.Printf("[Checks] incident %d was not linked to problem %d: %v", incident.ID, p.ID, err)
			continue
		}
		noteFinding(p.ID, userID, "linked", "Incident "+number+" was opened")
	}
}

func loadProblem(userID, id int) (problemView, error) {
	items, err := listProblems(userID, problemFilter{ID: id, Status: "all"})
	if err != nil || len(items) != 1 {
		return problemView{}, errors.Join(err, errors.New("not found"))
	}
	return items[0], nil
}

func problemsHandler(w http.ResponseWriter, r *http.Request, userID int, parts []string) {
	if len(parts) == 0 {
		project, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		items, err := listProblems(userID, problemFilter{ProjectID: project, Status: r.URL.Query().Get("status")})
		if err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "problems": items, "routes": findRoutes(items)})
		return
	}
	id, _ := strconv.Atoi(parts[0])
	problem, err := loadProblem(userID, id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "This problem was not found.", nil)
		return
	}
	step := ""
	if len(parts) > 1 {
		step = parts[1]
	}
	switch {
	case step == "" && r.Method == http.MethodGet:
		_, events, err := getVulnFinding(userID, id)
		if err != nil {
			events = []map[string]any{}
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "problem": problem, "events": events, "exceptions": listVulnExceptions(id)})
	case step == "explain" && r.Method == http.MethodPost:
		outcome := explainProblem(userID, problem)
		problem, err = loadProblem(userID, id)
		if err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "problem": problem, "note": aiNote(outcome)})
	case step == "draft-test" && r.Method == http.MethodPost:
		serveDraftTest(w, r, userID, problem)
	case step == "feedback" && r.Method == http.MethodPost:
		var body struct {
			Helpful bool `json:"helpful"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || problem.AI == nil {
			writeAPIError(w, r, http.StatusBadRequest, "There is no AI text to rate.", nil)
			return
		}
		if _, err := execContext(`INSERT INTO check_finding_feedback (finding_id, user_id, helpful) VALUES ($1,$2,$3) ON CONFLICT (finding_id, user_id) DO UPDATE SET helpful = EXCLUDED.helpful, created_at = CURRENT_TIMESTAMP`, id, userID, body.Helpful); err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
	case step == "check-again" && r.Method == http.MethodPost:
		ask := checkRequest{Kind: problem.Kind, RepoID: problem.RepoID, TargetID: problem.TargetID, Confirmed: true}
		if problem.Kind == "package" || problem.Kind == "imported" {
			ask.Kind = "code"
		}
		if problem.Kind == "api" {
			level := ""
			if err := queryRowContext(`SELECT level FROM app_checks WHERE id = $1`, problem.LastCheck).Scan(&level); err == nil {
				ask.Active = level != checkRead
			}
		}
		started, err := startAppCheck(r.Context(), userID, ask, "again")
		if err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		noteFinding(id, userID, "checked again", fmt.Sprintf("Check %d was started", started))
		_ = writeJSONResponse(w, http.StatusCreated, map[string]any{"status": "ok", "id": started})
	default:
		writeMethodNotAllowed(w, r)
	}
}

// ---- AI ----

const explainTask = `You explain one security problem to a developer who is not a security expert. ` +
	`Return JSON with these fields: "explanation" (what is wrong, at most 3 sentences), "impact" (what could happen, at most 2 sentences), "fix" (what to do, at most 4 sentences), ` +
	`"code_change" (a small changed version of the shown lines, or an empty string when no lines are shown), "likely_false_alarm" (true or false), "false_alarm_reason" (one sentence, or an empty string). ` +
	`Say that it is a likely false alarm only when the shown lines prove it.`

func checkProblemAI(ai *problemAI, sawCode bool) error {
	for _, part := range []struct {
		text string
		most int
		need bool
	}{{ai.Explanation, 900, true}, {ai.Impact, 600, true}, {ai.Fix, 1200, true}, {ai.CodeChange, 4000, false}, {ai.FalseReason, 400, ai.FalseAlarm}} {
		if len(part.text) > part.most || (part.need && strings.TrimSpace(part.text) == "") {
			return errors.New("a part is missing or too long")
		}
	}
	if !sawCode && (ai.CodeChange != "" || ai.FalseAlarm) {
		return errors.New("a claim about code that was not shown")
	}
	return nil
}

func explainProblem(userID int, p problemView) string {
	area, err := readAIArea(aiSecurity)
	if err != nil {
		return assistantOutcomeFailed
	}
	facts := map[string]any{"rule": p.Rule, "title": p.Title, "severity": p.Severity, "file": p.File, "line": p.Line, "what_the_rule_says": p.Why, "advice_of_the_rule": p.Fix, "weakness_number": p.CWE}
	data := []modelData{}
	// A page of a public site is no source code. Lines from a repository are sent only when a manager allowed it.
	sawCode := area.AllowCode || p.Kind == "web" || p.Kind == "api"
	if sawCode {
		data = append(data, modelData{"what the check saw", p.Proof})
		if p.Kind == "code" && p.Part != "secret" {
			if lines := linesAround(p); lines != "" {
				data = append(data, modelData{"lines around it", lines})
			}
		}
	}
	answer := problemAI{}
	outcome := askModelForm(aiSecurity, userID, "explain problem", explainTask, facts, data, &answer, func() error { return checkProblemAI(&answer, sawCode) })
	if outcome != assistantOutcomeAnswered {
		return outcome
	}
	// The AI may doubt a problem that needs a review. It can't doubt one that was proven.
	if p.State == findingProven {
		answer.FalseAlarm, answer.FalseReason = false, ""
	}
	raw, err := json.Marshal(answer)
	if err != nil {
		return assistantOutcomeFailed
	}
	if _, err := execContext(`INSERT INTO check_finding_ai (finding_id, answer_json, false_alarm) VALUES ($1,$2,$3) ON CONFLICT (finding_id) DO UPDATE SET answer_json = $2, false_alarm = $3, created_at = CURRENT_TIMESTAMP`, p.ID, string(raw), answer.FalseAlarm); err != nil {
		log.Printf("[Checks] the explanation of problem %d was not saved: %v", p.ID, err)
		return assistantOutcomeFailed
	}
	return outcome
}

type draftTest struct {
	Test string `json:"test"`
	Runs string `json:"runs"`
	Note string `json:"note"`
}

func checkDraftTest(d *draftTest) error {
	if strings.TrimSpace(d.Test) == "" || len(d.Test) > 6000 || strings.TrimSpace(d.Runs) == "" || len(d.Runs) > 200 || strings.ContainsAny(d.Runs, "\n;|&`$<>") || len(d.Note) > 600 {
		return errors.New("a part is missing or too long")
	}
	return nil
}

// serveDraftTest lets the AI write a test for one problem in the code. Nothing is run or saved.
func serveDraftTest(w http.ResponseWriter, r *http.Request, userID int, p problemView) {
	area, err := readAIArea(aiSecurity)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The AI settings could not be read.", err)
		return
	}
	if p.Kind != "code" || p.Part == "secret" {
		writeAPIError(w, r, http.StatusConflict, "A test can be drafted only for a problem in the code.", nil)
		return
	}
	if area.Enabled && !area.AllowCode {
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "note": "A manager must allow source code for security in Assistant settings first."})
		return
	}
	lines := linesAround(p)
	if lines == "" {
		writeAPIError(w, r, http.StatusBadGateway, "The code around this problem could not be read.", nil)
		return
	}
	var draft draftTest
	outcome := askModelForm(aiSecurity, userID, "draft a test", `Write one short automatic test that fails while this problem is in the code and passes when it is fixed. Use the language of the file and its usual test tool. Send only harmless input, and never connect to a real system. Form: {"test":"the test file","runs":"the one command that runs it","note":"what the developer must adapt"}.`,
		map[string]any{"title": p.Title, "file": p.File, "line": p.Line, "what_the_rule_says": p.Why, "advice_of_the_rule": p.Fix}, []modelData{{"lines around it", lines}}, &draft, func() error { return checkDraftTest(&draft) })
	answer := map[string]any{"status": "ok", "note": aiNote(outcome)}
	if outcome == assistantOutcomeAnswered {
		answer["draft"] = draft
	}
	_ = writeJSONResponse(w, http.StatusOK, answer)
}

func linesAround(p problemView) string {
	provider, owner, name, branch, err := repositoryName(p.RepoID)
	if err != nil || p.Line <= 0 {
		return ""
	}
	content, ok, err := fetchVulnRepoFile(provider, owner, name, p.File, branch)
	if err != nil || !ok {
		return ""
	}
	lines := strings.Split(content, "\n")
	from, to := max(0, p.Line-12), min(len(lines), p.Line+12)
	if from >= to {
		return ""
	}
	return strings.Join(lines[from:to], "\n")
}

// explainWorstFindings prepares the text for the first problems, so the result page has it at once.
func explainWorstFindings(check appCheck) {
	if area, err := readAIArea(aiSecurity); err != nil || !area.Enabled || !copilotModelReady() {
		return
	}
	items, err := listProblems(check.CreatedBy, problemFilter{CheckID: check.ID})
	if err != nil {
		return
	}
	for i, p := range items {
		if i >= 5 {
			return
		}
		if p.AI == nil && explainProblem(check.CreatedBy, p) == aiOutcomeLimit {
			return
		}
	}
}

// ---- report ----

var checkReportPage = template.Must(template.New("report").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Check of {{.Check.Place}}</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:52rem;margin:2rem auto;padding:0 1rem;color:#172033}h1,h2,h3{line-height:1.25}article{border-top:1px solid #ccd3df;padding:1rem 0;break-inside:avoid}pre{white-space:pre-wrap;overflow-wrap:anywhere;background:#f3f5f9;padding:.75rem;border-radius:.4rem}dt{font-weight:600}</style></head><body>
<h1>Check of {{.Check.Place}}</h1><p>Finished {{.When}}. {{.Open}} open problems, {{.Fixed}} fixed.{{if .Check.Commit}} Code version {{.Check.Commit}}.{{end}}</p>
<h2>What was checked</h2><ul>{{range .Check.Checked}}<li>{{.}}</li>{{end}}</ul><h2>What was not checked</h2><ul>{{range .Check.Skipped}}<li>{{.}}</li>{{else}}<li>Nothing was left out.</li>{{end}}</ul>
<h2>Problems</h2>{{range .Problems}}<article><h3>{{.Rank}}. {{.Title}}</h3><dl><dt>Seriousness</dt><dd>{{.Severity}}</dd><dt>State</dt><dd>{{if eq .State "proven"}}Proven{{else if eq .State "likely_false"}}Likely false alarm{{else}}Needs review{{end}}, {{.Status}}</dd><dt>Where</dt><dd>{{.File}}{{if .Line}}, line {{.Line}}{{end}}</dd><dt>Rule</dt><dd>{{.Rule}} {{.CWE}}</dd></dl>{{if .Proof}}<pre>{{.Proof}}</pre>{{end}}<p>{{.Why}}</p><p><strong>What to do:</strong> {{.Fix}}</p></article>{{else}}<p>This check found no problems. That is not a promise that there are none.</p>{{end}}</body></html>`))

func writeCheckReport(w http.ResponseWriter, r *http.Request, userID int, check appCheck) {
	if check.FinishedAt == nil {
		writeAPIError(w, r, http.StatusConflict, "The check is still running.", nil)
		return
	}
	items, err := listProblems(userID, problemFilter{CheckID: check.ID, Status: "all"})
	if err != nil {
		writeCheckProblem(w, r, err)
		return
	}
	fixed := 0
	for _, p := range items {
		if p.Status == vulnLifeFixed {
			fixed++
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="check-%d.html"`, check.ID))
	if err := checkReportPage.Execute(w, map[string]any{"Check": check, "Problems": items, "When": check.FinishedAt.UTC().Format("2 January 2006, 15:04 UTC"), "Fixed": fixed, "Open": len(items) - fixed}); err != nil {
		log.Printf("[Checks] the report of check %d was cut: %v", check.ID, err)
	}
}
