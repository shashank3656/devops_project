package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A code change is a draft pull request that changes one known value. A person sees the exact lines first and confirms
// them. A manager allows it for each repository. Nothing is ever merged, and nothing runs in the cloud or a cluster.

const (
	changeOpening = "opening"
	changeOpen    = "open"
	changeMerged  = "merged"
	changeClosed  = "closed"
	changeFailed  = "failed"

	codeFilesAtMost  = 80
	codeStateFreshed = 2 * time.Minute
)

// codeWork is one change that we know how to make.
type codeWork struct {
	Source, SourceID, Title, Reason, Link, Choice string
	ProjectID                                     int
	Environment                                   string
	RepoID                                        int      // when only one repository can hold the change
	Hints                                         []string // words that the right file is likely to have in its name
	Together                                      bool     // every file is needed, such as the two package files
	Edit                                          func(files map[string]string) (map[string]string, error)
}

// oneFile makes an edit for a change that belongs to exactly one file.
func oneFile(edit func(content string) (string, error)) func(map[string]string) (map[string]string, error) {
	return func(files map[string]string) (map[string]string, error) {
		for file, content := range files {
			changed, err := edit(content)
			if err != nil {
				return nil, err
			}
			return map[string]string{file: changed}, nil
		}
		return nil, errNotHere
	}
}

type codeAsk struct {
	Source   string `json:"source"`
	RepoID   int    `json:"repo_id"`
	File     string `json:"file"`
	Check    string `json:"check"`
	Failure  int    `json:"failure_id"`
	Resource int    `json:"resource_id"`
	Address  string `json:"address"`
	Type     string `json:"type"`
	SizeGB   int    `json:"size_gb"`
	Problem  int    `json:"problem_id"`
}

type codePreview struct {
	Files []string      `json:"files"` // more than one means that a person must choose
	Lines []changedLine `json:"lines"`
	Check string        `json:"check"`

	commit  string
	entries []codeFile
	texts   []string
}

type codeRepository struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ProjectID int    `json:"project_id"`
	On        bool   `json:"on"`

	owner, name, branch string
}

type codeChangeView struct {
	ID       int        `json:"id"`
	Source   string     `json:"source"`
	SourceID string     `json:"source_id"`
	Title    string     `json:"title"`
	File     string     `json:"file"`
	Before   string     `json:"before"`
	After    string     `json:"after"`
	Address  string     `json:"address"`
	State    string     `json:"state"`
	Made     time.Time  `json:"created_at"`
	Merged   *time.Time `json:"merged_at"`

	number, project, repo int
	checked               time.Time
}

// refusal is a reason that the person may read.
type refusal struct {
	status int
	words  string
}

func (r refusal) Error() string { return r.words }

func refuse(status int, words string) error { return refusal{status, words} }

func writeRefusal(w http.ResponseWriter, r *http.Request, err error, other string) {
	var no refusal
	if errors.As(err, &no) {
		writeAPIError(w, r, no.status, no.words, nil)
		return
	}
	writeAPIError(w, r, http.StatusInternalServerError, other, err)
}

func mayWriteProject(userID, project int, environment string) bool {
	return authorizeResource(authzRequest{Subject: authzSubjectForUser(userID), Action: authzWrite,
		Resource: authzResource{OrganizationID: pilotOrganizationID, ProjectID: project, Environment: scopedEnvironment(environment, ""), Kind: "code_change", ResourceID: strconv.Itoa(project)}}).Allowed
}

func listCodeRepositories(projects []int) ([]codeRepository, error) {
	out := []codeRepository{}
	err := eachRow(`SELECT r.id, r.owner, r.name, COALESCE(NULLIF(r.branch, ''), 'main'), r.project_id, c.repo_id IS NOT NULL FROM vuln_repositories r LEFT JOIN code_change_repositories c ON c.repo_id = r.id
		WHERE LOWER(COALESCE(NULLIF(r.provider, ''), 'github')) = 'github' AND r.project_id = ANY(string_to_array($1, ',')::int[]) ORDER BY r.owner, r.name`, []any{joinNumbers(projects)}, func(scan func(...any) error) error {
		one := codeRepository{}
		if err := scan(&one.ID, &one.owner, &one.name, &one.branch, &one.ProjectID, &one.On); err != nil {
			return err
		}
		one.Name = one.owner + "/" + one.name
		out = append(out, one)
		return nil
	})
	return out, err
}

func readCodeChanges(where string, args ...any) ([]codeChangeView, error) {
	out := []codeChangeView{}
	err := eachRow(`SELECT id, source, source_id, title, file, before_text, after_text, pr_url, state, created_at, merged_at, pr_number, project_id, repo_id, checked_at FROM code_changes WHERE `+where+` ORDER BY id DESC LIMIT 200`, args, func(scan func(...any) error) error {
		c := codeChangeView{}
		if err := scan(&c.ID, &c.Source, &c.SourceID, &c.Title, &c.File, &c.Before, &c.After, &c.Address, &c.State, &c.Made, &c.Merged, &c.number, &c.project, &c.repo, &c.checked); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}

// refreshCodeChanges asks GitHub for the state of open pull requests. When GitHub does not answer, the last state stays.
func refreshCodeChanges(ctx context.Context, items []codeChangeView, repositories []codeRepository) {
	asked := 0
	for i := range items {
		c := &items[i]
		at := slices.IndexFunc(repositories, func(r codeRepository) bool { return r.ID == c.repo })
		if c.State != changeOpen || at < 0 || time.Since(c.checked) < codeStateFreshed || asked >= 10 {
			continue
		}
		asked++
		host, err := openCodeHost(repositories[at].owner, repositories[at].name, true) // Reading a pull request needs the same rights.
		if err != nil {
			return
		}
		state, merged, err := host.State(ctx, c.number)
		if err != nil || !slices.Contains([]string{changeOpen, changeMerged, changeClosed}, state) {
			continue
		}
		if _, err := execContext(`UPDATE code_changes SET state = $2, merged_at = $3, checked_at = NOW() WHERE id = $1`, c.ID, state, merged); err != nil {
			log.Printf("[Code changes] the state of change %d was not saved: %v", c.ID, err)
			continue
		}
		c.State, c.Merged = state, merged
	}
}

// previewCodeChange finds the file and makes the change in memory.
func previewCodeChange(ctx context.Context, host codeHost, repo codeRepository, work codeWork, chosen string) (codePreview, error) {
	out := codePreview{Files: []string{}, Lines: []changedLine{}}
	commit, err := host.Head(ctx, repo.branch)
	if err != nil {
		return out, refuse(http.StatusBadGateway, err.Error())
	}
	all, err := host.Files(ctx, commit)
	if err != nil {
		return out, refuse(http.StatusBadGateway, err.Error())
	}
	files := []codeFile{}
	for _, f := range all {
		if codeFileAllowed(work.Source, f.Path) && (chosen == "" || f.Path == chosen) && (!work.Together || slices.Contains(work.Hints, f.Path)) {
			files = append(files, f)
		}
	}
	score := func(f codeFile) int {
		n := 0
		for _, hint := range work.Hints {
			if hint != "" && strings.Contains(strings.ToLower(f.Path), strings.ToLower(hint)) {
				n--
			}
		}
		return n
	}
	slices.SortStableFunc(files, func(a, b codeFile) int { return score(a) - score(b) })
	cut := len(files) > codeFilesAtMost
	files = firstItems(files, codeFilesAtMost)
	type found struct {
		files   []codeFile
		before  map[string]string
		changed map[string]string
	}
	matches := []found{}
	var reason error
	try := func(group []codeFile) error {
		before := map[string]string{}
		for _, f := range group {
			text, err := host.Read(ctx, f.SHA)
			if err != nil {
				return refuse(http.StatusBadGateway, err.Error())
			}
			before[f.Path] = text
		}
		changed, err := work.Edit(before)
		switch {
		case err == nil:
			matches = append(matches, found{group, before, changed})
		case !errors.Is(err, errNotHere) && reason == nil:
			reason = fmt.Errorf("%s: %s", group[0].Path, err.Error())
		}
		return nil
	}
	if work.Together {
		if len(files) != len(work.Hints) {
			return out, refuse(http.StatusConflict, "The files were not found in this repository.")
		}
		if err := try(files); err != nil {
			return out, err
		}
	} else {
		for _, f := range files {
			if err := try([]codeFile{f}); err != nil {
				return out, err
			}
		}
	}
	switch {
	case len(matches) == 0 && reason != nil:
		return out, refuse(http.StatusConflict, reason.Error())
	case len(matches) == 0 && cut:
		return out, refuse(http.StatusConflict, fmt.Sprintf("It was not found in the first %d files. Make the change by hand.", codeFilesAtMost))
	case len(matches) == 0:
		return out, refuse(http.StatusConflict, "No file in this repository sets this. Choose another repository, or make the change by hand.")
	case len(matches) > 1:
		for _, m := range matches {
			out.Files = append(out.Files, m.files[0].Path)
		}
		return out, nil
	}
	m, sum := matches[0], sha256.New()
	out.commit = commit
	for _, f := range m.files {
		after, touched := m.changed[f.Path]
		if !touched || after == m.before[f.Path] {
			continue
		}
		out.Files = append(out.Files, f.Path)
		out.Lines = append(out.Lines, changedLines(f.Path, m.before[f.Path], after)...)
		out.entries, out.texts = append(out.entries, f), append(out.texts, after)
		_, _ = fmt.Fprintf(sum, "%s\n%s\n%s\n", f.Path, f.SHA, after)
	}
	if len(out.Lines) == 0 {
		return out, refuse(http.StatusConflict, "The code already has this value.")
	}
	// The check changes when the file or the change does, so nobody confirms lines that they did not see.
	out.Check = hex.EncodeToString(sum.Sum(nil))
	return out, nil
}

func codeWorkFor(ctx context.Context, userID int, ask codeAsk) (codeWork, error) {
	switch ask.Source {
	case helperCrash:
		return crashWork(userID, ask.Failure)
	case helperTerraform:
		return terraformWork(userID, ask)
	case helperPackage:
		return packageWork(ctx, userID, ask.Problem)
	}
	return codeWork{}, refuse(http.StatusBadRequest, "This kind of change is not known.")
}

// codeChangesHandler: GET lists, PUT /repositories turns one on or off, POST /preview shows the lines, POST /open opens
// the pull request, POST /terraform and /choice belong to the pages that use it.
func codeChangesHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	step := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/code-changes"), "/")
	if step == "" && r.Method == http.MethodGet {
		serveCodeChanges(w, r, userID)
		return
	}
	if step == "repositories" && r.Method == http.MethodPut {
		setCodeRepository(w, r, userID)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	switch step {
	case "preview", "open":
		var ask codeAsk
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&ask) != nil {
			writeAPIError(w, r, http.StatusBadRequest, "The change could not be read.", nil)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		if step == "preview" {
			preview, err := makePreview(ctx, userID, ask)
			if err != nil {
				writeRefusal(w, r, err, "The change could not be prepared.")
				return
			}
			_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "preview": preview})
			return
		}
		change, err := openCodeChange(ctx, userID, ask)
		if err != nil {
			writeRefusal(w, r, err, "The pull request could not be opened.")
			return
		}
		_ = writeJSONResponse(w, http.StatusCreated, map[string]any{"status": "ok", "change": change})
	case "terraform":
		serveTerraformHelp(w, r, userID)
	case "choice":
		serveHelperChoice(w, r, userID)
	default:
		writeAPIError(w, r, http.StatusNotFound, "not found", nil)
	}
}

func serveCodeChanges(w http.ResponseWriter, r *http.Request, userID int) {
	projects := openProjectIDs(userID)
	repositories, err := listCodeRepositories(projects)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The repositories could not be loaded.", err)
		return
	}
	items, err := readCodeChanges(`project_id = ANY(string_to_array($1, ',')::int[]) AND state <> 'failed' AND ($2 = '' OR source = $2) AND ($3 = '' OR source_id = $3)`, joinNumbers(projects), r.URL.Query().Get("source"), r.URL.Query().Get("source_id"))
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The changes could not be loaded.", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	refreshCodeChanges(ctx, items, repositories)
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "repositories": repositories, "changes": items, "manager": devopsUserIsManager(userID)})
}

func setCodeRepository(w http.ResponseWriter, r *http.Request, userID int) {
	var body struct {
		RepoID int  `json:"repo_id"`
		On     bool `json:"on"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The setting could not be read.", nil)
		return
	}
	if !devopsUserIsManager(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only a DevOps manager can change this.", nil)
		return
	}
	repo, err := findCodeRepository(userID, body.RepoID)
	if err != nil {
		writeRefusal(w, r, err, "The repository could not be loaded.")
		return
	}
	query, args, word := `DELETE FROM code_change_repositories WHERE repo_id = $1`, []any{repo.ID}, "off"
	if body.On {
		query, args, word = `INSERT INTO code_change_repositories (repo_id, updated_by) VALUES ($1,$2) ON CONFLICT (repo_id) DO NOTHING`, []any{repo.ID, userID}, "on"
	}
	if _, err := execContext(query, args...); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The setting could not be saved.", err)
		return
	}
	AppendAuditLog(&userID, "code_changes_"+word, "repository", strconv.Itoa(repo.ID), repo.Name)
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "on": body.On})
}

func findCodeRepository(userID, id int) (codeRepository, error) {
	repositories, err := listCodeRepositories(openProjectIDs(userID))
	if err != nil {
		return codeRepository{}, err
	}
	at := slices.IndexFunc(repositories, func(r codeRepository) bool { return r.ID == id })
	if at < 0 {
		return codeRepository{}, refuse(http.StatusNotFound, "This repository was not found.")
	}
	return repositories[at], nil
}

// prepareCodeChange checks every rule that does not need the files.
func prepareCodeChange(ctx context.Context, userID int, ask codeAsk) (codeRepository, codeWork, error) {
	repo, err := findCodeRepository(userID, ask.RepoID)
	if err != nil {
		return repo, codeWork{}, err
	}
	if !repo.On {
		return repo, codeWork{}, refuse(http.StatusForbidden, "Pull requests are off for this repository. A DevOps manager can turn them on.")
	}
	work, err := codeWorkFor(ctx, userID, ask)
	if err != nil {
		return repo, work, err
	}
	if work.ProjectID != repo.ProjectID || work.RepoID > 0 && work.RepoID != repo.ID {
		return repo, work, refuse(http.StatusConflict, "This belongs to another repository.")
	}
	if !mayWriteProject(userID, work.ProjectID, work.Environment) {
		return repo, work, refuse(http.StatusForbidden, "You may look at this project, but not change it.")
	}
	open, err := readCodeChanges(`repo_id = $1 AND source = $2 AND source_id = $3 AND state IN ('opening', 'open')`, repo.ID, work.Source, work.SourceID)
	if err != nil {
		return repo, work, err
	}
	refreshCodeChanges(ctx, open, []codeRepository{repo})
	for _, c := range open {
		if c.State == changeOpen || c.State == changeOpening && time.Since(c.Made) < 10*time.Minute {
			return repo, work, refuse(http.StatusConflict, "A pull request for this is already open. "+c.Address)
		}
		if c.State == changeOpening { // The server stopped while it was opened.
			if _, err := execContext(`UPDATE code_changes SET state = 'failed' WHERE id = $1 AND state = 'opening'`, c.ID); err != nil {
				return repo, work, err
			}
		}
	}
	return repo, work, nil
}

func makePreview(ctx context.Context, userID int, ask codeAsk) (codePreview, error) {
	repo, work, err := prepareCodeChange(ctx, userID, ask)
	if err != nil {
		return codePreview{}, err
	}
	host, err := openCodeHost(repo.owner, repo.name, false)
	if err != nil {
		return codePreview{}, refuse(http.StatusBadGateway, err.Error())
	}
	return previewCodeChange(ctx, host, repo, work, ask.File)
}

// codeChangeWords is the text of the pull request. A public repository gets no reason, because it could show a weak spot.
func codeChangeWords(work codeWork, public bool) (title, body string) {
	link := strings.TrimRight(DevOpsFrontendURL, "/") + work.Link
	if public {
		return "Change one setting", "Suggested in OpsTrellis and confirmed by a person. The reason is on this page, for people with access: " + link + "\n\nPlease review it before you merge."
	}
	return maskSecrets(work.Title), maskSecrets(work.Reason) + "\n\nSuggested in OpsTrellis and confirmed by a person: " + link + "\n\nPlease review it before you merge."
}

func openCodeChange(ctx context.Context, userID int, ask codeAsk) (codeChangeView, error) {
	repo, work, err := prepareCodeChange(ctx, userID, ask)
	if err != nil {
		return codeChangeView{}, err
	}
	host, err := openCodeHost(repo.owner, repo.name, true)
	if err != nil {
		return codeChangeView{}, refuse(http.StatusBadGateway, err.Error())
	}
	preview, err := previewCodeChange(ctx, host, repo, work, ask.File)
	if err != nil {
		return codeChangeView{}, err
	}
	if preview.Check == "" || preview.Check != ask.Check {
		return codeChangeView{}, refuse(http.StatusConflict, "The file changed since you looked at it. Look at the new lines first.")
	}
	before, after := []string{}, []string{}
	for _, l := range preview.Lines {
		before, after = append(before, strings.TrimSpace(l.Before)), append(after, strings.TrimSpace(l.After))
	}
	c := codeChangeView{Source: work.Source, SourceID: work.SourceID, Title: cutText(work.Title, 200), File: strings.Join(preview.Files, ", "), Before: maskSecrets(strings.Join(before, "\n")), After: maskSecrets(strings.Join(after, "\n")), State: changeOpen, Made: time.Now().UTC()}
	// The table allows one open change for one problem, so two people can't open it twice.
	err = queryRowContext(`INSERT INTO code_changes (repo_id, project_id, source, source_id, title, file, before_text, after_text, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (repo_id, source, source_id) WHERE state IN ('opening', 'open') DO NOTHING RETURNING id`, repo.ID, work.ProjectID, c.Source, c.SourceID, c.Title, c.File, c.Before, c.After, userID).Scan(&c.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return c, refuse(http.StatusConflict, "Somebody else is opening a pull request for this. Refresh the page.")
	}
	if err != nil {
		return c, err
	}
	title, body := codeChangeWords(work, host.Public(ctx))
	branch := fmt.Sprintf("opstrellis/change-%d-%s", c.ID, preview.Check[:8])
	number, address, err := host.Propose(ctx, codeProposal{Base: repo.branch, Commit: preview.commit, Branch: branch, Title: title, Body: body, Files: preview.entries, Texts: preview.texts})
	if err != nil {
		saveOrLog("The failed code change", `UPDATE code_changes SET state = 'failed' WHERE id = $1`, c.ID)
		AppendAuditLog(&userID, "code_change_failed", "repository", strconv.Itoa(repo.ID), work.Title)
		return c, refuse(http.StatusBadGateway, err.Error())
	}
	c.Address, c.number = address, number
	if _, err := execContext(`UPDATE code_changes SET state = 'open', branch = $2, pr_number = $3, pr_url = $4, checked_at = NOW() WHERE id = $1`, c.ID, branch, number, address); err != nil {
		return c, refuse(http.StatusInternalServerError, "The pull request is open, but it could not be saved here: "+address)
	}
	AppendAuditLog(&userID, "code_change_opened", "repository", strconv.Itoa(repo.ID), repo.Name+" "+path.Base(c.File)+" "+address)
	countHelperChoice(work.Source, work.Choice, work.SourceID, work.ProjectID, userID)
	return c, nil
}

// serveHelperChoice counts a choice that happens only in the browser, such as copying a text.
func serveHelperChoice(w http.ResponseWriter, r *http.Request, userID int) {
	var body struct {
		Helper  string `json:"helper"`
		Choice  string `json:"choice"`
		Record  string `json:"record"`
		Project int    `json:"project_id"`
	}
	allowed := map[string][]string{helperCrash: {"copied", "not_useful"}, helperTerraform: {"back_to_code", "import"}}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || !slices.Contains(allowed[body.Helper], body.Choice) || body.Record == "" || len(body.Record) > 300 {
		writeAPIError(w, r, http.StatusBadRequest, "This choice is not known.", nil)
		return
	}
	if !visibleProjectNumber(userID, body.Project) {
		writeAPIError(w, r, http.StatusNotFound, "This project was not found.", nil)
		return
	}
	countHelperChoice(body.Helper, body.Choice, body.Record, body.Project, userID)
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}
