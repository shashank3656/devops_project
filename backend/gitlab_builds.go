package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/go-github/v61/github"
)

// Builds of GitLab, and starting a build. GitLab is reached with GITLAB_TOKEN of the server.

var errGitLabBuilds = errors.New("GitLab did not give access to the builds. The token of the server needs the right to use its API.")

type gitLabPipeline struct {
	ID      int64     `json:"id"`
	Ref     string    `json:"ref"`
	Commit  string    `json:"sha"`
	State   string    `json:"status"`
	Source  string    `json:"source"`
	Created time.Time `json:"created_at"`
	Updated time.Time `json:"updated_at"`
	URL     string    `json:"web_url"`
}

func gitLabRun(p gitLabPipeline) buildRun {
	run := buildRun{ID: p.ID, Workflow: "Pipeline", Branch: p.Ref, Commit: p.Commit, Title: "Pipeline of " + p.Ref, Attempt: 1, StartedAt: p.Created, URL: p.URL}
	switch p.State {
	case "success":
		run.Result = "success"
	case "failed":
		run.Result = "failure"
	case "canceled", "skipped":
		run.Result = "cancelled"
	default: // created, waiting, running, or held for a person
		run.Result = "running"
	}
	if run.Result != "running" {
		run.Minutes = round2(p.Updated.Sub(p.Created).Minutes())
	}
	return run
}

func readGitLabBuilds(owner, name string) ([]buildRun, error) {
	raw, err := gitlabDo(http.MethodGet, "/api/v4/projects/"+gitlabProjectPath(owner, name)+"/pipelines?per_page=100", nil)
	if err != nil {
		return nil, errGitLabBuilds
	}
	var found []gitLabPipeline
	if json.Unmarshal(raw, &found) != nil {
		return nil, errGitLabBuilds
	}
	runs := []buildRun{}
	for _, one := range found {
		runs = append(runs, gitLabRun(one))
	}
	return runs, nil
}

type gitLabJob struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Stage        string `json:"stage"`
	URL          string `json:"web_url"`
	AllowFailure bool   `json:"allow_failure"`
}

func readGitLabFailedStep(owner, name string, id int64) (failedStep, error) {
	project := "/api/v4/projects/" + gitlabProjectPath(owner, name)
	raw, err := gitlabDo(http.MethodGet, fmt.Sprintf("%s/pipelines/%d/jobs?scope[]=failed&per_page=100", project, id), nil)
	if err != nil {
		return failedStep{}, errGitLabBuilds
	}
	var jobs []gitLabJob
	if json.Unmarshal(raw, &jobs) != nil {
		return failedStep{}, errGitLabBuilds
	}
	jobs = slices.DeleteFunc(jobs, func(job gitLabJob) bool { return job.AllowFailure })
	if len(jobs) == 0 {
		return failedStep{}, errors.New("This build has no failed job.")
	}
	log, err := gitlabDo(http.MethodGet, fmt.Sprintf("%s/jobs/%d/trace", project, jobs[0].ID), nil)
	if err != nil {
		return failedStep{}, errors.New("GitLab no longer has this log.")
	}
	return failedStep{Job: jobs[0].Name, Step: jobs[0].Stage, URL: jobs[0].URL, Log: string(log)}, nil
}

func buildsOf(ctx context.Context, repo checkRepository) ([]buildRun, error) {
	owner, name := splitRepository(repo.Name)
	if repo.Provider == "gitlab" {
		return readGitLabBuilds(owner, name)
	}
	return readBuilds(ctx, owner, name)
}

func failedStepOf(ctx context.Context, repo checkRepository, id int64) (failedStep, error) {
	owner, name := splitRepository(repo.Name)
	if repo.Provider == "gitlab" {
		return readGitLabFailedStep(owner, name, id)
	}
	return readFailedStep(ctx, owner, name, id)
}

// splitRepository takes the last part as the name, because a GitLab group can have groups in it.
func splitRepository(full string) (owner, name string) {
	at := strings.LastIndex(full, "/")
	if at < 0 {
		return "", full
	}
	return full[:at], full[at+1:]
}

// ---- Start a build ----

type startableBuild struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Release bool   `json:"release"` // it may change a live system, so it needs an approved change
}

var (
	releaseWords     = regexp.MustCompile(`(?i)\b(?:deploy\w*|release\w*|publish\w*|prod(?:uction)?|terraform apply|kubectl|helm)\b`)
	startedByAPerson = regexp.MustCompile(`(?m)^\s*(?:workflow_dispatch\s*:?|on:.*\bworkflow_dispatch\b.*)`)
	branchName       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
)

// readStartable lists the builds that a person may start, with the branch they run on. It is a variable for tests.
var readStartable = func(ctx context.Context, repo checkRepository) ([]startableBuild, string, error) {
	owner, name := splitRepository(repo.Name)
	if repo.Provider == "gitlab" {
		branch := gitlabDefaultBranch(owner, name)
		if branch == "" {
			return nil, "", errGitLabBuilds
		}
		// One GitLab pipeline can do everything, so it counts as a release.
		return []startableBuild{{ID: 1, Name: "Pipeline", Release: true}}, branch, nil
	}
	client, err := gitHubClientWith(owner, name, gitHubReadBuilds)
	if err != nil {
		return nil, "", err
	}
	info, _, err := client.Repositories.Get(ctx, owner, name)
	if err != nil {
		return nil, "", plainGitHubProblem(err)
	}
	branch := info.GetDefaultBranch()
	found, _, err := client.Actions.ListWorkflows(ctx, owner, name, &github.ListOptions{PerPage: 50})
	if err != nil {
		return nil, "", plainGitHubProblem(err)
	}
	out := []startableBuild{}
	for _, one := range found.Workflows {
		if one.GetState() != "active" || !strings.HasPrefix(one.GetPath(), ".github/workflows/") {
			continue
		}
		file, _, _, err := client.Repositories.GetContents(ctx, owner, name, one.GetPath(), &github.RepositoryContentGetOptions{Ref: branch})
		if err != nil || file == nil {
			continue
		}
		if text, err := file.GetContent(); err == nil && startedByAPerson.MatchString(text) {
			out = append(out, startableBuild{ID: one.GetID(), Name: one.GetName(), Release: releaseWords.MatchString(one.GetName() + "\n" + one.GetPath() + "\n" + text)})
		}
	}
	return out, branch, nil
}

// sendStart is a variable for tests.
var sendStart = func(ctx context.Context, repo checkRepository, id int64, branch string) error {
	owner, name := splitRepository(repo.Name)
	if repo.Provider == "gitlab" {
		if _, err := gitlabDo(http.MethodPost, "/api/v4/projects/"+gitlabProjectPath(owner, name)+"/pipeline?ref="+url.QueryEscape(branch), nil); err != nil {
			return errors.New("GitLab did not start it. The token of the server needs the right to start pipelines.")
		}
		return nil
	}
	client, err := gitHubClientWith(owner, name, gitHubRunBuilds)
	if err != nil {
		return err
	}
	if _, err := client.Actions.CreateWorkflowDispatchEventByID(ctx, owner, name, id, github.CreateWorkflowDispatchEventRequest{Ref: branch}); err != nil {
		return errors.New("GitHub did not start it. The app needs the right to write Actions, and a build with required fields must be started on GitHub.")
	}
	return nil
}

// approvedChange says whether this change of the project was approved by a person and is still open.
func approvedChange(project int, number string) (bool, error) {
	found := false
	err := queryRowContext(`SELECT EXISTS (SELECT 1 FROM change_requests WHERE project_id = $1 AND LOWER(change_number) = LOWER($2) AND cab_approved_by IS NOT NULL
		AND LOWER(status) NOT IN ('closed', 'cancelled', 'failed', 'rejected', 'completed', 'rolled_back') AND created_at > CURRENT_TIMESTAMP - INTERVAL '90 days')`, project, strings.TrimSpace(number)).Scan(&found)
	return found, err
}

func startBuild(ctx context.Context, w http.ResponseWriter, r *http.Request, userID int, repo checkRepository) {
	var body struct {
		Workflow int64  `json:"workflow"`
		Change   string `json:"change"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 10_000)).Decode(&body) != nil || body.Workflow <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "Choose a build.", nil)
		return
	}
	if !buildMayStart(w, r, userID, repo) {
		return
	}
	list, branch, err := readStartable(ctx, repo)
	if err != nil {
		writeAPIError(w, r, http.StatusBadGateway, err.Error(), nil)
		return
	}
	at := slices.IndexFunc(list, func(one startableBuild) bool { return one.ID == body.Workflow })
	if at < 0 || !branchName.MatchString(branch) {
		writeAPIError(w, r, http.StatusNotFound, "This build can't be started here.", nil)
		return
	}
	if list[at].Release {
		ok, err := approvedChange(repo.ProjectID, body.Change)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The change could not be read.", err)
			return
		}
		if !ok {
			writeAPIError(w, r, http.StatusConflict, "This build may release. Give the number of an approved, open change of this project.", nil)
			return
		}
	}
	about := fmt.Sprintf("%s on %s, change %s", list[at].Name, branch, firstNonEmpty(cutText(strings.TrimSpace(body.Change), 60), "none"))
	if err := sendStart(ctx, repo, body.Workflow, branch); err != nil {
		AppendAuditLog(&userID, "build_start_failed", "repository", strconv.Itoa(repo.ID), about)
		writeAPIError(w, r, http.StatusBadGateway, err.Error(), nil)
		return
	}
	AppendAuditLog(&userID, "build_start", "repository", strconv.Itoa(repo.ID), about)
	forgetBuilds()
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}

// buildMayStart asks for a manager and refuses while releases are paused, because a build can release.
func buildMayStart(w http.ResponseWriter, r *http.Request, userID int, repo checkRepository) bool {
	if !devopsUserIsManager(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only a manager can start a build.", nil)
		return false
	}
	var project *int
	if repo.ProjectID > 0 {
		project = &repo.ProjectID
	}
	if reason := activeFreezeReason(project, "prod"); reason != "" {
		writeAPIError(w, r, http.StatusConflict, "Releases are paused, and this build may release: "+reason, nil)
		return false
	}
	return true
}

func forgetBuilds() {
	savedBuilds.Lock()
	clear(savedBuilds.items)
	savedBuilds.Unlock()
}
