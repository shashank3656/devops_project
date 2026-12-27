package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A person asks for a restart of one workload, a second person approves it, and only then OpsTrellis sends it to the
// cluster. Everything is off until an administrator turns it on and names the clusters. This is the only place that
// changes a cluster.

// moreSafetyTables is schema step 18.
const moreSafetyTables = `
	CREATE TABLE IF NOT EXISTS restart_switch (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		is_on BOOLEAN NOT NULL DEFAULT FALSE,
		updated_by INTEGER,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	INSERT INTO restart_switch (id) VALUES (1) ON CONFLICT DO NOTHING;
	CREATE TABLE IF NOT EXISTS restart_clusters (
		connection_id INTEGER PRIMARY KEY REFERENCES project_k8s_connections(id) ON DELETE CASCADE,
		endpoint TEXT NOT NULL,
		key_name TEXT NOT NULL,
		most_per_hour INTEGER NOT NULL,
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS restart_runs (
		id SERIAL PRIMARY KEY,
		connection_id INTEGER REFERENCES project_k8s_connections(id) ON DELETE SET NULL,
		project_id INTEGER NOT NULL,
		cluster TEXT NOT NULL,
		environment TEXT NOT NULL DEFAULT '',
		namespace TEXT NOT NULL,
		workload TEXT NOT NULL,
		reason TEXT NOT NULL,
		preview_json TEXT NOT NULL,
		generation BIGINT NOT NULL,
		state TEXT NOT NULL DEFAULT 'waiting',
		result TEXT NOT NULL DEFAULT '',
		asked_by INTEGER NOT NULL,
		asked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		decided_by INTEGER,
		decided_at TIMESTAMPTZ,
		started_at TIMESTAMPTZ,
		finished_at TIMESTAMPTZ
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_restart_runs_one_open ON restart_runs (connection_id, namespace, workload) WHERE state IN ('waiting', 'running');
	CREATE INDEX IF NOT EXISTS idx_restart_runs_project ON restart_runs (project_id, asked_at);
	CREATE TABLE IF NOT EXISTS log_sources (
		project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
		logs_address TEXT NOT NULL DEFAULT '',
		logs_key TEXT NOT NULL DEFAULT '',
		logs_query TEXT NOT NULL DEFAULT '',
		traces_address TEXT NOT NULL DEFAULT '',
		traces_key TEXT NOT NULL DEFAULT '',
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`

const (
	restartWaits      = time.Hour
	restartMostHourly = 20
	restartFieldOwner = "opstrellis"
)

var (
	restartWatchFor  = 5 * time.Minute
	restartLookEvery = 5 * time.Second

	restartKeyPattern  = regexp.MustCompile(`^RESTART_KEY_[A-Z0-9_]{1,60}$`)
	clusterNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

	// Tests replace these two to reach a practice cluster on this computer.
	clusterAddressProblem = validateK8sClusterEndpoint
	clusterIPProblem      = assertK8sProbeIPAllowed
)

type restartPreview struct {
	Copies int      `json:"copies"`
	Ready  int      `json:"ready"`
	Images []string `json:"images"`
	Will   []string `json:"will"`
	Warn   []string `json:"warn"`
	Undo   string   `json:"undo"`
}

type restartRun struct {
	ID          int            `json:"id"`
	Connection  int            `json:"connection_id"`
	ProjectID   int            `json:"project_id"`
	Cluster     string         `json:"cluster"`
	Environment string         `json:"environment"`
	Namespace   string         `json:"namespace"`
	Workload    string         `json:"workload"`
	Reason      string         `json:"reason"`
	Preview     restartPreview `json:"preview"`
	State       string         `json:"state"` // waiting, refused, running, done, failed, late or unknown
	Result      string         `json:"result"`
	AskedBy     string         `json:"asked_by"`
	AskedAt     time.Time      `json:"asked_at"`
	DecidedBy   string         `json:"decided_by"`
	DecidedAt   *time.Time     `json:"decided_at"`
	FinishedAt  *time.Time     `json:"finished_at"`
	MayDecide   bool           `json:"may_decide"`
	Mine        bool           `json:"mine"`

	askedBy    int
	generation int64
}

type restartCluster struct {
	Connection  int    `json:"connection_id"`
	ProjectID   int    `json:"project_id"`
	Project     string `json:"project"`
	Cluster     string `json:"cluster"`
	Environment string `json:"environment"`
	On          bool   `json:"on"`
	KeyName     string `json:"key_name,omitempty"`
	KeyReady    bool   `json:"key_ready"`
	Moved       bool   `json:"moved"` // the address changed after an administrator allowed it
	MostPerHour int    `json:"most_per_hour"`

	endpoint, allowed string
}

type clusterDeployment struct {
	Metadata struct {
		Generation int64 `json:"generation"`
	} `json:"metadata"`
	Spec struct {
		Replicas *int `json:"replicas"`
		Paused   bool `json:"paused"`
		Strategy struct {
			Type string `json:"type"`
		} `json:"strategy"`
		Template struct {
			Spec struct {
				Containers []struct {
					Image string `json:"image"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		Observed  int64 `json:"observedGeneration"`
		Replicas  int   `json:"replicas"`
		Updated   int   `json:"updatedReplicas"`
		Available int   `json:"availableReplicas"`
	} `json:"status"`
}

func (d clusterDeployment) copies() int {
	if d.Spec.Replicas == nil {
		return 1
	}
	return *d.Spec.Replicas
}

// ready is true when every old copy is gone and every new copy works.
func (d clusterDeployment) ready() bool {
	want := d.copies()
	return d.Status.Observed >= d.Metadata.Generation && d.Status.Updated == want && d.Status.Replicas == want && d.Status.Available == want
}

func previewRestart(d clusterDeployment) (restartPreview, string) {
	copies := d.copies()
	if d.Spec.Paused {
		return restartPreview{}, "This workload is paused in the cluster, so a restart would do nothing. Resume it first."
	}
	if copies == 0 {
		return restartPreview{}, "This workload has no copies, so there is nothing to restart."
	}
	p := restartPreview{Copies: copies, Ready: d.Status.Available, Images: []string{}, Warn: []string{},
		Will: []string{fmt.Sprintf("Each of the %d copies is replaced by a new one with the same image.", copies), "New copies read the settings and secrets that are saved in the cluster now."},
		Undo: "A restart has no undo. The old copies are gone."}
	if copies == 1 {
		p.Will[0] = "The one copy is replaced by a new one with the same image."
		p.Warn = append(p.Warn, "There is only one copy, so people may notice the restart.")
	}
	for _, c := range d.Spec.Template.Spec.Containers {
		p.Images = append(p.Images, maskSecrets(c.Image))
	}
	if strings.EqualFold(d.Spec.Strategy.Type, "Recreate") {
		p.Warn = append(p.Warn, "This workload stops every copy before it starts new ones. It is down for that time.")
	} else {
		p.Will = append(p.Will, "Copies are replaced step by step, so the workload keeps running if the new copies start.")
	}
	if d.Status.Available < copies {
		p.Warn = append(p.Warn, fmt.Sprintf("Only %d of %d copies work now. If the new copies do not start, a restart will not help.", d.Status.Available, copies))
	}
	return p, ""
}

// ---- the cluster ----

func (c restartCluster) client() (*http.Client, string, error) {
	if !restartKeyPattern.MatchString(c.KeyName) {
		return nil, "", errors.New("the name of the key is not allowed")
	}
	key := strings.TrimSpace(os.Getenv(c.KeyName))
	if key == "" {
		return nil, "", errors.New("the key is not set on the server")
	}
	if c.endpoint != c.allowed {
		return nil, "", errors.New("the address of the cluster changed")
	}
	if err := clusterAddressProblem(c.endpoint); err != nil {
		return nil, "", err
	}
	trust := &tls.Config{MinVersion: tls.VersionTLS12}
	if own := os.Getenv(c.KeyName + "_CA"); own != "" {
		trust.RootCAs = x509.NewCertPool()
		if !trust.RootCAs.AppendCertsFromPEM([]byte(strings.ReplaceAll(own, `\n`, "\n"))) {
			return nil, "", errors.New("the certificate of the cluster can't be read")
		}
	}
	// The address is checked at the moment of the connection, so a name that points inside later is refused.
	dialer := &net.Dialer{Timeout: 8 * time.Second, Control: func(_, resolved string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(resolved)
		if err != nil {
			return err
		}
		return clusterIPProblem(net.ParseIP(host))
	}}
	return &http.Client{
		Timeout:       15 * time.Second,
		Transport:     &http.Transport{Proxy: nil, DialContext: dialer.DialContext, TLSClientConfig: trust, TLSHandshakeTimeout: 8 * time.Second, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, key, nil
}

// errClusterSaidNo means the cluster answered and changed nothing. Any other error leaves the result open.
var errClusterSaidNo = errors.New("the cluster refused")

func (c restartCluster) deployment(ctx context.Context, namespace, workload string, restart bool) (clusterDeployment, error) {
	var out clusterDeployment
	client, key, err := c.client()
	if err != nil {
		return out, fmt.Errorf("%w: %w", errClusterSaidNo, err)
	}
	address := strings.TrimRight(c.endpoint, "/") + "/apis/apps/v1/namespaces/" + url.PathEscape(namespace) + "/deployments/" + url.PathEscape(workload)
	method, body := http.MethodGet, []byte(nil)
	if restart {
		method = http.MethodPatch
		address += "?fieldManager=" + restartFieldOwner
		// The same change that kubectl rollout restart makes, and nothing else.
		body = fmt.Appendf(nil, `{"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":%q}}}}}`, time.Now().UTC().Format(time.RFC3339))
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return out, fmt.Errorf("%w: %w", errClusterSaidNo, err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	if restart {
		req.Header.Set("Content-Type", "application/strategic-merge-patch+json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return out, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return out, err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return out, fmt.Errorf("%w: the key may not do this", errClusterSaidNo)
	case resp.StatusCode == http.StatusNotFound:
		return out, fmt.Errorf("%w: the workload was not found", errClusterSaidNo)
	case resp.StatusCode >= 500:
		return out, fmt.Errorf("the cluster answered %d", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return out, fmt.Errorf("%w: it answered %d", errClusterSaidNo, resp.StatusCode)
	}
	return out, json.Unmarshal(raw, &out)
}

// clusterProblem keeps addresses and keys out of the words that a person sees.
func clusterProblem(err error) string {
	if errors.Is(err, errClusterSaidNo) {
		return strings.TrimPrefix(err.Error(), errClusterSaidNo.Error()+": ")
	}
	return "the cluster did not answer"
}

// ---- records ----

func restartsAreOn() bool {
	on := false
	return DB != nil && queryRowContext(`SELECT is_on FROM restart_switch WHERE id = 1`).Scan(&on) == nil && on
}

const restartClusterQuery = `SELECT c.id, c.project_id, COALESCE(p.name,''), c.cluster_name, c.environment, c.cluster_endpoint, COALESCE(r.endpoint,''), COALESCE(r.key_name,''), COALESCE(r.most_per_hour,0), r.connection_id IS NOT NULL
	FROM project_k8s_connections c JOIN projects p ON p.id = c.project_id LEFT JOIN restart_clusters r ON r.connection_id = c.id `

func scanRestartCluster(scan func(...any) error) (restartCluster, error) {
	var c restartCluster
	err := scan(&c.Connection, &c.ProjectID, &c.Project, &c.Cluster, &c.Environment, &c.endpoint, &c.allowed, &c.KeyName, &c.MostPerHour, &c.On)
	c.Moved = c.On && c.endpoint != c.allowed
	c.KeyReady = c.On && restartKeyPattern.MatchString(c.KeyName) && os.Getenv(c.KeyName) != ""
	return c, err
}

func loadRestartCluster(connection int) (restartCluster, error) {
	return scanRestartCluster(queryRowContext(restartClusterQuery+`WHERE c.id = $1`, connection).Scan)
}

// refreshRestarts ends requests that nobody answered, and runs whose server stopped while it watched.
func refreshRestarts() {
	saveOrLog("Old restart requests", `UPDATE restart_runs SET state = 'late', result = 'Nobody approved it within one hour. Nothing was sent.', finished_at = NOW() WHERE state = 'waiting' AND asked_at < $1`, time.Now().Add(-restartWaits))
	saveOrLog("Restarts that lost their server", `UPDATE restart_runs SET state = 'unknown', result = 'We lost sight of this restart. Look at the workload in the cluster.', finished_at = NOW() WHERE state = 'running' AND started_at < $1`, time.Now().Add(-2*restartWatchFor-time.Minute))
}

const restartRunQuery = `SELECT r.id, COALESCE(r.connection_id,0), r.project_id, r.cluster, r.environment, r.namespace, r.workload, r.reason, r.preview_json, r.generation, r.state, r.result, r.asked_by, COALESCE(a.username,'Unknown'), r.asked_at, COALESCE(d.username,''), r.decided_at, r.finished_at
	FROM restart_runs r LEFT JOIN users a ON a.id = r.asked_by LEFT JOIN users d ON d.id = r.decided_by `

func scanRestartRun(scan func(...any) error) (restartRun, error) {
	var one restartRun
	preview := ""
	err := scan(&one.ID, &one.Connection, &one.ProjectID, &one.Cluster, &one.Environment, &one.Namespace, &one.Workload, &one.Reason, &preview, &one.generation, &one.State, &one.Result, &one.askedBy, &one.AskedBy, &one.AskedAt, &one.DecidedBy, &one.DecidedAt, &one.FinishedAt)
	if err == nil {
		err = json.Unmarshal([]byte(preview), &one.Preview)
	}
	return one, err
}

func endRestart(run restartRun, state, result string) {
	saveOrLog("The result of a restart", `UPDATE restart_runs SET state = $2, result = $3, finished_at = NOW() WHERE id = $1 AND state = 'running'`, run.ID, state, result)
	AppendAuditLog(nil, "cluster_restart_"+state, "cluster_restart", strconv.Itoa(run.ID), run.place()+" "+result)
	project := run.ProjectID
	if err := InsertUserNotification(run.askedBy, nil, &project, "restart", "Restart of "+run.Workload+": "+result); err != nil {
		log.Printf("[Restart] the person who asked for %d was not told: %v", run.ID, err)
	}
}

func (r restartRun) place() string { return r.Cluster + ":" + r.Namespace + ":" + r.Workload }

// ---- the steps ----

func mayRestart(userID, projectID int) bool {
	return projectID > 0 && k8sRank(userK8sAccessForProject(userID, projectID)) >= 2
}

// restartProblem says why no restart can run on this cluster now.
func restartProblem(c restartCluster) string {
	switch {
	case !restartsAreOn():
		return "Restarts are turned off."
	case !c.On:
		return "Restarts are not allowed for this cluster."
	case c.Moved:
		return "The address of this cluster changed after it was allowed. An administrator must allow it again."
	case !c.KeyReady:
		return "The key for restarts is not set on the server."
	}
	if blocked, reason := deploymentFreezeBlocksDay2(c.ProjectID, c.Environment); blocked {
		return "Changes are frozen: " + reason
	}
	return ""
}

type restartAsk struct {
	Connection int    `json:"connection_id"`
	Namespace  string `json:"namespace"`
	Workload   string `json:"workload"`
	Reason     string `json:"reason"`
	Look       bool   `json:"look"` // only show what will change
}

func askRestart(ctx context.Context, userID int, ask restartAsk) (restartPreview, int, int, string) {
	c, err := loadRestartCluster(ask.Connection)
	if err != nil || !mayRestart(userID, c.ProjectID) {
		return restartPreview{}, 0, http.StatusForbidden, "You need write access to this cluster to ask for a restart."
	}
	ask.Namespace, ask.Workload, ask.Reason = strings.TrimSpace(ask.Namespace), strings.TrimSpace(ask.Workload), strings.TrimSpace(ask.Reason)
	if !clusterNamePattern.MatchString(ask.Namespace) || !clusterNamePattern.MatchString(ask.Workload) {
		return restartPreview{}, 0, http.StatusBadRequest, "Choose a namespace and a workload."
	}
	if problem := restartProblem(c); problem != "" {
		return restartPreview{}, 0, http.StatusConflict, problem
	}
	now, err := c.deployment(ctx, ask.Namespace, ask.Workload, false)
	if err != nil {
		return restartPreview{}, 0, http.StatusBadGateway, "The workload could not be read: " + clusterProblem(err) + "."
	}
	preview, problem := previewRestart(now)
	if problem != "" {
		return preview, 0, http.StatusConflict, problem
	}
	if ask.Look {
		return preview, 0, http.StatusOK, ""
	}
	if len(ask.Reason) < 5 || len(ask.Reason) > 500 {
		return preview, 0, http.StatusBadRequest, "Say in a few words why it needs a restart."
	}
	raw, err := json.Marshal(preview)
	if err != nil {
		return preview, 0, http.StatusInternalServerError, "The request could not be saved."
	}
	refreshRestarts()
	id := 0
	err = queryRowContext(`INSERT INTO restart_runs (connection_id, project_id, cluster, environment, namespace, workload, reason, preview_json, generation, asked_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		c.Connection, c.ProjectID, c.Cluster, c.Environment, ask.Namespace, ask.Workload, ask.Reason, string(raw), now.Metadata.Generation, userID).Scan(&id)
	if isUniqueViolation(err) {
		return preview, 0, http.StatusConflict, "A restart of this workload is already waiting or running."
	}
	if err != nil {
		return preview, 0, http.StatusInternalServerError, "The request could not be saved."
	}
	AppendAuditLog(&userID, "cluster_restart_asked", "cluster_restart", strconv.Itoa(id), c.Cluster+":"+ask.Namespace+":"+ask.Workload+" reason="+ask.Reason)
	go tellRestartApprovers(userID, c, ask)
	return preview, id, http.StatusOK, ""
}

// tellRestartApprovers writes to the managers who may approve. The list of restarts shows the request to everyone else.
func tellRestartApprovers(userID int, c restartCluster, ask restartAsk) {
	managers := []int{}
	if err := eachRow(`SELECT user_id FROM devops_profiles WHERE is_manager AND user_id <> $1 LIMIT 200`, []any{userID}, func(scan func(...any) error) error {
		id := 0
		err := scan(&id)
		managers = append(managers, id)
		return err
	}); err != nil {
		log.Printf("[Restart] the managers could not be told: %v", err)
	}
	project := c.ProjectID
	for _, id := range managers {
		if mayRestart(id, project) {
			if err := InsertUserNotification(id, nil, &project, "restart", fmt.Sprintf("A restart of %s on %s waits for a second person. Open Kubernetes, then Restarts.", ask.Workload, c.Cluster)); err != nil {
				log.Printf("[Restart] manager %d was not told: %v", id, err)
			}
		}
	}
}

// claimRestart counts and starts in one step, so two approvals at the same moment can't pass the limit.
func claimRestart(run restartRun, userID int) string {
	ctx, cancel := dbTimeoutContext()
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return "The approval could not be saved. Nothing was sent."
	}
	defer func() { _ = tx.Rollback() }()
	on, most, used := false, 0, 0
	if tx.QueryRowContext(ctx, `SELECT is_on FROM restart_switch WHERE id = 1 FOR SHARE`).Scan(&on) != nil || !on {
		return "Restarts are turned off."
	}
	if tx.QueryRowContext(ctx, `SELECT most_per_hour FROM restart_clusters WHERE connection_id = $1 FOR UPDATE`, run.Connection).Scan(&most) != nil {
		return "Restarts are not allowed for this cluster."
	}
	if tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM restart_runs WHERE connection_id = $1 AND started_at > $2`, run.Connection, time.Now().Add(-time.Hour)).Scan(&used) != nil || used >= most {
		return fmt.Sprintf("The limit of %d restarts in one hour is reached for this cluster. Try again later.", most)
	}
	done, err := tx.ExecContext(ctx, `UPDATE restart_runs SET state = 'running', decided_by = $2, decided_at = NOW(), started_at = NOW() WHERE id = $1 AND state = 'waiting' AND asked_by <> $2 AND asked_at > $3`, run.ID, userID, time.Now().Add(-restartWaits))
	if err != nil {
		return "The approval could not be saved. Nothing was sent."
	}
	if n, err := done.RowsAffected(); err != nil || n != 1 {
		return "This request is not waiting any more."
	}
	if err := tx.Commit(); err != nil {
		return "The approval could not be saved. Nothing was sent."
	}
	return ""
}

func decideRestart(ctx context.Context, userID, id int, approve bool) (int, string) {
	refreshRestarts()
	run, err := scanRestartRun(queryRowContext(restartRunQuery+`WHERE r.id = $1`, id).Scan)
	if err != nil || !mayRestart(userID, run.ProjectID) {
		return http.StatusNotFound, "This request was not found."
	}
	if run.State != "waiting" {
		return http.StatusConflict, "This request is not waiting any more."
	}
	if !approve {
		// The person who asked may take it back.
		result, err := execContext(`UPDATE restart_runs SET state = 'refused', result = 'Nothing was sent.', decided_by = $2, decided_at = NOW(), finished_at = NOW() WHERE id = $1 AND state = 'waiting'`, id, userID)
		if err != nil {
			return http.StatusInternalServerError, "The answer could not be saved."
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return http.StatusConflict, "This request is not waiting any more."
		}
		AppendAuditLog(&userID, "cluster_restart_refused", "cluster_restart", strconv.Itoa(run.ID), run.place())
		return http.StatusOK, ""
	}
	if run.askedBy == userID {
		return http.StatusForbidden, "Another person must approve your request."
	}
	if state, err := personMayAct(run.askedBy); err != nil || !state.Active || !mayRestart(run.askedBy, run.ProjectID) {
		return http.StatusConflict, "The person who asked may not change this cluster any more."
	}
	c, err := loadRestartCluster(run.Connection)
	if err != nil {
		return http.StatusConflict, "This cluster is not connected any more."
	}
	if problem := restartProblem(c); problem != "" {
		return http.StatusConflict, problem
	}
	now, err := c.deployment(ctx, run.Namespace, run.Workload, false)
	if err != nil {
		return http.StatusBadGateway, "The workload could not be read: " + clusterProblem(err) + ". Nothing was sent."
	}
	if now.Metadata.Generation != run.generation {
		return http.StatusConflict, "The workload changed after this request was made. Refuse it and ask again."
	}
	if problem := claimRestart(run, userID); problem != "" {
		return http.StatusConflict, problem
	}
	if err := saveAuditLog(&userID, "cluster_restart_approved", "cluster_restart", strconv.Itoa(run.ID), fmt.Sprintf("%s asked_by=%d reason=%s", run.place(), run.askedBy, run.Reason)); err != nil {
		endRestart(run, "failed", "The audit log could not be written, so nothing was sent.")
		return http.StatusInternalServerError, "The audit log could not be written, so nothing was sent."
	}
	// The cluster gets the change even when the person closes the page now.
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	sent, err := c.deployment(sendCtx, run.Namespace, run.Workload, true)
	if errors.Is(err, errClusterSaidNo) {
		endRestart(run, "failed", "The restart failed: "+clusterProblem(err)+". Nothing was changed.")
		return http.StatusOK, ""
	}
	if err != nil {
		endRestart(run, "unknown", "The cluster did not confirm the restart. It may have started. Look at the workload.")
		return http.StatusOK, ""
	}
	go watchRestart(c, run, sent.Metadata.Generation)
	return http.StatusOK, ""
}

func watchRestart(c restartCluster, run restartRun, generation int64) {
	ctx, cancel := context.WithTimeout(context.Background(), restartWatchFor)
	defer cancel()
	seen, last := false, clusterDeployment{}
	for !apiStopping.Load() {
		now, err := c.deployment(ctx, run.Namespace, run.Workload, false)
		if err == nil {
			seen, last = true, now
			if now.Metadata.Generation > generation {
				endRestart(run, "unknown", "Someone changed the workload during the restart, so the result is unknown.")
				return
			}
			if now.ready() {
				endRestart(run, "done", fmt.Sprintf("All %d copies are new and work.", now.copies()))
				return
			}
		}
		select {
		case <-ctx.Done():
			if seen {
				endRestart(run, "failed", fmt.Sprintf("The restart did not finish in time. %d of %d new copies work.", min(last.Status.Updated, last.Status.Available), last.copies()))
			} else {
				endRestart(run, "unknown", "The restart was sent, but the cluster did not answer after it. Look at the workload.")
			}
			return
		case <-time.After(restartLookEvery):
		}
	}
}

// ---- addresses ----

// clusterRestartHandler serves /api/devops/k8s-restarts: GET the list, POST a request, POST {id}/approve or
// {id}/refuse, PUT switch and PUT clusters.
func clusterRestartHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/k8s-restarts"), "/")
	body := http.MaxBytesReader(w, r.Body, 10_000)
	answer := func(code int, problem string, more map[string]any) {
		if problem != "" {
			writeAPIError(w, r, code, problem, nil)
			return
		}
		out := map[string]any{"status": "ok"}
		for name, value := range more {
			out[name] = value
		}
		_ = writeJSONResponse(w, code, out)
	}
	switch {
	case path == "" && r.Method == http.MethodGet:
		listRestarts(w, r, userID)
	case path == "" && r.Method == http.MethodPost:
		var ask restartAsk
		if json.NewDecoder(body).Decode(&ask) != nil {
			answer(http.StatusBadRequest, "The form could not be read.", nil)
			return
		}
		preview, id, code, problem := askRestart(r.Context(), userID, ask)
		answer(code, problem, map[string]any{"preview": preview, "id": id})
	case path == "switch" && r.Method == http.MethodPut:
		var ask struct {
			On bool `json:"on"`
		}
		if json.NewDecoder(body).Decode(&ask) != nil {
			answer(http.StatusBadRequest, "The form could not be read.", nil)
			return
		}
		code, problem := setRestartSwitch(userID, ask.On)
		answer(code, problem, nil)
	case path == "clusters" && r.Method == http.MethodPut:
		var ask restartCluster
		if json.NewDecoder(body).Decode(&ask) != nil {
			answer(http.StatusBadRequest, "The form could not be read.", nil)
			return
		}
		code, problem := setRestartCluster(userID, ask)
		answer(code, problem, nil)
	case r.Method == http.MethodPost:
		number, action, _ := strings.Cut(path, "/")
		id, err := strconv.Atoi(number)
		if err != nil || (action != "approve" && action != "refuse") {
			answer(http.StatusNotFound, "This request was not found.", nil)
			return
		}
		code, problem := decideRestart(r.Context(), userID, id, action == "approve")
		answer(code, problem, nil)
	default:
		writeMethodNotAllowed(w, r)
	}
}

func listRestarts(w http.ResponseWriter, r *http.Request, userID int) {
	refreshRestarts()
	access := k8sAccessByProject(userID)
	admin := k8sSeesAll(userID)
	clusters, runs, waiting := []restartCluster{}, []restartRun{}, 0
	err := eachRow(restartClusterQuery+`ORDER BY p.name, c.cluster_name, c.environment LIMIT 500`, nil, func(scan func(...any) error) error {
		c, err := scanRestartCluster(scan)
		if err == nil && k8sProjectReadable(access, c.ProjectID) {
			if !admin {
				c.KeyName = ""
			}
			clusters = append(clusters, c)
		}
		return err
	})
	if err == nil {
		// The projects are part of the question, so the limit counts only what this person may see.
		projects := []string{}
		for id := range access {
			projects = append(projects, strconv.Itoa(id))
		}
		slices.Sort(projects)
		err = eachRow(restartRunQuery+`WHERE $1 OR r.project_id = ANY(string_to_array($2, ',')::int[]) ORDER BY (r.state IN ('waiting','running')) DESC, r.id DESC LIMIT 100`, []any{access == nil, strings.Join(projects, ",")}, func(scan func(...any) error) error {
			run, err := scanRestartRun(scan)
			if err == nil {
				run.Mine = run.askedBy == userID
				run.MayDecide = run.State == "waiting" && !run.Mine && (access == nil || k8sRank(access[run.ProjectID]) >= 2)
				if run.State == "waiting" {
					waiting++
				}
				runs = append(runs, run)
			}
			return err
		})
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The restarts could not be loaded.", err)
		return
	}
	write := []int{}
	for _, c := range clusters {
		if access == nil || k8sRank(access[c.ProjectID]) >= 2 {
			write = append(write, c.Connection)
		}
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "on": restartsAreOn(), "clusters": clusters, "may_ask": write, "runs": runs, "waiting": waiting, "admin": admin, "may_stop": admin || devopsUserIsManager(userID)})
}

// setRestartSwitch: only an administrator turns restarts on. Every manager can turn them off.
func setRestartSwitch(userID int, on bool) (int, string) {
	if on && !k8sSeesAll(userID) {
		return http.StatusForbidden, "Only an administrator can turn restarts on."
	}
	if !on && !devopsUserIsManager(userID) {
		return http.StatusForbidden, "Only a manager can turn restarts off."
	}
	change := func() error {
		_, err := execContext(`UPDATE restart_switch SET is_on = $1, updated_by = $2, updated_at = NOW() WHERE id = 1`, on, userID)
		return err
	}
	var err error
	if on {
		err = recordedAccessChange(&userID, "cluster_restart_switch", "setting", "restarts", "on=true", change)
	} else if err = change(); err == nil { // Turning it off must work without the audit log too.
		AppendAuditLog(&userID, "cluster_restart_switch", "setting", "restarts", "on=false")
	}
	if err != nil {
		return http.StatusInternalServerError, "The switch could not be changed."
	}
	return http.StatusOK, ""
}

func setRestartCluster(userID int, ask restartCluster) (int, string) {
	if !k8sSeesAll(userID) {
		return http.StatusForbidden, "Only an administrator can choose the clusters."
	}
	c, err := loadRestartCluster(ask.Connection)
	if errors.Is(err, sql.ErrNoRows) {
		return http.StatusNotFound, "This cluster was not found."
	}
	if err != nil {
		return http.StatusInternalServerError, "The cluster could not be loaded."
	}
	details := fmt.Sprintf("on=%t key=%s most_per_hour=%d", ask.On, ask.KeyName, ask.MostPerHour)
	change := func() error {
		_, err := execContext(`DELETE FROM restart_clusters WHERE connection_id = $1`, c.Connection)
		return err
	}
	if ask.On {
		if !restartKeyPattern.MatchString(ask.KeyName) {
			return http.StatusBadRequest, "Enter the name of a server setting that starts with RESTART_KEY_. Never enter the key itself."
		}
		if ask.MostPerHour < 1 || ask.MostPerHour > restartMostHourly {
			return http.StatusBadRequest, fmt.Sprintf("Choose between 1 and %d restarts in one hour.", restartMostHourly)
		}
		if err := clusterAddressProblem(c.endpoint); err != nil {
			return http.StatusBadRequest, "This cluster has no public https address, so a restart can't be sent."
		}
		change = func() error {
			_, err := execContext(`INSERT INTO restart_clusters (connection_id, endpoint, key_name, most_per_hour, updated_by) VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (connection_id) DO UPDATE SET endpoint = $2, key_name = $3, most_per_hour = $4, updated_by = $5, updated_at = NOW()`, c.Connection, c.endpoint, ask.KeyName, ask.MostPerHour, userID)
			return err
		}
	}
	if err := recordedAccessChange(&userID, "cluster_restart_allowed", "k8s_connection", strconv.Itoa(c.Connection), details, change); err != nil {
		return http.StatusInternalServerError, "The choice could not be saved."
	}
	return http.StatusOK, ""
}
