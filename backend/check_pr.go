package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v61/github"
)

// A pull request check compares the code before and after. Only problems that the change adds are reported.

const (
	prCheckMarker  = "<!-- opstrellis-app-check -->"
	prCheckContext = "opstrellis/check"
	prMostShown    = 3
)

type prProblem struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Why      string `json:"why"`
	Fix      string `json:"fix"`
	Part     string `json:"part"`
	Fixed    bool   `json:"fixed"`
}

func queuePRCheck(repoID, projectID, number int) {
	enabled := false
	if err := queryRowContext(`SELECT enabled FROM check_pr_settings WHERE repo_id = $1`, repoID).Scan(&enabled); err != nil || !enabled {
		return
	}
	// A push during a running check must be checked too, so the older run is stopped.
	saveOrLog("The older pull request check", `UPDATE app_checks SET state = 'stopped', stop_asked = TRUE, finished_at = CURRENT_TIMESTAMP WHERE repo_id = $1 AND pr_number = $2 AND state IN ('queued','running')`, repoID, number)
	if _, err := queueAppCheck(0, projectID, 0, repoID, number, "code", checkRead, "pull_request"); err != nil {
		log.Printf("[Checks] the check of a pull request was not queued: %v", err)
	}
}

func problemKey(f checkFinding) string { return f.Rule + "|" + f.File + "|" + f.Print }

// addedProblems lists what is in the new code and not in the old code. A problem in a renamed file is not new.
func addedProblems(before, after []checkFinding) []prProblem {
	old := map[string]int{}
	exact := map[string]bool{}
	for _, f := range before {
		old[f.Rule+"|"+f.Print]++
		exact[problemKey(f)] = true
	}
	files := map[string]bool{}
	for _, f := range after {
		files[f.File] = true
	}
	moved := map[string]int{}
	for _, f := range before {
		if !files[f.File] {
			moved[f.Rule+"|"+f.Print]++
		}
	}
	out := []prProblem{}
	for _, f := range after {
		if exact[problemKey(f)] {
			continue
		}
		if moved[f.Rule+"|"+f.Print] > 0 {
			moved[f.Rule+"|"+f.Print]--
			continue
		}
		out = append(out, prProblem{Key: problemKey(f), Title: f.Title, Severity: f.Severity, File: f.File, Line: f.Line, Why: f.Why, Fix: f.Fix, Part: f.Part})
	}
	sortPRProblems(out)
	return out
}

func sortPRProblems(items []prProblem) {
	slices.SortStableFunc(items, func(a, b prProblem) int { return severityOrder[b.Severity] - severityOrder[a.Severity] })
}

// markFixed keeps problems from the last comment that are gone now, so the comment can say so.
func markFixed(before, now []prProblem) []prProblem {
	out := slices.Clone(now)
	for _, p := range before {
		if !slices.ContainsFunc(now, func(n prProblem) bool { return n.Key == p.Key }) {
			p.Fixed = true
			out = append(out, p)
		}
	}
	return out
}

func codeText(text string) string {
	return "`" + strings.ReplaceAll(strings.ReplaceAll(text, "`", "'"), "\n", " ") + "`"
}

// prComment writes the one comment. In a public repository it never gives details of a serious problem or a key.
func prComment(problems []prProblem, public bool, failure, link string) string {
	out := &strings.Builder{}
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(out, format+"\n", args...) }
	line("%s", prCheckMarker)
	open, fixed := []prProblem{}, 0
	for _, p := range problems {
		if p.Fixed {
			fixed++
		} else {
			open = append(open, p)
		}
	}
	if failure != "" {
		line("### The security check did not finish\n\n%s This is not a pass. Push again or start the check in the portal.", failure)
		line("\n[Open the portal](%s)", link)
		return out.String()
	}
	if len(open) == 0 {
		line("### The problems of this pull request are fixed\n")
	} else {
		line("### This pull request adds %d %s\n", len(open), plural(len(open), "problem", "problems"))
	}
	for i, p := range open {
		if i >= prMostShown {
			line("\nThere are %d more. [See all in the portal](%s).", len(open)-prMostShown, link)
			break
		}
		if public && (severityOrder[p.Severity] >= 3 || p.Part == "secret") {
			line("**%d. A serious problem was found.** The details are not shown here because this repository is public. [Open it in the portal](%s).\n", i+1, link)
			continue
		}
		line("**%d. %s** (%s)\n%s\n%s\n**Suggested change:** %s\n", i+1, p.Title, p.Severity, codeText(fmt.Sprintf("%s:%d", p.File, p.Line)), p.Why, p.Fix)
	}
	if fixed > 0 && len(open) > 0 {
		line("\n✅ %d %s from an earlier version %s fixed.", fixed, plural(fixed, "problem", "problems"), plural(fixed, "is", "are"))
	} else if fixed > 0 {
		line("✅ %d %s fixed.", fixed, plural(fixed, "problem is", "problems are"))
	}
	line("\nOnly new problems are listed. Older ones are in [the portal](%s).", link)
	return out.String()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func collectFindings(checkID int, archive string) ([]checkFinding, error) {
	out := []checkFinding{}
	err := startCheckWorker(context.Background(), checkJob{Kind: "code", Archive: archive}, func() bool { return checkStopAsked(checkID) }, func(line checkLine) {
		if line.Type == "finding" {
			out = append(out, *line.Finding)
		}
	})
	return out, err
}

func runPRCheck(check appCheck) {
	provider, owner, name, _, err := repositoryName(check.RepoID)
	if err != nil || provider != vulnProviderGitHub {
		endAppCheck(&check, errors.New("Pull request checks work with GitHub repositories for now."))
		return
	}
	allowForks, block := false, false
	if err := queryRowContext(`SELECT r.allow_fork_prs, p.block FROM vuln_repositories r JOIN check_pr_settings p ON p.repo_id = r.id WHERE r.id = $1`, check.RepoID).Scan(&allowForks, &block); err != nil {
		endAppCheck(&check, err)
		return
	}
	base, head, err := loadGitHubPRSHAs(owner, name, check.PRNumber, allowForks)
	if err != nil {
		// Nothing is written for a fork that the settings don't allow, or for a pull request that can't be read.
		endAppCheck(&check, err)
		return
	}
	check.Commit = head
	added, err := comparePullRequest(check, owner, name, base, head)
	if errors.Is(err, errCheckStopped) || (err != nil && apiStopping.Load()) {
		endAppCheck(&check, err)
		return
	}
	writeErr := publishPRCheck(check, owner, name, head, added, err, block)
	endAppCheck(&check, errors.Join(err, writeErr))
}

func comparePullRequest(check appCheck, owner, name, base, head string) ([]prProblem, error) {
	client, err := gitHubClientFor(owner, name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Compare with the point where the branch started, so newer changes on the main branch are not blamed on it.
	if diff, _, err := client.Repositories.CompareCommits(ctx, owner, name, base, head, &github.ListOptions{PerPage: 1}); err == nil && diff.GetMergeBaseCommit().GetSHA() != "" {
		base = diff.GetMergeBaseCommit().GetSHA()
	}
	results, problems := [2][]checkFinding{}, [2]error{}
	var both sync.WaitGroup
	for i, sha := range []string{base, head} {
		both.Go(func() {
			archive, err := downloadRepository(client, owner, name, sha)
			if err != nil {
				problems[i] = err
				return
			}
			defer func() {
				if err := os.Remove(archive); err != nil {
					log.Printf("[Checks] the code of a pull request could not be deleted: %v", err)
				}
			}()
			results[i], problems[i] = collectFindings(check.ID, archive)
		})
	}
	both.Wait()
	if err := errors.Join(problems[0], problems[1]); err != nil {
		if errors.Is(err, errCheckStopped) {
			return nil, errCheckStopped
		}
		return nil, err
	}
	out := addedProblems(results[0], results[1])
	packages, err := addedPackages(check.RepoID, check.PRNumber, head)
	if err != nil {
		return nil, err
	}
	out = append(out, packages...)
	sortPRProblems(out)
	return out, nil
}

// addedPackages reads the package comparison that ran for the same commit.
func addedPackages(repoID, number int, head string) ([]prProblem, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT i.canonical_id, i.package_name, COALESCE(i.head_version,''), i.module_path, i.severity FROM vuln_pr_comparison_items i
		WHERE i.classification = 'introduced' AND i.comparison_id = (SELECT id FROM vuln_pr_comparisons WHERE repo_id = $1 AND pr_number = $2 AND head_sha = $3 AND state IN ('succeeded','partial') ORDER BY id DESC LIMIT 1)`, repoID, number, head)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []prProblem{}
	for rows.Next() {
		var id, pkg, version, module, severity string
		if err := rows.Scan(&id, &pkg, &version, &module, &severity); err != nil {
			return nil, err
		}
		out = append(out, prProblem{Key: "package|" + id + "|" + pkg, Title: pkg + " " + version + " has a known weakness (" + id + ")", Severity: severity, File: firstNonEmpty(module, "package file"), Why: "The weakness of this version is public.", Fix: "Choose a version without it.", Part: "package"})
	}
	return out, rows.Err()
}

func publishPRCheck(check appCheck, owner, name, head string, added []prProblem, failure error, block bool) error {
	client, err := gitHubClientWith(owner, name, gitHubWriteComment)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	public := true // When GitHub does not say, the comment stays careful.
	if repo, _, err := client.Repositories.Get(ctx, owner, name); err == nil {
		public = !repo.GetPrivate()
	}
	var comment int64
	saved := ""
	before := []prProblem{}
	if queryRowContext(`SELECT comment_id, problems_json FROM check_pr_results WHERE repo_id = $1 AND pr_number = $2`, check.RepoID, check.PRNumber).Scan(&comment, &saved) == nil {
		if err := json.Unmarshal([]byte(saved), &before); err != nil {
			before = []prProblem{}
		}
	}
	problems, note := before, ""
	if failure != nil {
		note = failure.Error()
	} else {
		problems = markFixed(before, added)
	}
	link := strings.TrimRight(DevOpsFrontendURL, "/") + fmt.Sprintf("/security/check/run?id=%d", check.ID)
	if len(problems) > 0 || note != "" || comment > 0 {
		body := prComment(problems, public, note, link)
		if comment > 0 {
			if _, resp, err := client.Issues.EditComment(ctx, owner, name, comment, &github.IssueComment{Body: github.String(body)}); err != nil {
				if resp == nil || resp.StatusCode != 404 {
					return errors.New("The comment could not be changed. Check the rights of the GitHub connection.")
				}
				comment = 0 // A person deleted it.
			}
		}
		if comment == 0 {
			created, _, err := client.Issues.CreateComment(ctx, owner, name, check.PRNumber, &github.IssueComment{Body: github.String(body)})
			if err != nil {
				return errors.New("The comment could not be written. Check the rights of the GitHub connection.")
			}
			comment = created.GetID()
		}
	}
	raw, err := json.Marshal(problems)
	if err != nil {
		return err
	}
	state := "done"
	if failure != nil {
		state = "failed"
	}
	if _, err := execContext(`INSERT INTO check_pr_results (repo_id, pr_number, head_sha, state, comment_id, problems_json) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (repo_id, pr_number) DO UPDATE SET head_sha=$3, state=$4, comment_id=$5, problems_json=$6, updated_at=CURRENT_TIMESTAMP`, check.RepoID, check.PRNumber, head, state, comment, string(raw)); err != nil {
		return err
	}
	status, text := prStatus(added, failure, block)
	if _, _, err := client.Repositories.CreateStatus(ctx, owner, name, head, &github.RepoStatus{State: github.String(status), Context: github.String(prCheckContext), Description: github.String(text), TargetURL: github.String(link)}); err != nil {
		return errors.New("The result could not be shown on the pull request. Check the rights of the GitHub connection.")
	}
	return nil
}

// prStatus turns red only when the owner chose to block, or when the check itself failed.
func prStatus(added []prProblem, failure error, block bool) (string, string) {
	serious := 0
	for _, p := range added {
		if severityOrder[p.Severity] >= 3 {
			serious++
		}
	}
	switch {
	case failure != nil:
		return "error", "The check did not finish"
	case serious > 0 && block:
		return "failure", fmt.Sprintf("%d serious new %s", serious, plural(serious, "problem", "problems"))
	case len(added) > 0:
		return "success", fmt.Sprintf("%d new %s. Merging is not blocked", len(added), plural(len(added), "problem", "problems"))
	}
	return "success", "No new problems found"
}
