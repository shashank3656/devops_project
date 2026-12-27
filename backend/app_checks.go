package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v61/github"
)

// "Check my app" runs one check at a time for each site or repository. The results are saved with the other
// security problems, so owners, due dates and exceptions work the same for all of them.

const (
	checkMostArchive  = 150 << 20
	checkMostHistory  = 60 // the newest changes of the main branch that are searched for saved keys
	checkMostWaiting  = 30
	checkFindingOwner = "opstrellis-check"
)

var checkSlots = make(chan struct{}, 2)

type appCheck struct {
	ID         int        `json:"id"`
	ProjectID  int        `json:"project_id"`
	TargetID   int        `json:"target_id"`
	RepoID     int        `json:"repo_id"`
	Kind       string     `json:"kind"`
	Level      string     `json:"level"`
	Place      string     `json:"place"`
	State      string     `json:"state"` // queued, running, done, stopped or failed
	Percent    int        `json:"percent"`
	Step       string     `json:"step"`
	Error      string     `json:"error"`
	Checked    []string   `json:"checked"`
	Skipped    []string   `json:"not_checked"`
	Commit     string     `json:"commit"`
	PackageJob int        `json:"package_scan_id"`
	PRNumber   int        `json:"pr_number"`
	StopAsked  bool       `json:"stop_asked"`
	Trigger    string     `json:"trigger"`
	CreatedBy  int        `json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Open       int        `json:"open_problems"`
	Serious    int        `json:"serious_problems"`
	Service    string     `json:"service"`
}

const appCheckColumns = `c.id, COALESCE(c.project_id,0), COALESCE(c.target_id,0), c.repo_id, c.kind, c.level, CASE WHEN r.provider = 'web' THEN r.name ELSE r.owner || '/' || r.name END,
	c.state, c.percent, c.step, c.error, c.checked_json, c.skipped_json, c.commit_sha, COALESCE(c.package_scan_id,0), c.pr_number, c.stop_asked, c.trigger, c.created_by, c.created_at, c.started_at, c.finished_at,
	(SELECT COUNT(*) FROM vuln_findings f JOIN check_finding_details d ON d.finding_id = f.id WHERE d.last_check_id = c.id AND f.lifecycle NOT IN ('fixed','withdrawn','false_positive')),
	(SELECT COUNT(*) FROM vuln_findings f JOIN check_finding_details d ON d.finding_id = f.id WHERE d.last_check_id = c.id AND d.severity IN ('critical','high') AND f.lifecycle NOT IN ('fixed','withdrawn','false_positive')),
	COALESCE((SELECT s.service FROM service_map s WHERE s.id = COALESCE((SELECT NULLIF(t.service_id,0) FROM check_targets t WHERE t.id = c.target_id), (SELECT l.service_id FROM vuln_service_repos l WHERE l.repo_id = c.repo_id ORDER BY l.id LIMIT 1))), '')`

func scanAppCheck(scan func(...any) error) (appCheck, error) {
	var c appCheck
	var checked, skipped string
	err := scan(&c.ID, &c.ProjectID, &c.TargetID, &c.RepoID, &c.Kind, &c.Level, &c.Place, &c.State, &c.Percent, &c.Step, &c.Error, &checked, &skipped, &c.Commit, &c.PackageJob, &c.PRNumber, &c.StopAsked, &c.Trigger, &c.CreatedBy, &c.CreatedAt, &c.StartedAt, &c.FinishedAt, &c.Open, &c.Serious, &c.Service)
	c.Checked, c.Skipped = []string{}, []string{}
	if err == nil {
		err = errors.Join(json.Unmarshal([]byte(checked), &c.Checked), json.Unmarshal([]byte(skipped), &c.Skipped))
	}
	return c, err
}

func loadAppCheck(userID, id int) (appCheck, error) {
	c, err := scanAppCheck(queryRowContext(`SELECT `+appCheckColumns+` FROM app_checks c JOIN vuln_repositories r ON r.id = c.repo_id WHERE c.id = $1`, id).Scan)
	if err == nil && userID > 0 && !vulnProjectVisibleToUser(userID, c.ProjectID) {
		return appCheck{}, errors.New("not found")
	}
	return c, err
}

func listAppChecks(userID, projectID, limit int) ([]appCheck, error) {
	seeAll, ids, err := visibleServiceProjectIDs(userID)
	if err != nil {
		return nil, err
	}
	where, args := vulnProjectFilter(seeAll, ids, "c.project_id", nil)
	if projectID > 0 {
		args = append(args, projectID)
		where += fmt.Sprintf(" AND c.project_id = $%d", len(args))
	}
	rows, cancel, err := queryRowsWithTimeout(`SELECT `+appCheckColumns+` FROM app_checks c JOIN vuln_repositories r ON r.id = c.repo_id WHERE c.pr_number = 0 `+where+fmt.Sprintf(` ORDER BY c.id DESC LIMIT %d`, limit), args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []appCheck{}
	for rows.Next() {
		c, err := scanAppCheck(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// targetPlace gives a site its own row next to the repositories, so its problems can be saved the same way.
func targetPlace(t checkTarget) (int, error) {
	id := 0
	err := queryRowContext(`INSERT INTO vuln_repositories (project_id, provider, owner, name, branch, owner_team, enabled, created_by) VALUES ($1,'web',$2,$3,'site',$4,FALSE,$5)
		ON CONFLICT (provider, owner, name) DO UPDATE SET owner_team = EXCLUDED.owner_team, updated_at = CURRENT_TIMESTAMP RETURNING id`,
		t.ProjectID, fmt.Sprintf("site-%d", t.ID), t.Host, t.Owner, t.CreatedBy).Scan(&id)
	return id, err
}

type checkRequest struct {
	Kind        string `json:"kind"`
	ProjectID   int    `json:"project_id"`
	Address     string `json:"address"`
	Environment string `json:"environment"`
	RepoID      int    `json:"repo_id"`
	Repository  string `json:"repository"`
	TargetID    int    `json:"target_id"`
	Active      bool   `json:"active"`
	Confirmed   bool   `json:"confirmed"`
}

// refusedCheck is a reason that a person can act on.
type refusedCheck string

func (r refusedCheck) Error() string { return string(r) }

func startAppCheck(ctx context.Context, userID int, ask checkRequest, trigger string) (int, error) {
	level, targetID, repoID, project := checkRead, 0, 0, ask.ProjectID
	switch ask.Kind {
	case "web", "api":
		var target checkTarget
		var err error
		if ask.TargetID > 0 {
			if target, err = loadCheckTarget(userID, ask.TargetID); err != nil {
				return 0, refusedCheck("This site was not found.")
			}
		} else {
			if !visibleProjectNumber(userID, ask.ProjectID) {
				return 0, refusedCheck("Choose a project that you can see.")
			}
			if target, err = saveCheckTarget(userID, ask.ProjectID, ask.Address, ask.Environment); err != nil {
				noteCheckRule(0, ask.ProjectID, userID, "start read check", "refused", err.Error())
				return 0, refusedCheck(err.Error())
			}
		}
		if ask.Kind == "api" {
			if ask.Active {
				level = checkActive
				if target.production() {
					level = checkProduction
				}
			}
			n := 0
			if err := queryRowContext(`SELECT COUNT(*) FROM check_api_files WHERE target_id = $1`, target.ID).Scan(&n); err != nil || n == 0 {
				return 0, refusedCheck("Add the API file of this site first.")
			}
		}
		if problem := mayStartCheck(ctx, target, userID, level, ask.Confirmed); problem != "" {
			return 0, refusedCheck(problem)
		}
		if repoID, err = targetPlace(target); err != nil {
			return 0, err
		}
		targetID, project = target.ID, target.ProjectID
	case "code":
		if !ask.Confirmed {
			return 0, refusedCheck("Confirm that you may check this code.")
		}
		if ask.RepoID > 0 {
			err := queryRowContext(`SELECT id, COALESCE(project_id,0) FROM vuln_repositories WHERE id = $1 AND provider <> 'web'`, ask.RepoID).Scan(&repoID, &project)
			if err != nil || !vulnProjectVisibleToUser(userID, project) {
				return 0, refusedCheck("This repository was not found.")
			}
		} else {
			id, err := connectRepositoryForCheck(userID, ask.ProjectID, ask.Repository)
			if err != nil {
				return 0, err
			}
			repoID = id
		}
	default:
		return 0, refusedCheck("Choose what to check.")
	}
	return queueAppCheck(userID, project, targetID, repoID, 0, ask.Kind, level, trigger)
}

// connectRepositoryForCheck never moves a repository that belongs to another project.
func connectRepositoryForCheck(userID, projectID int, raw string) (int, error) {
	if !visibleProjectNumber(userID, projectID) {
		return 0, refusedCheck("Choose a project that you can see.")
	}
	provider, owner, name := parseVulnRepo(raw)
	if owner == "" || name == "" {
		return 0, refusedCheck("Enter a repository like my-team/shop.")
	}
	id, current := 0, 0
	if queryRowContext(`SELECT id, COALESCE(project_id,0) FROM vuln_repositories WHERE provider = $1 AND LOWER(owner) = LOWER($2) AND LOWER(name) = LOWER($3)`, provider, owner, name).Scan(&id, &current) == nil {
		if current == projectID {
			return id, nil
		}
		if current > 0 {
			return 0, refusedCheck("This repository is already connected to another project.")
		}
	}
	if !devopsUserIsManager(userID) {
		return 0, refusedCheck("A manager must connect this repository first.")
	}
	return ensureVulnRepository(projectID, provider, owner, name, "", "", userID)
}

func queueAppCheck(userID, projectID, targetID, repoID, pr int, kind, level, trigger string) (int, error) {
	id := 0
	if err := queryRowContext(`SELECT COUNT(*) FROM app_checks WHERE state IN ('queued','running') AND pr_number = 0`).Scan(&id); err != nil {
		return 0, err
	}
	if id >= checkMostWaiting {
		return 0, refusedCheck("Many checks are waiting. Try again in a few minutes.")
	}
	err := queryRowContext(`INSERT INTO app_checks (project_id, target_id, repo_id, pr_number, kind, level, trigger, created_by, step) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'Waiting to start') RETURNING id`,
		nullIfZero(projectID), nullIfZero(targetID), repoID, pr, kind, level, trigger, userID).Scan(&id)
	if isUniqueViolation(err) {
		// The same check is open already, so the person sees that one.
		err = queryRowContext(`SELECT id FROM app_checks WHERE repo_id = $1 AND kind = $2 AND pr_number = $3 AND state IN ('queued','running')`, repoID, kind, pr).Scan(&id)
	}
	return id, err
}

func startAppCheckWorker() {
	go func() {
		for turn := 0; !apiStopping.Load(); turn++ {
			drainAppChecks()
			if turn%150 == 0 {
				startDueChecks()
			}
			time.Sleep(2 * time.Second)
		}
	}()
}

func drainAppChecks() {
	for {
		select {
		case checkSlots <- struct{}{}:
		default:
			return
		}
		id := 0
		err := queryRowContext(`UPDATE app_checks SET state = 'running', started_at = CURRENT_TIMESTAMP, heartbeat_at = CURRENT_TIMESTAMP, step = 'Starting'
			WHERE id = (SELECT id FROM app_checks WHERE state = 'queued' ORDER BY (pr_number > 0), id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id`).Scan(&id)
		if err != nil {
			<-checkSlots
			return
		}
		go func() {
			defer func() { <-checkSlots }()
			defer startWork(checkWork, id)()
			runAppCheck(id)
		}()
	}
}

func checkStopAsked(id int) bool {
	asked := false
	// When the answer can't be read, the check goes on. Its own time limit still ends it.
	return queryRowContext(`SELECT stop_asked OR state <> 'running' FROM app_checks WHERE id = $1`, id).Scan(&asked) == nil && asked
}

func runAppCheck(id int) {
	check, err := loadAppCheck(0, id)
	if err != nil {
		log.Printf("[Checks] %d could not be read: %v", id, err)
		return
	}
	if check.PRNumber > 0 {
		runPRCheck(check)
		return
	}
	job, clean, err := prepareCheckJob(&check)
	defer clean()
	if err != nil {
		endAppCheck(&check, err)
		return
	}
	seen, read, partial, unsaved := []int{}, []string{}, false, false
	lastSaved := time.Time{}
	err = startCheckWorker(context.Background(), job, func() bool { return checkStopAsked(id) }, func(line checkLine) {
		switch line.Type {
		case "progress":
			check.Percent, check.Step = line.Percent, line.Text
			if time.Since(lastSaved) > time.Second {
				lastSaved = time.Now()
				saveOrLog("The progress of a check", `UPDATE app_checks SET percent = $2, step = $3 WHERE id = $1`, id, line.Percent, cutText(line.Text, 200))
			}
		case "finding":
			if finding, err := saveCheckFinding(check, *line.Finding); err != nil {
				log.Printf("[Checks] a problem of check %d was not saved: %v", id, err)
				unsaved = true
			} else {
				seen = append(seen, finding)
			}
		case "read":
			read = append(read, line.Text)
		case "checked":
			check.Checked = append(check.Checked, line.Text)
		case "skipped":
			check.Skipped = append(check.Skipped, line.Text)
		case "facts":
			if raw, err := json.Marshal(line.Detected); err == nil {
				saveOrLog("What was found about a repository", `UPDATE vuln_repositories SET facts_json = $2 WHERE id = $1`, check.RepoID, string(raw))
			}
		case "done":
			partial = partial || line.Partial
		}
	})
	if err == nil && !unsaved {
		if !partial {
			read = nil
		}
		closeGoneFindings(check, seen, partial, read)
	}
	if err == nil && check.Kind == "code" {
		check.Checked = append(check.Checked, "Packages with known weaknesses. This part runs next to the check and can finish later.")
	}
	endAppCheck(&check, err)
	if err == nil {
		explainWorstFindings(check)
	}
}

func cutText(text string, most int) string {
	if len(text) <= most {
		return text
	}
	return strings.ToValidUTF8(text[:most], "")
}

func endAppCheck(check *appCheck, problem error) {
	state, text := "done", ""
	if errors.Is(problem, errCheckStopped) {
		state, text = "stopped", "A person stopped the check. What was found before that is kept."
	} else if problem != nil {
		state, text = "failed", problem.Error()
	}
	if apiStopping.Load() && problem != nil {
		return // The check goes back to the queue.
	}
	checked, errA := json.Marshal(check.Checked)
	skipped, errB := json.Marshal(check.Skipped)
	if errors.Join(errA, errB) != nil {
		checked, skipped = []byte("[]"), []byte("[]")
	}
	saveOrLog("The end of a check", `UPDATE app_checks SET state = $2, error = $3, checked_json = $4, skipped_json = $5, commit_sha = $6, package_scan_id = $7, percent = CASE WHEN $2 = 'done' THEN 100 ELSE percent END, step = '', finished_at = CURRENT_TIMESTAMP WHERE id = $1 AND state = 'running'`,
		check.ID, state, text, string(checked), string(skipped), check.Commit, nullIfZero(check.PackageJob))
}

func prepareCheckJob(check *appCheck) (checkJob, func(), error) {
	nothing := func() {}
	job := checkJob{Kind: check.Kind}
	if check.Kind == "code" {
		archive, history, err := fetchRepositoryForCheck(check)
		if err != nil {
			return job, nothing, err
		}
		job.Archive, job.History = archive, history
		if jobID, err := enqueueVulnScan(check.RepoID, 0, check.ProjectID, check.CreatedBy, "check", ""); err != nil {
			check.Skipped = append(check.Skipped, "Packages with known weaknesses. The package check could not start.")
		} else {
			check.PackageJob = jobID
		}
		return job, func() {
			if err := os.Remove(archive); err != nil {
				log.Printf("[Checks] the code of check %d could not be deleted: %v", check.ID, err)
			}
		}, nil
	}
	target, err := loadCheckTarget(0, check.TargetID)
	if err != nil {
		return job, nothing, errors.New("The site was removed.")
	}
	job.Target = target
	job.Target.Token = ""
	if check.Kind == "api" {
		if job.API, err = loadAPICheck(target, check.CreatedBy, check.Level != checkRead); err != nil {
			return job, nothing, err
		}
	}
	if check.Kind == "web" {
		planBrowser(&job, target)
		if err := eachRow(`SELECT DISTINCT d.file FROM vuln_findings f JOIN check_finding_details d ON d.finding_id = f.id WHERE f.repo_id = $1 AND d.kind = 'web' AND d.file LIKE '/%.js' AND f.lifecycle NOT IN ('fixed','withdrawn','false_positive') LIMIT 50`, []any{check.RepoID}, func(scan func(...any) error) error {
			file := ""
			err := scan(&file)
			job.Look = append(job.Look, file)
			return err
		}); err != nil {
			return job, nothing, errors.New("The open problems of this site could not be read.")
		}
	}
	return job, nothing, nil
}

func repositoryName(repoID int) (provider, owner, name, branch string, err error) {
	err = queryRowContext(`SELECT COALESCE(NULLIF(provider,''),'github'), owner, name, branch FROM vuln_repositories WHERE id = $1`, repoID).Scan(&provider, &owner, &name, &branch)
	return
}

// fetchRepositoryForCheck downloads the code to one file that is deleted after the check.
func fetchRepositoryForCheck(check *appCheck) (string, string, error) {
	provider, owner, name, branch, err := repositoryName(check.RepoID)
	if err != nil {
		return "", "", errors.New("The repository was not found.")
	}
	if provider != vulnProviderGitHub {
		return "", "", errors.New("The code check works with GitHub repositories for now. Packages of this repository are still checked on the Vulnerabilities page.")
	}
	sha, _, err := resolveVulnCommit(provider, owner, name, branch)
	if err != nil {
		return "", "", err
	}
	check.Commit = sha
	client, err := gitHubClientFor(owner, name)
	if err != nil {
		return "", "", err
	}
	history := ""
	var archive string
	var archiveErr error
	var both sync.WaitGroup
	both.Go(func() { archive, archiveErr = downloadRepository(client, owner, name, sha) })
	both.Go(func() { history = readRecentChanges(client, owner, name, sha) })
	both.Wait()
	return archive, history, archiveErr
}

func downloadRepository(client *github.Client, owner, name, sha string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	link, _, err := client.Repositories.GetArchiveLink(ctx, owner, name, github.Tarball, &github.RepositoryContentGetOptions{Ref: sha}, 3)
	if err != nil {
		return "", errors.New("GitHub did not give the code. Check the access to the repository.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 3 * time.Minute}).Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if err == nil {
			_ = resp.Body.Close()
		}
		return "", errors.New("The code could not be downloaded from GitHub. Try again.")
	}
	defer func() { _ = resp.Body.Close() }()
	file, err := os.CreateTemp("", "opstrellis-check-*.tar.gz")
	if err != nil {
		return "", err
	}
	size, err := io.Copy(file, io.LimitReader(resp.Body, checkMostArchive+1))
	err = errors.Join(err, file.Close())
	if err == nil && size > checkMostArchive {
		err = errors.New("The repository is larger than 150 MB when packed, so it can't be checked here.")
	}
	if err != nil {
		return "", errors.Join(err, os.Remove(file.Name()))
	}
	return file.Name(), nil
}

// readRecentChanges collects the lines that recent commits added. A key that was deleted later is still in them.
func readRecentChanges(client *github.Client, owner, name, sha string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	commits, _, err := client.Repositories.ListCommits(ctx, owner, name, &github.CommitsListOptions{SHA: sha, ListOptions: github.ListOptions{PerPage: checkMostHistory}})
	if err != nil {
		return ""
	}
	parts := make([]string, len(commits))
	slots := make(chan struct{}, 6)
	var all sync.WaitGroup
	for i, commit := range commits {
		all.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			full, _, err := client.Repositories.GetCommit(ctx, owner, name, commit.GetSHA(), nil)
			if err != nil {
				return
			}
			text := &strings.Builder{}
			for _, file := range full.Files {
				_, _ = fmt.Fprintf(text, "\n### %s %s\n", commit.GetSHA(), file.GetFilename())
				for _, line := range strings.Split(file.GetPatch(), "\n") {
					if strings.HasPrefix(line, "+") && text.Len() < 1<<20 {
						text.WriteString(line[1:] + "\n")
					}
				}
			}
			parts[i] = text.String()
		})
	}
	all.Wait()
	if slices.Contains(parts, "") {
		return "" // Some changes could not be read, so the check must say that the history is missing.
	}
	out := strings.Join(parts, "")
	return out[:min(len(out), 20<<20)]
}

// ---- saving problems ----

func findingPriority(severity string) string {
	switch severity {
	case "critical":
		return vulnPriorityUrgent
	case "high":
		return vulnPriorityHigh
	}
	return "review"
}

func saveCheckFinding(check appCheck, f checkFinding) (int, error) {
	branch, team := "", ""
	if err := queryRowContext(`SELECT branch, owner_team FROM vuln_repositories WHERE id = $1`, check.RepoID).Scan(&branch, &team); err != nil {
		return 0, err
	}
	canonical := "check:" + f.Rule
	advisory := 0
	if err := queryRowContext(`INSERT INTO vuln_advisories (canonical_id, title, severity, source) VALUES ($1,$2,$3,$4) ON CONFLICT (canonical_id) DO UPDATE SET title = EXCLUDED.title RETURNING id`, canonical, f.Title, f.Severity, checkFindingOwner).Scan(&advisory); err != nil {
		return 0, err
	}
	id, life, isNew := 0, "", false
	key := cutText(f.File, 360) + "#" + f.Print
	if err := queryRowContext(`
		INSERT INTO vuln_findings (repo_id, project_id, service_id, advisory_id, canonical_id, ecosystem, package_name, path, branch, confidence, lifecycle, priority, priority_reason, owner, due_at)
		VALUES ($1,$2,(SELECT service_id FROM vuln_service_repos WHERE repo_id = $1 ORDER BY id LIMIT 1),$3,$4,$5,$6,$7,$8,'confirmed','open',$9,$10,$11,$12)
		ON CONFLICT (repo_id, branch, module_path, ecosystem, package_name, canonical_id) DO UPDATE SET last_seen_at = CURRENT_TIMESTAMP
		RETURNING id, lifecycle, xmax = 0`,
		check.RepoID, nullIfZero(check.ProjectID), advisory, canonical, f.Part, key, cutText(f.File, 480), branch, findingPriority(f.Severity), f.Why, team, dueAtForPriority(findingPriority(f.Severity))).Scan(&id, &life, &isNew); err != nil {
		return 0, err
	}
	if _, err := execContext(`
		INSERT INTO check_finding_details (finding_id, kind, part, rule, title, severity, state, file, line, proof, why, fix, cwe, tool, first_check_id, last_check_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$15)
		ON CONFLICT (finding_id) DO UPDATE SET title=$5, severity=$6, state=$7, line=$9, proof=$10, why=$11, fix=$12, cwe=$13, tool=$14, last_check_id=$15`,
		id, check.Kind, f.Part, f.Rule, f.Title, f.Severity, f.State, f.File, f.Line, f.Proof, f.Why, f.Fix, f.CWE, f.Tool, check.ID); err != nil {
		return 0, err
	}
	if isNew {
		noteFinding(id, 0, "detected", fmt.Sprintf("Found by check %d", check.ID))
	} else if life == vulnLifeFixed {
		if _, err := execContext(`UPDATE vuln_findings SET lifecycle = 'open', episode = episode + 1 WHERE id = $1`, id); err != nil {
			return 0, err
		}
		noteFinding(id, 0, "reintroduced", fmt.Sprintf("Came back in check %d", check.ID))
	}
	return id, nil
}

func noteFinding(id, userID int, kind, detail string) {
	saveOrLog("The history of a problem", `INSERT INTO vuln_finding_events (finding_id, kind, detail, actor_id) VALUES ($1,$2,$3,$4)`, id, kind, detail, userID)
}

// closeGoneFindings marks problems as fixed that a check of the same kind no longer sees. An incomplete check closes
// only the saved keys and page libraries in files that it read in full, because their rules need nothing but that file.
func closeGoneFindings(check appCheck, seen []int, partial bool, read []string) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT f.id, d.file, d.rule LIKE 'secret.%' OR d.rule = 'web.weak-library' FROM vuln_findings f JOIN check_finding_details d ON d.finding_id = f.id WHERE f.repo_id = $1 AND d.kind = $2 AND f.lifecycle NOT IN ('fixed','withdrawn','false_positive')`, check.RepoID, check.Kind)
	if err != nil {
		log.Printf("[Checks] fixed problems of check %d were not marked: %v", check.ID, err)
		return
	}
	gone := []int{}
	for rows.Next() {
		id, file, ownFile := 0, "", false
		if err := rows.Scan(&id, &file, &ownFile); err != nil {
			gone = nil
			break
		}
		if !slices.Contains(seen, id) && (!partial || (ownFile && slices.Contains(read, file))) {
			gone = append(gone, id)
		}
	}
	err = errors.Join(rows.Err(), rows.Close())
	cancel()
	if err != nil {
		return
	}
	for _, id := range gone {
		saveOrLog("A fixed problem", `UPDATE vuln_findings SET lifecycle = 'fixed', patch_state = 'repository_verified' WHERE id = $1`, id)
		noteFinding(id, 0, "verified", fmt.Sprintf("Check %d no longer finds it", check.ID))
	}
}

// ---- requests ----

func writeCheckProblem(w http.ResponseWriter, r *http.Request, err error) {
	var refused refusedCheck
	if errors.As(err, &refused) {
		writeAPIError(w, r, http.StatusConflict, refused.Error(), nil)
		return
	}
	writeAPIError(w, r, http.StatusInternalServerError, "This did not work. Try again.", err)
}

// appChecksHandler serves /api/devops/checks and everything below it.
func appChecksHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/checks"), "/"), "/")
	id, _ := strconv.Atoi(parts[0])
	step := ""
	if len(parts) > 1 {
		step = parts[1]
	}
	switch {
	case parts[0] == "" && r.Method == http.MethodGet:
		project, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		items, err := listAppChecks(userID, project, 50)
		if err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "checks": items})
	case parts[0] == "" && r.Method == http.MethodPost:
		var ask checkRequest
		if json.NewDecoder(r.Body).Decode(&ask) != nil {
			writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
			return
		}
		started, err := startAppCheck(r.Context(), userID, ask, "manual")
		if err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		AppendAuditLog(&userID, "app_check_started", "app_check", strconv.Itoa(started), ask.Kind)
		_ = writeJSONResponse(w, http.StatusCreated, map[string]any{"status": "ok", "id": started})
	case parts[0] == "options" && r.Method == http.MethodGet:
		writeCheckOptions(w, r, userID)
	case parts[0] == "problems":
		problemsHandler(w, r, userID, parts[1:])
	case parts[0] == "schedules":
		checkSchedulesHandler(w, r, userID, step)
	case parts[0] == "repositories" && len(parts) == 3:
		repo, _ := strconv.Atoi(parts[1])
		checkRepositoryHandler(w, r, userID, repo, parts[2])
	case id > 0:
		check, err := loadAppCheck(userID, id)
		if err != nil {
			writeAPIError(w, r, http.StatusNotFound, "This check was not found.", nil)
			return
		}
		switch {
		case step == "" && r.Method == http.MethodGet:
			items, err := listProblems(userID, problemFilter{CheckID: check.ID, Status: "all"})
			if err != nil {
				writeCheckProblem(w, r, err)
				return
			}
			added := json.RawMessage("[]")
			if check.PRNumber > 0 {
				saved := ""
				if err := queryRowContext(`SELECT problems_json FROM check_pr_results WHERE repo_id = $1 AND pr_number = $2`, check.RepoID, check.PRNumber).Scan(&saved); err == nil && json.Valid([]byte(saved)) {
					added = json.RawMessage(saved)
				}
			}
			_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "check": check, "problems": items, "pull_request_problems": added})
		case step == "stop" && r.Method == http.MethodPost:
			if _, err := execContext(`UPDATE app_checks SET stop_asked = TRUE, state = CASE WHEN state = 'queued' THEN 'stopped' ELSE state END, finished_at = CASE WHEN state = 'queued' THEN CURRENT_TIMESTAMP ELSE finished_at END WHERE id = $1 AND state IN ('queued','running')`, id); err != nil {
				writeCheckProblem(w, r, err)
				return
			}
			AppendAuditLog(&userID, "app_check_stopped", "app_check", strconv.Itoa(id), "")
			_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
		case step == "report" && r.Method == http.MethodGet:
			writeCheckReport(w, r, userID, check)
		default:
			writeMethodNotAllowed(w, r)
		}
	default:
		writeAPIError(w, r, http.StatusNotFound, "not found", nil)
	}
}

type checkRepository struct {
	ID         int             `json:"id"`
	ProjectID  int             `json:"project_id"`
	Name       string          `json:"name"`
	Provider   string          `json:"provider"`
	OwnerTeam  string          `json:"owner_team"`
	ServiceID  int             `json:"service_id"`
	Service    string          `json:"service"`
	Facts      json.RawMessage `json:"facts"`
	PRChecks   bool            `json:"pr_checks"`
	PRBlock    bool            `json:"pr_block"`
	WithApp    bool            `json:"with_app"`
	SuggestID  int             `json:"suggested_service_id"`
	Suggested  string          `json:"suggested_service"`
	SuggestFor string          `json:"suggested_owner"`
}

func listCheckRepositories(userID int) ([]checkRepository, error) {
	seeAll, ids, err := visibleServiceProjectIDs(userID)
	if err != nil {
		return nil, err
	}
	where, args := vulnProjectFilter(seeAll, ids, "r.project_id", nil)
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT r.id, COALESCE(r.project_id,0), r.owner || '/' || r.name, r.provider, r.owner_team, COALESCE(s.id,0), COALESCE(s.service,''), r.facts_json,
		       COALESCE(p.enabled,FALSE), COALESCE(p.block,FALSE), r.installation_ref IS NOT NULL, COALESCE(g.id,0), COALESCE(g.service,''), COALESCE(g.team,'')
		FROM vuln_repositories r
		LEFT JOIN check_pr_settings p ON p.repo_id = r.id
		LEFT JOIN LATERAL (SELECT m.id, m.service FROM vuln_service_repos l JOIN service_map m ON m.id = l.service_id WHERE l.repo_id = r.id ORDER BY l.id LIMIT 1) s ON TRUE
		LEFT JOIN LATERAL (SELECT m.id, m.service, m.team FROM service_map m WHERE m.project_id = r.project_id AND (LOWER(m.repo) LIKE '%' || LOWER(r.owner || '/' || r.name) || '%' OR LOWER(m.service) = LOWER(r.name)) ORDER BY m.id LIMIT 1) g ON s.id IS NULL
		WHERE r.provider <> 'web' `+where+` ORDER BY r.owner, r.name LIMIT 300`, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []checkRepository{}
	for rows.Next() {
		var c checkRepository
		facts := ""
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Name, &c.Provider, &c.OwnerTeam, &c.ServiceID, &c.Service, &facts, &c.PRChecks, &c.PRBlock, &c.WithApp, &c.SuggestID, &c.Suggested, &c.SuggestFor); err != nil {
			return nil, err
		}
		if json.Valid([]byte(facts)) {
			c.Facts = json.RawMessage(facts)
		} else {
			c.Facts = json.RawMessage("null")
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func writeCheckOptions(w http.ResponseWriter, r *http.Request, userID int) {
	repos, err := listCheckRepositories(userID)
	if err != nil {
		writeCheckProblem(w, r, err)
		return
	}
	targets, err := listCheckTargets(userID)
	if err != nil {
		writeCheckProblem(w, r, err)
		return
	}
	projects, err := listCheckProjects(userID)
	if err != nil {
		writeCheckProblem(w, r, err)
		return
	}
	area, err := readAIArea(aiSecurity)
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "repositories": repos, "targets": targets, "projects": projects, "manager": devopsUserIsManager(userID), "github_app": gitHubAppReady(), "ai_on": err == nil && area.Enabled && copilotModelReady(), "secrets_ready": masterKeyReady()})
}

type namedID struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func listCheckProjects(userID int) ([]namedID, error) {
	seeAll, ids, err := visibleServiceProjectIDs(userID)
	if err != nil {
		return nil, err
	}
	where, args := vulnProjectFilter(seeAll, ids, "id", nil)
	rows, cancel, err := queryRowsWithTimeout(`SELECT id, name FROM projects WHERE COALESCE(status,'active') <> 'archived' `+where+` ORDER BY name LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []namedID{}
	for rows.Next() {
		var p namedID
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// checkRepositoryHandler: PUT /repositories/{id}/pull-requests and PUT /repositories/{id}/service.
func checkRepositoryHandler(w http.ResponseWriter, r *http.Request, userID, repoID int, step string) {
	if _, ok := requireDevopsManager(w, r); !ok {
		return
	}
	project := 0
	if err := queryRowContext(`SELECT COALESCE(project_id,0) FROM vuln_repositories WHERE id = $1 AND provider <> 'web'`, repoID).Scan(&project); err != nil || !vulnProjectVisibleToUser(userID, project) {
		writeAPIError(w, r, http.StatusNotFound, "This repository was not found.", nil)
		return
	}
	var body struct {
		Enabled   bool   `json:"enabled"`
		Block     bool   `json:"block"`
		ServiceID int    `json:"service_id"`
		OwnerTeam string `json:"owner_team"`
	}
	if r.Method != http.MethodPut || json.NewDecoder(r.Body).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	switch step {
	case "pull-requests":
		if _, err := execContext(`INSERT INTO check_pr_settings (repo_id, enabled, block, updated_by) VALUES ($1,$2,$3,$4) ON CONFLICT (repo_id) DO UPDATE SET enabled=$2, block=$3, updated_by=$4, updated_at=CURRENT_TIMESTAMP`, repoID, body.Enabled, body.Enabled && body.Block, userID); err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		AppendAuditLog(&userID, "pr_check_settings", "repository", strconv.Itoa(repoID), fmt.Sprintf("enabled=%t block=%t", body.Enabled, body.Block))
	case "service":
		if body.ServiceID > 0 {
			n := 0
			if err := queryRowContext(`SELECT COUNT(*) FROM service_map WHERE id = $1 AND project_id = $2`, body.ServiceID, project).Scan(&n); err != nil || n == 0 {
				writeAPIError(w, r, http.StatusBadRequest, "Choose a service of the same project.", nil)
				return
			}
			linkServiceRepo(body.ServiceID, repoID, "")
		}
		if _, err := execContext(`UPDATE vuln_repositories SET owner_team = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, repoID, strings.TrimSpace(body.OwnerTeam)); err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		AppendAuditLog(&userID, "repository_owner_confirmed", "repository", strconv.Itoa(repoID), "")
	default:
		writeAPIError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}
