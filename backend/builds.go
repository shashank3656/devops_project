package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v61/github"
)

// Builds are read live from GitHub Actions and GitLab. A manager can start one, or run the failed jobs again.
// Nothing is merged or rolled back.

type buildRun struct {
	ID        int64     `json:"id"`
	Workflow  string    `json:"workflow"`
	Branch    string    `json:"branch"`
	Commit    string    `json:"commit"`
	Title     string    `json:"title"`
	Result    string    `json:"result"` // success, failure, cancelled, running
	Minutes   float64   `json:"minutes"`
	Attempt   int       `json:"attempt"`
	StartedAt time.Time `json:"started_at"`
	URL       string    `json:"url"`
}

type buildHealth struct {
	Workflow   string   `json:"workflow"`
	Runs       int      `json:"runs"`
	Failed     int      `json:"failed"`
	Minutes    *float64 `json:"minutes"`     // the usual time now
	WasMinutes *float64 `json:"was_minutes"` // the usual time before
	Slower     bool     `json:"slower"`
	Unreliable int      `json:"unreliable"` // commits that failed and then passed without a change
	Signs      []string `json:"signs"`
	LastFailed *int64   `json:"last_failed_id"`
}

func median(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	value := sorted[len(sorted)/2]
	if len(sorted)%2 == 0 {
		value = (value + sorted[len(sorted)/2-1]) / 2
	}
	value = round2(value)
	return &value
}

func countOf(n int, one, many string) string { return strconv.Itoa(n) + " " + plural(n, one, many) }

// summarizeBuilds expects the newest run first.
func summarizeBuilds(runs []buildRun) []buildHealth {
	groups := map[string][]buildRun{}
	for _, run := range runs {
		groups[run.Workflow] = append(groups[run.Workflow], run)
	}
	out := []buildHealth{}
	for _, name := range sortedKeys(groups) {
		h := buildHealth{Workflow: name, Signs: []string{}}
		times := []float64{}
		failedCommit, unreliable := map[string]bool{}, map[string]bool{}
		for i := len(groups[name]) - 1; i >= 0; i-- { // the oldest first
			run := groups[name][i]
			if run.Result == "running" {
				continue
			}
			h.Runs++
			switch run.Result {
			case "failure":
				h.Failed++
				h.LastFailed = &run.ID
				failedCommit[run.Commit] = true
			case "success":
				times = append(times, run.Minutes)
				if failedCommit[run.Commit] || run.Attempt > 1 {
					unreliable[run.Commit] = true
				}
			}
		}
		h.Unreliable = len(unreliable)
		if len(times) >= 10 { // Five runs on each side are the least we compare.
			recent := min(10, len(times)/2)
			h.Minutes, h.WasMinutes = median(times[len(times)-recent:]), median(times[:len(times)-recent])
			h.Slower = *h.Minutes > *h.WasMinutes*1.3 && *h.Minutes-*h.WasMinutes >= 1
		} else {
			h.Minutes = median(times)
		}
		if h.Slower {
			h.Signs = append(h.Signs, fmt.Sprintf("It takes %.1f minutes now. Before it took %.1f.", *h.Minutes, *h.WasMinutes))
		}
		if h.Unreliable > 0 {
			h.Signs = append(h.Signs, fmt.Sprintf("%s passed only after another try, without a new commit.", countOf(h.Unreliable, "commit", "commits")))
		}
		if h.Runs >= 5 && h.Failed*5 >= h.Runs {
			h.Signs = append(h.Signs, fmt.Sprintf("%d of the last %d runs failed.", h.Failed, h.Runs))
		}
		out = append(out, h)
	}
	slices.SortStableFunc(out, func(a, b buildHealth) int { return cmp.Compare(len(b.Signs), len(a.Signs)) })
	return out
}

// ---- why did the build fail ----

type buildCause struct {
	Cause   string   `json:"cause"`
	Advice  string   `json:"advice"`
	Lines   []string `json:"lines"`
	Retry   bool     `json:"retry"` // running it again can help
	Known   bool     `json:"known"`
	pattern *regexp.Regexp
}

var buildCauses = []buildCause{
	{Cause: "The machine ran out of memory.", Advice: "Use a larger build machine, or run fewer jobs at the same time.", pattern: regexp.MustCompile(`(?i)heap out of memory|OOMKilled|exit code 137|cannot allocate memory`)},
	{Cause: "The disk of the build machine is full.", Advice: "Delete old build files and images at the start of the job.", pattern: regexp.MustCompile(`(?i)no space left on device`)},
	{Cause: "A secret or setting is missing.", Advice: "Add it in the settings of the repository. A pull request from a fork never gets secrets.", pattern: regexp.MustCompile(`(?i)input required and not supplied|secret.{0,40}(not set|is missing|is required|not found)|environment variable.{0,60}(not set|is required|missing)`)},
	{Cause: "The build was not allowed to use a registry or service.", Advice: "Check the sign-in step and whether the access key has ended.", pattern: regexp.MustCompile(`(?i)unauthorized: authentication required|denied: requested access|403 forbidden|401 unauthorized|permission denied \(publickey\)|resource not accessible by integration`)},
	{Cause: "Packages do not fit together.", Advice: "Update the package that asks for the older version, then commit the new lock file.", pattern: regexp.MustCompile(`(?i)ERESOLVE|conflicting peer dependency|npm ci. can only install|lock file.{0,40}(out of date|not up to date)|go: updates to go\.mod needed|ResolutionImpossible`)},
	{Cause: "A package could not be found.", Advice: "Check the name and version. A private package needs a sign-in to its registry.", pattern: regexp.MustCompile(`(?i)npm (err!|error) (code )?E?404|no matching distribution found|unknown revision|manifest unknown|could not find artifact`)},
	{Cause: "The code does not compile.", Advice: "Fix the line below. It has the file and the reason.", pattern: regexp.MustCompile(`error TS\d+|(?i)cannot find (module|symbol|name)|undefined: \w+|syntaxerror|compilation (failed|error)|error\[E\d+\]`)},
	{Cause: "A style or rule check failed.", Advice: "Run the same check on your computer. Many tools can fix it for you.", pattern: regexp.MustCompile(`✖ \d+ problems?|(?i)code style issues found|run prettier|golangci-lint.{0,40}issues|would reformat`)},
	{Cause: "A test failed.", Advice: "Run this test on your own computer and compare the two values.", pattern: regexp.MustCompile(`--- FAIL:|^FAIL\s|AssertionError|(?i)\b[1-9]\d* (failed|failing)\b|✖ |not ok \d+|FAILED .*::`)},
	{Cause: "Terraform refused the change.", Advice: "Read the first Terraform error below. The later ones often come from it.", pattern: regexp.MustCompile(`(?i)error: (invalid|unsupported|reference to undeclared|error acquiring the state lock|creating|updating|deleting)`)},
	{Cause: "It took too long.", Advice: "Find the step that waits. Give it its own time limit.", Retry: true, pattern: regexp.MustCompile(`(?i)exceeded the maximum execution time|\btimed out\b|context deadline exceeded`)},
	{Cause: "Another service did not answer.", Advice: "Run the build again. If this happens often, keep a copy of what you download.", Retry: true, pattern: regexp.MustCompile(`(?i)connection (refused|reset)|ETIMEDOUT|ECONNRESET|EAI_AGAIN|could not resolve host|temporary failure|too many requests|rate limit|50[234] (bad gateway|service unavailable|gateway time)`)},
}

var (
	logTimePattern  = regexp.MustCompile(`^\d{4}-\d\d-\d\dT[\d:.]+Z `)
	logColorPattern = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")
	logErrorPattern = regexp.MustCompile(`(?i)##\[error\]|\berror\b|\bfailed\b|\bfatal\b|panic:`)
)

func cleanBuildLog(raw string) []string {
	out := []string{}
	for _, line := range strings.Split(maskSecrets(raw), "\n") {
		line = strings.TrimRight(logColorPattern.ReplaceAllString(logTimePattern.ReplaceAllString(strings.TrimPrefix(line, "\ufeff"), ""), ""), "\r ")
		if strings.TrimSpace(line) != "" {
			out = append(out, cutText(line, 400))
		}
	}
	return out
}

// failedStepLog keeps what the failed step wrote. A job log also has the steps before it, the steps that always run
// after it, and the source of each command; their words must not be taken for the cause.
func failedStepLog(lines []string) []string {
	end := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "##[error]Process completed with exit code") })
	for i := len(lines) - 1; end < 0 && i >= 0; i-- {
		if strings.HasPrefix(lines[i], "##[error]") {
			end = i
		}
	}
	if end < 0 {
		return lines
	}
	start := end
	for start > 0 && !strings.HasPrefix(lines[start], "##[group]Run ") {
		start--
	}
	if strings.HasPrefix(lines[start], "##[group]Run ") {
		if source := slices.Index(lines[start:end], "##[endgroup]"); source >= 0 && start+source+1 < end {
			start += source + 1
		}
	}
	return lines[start : end+1]
}

// explainBuildLog finds the cause with fixed rules, the most telling rule first. It shows the first line that matches,
// because later errors often come from it.
func explainBuildLog(lines []string) buildCause {
	lines = failedStepLog(lines)
	best, bestAt := buildCause{Cause: "The cause is not known.", Advice: "Read the last lines of the log below."}, -1
	from := max(0, len(lines)-1500)
	for _, rule := range buildCauses {
		if at := slices.IndexFunc(lines[from:], rule.pattern.MatchString); at >= 0 {
			best, bestAt = rule, from+at
			best.Known = true
			break
		}
	}
	if bestAt < 0 {
		for i := len(lines) - 1; i >= from; i-- {
			if logErrorPattern.MatchString(lines[i]) && !strings.Contains(lines[i], "Process completed with exit code") {
				bestAt = i
				break
			}
		}
	}
	if bestAt < 0 {
		bestAt = max(0, len(lines)-6)
	}
	best.Lines = append([]string{}, lines[min(len(lines), max(0, bestAt-2)):min(len(lines), bestAt+8)]...)
	return best
}

type buildAnswer struct {
	Cause      string `json:"cause"`
	Line       string `json:"line"`
	Suggestion string `json:"suggestion"`
	Change     string `json:"change"`
}

func checkBuildAnswer(a *buildAnswer, lines []string) error {
	if strings.TrimSpace(a.Cause) == "" || strings.TrimSpace(a.Suggestion) == "" || len(a.Cause)+len(a.Suggestion)+len(a.Change) > 6000 {
		return errors.New("the answer is empty or too long")
	}
	// The proof must be a real line of the log.
	if line := strings.TrimSpace(a.Line); len(line) < 5 || !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, line) }) {
		return errors.New("the quoted line is not in the log")
	}
	return nil
}

// ---- is this release safe ----

type releaseFacts struct {
	Files      []releaseFile
	Checks     string // passed, failed, running, unknown
	Reviewed   *bool
	Behind     int
	FailedRate *float64 // of the main build
	OpenHigh   *int
	Freeze     string
	Incidents  *int
}

type releaseFile struct {
	Name           string
	Added, Removed int
}

type releaseReason struct {
	Text  string `json:"text"`
	Level string `json:"level"` // stop, careful, good, unknown
}

type releaseAnswer struct {
	Risk    string          `json:"risk"` // high, medium, low, unknown
	Words   string          `json:"words"`
	Reasons []releaseReason `json:"reasons"`
	Touches []string        `json:"touches"`
	After   []string        `json:"after"`
}

var releaseAreas = []struct {
	Name    string
	Weight  int
	Pattern *regexp.Regexp
}{
	{"the database structure", 3, regexp.MustCompile(`(?i)(^|/)(migrations?|schema|migrate)[^/]*(/|\.)|\.sql$`)},
	{"sign-in and access", 3, regexp.MustCompile(`(?i)(auth|login|session|permission|rbac|oauth|iam)`)},
	{"payments", 3, regexp.MustCompile(`(?i)(payment|billing|checkout|invoice)`)},
	{"servers and network", 3, regexp.MustCompile(`(?i)\.tf$|\.tfvars$|(^|/)(terraform|helm|k8s|kubernetes|charts)/|dockerfile`)},
	{"the build itself", 2, regexp.MustCompile(`^\.github/workflows/|(?i)\.gitlab-ci|jenkinsfile`)},
	{"packages", 1, regexp.MustCompile(`(?i)(^|/)(package(-lock)?\.json|yarn\.lock|pnpm-lock\.yaml|go\.(mod|sum)|requirements[^/]*\.txt|poetry\.lock|pom\.xml|cargo\.lock)$`)},
}

var releaseTestPattern = regexp.MustCompile(`(?i)(^|/)(tests?|__tests__|spec)/|_test\.|\.test\.|\.spec\.|(^|/)test_`)

// judgeRelease adds up fixed rules, so the same pull request always gets the same answer.
func judgeRelease(f releaseFacts) releaseAnswer {
	out := releaseAnswer{Reasons: []releaseReason{}, Touches: []string{}, After: []string{}}
	score, stop, unknown := 0, false, 0
	say := func(level, text string) { out.Reasons = append(out.Reasons, releaseReason{text, level}) }
	switch f.Checks {
	case "passed":
		say("good", "All checks passed.")
	case "failed":
		stop = true
		say("stop", "A check failed.")
	case "running":
		stop = true
		say("stop", "The checks are still running.")
	default:
		unknown++
		say("unknown", "It is not known whether the checks passed.")
	}
	if f.Freeze != "" {
		stop = true
		say("stop", "Releases are paused: "+f.Freeze)
	}
	lines, code, tests := 0, 0, 0
	seen := map[string]bool{}
	for _, file := range f.Files {
		lines += file.Added + file.Removed
		if releaseTestPattern.MatchString(file.Name) {
			tests++
			continue
		}
		if slices.Contains([]string{".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".java", ".rb", ".cs", ".php", ".rs", ".kt"}, strings.ToLower(path.Ext(file.Name))) {
			code++
		}
		for _, area := range releaseAreas {
			if area.Pattern.MatchString(file.Name) && !seen[area.Name] {
				seen[area.Name] = true
				score += area.Weight
				out.Touches = append(out.Touches, area.Name)
			}
		}
	}
	if len(out.Touches) > 0 {
		say("careful", "It changes "+strings.Join(out.Touches, ", ")+".")
	}
	switch {
	case lines > 1000 || len(f.Files) > 40:
		score += 3
		say("careful", fmt.Sprintf("It is large: %d lines in %s.", lines, countOf(len(f.Files), "file", "files")))
	case lines > 300:
		score++
		say("careful", fmt.Sprintf("It changes %d lines.", lines))
	case lines > 0:
		say("good", fmt.Sprintf("It is small: %d lines.", lines))
	}
	if code > 0 && tests == 0 {
		score += 2
		say("careful", "It changes code, but no test.")
	} else if tests > 0 {
		say("good", "It changes tests too.")
	}
	if f.Reviewed == nil {
		unknown++
		say("unknown", "It is not known whether someone reviewed it.")
	} else if !*f.Reviewed {
		score += 2
		say("careful", "Nobody has approved it yet.")
	} else {
		say("good", "Another person approved it.")
	}
	if f.Behind > 20 {
		score++
		say("careful", fmt.Sprintf("It misses %d newer commits of the main branch.", f.Behind))
	}
	if f.FailedRate != nil && *f.FailedRate > .3 {
		score++
		say("careful", fmt.Sprintf("%.0f%% of the last builds of this repository failed.", *f.FailedRate*100))
	}
	if f.OpenHigh != nil && *f.OpenHigh > 0 {
		score++
		say("careful", fmt.Sprintf("This repository has %s open.", countOf(*f.OpenHigh, "serious security problem", "serious security problems")))
	}
	if f.Incidents != nil && *f.Incidents > 0 {
		score += 2
		say("careful", fmt.Sprintf("%s open in this project now.", countOf(*f.Incidents, "incident is", "incidents are")))
	}
	switch {
	case stop:
		out.Risk, out.Words = "high", "Don't release this yet."
	case score >= 6:
		out.Risk, out.Words = "high", "Release this at a quiet time, with someone ready to roll back."
	case score >= 3:
		out.Risk, out.Words = "medium", "You can release this. Watch it closely."
	case unknown > 0:
		out.Risk, out.Words = "unknown", "Some facts are missing, so check them by hand."
	default:
		out.Risk, out.Words = "low", "This looks like a safe release."
	}
	out.After = append(out.After, "Watch the error rate and the speed for the first 30 minutes.")
	if seen["the database structure"] {
		out.After = append(out.After, "Going back to old code does not undo a database change. Write down how to undo it first.")
	}
	if seen["sign-in and access"] {
		out.After = append(out.After, "Sign in once as a normal person and once as a manager.")
	}
	if seen["servers and network"] {
		out.After = append(out.After, "Compare the plan with what really changed.")
	}
	return out
}

// ---- reading GitHub ----

const buildsKept = 5 * time.Minute

var savedBuilds = struct {
	sync.Mutex
	items map[string]savedBuildList
}{items: map[string]savedBuildList{}}

type savedBuildList struct {
	runs []buildRun
	at   time.Time
}

// readBuilds is a variable, so tests need no GitHub.
var readBuilds = func(ctx context.Context, owner, name string) ([]buildRun, error) {
	key := strings.ToLower(owner + "/" + name)
	savedBuilds.Lock()
	kept, ok := savedBuilds.items[key]
	savedBuilds.Unlock()
	if ok && time.Since(kept.at) < buildsKept {
		return kept.runs, nil
	}
	client, err := gitHubClientWith(owner, name, gitHubReadBuilds)
	if err != nil {
		return nil, err
	}
	runs := []buildRun{}
	for page := 1; page <= 2; page++ {
		found, _, err := client.Actions.ListRepositoryWorkflowRuns(ctx, owner, name, &github.ListWorkflowRunsOptions{ListOptions: github.ListOptions{PerPage: 100, Page: page}})
		if err != nil {
			return nil, plainGitHubProblem(err)
		}
		for _, run := range found.WorkflowRuns {
			one := buildRun{ID: run.GetID(), Workflow: run.GetName(), Branch: run.GetHeadBranch(), Commit: run.GetHeadSHA(), Title: cutText(run.GetDisplayTitle(), 200), Result: run.GetConclusion(), Attempt: run.GetRunAttempt(), StartedAt: run.GetRunStartedAt().Time, URL: run.GetHTMLURL()}
			switch {
			case run.GetStatus() != "completed":
				one.Result = "running"
			case one.Result == "timed_out" || one.Result == "startup_failure":
				one.Result = "failure"
			case one.Result != "success" && one.Result != "failure":
				one.Result = "cancelled"
			}
			if one.Result != "running" {
				one.Minutes = round2(run.GetUpdatedAt().Sub(one.StartedAt).Minutes())
			}
			runs = append(runs, one)
		}
		if len(found.WorkflowRuns) < 100 {
			break
		}
	}
	savedBuilds.Lock()
	savedBuilds.items[key] = savedBuildList{runs, time.Now()}
	savedBuilds.Unlock()
	return runs, nil
}

func plainGitHubProblem(err error) error {
	var limit *github.RateLimitError
	var answer *github.ErrorResponse
	switch {
	case errors.As(err, &limit):
		return errors.New("GitHub asked us to wait. Try again in some minutes.")
	case errors.As(err, &answer) && answer.Response != nil && answer.Response.StatusCode == http.StatusUnauthorized:
		return errors.New("GitHub refused the key of the server. It has expired or was removed. The owner must add a new one.")
	case errors.As(err, &answer) && answer.Response != nil && (answer.Response.StatusCode == http.StatusForbidden || answer.Response.StatusCode == http.StatusNotFound):
		return errors.New("GitHub did not give access to the builds. Allow the app to read Actions.")
	}
	return errors.New("GitHub did not answer as expected. Try again.")
}

type failedStep struct {
	Job  string
	Step string
	URL  string
	Log  string
}

var readFailedStep = func(ctx context.Context, owner, name string, runID int64) (failedStep, error) {
	client, err := gitHubClientWith(owner, name, gitHubReadBuilds)
	if err != nil {
		return failedStep{}, err
	}
	jobs, _, err := client.Actions.ListWorkflowJobs(ctx, owner, name, runID, &github.ListWorkflowJobsOptions{ListOptions: github.ListOptions{PerPage: 100}})
	if err != nil {
		return failedStep{}, plainGitHubProblem(err)
	}
	for _, job := range jobs.Jobs {
		if job.GetConclusion() != "failure" && job.GetConclusion() != "timed_out" {
			continue
		}
		out := failedStep{Job: job.GetName(), URL: job.GetHTMLURL()}
		for _, step := range job.Steps {
			if step.GetConclusion() == "failure" {
				out.Step = step.GetName()
				break
			}
		}
		address, _, err := client.Actions.GetWorkflowJobLogs(ctx, owner, name, job.GetID(), 2)
		if err != nil {
			return out, plainGitHubProblem(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
		if err != nil {
			return out, err
		}
		res, err := awsReadClient.Do(req) // The address is signed for one use, so no token goes with it.
		if err != nil {
			return out, errors.New("The log could not be downloaded.")
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusOK {
			return out, errors.New("GitHub no longer has this log.")
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, 20<<20))
		if err != nil {
			return out, errors.New("The log could not be downloaded.")
		}
		out.Log = string(raw)
		return out, nil
	}
	return failedStep{}, errors.New("This build has no failed job.")
}

var readReleaseFacts = func(ctx context.Context, owner, name string, number int) (string, releaseFacts, error) {
	f := releaseFacts{Checks: "unknown"}
	client, err := gitHubClientWith(owner, name, gitHubReadBuilds)
	if err != nil {
		return "", f, err
	}
	pr, _, err := client.PullRequests.Get(ctx, owner, name, number)
	if err != nil {
		return "", f, plainGitHubProblem(err)
	}
	for page := 1; page <= 10; {
		files, res, err := client.PullRequests.ListFiles(ctx, owner, name, number, &github.ListOptions{PerPage: 100, Page: page})
		if err != nil {
			return "", f, plainGitHubProblem(err)
		}
		for _, file := range files {
			f.Files = append(f.Files, releaseFile{file.GetFilename(), file.GetAdditions(), file.GetDeletions()})
		}
		if page = res.NextPage; page == 0 {
			break
		}
	}
	if checks, _, err := client.Checks.ListCheckRunsForRef(ctx, owner, name, pr.GetHead().GetSHA(), &github.ListCheckRunsOptions{ListOptions: github.ListOptions{PerPage: 100}}); err == nil && len(checks.CheckRuns) > 0 {
		f.Checks = "passed"
		for _, check := range checks.CheckRuns {
			if check.GetStatus() != "completed" && f.Checks == "passed" {
				f.Checks = "running"
			}
			if slices.Contains([]string{"failure", "timed_out", "action_required"}, check.GetConclusion()) {
				f.Checks = "failed"
			}
		}
	}
	if reviews, _, err := client.PullRequests.ListReviews(ctx, owner, name, number, &github.ListOptions{PerPage: 100}); err == nil {
		latest := map[string]string{}
		for _, review := range reviews {
			if state := review.GetState(); state == "APPROVED" || state == "CHANGES_REQUESTED" || state == "DISMISSED" {
				latest[review.GetUser().GetLogin()] = state
			}
		}
		approved := false
		for who, state := range latest {
			approved = approved || (state == "APPROVED" && who != pr.GetUser().GetLogin())
		}
		f.Reviewed = &approved
	}
	if compared, _, err := client.Repositories.CompareCommits(ctx, owner, name, pr.GetBase().GetRef(), pr.GetHead().GetSHA(), &github.ListOptions{PerPage: 1}); err == nil {
		f.Behind = compared.GetBehindBy()
	}
	if runs, err := readBuilds(ctx, owner, name); err == nil {
		done, failed := 0, 0
		for _, run := range runs {
			if run.Branch == pr.GetBase().GetRef() && (run.Result == "success" || run.Result == "failure") {
				done++
				if run.Result == "failure" {
					failed++
				}
			}
		}
		if done >= 5 {
			rate := float64(failed) / float64(done)
			f.FailedRate = &rate
		}
	}
	return cutText(pr.GetTitle(), 200), f, nil
}

// buildsHandler: GET /api/devops/builds, /{repo}, /{repo}/runs/{run}, /{repo}/release/{number} and /{repo}/start.
// POST /{repo}/runs/{run} runs the failed jobs again, and POST /{repo}/start starts a build.
func buildsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	repos, err := listCheckRepositories(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The repositories could not be loaded.", err)
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/builds"), "/"), "/")
	if parts[0] == "" {
		names := []namedID{}
		for _, repo := range repos {
			if repo.Provider == "github" || repo.Provider == "gitlab" {
				names = append(names, namedID{repo.ID, repo.Name})
			}
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "repositories": names})
		return
	}
	id, _ := strconv.Atoi(parts[0])
	at := slices.IndexFunc(repos, func(c checkRepository) bool { return c.ID == id })
	if at < 0 || (repos[at].Provider != "github" && repos[at].Provider != "gitlab") {
		writeAPIError(w, r, http.StatusNotFound, "This repository was not found.", nil)
		return
	}
	repo := repos[at]
	owner, name := splitRepository(repo.Name)
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	number := int64(0)
	if len(parts) == 3 {
		number, _ = strconv.ParseInt(parts[2], 10, 64)
	}
	switch {
	case r.Method == http.MethodPost && len(parts) == 2 && parts[1] == "start":
		startBuild(ctx, w, r, userID, repo)
	case r.Method == http.MethodPost:
		if len(parts) != 3 || parts[1] != "runs" || number <= 0 {
			writeAPIError(w, r, http.StatusNotFound, "This page was not found.", nil)
			return
		}
		runBuildAgain(ctx, w, r, userID, repo, number)
	case len(parts) == 1:
		runs, err := buildsOf(ctx, repo)
		if err != nil {
			writeAPIError(w, r, http.StatusBadGateway, err.Error(), nil)
			return
		}
		failed := []buildRun{}
		for _, run := range runs {
			if run.Result == "failure" && len(failed) < 20 {
				failed = append(failed, run)
			}
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "repository": repo.Name, "provider": repo.Provider, "workflows": summarizeBuilds(runs), "failed": failed, "runs": len(runs), "manager": devopsUserIsManager(userID)})
	case len(parts) == 2 && parts[1] == "start":
		list, branch, err := readStartable(ctx, repo)
		if err != nil {
			writeAPIError(w, r, http.StatusBadGateway, err.Error(), nil)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "builds": list, "branch": branch})
	case len(parts) == 3 && parts[1] == "runs" && number > 0:
		step, err := failedStepOf(ctx, repo, number)
		if err != nil {
			writeAPIError(w, r, http.StatusBadGateway, err.Error(), nil)
			return
		}
		lines := cleanBuildLog(step.Log)
		failed := failedStepLog(lines)
		answer := map[string]any{"status": "ok", "job": step.Job, "step": step.Step, "url": step.URL, "found": explainBuildLog(lines)}
		if r.URL.Query().Get("ai") == "true" {
			var ai buildAnswer
			outcome := aiOutcomeOff
			// A build log shows parts of the code, so the same permission counts.
			if area, err := readAIArea(aiDelivery); err == nil && area.Enabled && !area.AllowCode {
				answer["ai_note"] = "A manager must allow source code for builds in Assistant settings first."
			} else {
				outcome = askModelForm(aiDelivery, userID, "build failure", `Say why this build failed and what to change. The log is in "data". Copy one line of the log into "line" as proof. "change" is a small code or setup change, or an empty text when you are not sure. Form: {"cause":"","line":"","suggestion":"","change":""}.`,
					map[string]any{"job": step.Job, "step": step.Step, "rule": explainBuildLog(lines).Cause}, []modelData{{Name: "end of the log", Text: strings.Join(failed[max(0, len(failed)-250):], "\n")}}, &ai, func() error { return checkBuildAnswer(&ai, lines) })
				answer["ai_note"] = aiNote(outcome)
			}
			if outcome == assistantOutcomeAnswered {
				answer["ai"] = ai
			}
		}
		_ = writeJSONResponse(w, http.StatusOK, answer)
	case len(parts) == 3 && parts[1] == "release" && number > 0 && repo.Provider == "github":
		title, facts, err := readReleaseFacts(ctx, owner, name, int(number))
		if err != nil {
			writeAPIError(w, r, http.StatusBadGateway, err.Error(), nil)
			return
		}
		addReleaseRecords(&facts, repo)
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "title": title, "number": number, "answer": judgeRelease(facts)})
	default:
		writeAPIError(w, r, http.StatusNotFound, "This page was not found.", nil)
	}
}

// runBuildAgain starts only the failed jobs of one build. A build can release, so a manager decides, and a pause
// of the releases holds it too.
func runBuildAgain(ctx context.Context, w http.ResponseWriter, r *http.Request, userID int, repo checkRepository, number int64) {
	if !buildMayStart(w, r, userID, repo) {
		return
	}
	owner, name := splitRepository(repo.Name)
	if repo.Provider == "gitlab" {
		if _, err := gitlabDo(http.MethodPost, fmt.Sprintf("/api/v4/projects/%s/pipelines/%d/retry", gitlabProjectPath(owner, name), number), nil); err != nil {
			AppendAuditLog(&userID, "build_run_again_failed", "repository", strconv.Itoa(repo.ID), strconv.FormatInt(number, 10))
			writeAPIError(w, r, http.StatusBadGateway, "GitLab did not start it. The token of the server needs the right to start pipelines.", err)
			return
		}
		AppendAuditLog(&userID, "build_run_again", "repository", strconv.Itoa(repo.ID), strconv.FormatInt(number, 10))
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
		return
	}
	client, err := gitHubClientWith(owner, name, gitHubRunBuilds)
	if err != nil {
		writeAPIError(w, r, http.StatusBadGateway, err.Error(), nil)
		return
	}
	if _, err := client.Actions.RerunFailedJobsByID(ctx, owner, name, number); err != nil {
		AppendAuditLog(&userID, "build_run_again_failed", "repository", strconv.Itoa(repo.ID), strconv.FormatInt(number, 10))
		writeAPIError(w, r, http.StatusBadGateway, "GitHub did not start it. The app needs the right to write Actions, and a build older than 30 days can't run again.", err)
		return
	}
	AppendAuditLog(&userID, "build_run_again", "repository", strconv.Itoa(repo.ID), strconv.FormatInt(number, 10))
	forgetBuilds()
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}

// addReleaseRecords adds what OpsTrellis knows. A fact that can't be read stays out of the answer.
func addReleaseRecords(f *releaseFacts, repo checkRepository) {
	problems, incidents, freeze := 0, 0, ""
	if queryRowContext(`SELECT COUNT(*) FROM vuln_findings WHERE repo_id = $1 AND lifecycle IN ('open','acknowledged','in_remediation') AND priority IN ('critical','high','urgent')`, repo.ID).Scan(&problems) == nil {
		f.OpenHigh = &problems
	}
	if repo.ProjectID <= 0 {
		return
	}
	if queryRowContext(`SELECT COUNT(*) FROM request_incidents WHERE project_id = $1 AND status NOT IN ('resolved','closed') AND severity IN ('critical','high')`, repo.ProjectID).Scan(&incidents) == nil {
		f.Incidents = &incidents
	}
	if queryRowContext(`SELECT COALESCE(NULLIF(reason, ''), 'no reason given') FROM deployment_freezes WHERE (project_id = $1 OR project_id IS NULL) AND LOWER(environment) IN ('prod','production','all','') AND starts_at <= CURRENT_TIMESTAMP AND ends_at > CURRENT_TIMESTAMP ORDER BY ends_at DESC LIMIT 1`, repo.ProjectID).Scan(&freeze) == nil {
		f.Freeze = freeze
	}
}
