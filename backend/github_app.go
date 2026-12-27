package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v61/github"
	"golang.org/x/oauth2"
)

// The GitHub App lets a person choose repositories on GitHub. The portal gets access for one hour and for one
// repository at a time. Repositories without the app keep using the shared token.

const (
	gitHubConnected = "connected"
	gitHubAttention = "needs_attention"
	gitHubRemoved   = "removed"
)

var gitHubAPIAddress = "https://api.github.com"
var gitHubSignInAddress = "https://github.com"

func gitHubAppKey() (*rsa.PrivateKey, error) {
	raw := strings.ReplaceAll(strings.TrimSpace(os.Getenv("GITHUB_APP_PRIVATE_KEY")), `\n`, "\n")
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return nil, errors.New("GITHUB_APP_PRIVATE_KEY is missing or damaged")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("GITHUB_APP_PRIVATE_KEY is damaged")
	}
	if rsaKey, ok := key.(*rsa.PrivateKey); ok {
		return rsaKey, nil
	}
	return nil, errors.New("GITHUB_APP_PRIVATE_KEY is not an RSA key")
}

func gitHubAppReady() bool {
	for _, name := range []string{"GITHUB_APP_ID", "GITHUB_APP_SLUG", "GITHUB_APP_CLIENT_ID", "GITHUB_APP_CLIENT_SECRET"} {
		if strings.TrimSpace(os.Getenv(name)) == "" {
			return false
		}
	}
	_, err := gitHubAppKey()
	return err == nil
}

// gitHubAppToken proves to GitHub that this is the app. It counts for 9 minutes.
func gitHubAppToken(now time.Time) (string, error) {
	key, err := gitHubAppKey()
	if err != nil {
		return "", err
	}
	encode := base64.RawURLEncoding.EncodeToString
	claims, err := json.Marshal(map[string]any{"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(8 * time.Minute).Unix(), "iss": strings.TrimSpace(os.Getenv("GITHUB_APP_ID"))})
	if err != nil {
		return "", err
	}
	text := encode([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encode(claims)
	sum := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return text + "." + encode(signature), nil
}

func gitHubJSON(ctx context.Context, method, address, token string, body, out any) (int, error) {
	raw := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		raw = string(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(raw))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("GitHub answered with status %d", resp.StatusCode)
	}
	return resp.StatusCode, json.Unmarshal(answer, out)
}

var installationTokens = struct {
	sync.Mutex
	saved map[string]installationToken
}{saved: map[string]installationToken{}}

type installationToken struct {
	value string
	until time.Time
}

// What a token is for. Each one asks GitHub only for the rights that this needs.
const (
	gitHubReadCode     = "code"
	gitHubReadBuilds   = "builds"
	gitHubWriteComment = "comment"
	gitHubRunBuilds    = "run builds"
	gitHubWriteCode    = "write code"
)

func gitHubRightsFor(use string) map[string]string {
	rights := map[string]string{"contents": "read", "metadata": "read"}
	switch use {
	case gitHubReadBuilds:
		rights["actions"], rights["checks"], rights["pull_requests"] = "read", "read", "read"
	case gitHubRunBuilds:
		rights["actions"] = "write"
	case gitHubWriteCode:
		rights["contents"], rights["pull_requests"] = "write", "write"
	case gitHubWriteComment:
		rights["pull_requests"], rights["statuses"] = "write", "write"
	}
	return rights
}

// repositoryToken asks for access to one repository.
func repositoryToken(ctx context.Context, installation int64, name, use string) (string, int, error) {
	key := fmt.Sprintf("%d/%s/%s", installation, name, use)
	installationTokens.Lock()
	saved, ok := installationTokens.saved[key]
	installationTokens.Unlock()
	if ok && time.Now().Before(saved.until) {
		return saved.value, http.StatusOK, nil
	}
	app, err := gitHubAppToken(time.Now())
	if err != nil {
		return "", 0, err
	}
	var answer struct {
		Token string `json:"token"`
	}
	status, err := gitHubJSON(ctx, http.MethodPost, fmt.Sprintf("%s/app/installations/%d/access_tokens", gitHubAPIAddress, installation), app, map[string]any{"repositories": []string{name}, "permissions": gitHubRightsFor(use)}, &answer)
	if err != nil {
		return "", status, err
	}
	installationTokens.Lock()
	installationTokens.saved[key] = installationToken{answer.Token, time.Now().Add(50 * time.Minute)}
	installationTokens.Unlock()
	return answer.Token, status, nil
}

func forgetInstallationTokens(installation int64) {
	installationTokens.Lock()
	defer installationTokens.Unlock()
	for key := range installationTokens.saved {
		if strings.HasPrefix(key, strconv.FormatInt(installation, 10)+"/") {
			delete(installationTokens.saved, key)
		}
	}
}

type repositoryConnection struct {
	Ref          int
	Installation int64
	State        string
}

var readRepositoryConnection = func(owner, name string) (repositoryConnection, error) {
	c := repositoryConnection{}
	if DB == nil {
		return c, sql.ErrNoRows
	}
	err := queryRowContext(`SELECT i.id, i.installation_id, i.state FROM vuln_repositories r JOIN github_installations i ON i.id = r.installation_ref WHERE r.provider = 'github' AND LOWER(r.owner) = LOWER($1) AND LOWER(r.name) = LOWER($2)`, owner, name).Scan(&c.Ref, &c.Installation, &c.State)
	return c, err
}

// gitHubClientFor uses the app for a repository that was connected with it. A removed app never falls back to
// the shared token, because the person took the access away.
func gitHubClientFor(owner, name string) (*github.Client, error) {
	return gitHubClientWith(owner, name, gitHubReadCode)
}

func gitHubClientWith(owner, name, use string) (*github.Client, error) {
	connection, err := readRepositoryConnection(owner, name)
	if errors.Is(err, sql.ErrNoRows) {
		return vulnGitHubClient()
	}
	if err != nil {
		return nil, errors.New("The connection to GitHub could not be read. Try again.")
	}
	if connection.State == gitHubRemoved {
		return nil, errors.New("The GitHub App was removed from this repository. Connect it again to check it.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	token, status, err := repositoryToken(ctx, connection.Installation, name, use)
	if err != nil {
		if status == http.StatusUnprocessableEntity && use == gitHubWriteComment {
			return nil, errors.New("The GitHub App may not write comments yet. Allow it in the settings of the app on GitHub.")
		}
		if status == http.StatusUnprocessableEntity && use == gitHubRunBuilds {
			return nil, errors.New("The GitHub App may not start builds yet. Allow writing of Actions in the settings of the app on GitHub.")
		}
		if status == http.StatusUnprocessableEntity && use == gitHubWriteCode {
			return nil, errors.New("The GitHub App may not open pull requests yet. Allow writing of Contents and Pull requests in the settings of the app on GitHub.")
		}
		if status == http.StatusUnprocessableEntity && use == gitHubReadBuilds {
			return nil, errors.New("The GitHub App may not read builds yet. Allow reading of Actions, Checks and Pull requests in the settings of the app on GitHub.")
		}
		state, detail := gitHubAttention, "GitHub did not give access. Open the app on GitHub and check the chosen repositories."
		if status == http.StatusNotFound || status == http.StatusUnauthorized || status == http.StatusForbidden {
			state, detail = gitHubRemoved, "The app was removed or paused on GitHub."
			if status != http.StatusNotFound {
				state = gitHubAttention
			}
		}
		setInstallationState(connection.Installation, state, detail)
		return nil, errors.New(detail)
	}
	client := github.NewClient(oauth2.NewClient(context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Timeout: gitHubTimeout}), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})))
	if gitHubAPIAddress != "https://api.github.com" {
		if base, err := url.Parse(gitHubAPIAddress + "/"); err == nil {
			client.BaseURL = base
		}
	}
	return client, nil
}

func setInstallationState(installation int64, state, detail string) {
	saveOrLog("The state of the GitHub connection", `UPDATE github_installations SET state = $2, detail = $3, checked_at = CURRENT_TIMESTAMP WHERE installation_id = $1`, installation, state, detail)
	if state != gitHubConnected {
		forgetInstallationTokens(installation)
	}
}

// handleInstallationEvent follows what a person does with the app on GitHub.
func handleInstallationEvent(event string, payload map[string]any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	var body struct {
		Action       string `json:"action"`
		Installation struct {
			ID          int64             `json:"id"`
			Permissions map[string]string `json:"permissions"`
		} `json:"installation"`
		Removed []struct {
			FullName string `json:"full_name"`
		} `json:"repositories_removed"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Installation.ID == 0 {
		return
	}
	switch {
	case event == "installation" && body.Action == "deleted":
		setInstallationState(body.Installation.ID, gitHubRemoved, "The app was removed on GitHub.")
	case event == "installation" && body.Action == "suspend":
		setInstallationState(body.Installation.ID, gitHubAttention, "The app was paused on GitHub.")
	case event == "installation" && body.Action == "unsuspend":
		setInstallationState(body.Installation.ID, gitHubConnected, "")
	case event == "installation" && body.Action == "new_permissions_accepted":
		saveOrLog("The rights of the GitHub App", `UPDATE github_installations SET can_comment = $2 WHERE installation_id = $1`, body.Installation.ID, body.Installation.Permissions["pull_requests"] == "write")
		forgetInstallationTokens(body.Installation.ID)
	case event == "installation_repositories":
		forgetInstallationTokens(body.Installation.ID)
		for _, repo := range body.Removed {
			owner, name, _ := strings.Cut(repo.FullName, "/")
			saveOrLog("The removed repository", `UPDATE vuln_repositories SET access_state = 'denied', access_detail = 'The repository was taken out of the app on GitHub.', enabled = FALSE WHERE provider = 'github' AND owner = $1 AND name = $2 AND installation_ref IS NOT NULL`, owner, name)
		}
	}
}

type gitHubConnectionView struct {
	ID           int       `json:"id"`
	ProjectID    int       `json:"project_id"`
	Account      string    `json:"account"`
	State        string    `json:"state"`
	Detail       string    `json:"detail"`
	CanComment   bool      `json:"can_comment"`
	Repositories int       `json:"repositories"`
	CheckedAt    time.Time `json:"checked_at"`
	ManageURL    string    `json:"manage_url"`
}

func listGitHubConnections(userID int) ([]gitHubConnectionView, error) {
	seeAll, ids, err := visibleServiceProjectIDs(userID)
	if err != nil {
		return nil, err
	}
	where, args := vulnProjectFilter(seeAll, ids, "i.project_id", nil)
	rows, cancel, err := queryRowsWithTimeout(`SELECT i.id, i.project_id, i.account, i.state, i.detail, i.can_comment, (SELECT COUNT(*) FROM vuln_repositories r WHERE r.installation_ref = i.id), i.checked_at, i.installation_id FROM github_installations i WHERE TRUE `+where+` ORDER BY i.account, i.id`, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []gitHubConnectionView{}
	for rows.Next() {
		var c gitHubConnectionView
		var installation int64
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Account, &c.State, &c.Detail, &c.CanComment, &c.Repositories, &c.CheckedAt, &installation); err != nil {
			return nil, err
		}
		c.ManageURL = fmt.Sprintf("%s/settings/installations/%d", gitHubSignInAddress, installation)
		out = append(out, c)
	}
	return out, rows.Err()
}

func hashState(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// gitHubAppHandler: GET /api/devops/github-app, POST /start and POST /finish.
func gitHubAppHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	step := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/github-app"), "/")
	if step == "" && r.Method == http.MethodGet {
		userID, ok := requireDevopsUser(w, r)
		if !ok {
			return
		}
		items, err := listGitHubConnections(userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The connections could not be read.", err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "ready": gitHubAppReady(), "connections": items})
		return
	}
	userID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost || (step != "start" && step != "finish") {
		writeMethodNotAllowed(w, r)
		return
	}
	if !gitHubAppReady() {
		writeAPIError(w, r, http.StatusConflict, "The GitHub App is not set up on the server yet. The owner must create it first.", nil)
		return
	}
	var body struct {
		ProjectID    int    `json:"project_id"`
		State        string `json:"state"`
		Code         string `json:"code"`
		Installation int64  `json:"installation_id"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	if step == "start" {
		if !visibleProjectNumber(userID, body.ProjectID) {
			writeAPIError(w, r, http.StatusBadRequest, "Choose a project that you can see.", nil)
			return
		}
		state := randomHex(24)
		if _, err := execContext(`INSERT INTO github_app_starts (state_hash, user_id, project_id, expires_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP + INTERVAL '1 hour')`, hashState(state), userID, body.ProjectID); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The connection could not be started.", err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "url": gitHubSignInAddress + "/apps/" + url.PathEscape(strings.TrimSpace(os.Getenv("GITHUB_APP_SLUG"))) + "/installations/new?state=" + state})
		return
	}
	project := 0
	if err := queryRowContext(`DELETE FROM github_app_starts WHERE state_hash = $1 AND user_id = $2 AND expires_at > CURRENT_TIMESTAMP RETURNING project_id`, hashState(body.State), userID).Scan(&project); err != nil || !visibleProjectNumber(userID, project) {
		writeAPIError(w, r, http.StatusForbidden, "This connection was not started by you, or it took longer than an hour. Start again.", nil)
		return
	}
	added, other, err := finishGitHubConnection(r.Context(), userID, project, body.Installation, body.Code)
	if err != nil {
		writeAPIError(w, r, http.StatusConflict, err.Error(), nil)
		return
	}
	AppendAuditLog(&userID, "github_app_connected", "project", strconv.Itoa(project), fmt.Sprintf("repositories=%d", len(added)))
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "repositories": added, "in_other_projects": other})
}

type gitHubRepository struct {
	Name          string `json:"name"`
	DefaultBranch string `json:"default_branch"`
	Owner         struct {
		Login string `json:"login"`
	} `json:"owner"`
}

// finishGitHubConnection asks GitHub, as the person, which repositories of this installation they can see.
// So nobody can connect an installation of someone else by guessing its number.
func finishGitHubConnection(ctx context.Context, userID, projectID int, installation int64, code string) ([]map[string]any, int, error) {
	if installation <= 0 || code == "" {
		return nil, 0, errors.New("GitHub did not finish the connection. Start again.")
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	var person struct {
		Token string `json:"access_token"`
	}
	if _, err := gitHubJSON(ctx, http.MethodPost, gitHubSignInAddress+"/login/oauth/access_token", "", map[string]string{"client_id": strings.TrimSpace(os.Getenv("GITHUB_APP_CLIENT_ID")), "client_secret": strings.TrimSpace(os.Getenv("GITHUB_APP_CLIENT_SECRET")), "code": code}, &person); err != nil || person.Token == "" {
		return nil, 0, errors.New("GitHub did not confirm who you are. Start again.")
	}
	repos := []gitHubRepository{}
	for page := 1; page <= 5; page++ {
		var answer struct {
			Repositories []gitHubRepository `json:"repositories"`
		}
		if _, err := gitHubJSON(ctx, http.MethodGet, fmt.Sprintf("%s/user/installations/%d/repositories?per_page=100&page=%d", gitHubAPIAddress, installation, page), person.Token, nil, &answer); err != nil {
			return nil, 0, errors.New("You don't have access to this installation on GitHub.")
		}
		repos = append(repos, answer.Repositories...)
		if len(answer.Repositories) < 100 {
			break
		}
	}
	if len(repos) == 0 {
		return nil, 0, errors.New("No repository was chosen on GitHub.")
	}
	app, err := gitHubAppToken(time.Now())
	if err != nil {
		return nil, 0, errors.New("The GitHub App is not set up correctly on the server.")
	}
	var about struct {
		Account struct {
			Login string `json:"login"`
		} `json:"account"`
		Permissions map[string]string `json:"permissions"`
	}
	if _, err := gitHubJSON(ctx, http.MethodGet, fmt.Sprintf("%s/app/installations/%d", gitHubAPIAddress, installation), app, nil, &about); err != nil {
		return nil, 0, errors.New("This installation belongs to another app.")
	}
	ref := 0
	if err := queryRowContext(`INSERT INTO github_installations (installation_id, project_id, account, can_comment, created_by) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (installation_id, project_id) DO UPDATE SET state = 'connected', detail = '', account = EXCLUDED.account, can_comment = EXCLUDED.can_comment, checked_at = CURRENT_TIMESTAMP RETURNING id`,
		installation, projectID, about.Account.Login, about.Permissions["pull_requests"] == "write", userID).Scan(&ref); err != nil {
		return nil, 0, errors.New("The connection could not be saved. Try again.")
	}
	added, other := []map[string]any{}, 0
	for _, repo := range repos {
		id := 0
		// A repository that another project already uses stays there.
		err := queryRowContext(`INSERT INTO vuln_repositories (project_id, provider, owner, name, branch, created_by, installation_ref, access_state, access_detail) VALUES ($1,'github',$2,$3,$4,$5,$6,'reachable','Connected with the GitHub App.')
			ON CONFLICT (provider, owner, name) DO UPDATE SET installation_ref = EXCLUDED.installation_ref, project_id = EXCLUDED.project_id, access_state = 'reachable', access_detail = EXCLUDED.access_detail, enabled = TRUE, updated_at = CURRENT_TIMESTAMP
			WHERE COALESCE(vuln_repositories.project_id, EXCLUDED.project_id) = EXCLUDED.project_id RETURNING id`,
			projectID, repo.Owner.Login, repo.Name, firstNonEmpty(repo.DefaultBranch, "main"), userID, ref).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			other++
			continue
		}
		if err != nil {
			log.Printf("[GitHub App] a repository could not be saved: %v", err)
			continue
		}
		added = append(added, map[string]any{"id": id, "repository": repo.Owner.Login + "/" + repo.Name})
	}
	return added, other, nil
}
