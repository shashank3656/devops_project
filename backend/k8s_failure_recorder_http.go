package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func k8sFailureRecorderHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/k8s-failures"), "/")
	if rest == "ingest" {
		serveK8sFailureIngest(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	switch {
	case rest == "" || rest == "summary":
		serveK8sFailureHome(w, r, userID)
	case rest == "collectors":
		serveK8sFailureCollectors(w, r, userID)
	case strings.HasPrefix(rest, "collectors/") && strings.HasSuffix(rest, "/rotate-token"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "collectors/"), "/rotate-token"))
		serveK8sFailureRotateToken(w, r, userID, id)
	case strings.HasPrefix(rest, "collectors/") && strings.HasSuffix(rest, "/install"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "collectors/"), "/install"))
		serveK8sFailureInstallManifest(w, r, userID, id)
	case strings.HasPrefix(rest, "collectors/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "collectors/"))
		serveK8sFailureCollectorDetail(w, r, userID, id)
	case rest == "seed-fixtures":
		serveK8sFailureSeedFixtures(w, r, userID)
	case strings.HasPrefix(rest, "failures/") && strings.HasSuffix(rest, "/incident-link"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "failures/"), "/incident-link"))
		serveK8sFailureIncidentLink(w, r, userID, id)
	case strings.HasPrefix(rest, "failures/") && strings.HasSuffix(rest, "/create-incident"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "failures/"), "/create-incident"))
		serveK8sFailureCreateIncident(w, r, userID, id)
	case strings.HasPrefix(rest, "failures/") && strings.HasSuffix(rest, "/investigation"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, "failures/"), "/investigation"))
		serveK8sFailureInvestigation(w, r, userID, id)
	case strings.HasPrefix(rest, "failures/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(rest, "failures/"))
		serveK8sFailureDetail(w, r, userID, id)
	case rest == "failures":
		serveK8sFailureList(w, r, userID)
	case rest == "manifest":
		serveK8sFailureCollectorManifest(w, r, userID)
	default:
		writeAPIError(w, r, http.StatusNotFound, "Unknown Kubernetes failures route.", nil)
	}
}

func serveK8sFailureHome(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
	if projectID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "project_id is required.", errK8sFailureInvalid)
		return
	}
	if !userCanAccessK8sFailureProject(userID, projectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errK8sFailureDenied)
		return
	}
	environment := strings.TrimSpace(r.URL.Query().Get("environment"))
	since := strings.TrimSpace(r.URL.Query().Get("since"))
	if since == "" {
		since = time.Now().UTC().Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	}
	collectors, err := listK8sFailureCollectors(projectID, environment)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Collectors could not be loaded.", err)
		return
	}
	failures, err := listK8sFailureRecords(map[string]string{
		"project_id":    strconv.Itoa(projectID),
		"environment":   environment,
		"namespace":     r.URL.Query().Get("namespace"),
		"service":       r.URL.Query().Get("service"),
		"reason":        r.URL.Query().Get("reason"),
		"completeness":  r.URL.Query().Get("completeness"),
		"cluster_uid":   r.URL.Query().Get("cluster_uid"),
		"since":         since,
	})
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Failures could not be loaded.", err)
		return
	}
	summary := summarizeK8sFailures(failures, collectors)
	writeJSON(w, http.StatusOK, map[string]any{
		"summary":     summary,
		"collectors":  collectors,
		"failures":    failures,
		"since":       since,
		"setup_needed": len(collectors) == 0,
		"note":        "Completed capture means evidence was stored. It does not mean the workload is healthy. Collector Current means the feed was read successfully.",
		"status":      "ok",
	})
}

func serveK8sFailureList(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
	if projectID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "project_id is required.", errK8sFailureInvalid)
		return
	}
	if !userCanAccessK8sFailureProject(userID, projectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errK8sFailureDenied)
		return
	}
	failures, err := listK8sFailureRecords(map[string]string{
		"project_id":   strconv.Itoa(projectID),
		"environment":  r.URL.Query().Get("environment"),
		"namespace":    r.URL.Query().Get("namespace"),
		"service":      r.URL.Query().Get("service"),
		"reason":       r.URL.Query().Get("reason"),
		"completeness": r.URL.Query().Get("completeness"),
		"cluster_uid":  r.URL.Query().Get("cluster_uid"),
		"since":        r.URL.Query().Get("since"),
	})
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Failures could not be loaded.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"failures": failures, "status": "ok"})
}

func serveK8sFailureDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	if id <= 0 {
		writeAPIError(w, r, http.StatusNotFound, "Failure not found.", errK8sFailureMissing)
		return
	}
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	item, err := getK8sFailureRecord(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Failure not found.", err)
		return
	}
	if !userCanAccessK8sFailureProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This failure is not permitted.", errK8sFailureDenied)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"failure": item,
		"note":    "Evidence is separate from correlated changes. Correlation is not causation. Reviewed does not mean the workload recovered.",
		"status":  "ok",
	})
}

func serveK8sFailureCollectors(w http.ResponseWriter, r *http.Request, userID int) {
	switch r.Method {
	case http.MethodGet:
		projectID, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		if projectID <= 0 {
			writeAPIError(w, r, http.StatusBadRequest, "project_id is required.", errK8sFailureInvalid)
			return
		}
		if !userCanAccessK8sFailureProject(userID, projectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errK8sFailureDenied)
			return
		}
		items, err := listK8sFailureCollectors(projectID, r.URL.Query().Get("environment"))
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Collectors could not be loaded.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"collectors": items, "status": "ok"})
	case http.MethodPost:
		// Admin, DevOps manager, and regular DevOps operator may register collectors.
		var body struct {
			ProjectID    int      `json:"project_id"`
			Environment  string   `json:"environment"`
			ClusterUID   string   `json:"cluster_uid"`
			ClusterName  string   `json:"cluster_name"`
			ConnectionID *int     `json:"connection_id"`
			Namespaces   []string `json:"namespaces"`
			OwnerTeam    string   `json:"owner_team"`
			CaptureLogs  bool     `json:"capture_logs"`
			RetainDays   int      `json:"retain_days"`
			TestOnly     bool     `json:"test_only"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Invalid collector payload.", errK8sFailureInvalid)
			return
		}
		if body.ProjectID <= 0 || strings.TrimSpace(body.ClusterUID) == "" || strings.TrimSpace(body.ClusterName) == "" || strings.TrimSpace(body.OwnerTeam) == "" {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "cluster, scope owner, and project are required. Do not paste kubeconfig in the browser.", errK8sFailureInvalid)
			return
		}
		body.Environment = strings.ToLower(strings.TrimSpace(body.Environment))
		if !isConcreteK8sFailureEnvironment(body.Environment) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "Select a concrete environment. All environments is not a valid collector scope.", errK8sFailureInvalid)
			return
		}
		if !userCanAccessK8sFailureProject(userID, body.ProjectID) {
			writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errK8sFailureDenied)
			return
		}
		if body.TestOnly {
			issues := []string{}
			if !isConcreteK8sFailureEnvironment(body.Environment) {
				issues = append(issues, "a concrete environment is required")
			}
			if len(body.Namespaces) == 0 {
				issues = append(issues, "namespace scope is required")
			}
			if body.RetainDays != 0 && (body.RetainDays < 1 || body.RetainDays > 90) {
				issues = append(issues, "retention must be 1-90 days")
			}
			capable := len(issues) == 0
			writeJSON(w, http.StatusOK, map[string]any{
				"tested":   true,
				"capable":  capable,
				"issues":   issues,
				"note":     "Policy validation checks configuration only, not workload health. Live reachability is confirmed by the first collector heartbeat after install.",
				"manifest": collectorPermissionManifest(body.CaptureLogs),
				"status":   "ok",
			})
			return
		}
		uid := userID
		token, err := randomVulnToken("ost_kfr_")
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "Collector identity could not be issued.", err)
			return
		}
		saved, err := saveK8sFailureCollector(k8sFailureCollector{
			ProjectID: body.ProjectID, Environment: body.Environment, ClusterUID: body.ClusterUID, ClusterName: body.ClusterName,
			ConnectionID: body.ConnectionID, Namespaces: body.Namespaces, OwnerTeam: body.OwnerTeam, CaptureLogs: body.CaptureLogs,
			RetainDays: body.RetainDays, CoverageState: k8sCollectorCoverageNotConnected, CreatedBy: &uid, ConnectionTested: true,
		})
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Collector could not be saved.", err)
			return
		}
		if err := setK8sFailureCollectorToken(saved.ID, hashVulnToken(token)); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Collector token could not be stored.", err)
			return
		}
		saved, _ = getK8sFailureCollector(saved.ID)
		enrichCollectorExtras(&saved)
		writeJSON(w, http.StatusCreated, map[string]any{
			"collector":       saved,
			"collector_token": token,
			"manifest":        collectorPermissionManifest(body.CaptureLogs),
			"note":            "Collector starts as not_connected until the first heartbeat. Store the token securely; it is shown once. No kubeconfig is stored from the browser.",
			"status":          "ok",
		})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveK8sFailureCollectorDetail(w http.ResponseWriter, r *http.Request, userID, id int) {
	item, err := getK8sFailureCollector(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Collector not found.", err)
		return
	}
	if !userCanAccessK8sFailureProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This collector is not permitted.", errK8sFailureDenied)
		return
	}
	switch r.Method {
	case http.MethodGet:
		enrichCollectorExtras(&item)
		writeJSON(w, http.StatusOK, map[string]any{"collector": item, "manifest": collectorPermissionManifest(item.CaptureLogs), "status": "ok"})
	case http.MethodPost:
		var body struct {
			CoverageState string `json:"coverage_state"`
			LastError     string `json:"last_error"`
			Heartbeat     bool   `json:"heartbeat"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		state := firstNonEmpty(body.CoverageState, k8sCollectorCoverageCurrent)
		if body.Heartbeat || body.CoverageState != "" {
			if err := touchK8sFailureCollector(id, state, body.LastError); err != nil {
				writeAPIError(w, r, http.StatusBadRequest, "Collector heartbeat failed.", err)
				return
			}
		}
		updated, _ := getK8sFailureCollector(id)
		writeJSON(w, http.StatusOK, map[string]any{"collector": updated, "status": "ok"})
	case http.MethodDelete:
		// Admin, DevOps manager, and regular DevOps operator may remove collectors.
		// Clear token first so any in-flight ingest using the old secret is denied immediately.
		_, _ = DB.Exec(`UPDATE k8s_failure_collectors SET token_hash = '', coverage_state = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, id, k8sCollectorCoverageNotConnected)
		if _, err := DB.Exec(`DELETE FROM k8s_failure_collectors WHERE id = $1`, id); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Collector could not be removed.", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"deleted": true,
			"note":    "Collector registration removed and ingestion identity revoked. Already stored evidence is retained until retention expiry.",
			"status":  "ok",
		})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func serveK8sFailureCollectorManifest(w http.ResponseWriter, r *http.Request, _ int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	captureLogs := strings.EqualFold(r.URL.Query().Get("capture_logs"), "true")
	writeJSON(w, http.StatusOK, map[string]any{
		"manifest": collectorPermissionManifest(captureLogs),
		"note":     "Node reads are optional cluster-wide privileges and must be surfaced before installation.",
		"status":   "ok",
	})
}

func serveK8sFailureRotateToken(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	item, err := getK8sFailureCollector(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Collector not found.", err)
		return
	}
	if !userCanAccessK8sFailureProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This collector is not permitted.", errK8sFailureDenied)
		return
	}
	token, err := randomVulnToken("ost_kfr_")
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "Collector token could not be issued.", err)
		return
	}
	if err := setK8sFailureCollectorToken(id, hashVulnToken(token)); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Collector token could not be rotated.", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"collector_id":    id,
		"collector_token": token,
		"note":            "Previous collector token is revoked. Update the in-cluster secret with this new token. Shown once.",
		"status":          "ok",
	})
}

func serveK8sFailureInstallManifest(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	item, err := getK8sFailureCollector(id)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Collector not found.", err)
		return
	}
	if !userCanAccessK8sFailureProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This collector is not permitted.", errK8sFailureDenied)
		return
	}
	apiBase := firstNonEmpty(strings.TrimSpace(r.URL.Query().Get("api_url")), "https://opstrellis.example")
	yamlDoc := buildK8sFailureCollectorInstallYAML(item, strings.TrimRight(apiBase, "/"))
	writeJSON(w, http.StatusOK, map[string]any{
		"collector": item,
		"yaml":      yamlDoc,
		"manifest":  collectorPermissionManifest(item.CaptureLogs),
		"note":      "Apply the YAML in the target cluster. Replace REPLACE_WITH_COLLECTOR_TOKEN with the issued token. Outbound TLS 443 only; no inbound ports.",
		"status":    "ok",
	})
}

func buildK8sFailureCollectorInstallYAML(collector k8sFailureCollector, apiBase string) string {
	nsList := strings.Join(collector.Namespaces, ",")
	if nsList == "" {
		nsList = "*"
	}
	saRules := `apiGroups: [""]
  resources: ["pods", "events"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["apps", "batch"]
  resources: ["deployments", "replicasets", "statefulsets", "daemonsets", "jobs"]
  verbs: ["get", "list", "watch"]`
	if collector.CaptureLogs {
		saRules += `
- apiGroups: [""]
  resources: ["pods/log"]
  verbs: ["get", "list"]`
	}
	return fmt.Sprintf(`# OpsTrellis Kubernetes Failure Recorder collector
# Cluster: %s (%s)  Project: %d
apiVersion: v1
kind: Namespace
metadata:
  name: opstrellis-failure-recorder
---
apiVersion: v1
kind: Secret
metadata:
  name: opstrellis-kfr-token
  namespace: opstrellis-failure-recorder
type: Opaque
stringData:
  token: REPLACE_WITH_COLLECTOR_TOKEN
  api_url: %s
  collector_id: "%d"
  namespaces: %q
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: opstrellis-kfr
  namespace: opstrellis-failure-recorder
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: opstrellis-kfr-reader
rules:
- %s
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: opstrellis-kfr-reader
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: opstrellis-kfr-reader
subjects:
- kind: ServiceAccount
  name: opstrellis-kfr
  namespace: opstrellis-failure-recorder
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: opstrellis-kfr-collector
  namespace: opstrellis-failure-recorder
spec:
  replicas: 1
  selector:
    matchLabels:
      app: opstrellis-kfr-collector
  template:
    metadata:
      labels:
        app: opstrellis-kfr-collector
    spec:
      serviceAccountName: opstrellis-kfr
      containers:
      - name: collector
        image: ghcr.io/opstrellis/kfr-collector:1.0.0
        imagePullPolicy: IfNotPresent
        env:
        - name: OPSTRELLIS_API_URL
          valueFrom:
            secretKeyRef:
              name: opstrellis-kfr-token
              key: api_url
        - name: OPSTRELLIS_COLLECTOR_TOKEN
          valueFrom:
            secretKeyRef:
              name: opstrellis-kfr-token
              key: token
        - name: OPSTRELLIS_COLLECTOR_ID
          valueFrom:
            secretKeyRef:
              name: opstrellis-kfr-token
              key: collector_id
        - name: OPSTRELLIS_NAMESPACES
          valueFrom:
            secretKeyRef:
              name: opstrellis-kfr-token
              key: namespaces
        - name: OPSTRELLIS_CAPTURE_LOGS
          value: %q
        resources:
          requests:
            cpu: 50m
            memory: 64Mi
          limits:
            cpu: 250m
            memory: 256Mi
`, collector.ClusterName, collector.ClusterUID, collector.ProjectID, apiBase, collector.ID, nsList, saRules, strconv.FormatBool(collector.CaptureLogs))
}

func collectorPermissionManifest(captureLogs bool) map[string]any {
	verbs := []string{"get", "list", "watch"}
	resources := []string{"pods", "events", "deployments", "replicasets", "statefulsets", "daemonsets", "jobs"}
	optional := []string{}
	if captureLogs {
		optional = append(optional, "pods/log")
	}
	return map[string]any{
		"api_groups":          []string{"", "apps", "batch"},
		"resources":           resources,
		"verbs":               verbs,
		"optional_resources":  optional,
		"denied_by_default":   []string{"secrets", "pods/exec", "pods/attach", "nodes"},
		"outbound_only":       true,
		"ingestion_port":      443,
		"redaction_at_source": true,
		"log_cap_kib":         256,
		"log_timeout_seconds": 5,
	}
}

func serveK8sFailureIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	actorUserID := 0
	var collector *k8sFailureCollector
	if item, ok := lookupK8sFailureCollectorByToken(strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))); ok {
		collector = &item
	} else {
		userID, ok := requireDevopsUser(w, r)
		if !ok {
			return
		}
		actorUserID = userID
	}

	raw, err := decodeK8sFailureIngestBody(r)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Invalid ingest payload.", errK8sFailureInvalid)
		return
	}
	items := raw
	if collector != nil {
		for i := range items {
			items[i].ProjectID = collector.ProjectID
			if items[i].CollectorID == nil {
				id := collector.ID
				items[i].CollectorID = &id
			}
			if items[i].ClusterUID == "" {
				items[i].ClusterUID = collector.ClusterUID
			}
			if items[i].ClusterName == "" {
				items[i].ClusterName = collector.ClusterName
			}
			if items[i].Environment == "" {
				items[i].Environment = collector.Environment
			}
		}
	} else {
		for _, item := range items {
			if item.ProjectID <= 0 || !userCanAccessK8sFailureProject(actorUserID, item.ProjectID) {
				writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errK8sFailureDenied)
				return
			}
		}
	}

	saved := []k8sFailureRecord{}
	for _, item := range items {
		detail, err := applyK8sFailureIngest(item, actorUserID)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "Failure could not be recorded.", err)
			return
		}
		saved = append(saved, detail)
	}
	if len(saved) == 1 {
		writeJSON(w, http.StatusCreated, map[string]any{"failure": saved[0], "failures": saved, "status": "ok"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"failures": saved, "count": len(saved), "status": "ok"})
}

func decodeK8sFailureIngestBody(r *http.Request) ([]k8sFailureIngestItem, error) {
	var payload json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		return nil, err
	}
	var batch struct {
		Items []k8sFailureIngestItem `json:"items"`
	}
	if err := json.Unmarshal(payload, &batch); err == nil && len(batch.Items) > 0 {
		return batch.Items, nil
	}
	var single k8sFailureIngestItem
	if err := json.Unmarshal(payload, &single); err != nil {
		return nil, err
	}
	return []k8sFailureIngestItem{single}, nil
}

func serveK8sFailureSeedFixtures(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		ProjectID   int    `json:"project_id"`
		Environment string `json:"environment"`
		CollectorID int    `json:"collector_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ProjectID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "project_id is required.", errK8sFailureInvalid)
		return
	}
	if !userCanAccessK8sFailureProject(userID, body.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errK8sFailureDenied)
		return
	}
	body.Environment = strings.ToLower(strings.TrimSpace(body.Environment))
	var collector *k8sFailureCollector
	if body.CollectorID > 0 {
		item, err := getK8sFailureCollector(body.CollectorID)
		if err != nil || item.ProjectID != body.ProjectID {
			writeAPIError(w, r, http.StatusNotFound, "Collector not found.", errK8sFailureMissing)
			return
		}
		collector = &item
		if body.Environment == "" {
			body.Environment = strings.ToLower(strings.TrimSpace(item.Environment))
		}
	} else {
		list, _ := listK8sFailureCollectors(body.ProjectID, body.Environment)
		if len(list) > 0 {
			collector = &list[0]
		}
	}
	if !isConcreteK8sFailureEnvironment(body.Environment) {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "Seed fixtures require a concrete non-production environment.", errK8sFailureInvalid)
		return
	}
	if isProductionK8sFailureEnvironment(body.Environment) {
		writeAPIError(w, r, http.StatusForbidden, "Acceptance fixtures cannot be seeded into production. Use a non-production environment.", errK8sFailureDenied)
		return
	}
	failures, err := seedK8sFailureAcceptanceFixtures(body.ProjectID, body.Environment, collector, userID)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Acceptance fixtures could not be seeded.", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"failures": failures,
		"count":    len(failures),
		"note":     "Seeded non-production acceptance fixtures (OOM, exit1, eviction, replacement, node, rollout, gaps, denial, spool). Duplicate replay is deduplicated by identity.",
		"status":   "ok",
	})
}

func serveK8sFailureIncidentLink(w http.ResponseWriter, r *http.Request, userID, failureID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	item, err := getK8sFailureRecord(failureID)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Failure not found.", err)
		return
	}
	if !userCanAccessK8sFailureProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This failure is not permitted.", errK8sFailureDenied)
		return
	}
	var body struct {
		InternalIncidentID int `json:"internal_incident_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.InternalIncidentID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "internal_incident_id is required.", errK8sFailureInvalid)
		return
	}
	internal, err := getRequestIncidentByID(body.InternalIncidentID)
	if err != nil || internal == nil {
		writeAPIError(w, r, http.StatusNotFound, "Internal incident not found.", err)
		return
	}
	if err := linkK8sFailureIncident(failureID, body.InternalIncidentID, userID); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Could not link incident.", err)
		return
	}
	note := fmt.Sprintf("Linked to Kubernetes failure #%d (%s/%s). Workload recovery is separate from investigation status.", failureID, item.Namespace, item.Workload)
	_, _ = DB.Exec(`
		UPDATE request_incidents
		SET notes = CASE WHEN COALESCE(notes,'') = '' THEN $2 ELSE notes || E'\n' || $2 END,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, body.InternalIncidentID, note)
	detail, _ := getK8sFailureRecord(failureID)
	writeJSON(w, http.StatusOK, map[string]any{
		"linked":            true,
		"failure":           detail,
		"internal_incident": internal,
		"note":              "Link uses existing incident permissions. Reviewed/linked never means the workload recovered.",
		"status":            "ok",
	})
}

func serveK8sFailureCreateIncident(w http.ResponseWriter, r *http.Request, userID, failureID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	item, err := getK8sFailureRecord(failureID)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Failure not found.", err)
		return
	}
	if !userCanAccessK8sFailureProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This failure is not permitted.", errK8sFailureDenied)
		return
	}
	if item.LinkedIncidentID != nil && *item.LinkedIncidentID > 0 {
		writeAPIError(w, r, http.StatusConflict, "An incident is already linked to this failure.", errK8sFailureInvalid)
		return
	}
	summary := fmt.Sprintf("K8s failure: %s/%s (%s)", item.Namespace, item.Workload, item.ExitReason)
	notes := fmt.Sprintf("Draft from Kubernetes Failure Recorder #%d.\nPod UID: %s\nContainer: %s\nKind: %s\nCompleteness: %s\nEvidence and correlation remain in /k8s-failures/%d.",
		item.ID, item.PodUID, item.ContainerName, item.FailureKind, item.Completeness, item.ID)
	created, err := createStandaloneIncident(nil, "sev2", "investigating", "l1", &userID, summary, notes, &userID, item.ProjectID, item.Workload, firstNonEmpty(item.Environment, item.Namespace))
	if err != nil || created == nil {
		writeAPIError(w, r, http.StatusBadRequest, "Draft incident could not be created.", err)
		return
	}
	if err := linkK8sFailureIncident(failureID, created.ID, userID); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Incident created but link failed.", err)
		return
	}
	detail, _ := getK8sFailureRecord(failureID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"created":           true,
		"failure":           detail,
		"internal_incident": created,
		"note":              "Draft incident created with existing incident permissions. Confirm impact separately.",
		"status":            "ok",
	})
}

func serveK8sFailureInvestigation(w http.ResponseWriter, r *http.Request, userID, failureID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	item, err := getK8sFailureRecord(failureID)
	if err != nil {
		writeAPIError(w, r, http.StatusNotFound, "Failure not found.", err)
		return
	}
	if !userCanAccessK8sFailureProject(userID, item.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This failure is not permitted.", errK8sFailureDenied)
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "status is required.", errK8sFailureInvalid)
		return
	}
	if err := updateK8sFailureInvestigation(failureID, body.Status, userID); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Investigation status could not be updated.", err)
		return
	}
	detail, _ := getK8sFailureRecord(failureID)
	writeJSON(w, http.StatusOK, map[string]any{
		"failure": detail,
		"note":    "Investigation status is separate from capture completeness and workload recovery.",
		"status":  "ok",
	})
}

func userCanAccessK8sFailureProject(userID, projectID int) bool {
	if userID <= 0 || projectID <= 0 {
		return false
	}
	user, err := GetUserByID(userID)
	if err != nil || user == nil {
		return false
	}
	if strings.EqualFold(user.Role, "admin") {
		return true
	}
	return catalogEnvironmentsAllowed(authzSubjectForUser(userID), projectID, nil, authzRead)
}

func isConcreteK8sFailureEnvironment(env string) bool {
	e := strings.ToLower(strings.TrimSpace(env))
	return e != "" && e != "all" && e != "*" && e != "all environments"
}

func isProductionK8sFailureEnvironment(env string) bool {
	e := strings.ToLower(strings.TrimSpace(env))
	if e == "" {
		return false
	}
	return e == "prod" || e == "production" || strings.HasPrefix(e, "prod-") || strings.HasPrefix(e, "production-") || strings.HasPrefix(e, "prod_")
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}
