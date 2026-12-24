package main

import (
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"
)

// Evidence shown beside an approval decision. The risk level comes only from the written rules in
// assessApprovalRisk, so the page can always say why. Missing evidence is reported as unknown.

const (
	approvalRiskHigh    = "high"
	approvalRiskMedium  = "medium"
	approvalRiskUnknown = "unknown"
	approvalRiskLow     = "low"

	approvalStateClear   = "clear"
	approvalStateReview  = "review"
	approvalStateProblem = "problem"
	approvalStateUnknown = "unknown"

	// Requests have no planned time, so conflicts are checked for the day after the decision.
	approvalConflictWindow = 24 * time.Hour
	approvalQueueLimit     = 100
	approvalQueueWorkers   = 6
	requestDetailWorkers   = 8
)

type approvalRisk struct {
	Level   string   `json:"level"`
	Reasons []string `json:"reasons"`
	Missing []string `json:"missing"`
}

type approvalEvidenceCard struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	State   string   `json:"state"`
	Summary string   `json:"summary"`
	Details []string `json:"details"`
}

type approvalEvidence struct {
	Risk  approvalRisk           `json:"risk"`
	Cards []approvalEvidenceCard `json:"cards"`
}

type approvalFacts struct {
	Env              string
	Service          string
	HasProject       bool
	Plan             planReview
	Policy           policyCheckSummary
	Cost             requestCostCheck
	Budget           int
	Runbook          prodRunbookGateResult
	HighRiskMerge    highRiskMergeGateResult
	Merge            *repoDeployEvent
	ConflictsChecked bool
	Conflicts        []changeClash
}

func (f approvalFacts) overBudget() bool {
	return f.Budget > 0 && f.Cost.HasInfracost && f.Cost.MonthlyCost > float64(f.Budget)
}

func (f approvalFacts) frozen() bool {
	for _, clash := range f.Conflicts {
		if clash.Kind == "freeze" {
			return true
		}
	}
	return false
}

func countLabel(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func planRemovalText(plan planReview) string {
	parts := []string{}
	if n := planPureDestroys(plan); n > 0 {
		parts = append(parts, "deletes "+countLabel(n, "resource", "resources"))
	}
	if plan.Replace > 0 {
		parts = append(parts, "replaces "+countLabel(plan.Replace, "resource", "resources"))
	}
	return strings.Join(parts, " and ")
}

// assessApprovalRisk applies the written rules. A request with no plan or no policy results is never low.
func assessApprovalRisk(f approvalFacts) approvalRisk {
	high, medium, missing := []string{}, []string{}, []string{}
	prod := envEqualsProd(f.Env)

	switch {
	case !f.Plan.HasPlan:
		missing = append(missing, "No Terraform plan has been received.")
	case planDestroysResources(f.Plan) && prod:
		high = append(high, "The plan "+planRemovalText(f.Plan)+" in production.")
	case planDestroysResources(f.Plan):
		medium = append(medium, "The plan "+planRemovalText(f.Plan)+".")
	}
	switch f.Policy.State {
	case "pass":
	case "fail":
		high = append(high, countLabel(f.Policy.Blocking, "critical or high policy finding", "critical or high policy findings")+" not fixed.")
	case "warn":
		medium = append(medium, countLabel(f.Policy.Failed, "lower-severity policy finding", "lower-severity policy findings")+" to review.")
	default:
		missing = append(missing, "No policy results have been received.")
	}
	if f.HighRiskMerge.Required {
		high = append(high, "A high-risk merge on this request has not been acknowledged.")
	}
	if f.frozen() {
		high = append(high, "A deployment freeze is active or starts within 24 hours.")
	}
	if f.overBudget() {
		high = append(high, "The planned cost is above the project's monthly budget.")
	}
	if prod {
		medium = append(medium, "It changes production.")
		if isStatefulService(f.Service) {
			medium = append(medium, "It changes a service that stores data.")
		}
	}
	if f.Runbook.Required {
		medium = append(medium, "No runbook covers this production service.")
	}
	if len(f.Conflicts) > 0 && !f.frozen() {
		medium = append(medium, "Other work on this service is planned within 24 hours.")
	}

	risk := approvalRisk{Reasons: append(high, medium...), Missing: missing}
	switch {
	case len(high) > 0:
		risk.Level = approvalRiskHigh
	case len(medium) > 0:
		risk.Level = approvalRiskMedium
	case len(missing) > 0:
		risk.Level = approvalRiskUnknown
	default:
		risk.Level = approvalRiskLow
	}
	return risk
}

func buildApprovalEvidence(f approvalFacts) approvalEvidence {
	return approvalEvidence{
		Risk: assessApprovalRisk(f),
		Cards: []approvalEvidenceCard{
			approvalPlanCard(f), approvalPolicyCard(f), approvalCostCard(f),
			approvalConflictCard(f), approvalRunbookCard(f), approvalReleaseCard(f),
		},
	}
}

func approvalPlanCard(f approvalFacts) approvalEvidenceCard {
	card := approvalEvidenceCard{Key: "plan", Title: "Plan", Details: []string{}}
	switch {
	case !f.Plan.HasPlan:
		card.State, card.Summary = approvalStateUnknown, "Unknown. CI has not sent a Terraform plan for this request."
		return card
	case f.Plan.NoChanges:
		card.State, card.Summary = approvalStateClear, "The plan makes no changes."
		return card
	}
	created := f.Plan.Add - f.Plan.Replace
	if created < 0 {
		created = 0
	}
	card.Summary = fmt.Sprintf("%d to create, %d to change, %d to replace, %d to delete.", created, f.Plan.Change, f.Plan.Replace, planPureDestroys(f.Plan))
	card.State = approvalStateClear
	if planDestroysResources(f.Plan) {
		card.State = approvalStateReview
		if envEqualsProd(f.Env) {
			card.State = approvalStateProblem
		}
	}
	for _, change := range f.Plan.Changes {
		if len(card.Details) == 5 {
			break
		}
		if change.Action == "destroy" || change.Action == "replace" {
			card.Details = append(card.Details, map[string]string{"destroy": "Deletes ", "replace": "Replaces "}[change.Action]+change.Address)
		}
	}
	return card
}

func approvalPolicyCard(f approvalFacts) approvalEvidenceCard {
	card := approvalEvidenceCard{Key: "policy", Title: "Policy", Details: []string{}}
	switch f.Policy.State {
	case "pass":
		card.State, card.Summary = approvalStateClear, countLabel(f.Policy.Passed, "check", "checks")+" passed."
	case "warn":
		card.State, card.Summary = approvalStateReview, countLabel(f.Policy.Failed, "lower-severity finding", "lower-severity findings")+" to review."
	case "fail":
		card.State, card.Summary = approvalStateProblem, countLabel(f.Policy.Blocking, "critical or high finding", "critical or high findings")+". These block the merge."
	default:
		card.State, card.Summary = approvalStateUnknown, "Unknown. No policy results have been received for this request."
		return card
	}
	for _, tool := range f.Policy.Tools {
		for _, finding := range tool.Findings {
			if len(card.Details) < 5 && (policySeverityBlocks(finding.Severity) || f.Policy.State == "warn") {
				card.Details = append(card.Details, strings.TrimSpace(finding.Rule+" "+finding.Message))
			}
		}
	}
	return card
}

func approvalCostCard(f approvalFacts) approvalEvidenceCard {
	card := approvalEvidenceCard{Key: "cost", Title: "Cost", Details: []string{}}
	if !f.Cost.HasInfracost {
		card.State, card.Summary = approvalStateUnknown, "Unknown. No cost has been worked out from the plan."
		if f.Cost.EstimateHigh > 0 {
			card.Details = append(card.Details, fmt.Sprintf("A rough guide for this kind of service is %d to %d USD a month.", f.Cost.EstimateLow, f.Cost.EstimateHigh))
		}
		return card
	}
	card.State = approvalStateClear
	card.Summary = fmt.Sprintf("%.0f %s a month, %+.0f from today.", f.Cost.MonthlyCost, f.Cost.Currency, f.Cost.DiffMonthlyCost)
	if f.Cost.Variance == "above" {
		card.State = approvalStateReview
		card.Details = append(card.Details, "This is higher than expected for this kind of service.")
	}
	if f.Budget <= 0 {
		card.Details = append(card.Details, "The project has no monthly budget set.")
	} else {
		card.Details = append(card.Details, fmt.Sprintf("The project's monthly budget is %d USD.", f.Budget))
	}
	if f.overBudget() {
		card.State = approvalStateProblem
	}
	return card
}

func approvalConflictCard(f approvalFacts) approvalEvidenceCard {
	card := approvalEvidenceCard{Key: "conflicts", Title: "Conflicts", Details: []string{}}
	if !f.ConflictsChecked {
		card.State, card.Summary = approvalStateUnknown, "Unknown. The request is not linked to a project, so conflicts cannot be checked."
		return card
	}
	if len(f.Conflicts) == 0 {
		card.State, card.Summary = approvalStateClear, "No freeze, maintenance, or change found in the next 24 hours."
		return card
	}
	card.State = approvalStateReview
	if f.frozen() {
		card.State = approvalStateProblem
	}
	card.Summary = countLabel(len(f.Conflicts), "conflict", "conflicts") + " in the next 24 hours."
	for _, clash := range f.Conflicts {
		if len(card.Details) == 5 {
			break
		}
		card.Details = append(card.Details, clash.Detail)
	}
	return card
}

func approvalRunbookCard(f approvalFacts) approvalEvidenceCard {
	card := approvalEvidenceCard{Key: "runbook", Title: "Runbook", Details: []string{}}
	switch {
	case !envEqualsProd(f.Env):
		card.State, card.Summary = approvalStateClear, "Only production requests need a runbook."
	case f.Runbook.Required:
		card.State, card.Summary = approvalStateReview, f.Runbook.Message
	default:
		card.State, card.Summary = approvalStateClear, countLabel(len(f.Runbook.Runbooks), "runbook covers", "runbooks cover")+" this service."
		for i, runbook := range f.Runbook.Runbooks {
			if i == 3 {
				break
			}
			card.Details = append(card.Details, runbook.Title)
		}
	}
	return card
}

func approvalReleaseCard(f approvalFacts) approvalEvidenceCard {
	card := approvalEvidenceCard{Key: "releases", Title: "Similar releases", Details: []string{}}
	event := f.HighRiskMerge.Event
	if event == nil {
		event = f.Merge
	}
	if event == nil {
		card.State, card.Summary = approvalStateUnknown, "Unknown. No merged release is linked to this request yet, so there is nothing to compare."
		return card
	}
	similar := event.SimilarMerges
	if len(similar) == 0 {
		similar = f.HighRiskMerge.SimilarMerges
	}
	reverted := 0
	for _, merge := range similar {
		line := strings.TrimSpace(fmt.Sprintf("#%d %s", merge.PRNumber, firstNonEmpty(merge.Headline, merge.Title)))
		if merge.LaterRevert != nil {
			reverted++
			line += fmt.Sprintf(" (reverted by #%d)", merge.LaterRevert.PRNumber)
		}
		if len(card.Details) < 3 {
			card.Details = append(card.Details, line)
		}
	}
	card.State = approvalStateClear
	card.Summary = countLabel(len(similar), "similar release", "similar releases") + ", none reverted."
	if len(similar) == 0 {
		card.Summary = "No similar release found."
	}
	if reverted > 0 {
		card.State = approvalStateReview
		card.Summary = fmt.Sprintf("%s, %d reverted.", countLabel(len(similar), "similar release", "similar releases"), reverted)
	}
	if f.HighRiskMerge.Required {
		card.State = approvalStateProblem
		card.Summary = f.HighRiskMerge.Message
	}
	return card
}

// approvalLookups remembers project-level answers while one queue is built.
type approvalLookups struct {
	mu        sync.Mutex
	budgets   map[int]int
	runbooks  map[string]prodRunbookGateResult
	conflicts map[string][]changeClash
}

func newApprovalLookups() *approvalLookups {
	return &approvalLookups{budgets: map[int]int{}, runbooks: map[string]prodRunbookGateResult{}, conflicts: map[string][]changeClash{}}
}

func rememberApprovalLookup[K comparable, V any](mu *sync.Mutex, cache map[K]V, key K, load func() V) V {
	mu.Lock()
	value, ok := cache[key]
	mu.Unlock()
	if ok {
		return value
	}
	value = load()
	mu.Lock()
	cache[key] = value
	mu.Unlock()
	return value
}

// runParallel runs independent lookups together, at most limit at a time. A panic is raised again here, in the
// caller, so one bad request cannot stop the server.
func runParallel(limit int, tasks ...func()) {
	var wg sync.WaitGroup
	var once sync.Once
	var failure any
	slots := make(chan struct{}, limit)
	for _, task := range tasks {
		wg.Add(1)
		slots <- struct{}{}
		go func(task func()) {
			defer func() {
				if err := recover(); err != nil {
					once.Do(func() { failure = err })
				}
				<-slots
				wg.Done()
			}()
			task()
		}(task)
	}
	wg.Wait()
	if failure != nil {
		panic(failure)
	}
}

func loadApprovalFacts(req *PRRequest, lookups *approvalLookups) approvalFacts {
	facts := approvalFacts{
		Plan: buildPlanReview(req), Policy: buildPolicyCheckSummary(req.ID), Cost: buildRequestCostCheck(req),
		HighRiskMerge: evaluateHighRiskMergeAck(req),
	}
	loadApprovalScopeFacts(&facts, req, lookups)
	return facts
}

// loadRequestApprovalFacts loads what the request page shows for one request, together.
func loadRequestApprovalFacts(req *PRRequest) approvalFacts {
	facts, scope := approvalFacts{}, approvalFacts{}
	runParallel(4,
		func() { facts.Plan = buildPlanReview(req) },
		func() { facts.Policy = buildPolicyCheckSummary(req.ID) },
		func() { facts.Cost = buildRequestCostCheck(req) },
		func() { facts.HighRiskMerge = evaluateHighRiskMergeAck(req) },
		func() { facts.Merge, _ = lookupLatestMerge(req.ID, req, latestMergeWindow, false) },
		func() { loadApprovalScopeFacts(&scope, req, newApprovalLookups()) },
	)
	scope.Plan, scope.Policy, scope.Cost, scope.HighRiskMerge, scope.Merge = facts.Plan, facts.Policy, facts.Cost, facts.HighRiskMerge, facts.Merge
	return scope
}

// loadApprovalScopeFacts fills in what depends on the project, environment, and service.
func loadApprovalScopeFacts(facts *approvalFacts, req *PRRequest, lookups *approvalLookups) {
	facts.Env, facts.Service = req.Env, req.Service
	facts.HasProject = req.ProjectID != nil && *req.ProjectID > 0
	projectID := 0
	if facts.HasProject {
		projectID = *req.ProjectID
		facts.Budget = rememberApprovalLookup(&lookups.mu, lookups.budgets, projectID, func() int { return loadProjectBudget(projectID) })
	}
	key := fmt.Sprintf("%d|%s|%s", projectID, strings.ToLower(req.Env), strings.ToLower(req.Service))
	facts.Runbook = rememberApprovalLookup(&lookups.mu, lookups.runbooks, key, func() prodRunbookGateResult { return evaluateProdRunbookGate(req) })
	if facts.HasProject && DB != nil {
		facts.ConflictsChecked = true
		facts.Conflicts = rememberApprovalLookup(&lookups.mu, lookups.conflicts, key, func() []changeClash {
			start := time.Now()
			end := start.Add(approvalConflictWindow)
			return findChangeClashes(projectID, req.Service, req.Env, &start, &end, 0)
		})
	}
}

var approvalRiskRank = map[string]int{approvalRiskHigh: 0, approvalRiskMedium: 1, approvalRiskUnknown: 2, approvalRiskLow: 3}

type approvalQueueItem struct {
	PRRequest
	DueStatus string       `json:"due_status"`
	Risk      approvalRisk `json:"risk"`
}

// sortApprovalQueue puts the riskiest first, then the earliest due date, then the oldest request.
func sortApprovalQueue(items []approvalQueueItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if ra, rb := approvalRiskRank[a.Risk.Level], approvalRiskRank[b.Risk.Level]; ra != rb {
			return ra < rb
		}
		if (a.DueDate == nil) != (b.DueDate == nil) {
			return a.DueDate != nil
		}
		if a.DueDate != nil && !a.DueDate.Equal(*b.DueDate) {
			return a.DueDate.Before(*b.DueDate)
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})
}

// visibleProjectRestriction returns nil when the caller sees every project, and otherwise their project IDs.
func visibleProjectRestriction(userID int) ([]int, error) {
	if callerSeesEveryProject(userID) {
		return nil, nil
	}
	visible, err := getVisibleProjectIDSetForUser(userID)
	if err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(visible))
	for id, ok := range visible {
		if ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func loadRequestPlanOutputs(ids []int) (map[int]string, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT id, COALESCE(terraform_plan_output, '') FROM pr_requests WHERE id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	outputs := map[int]string{}
	for rows.Next() {
		var id int
		var output string
		if err := rows.Scan(&id, &output); err != nil {
			return nil, err
		}
		outputs[id] = output
	}
	return outputs, rows.Err()
}

func buildApprovalQueue(requests []PRRequest) ([]approvalQueueItem, error) {
	items := make([]approvalQueueItem, len(requests))
	if len(requests) == 0 {
		return items, nil
	}
	ids := make([]int, len(requests))
	creators := []int{}
	for i, req := range requests {
		ids[i] = req.ID
		if req.CreatedBy != nil && *req.CreatedBy > 0 {
			creators = append(creators, *req.CreatedBy)
		}
	}
	plans, err := loadRequestPlanOutputs(ids)
	if err != nil {
		return nil, err
	}
	names, _ := GetUsernamesByUserIDs(creators)
	lookups := newApprovalLookups()
	tasks := make([]func(), len(requests))
	for i := range requests {
		tasks[i] = func() {
			req := requests[i]
			req.TerraformPlanOutput = plans[req.ID]
			risk := assessApprovalRisk(loadApprovalFacts(&req, lookups))
			req.TerraformPlanOutput = ""
			req.Config = maskConfigForAdmin(req.Config)
			if req.CreatedBy != nil {
				req.CreatedByUsername = names[*req.CreatedBy]
			}
			items[i] = approvalQueueItem{PRRequest: req, DueStatus: dueStatus(req.DueDate), Risk: risk}
		}
	}
	runParallel(approvalQueueWorkers, tasks...)
	sortApprovalQueue(items)
	return items, nil
}

// devopsApprovalQueueHandler GET /api/devops/approval-queue - manager only; waiting requests, riskiest first.
func devopsApprovalQueueHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r, http.MethodGet)
		return
	}
	userID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	projectID, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("project_id")))
	if projectID > 0 && !ensureProjectVisible(w, r, userID, projectID) {
		return
	}
	restrict, err := visibleProjectRestriction(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "request failed", err)
		return
	}
	env := requestQueryEnv(r)
	requests, err := listPRRequests("", env, "", projectID, "pending_devops_approval", "", "", 0, 0, nil, approvalQueueLimit, 0, "due_date", "asc", false, "", "", 0, restrict)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The approval queue could not be loaded.", err)
		return
	}
	items, err := buildApprovalQueue(requests)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The approval queue could not be loaded.", err)
		return
	}
	total, err := countPRRequests("", env, "", projectID, "pending_devops_approval", "", "", 0, 0, nil, false, "", "", 0, restrict)
	if err != nil {
		log.Printf("[approvals] count failed: %v", err)
		total = len(items)
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"requests": items, "total_count": total, "status": "ok"})
}
