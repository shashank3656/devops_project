package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Preview environment lifecycle: every preview gets an expiry (PREVIEW_TTL_HOURS, default 72).
// An expired, still-live preview is enqueued into Cleanup as a candidate (rule
// preview_environment_expired) exactly once. The decommission golden path opens a Cleanup
// candidate for any resource and returns a GitOps PR stub describing the removal.

const (
	cleanupRulePreviewExpired = "preview_environment_expired"
	cleanupRuleDecommission   = "manual_decommission"
	previewExpiryInterval     = 15 * time.Minute
)

func previewTTL() time.Duration {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("PREVIEW_TTL_HOURS"))); err == nil && v > 0 {
		return time.Duration(v) * time.Hour
	}
	return 72 * time.Hour
}

func migratePreviewExpirySchema() {
	if DB == nil {
		return
	}
	// CREATE TABLE previously used UNIQUE (LOWER(repo), pr_number), which Postgres rejects —
	// the relation never existed and the expiry worker logged every cycle. Create the table
	// here with a proper unique index so a single boot self-heals production.
	if _, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS preview_environments (
			id SERIAL PRIMARY KEY,
			repo VARCHAR(400) NOT NULL,
			pr_number INTEGER NOT NULL,
			branch VARCHAR(240) NOT NULL DEFAULT '',
			sha VARCHAR(80) NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			status VARCHAR(40) NOT NULL DEFAULT 'pending',
			change_id INTEGER,
			estimated_cost_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
			expires_at TIMESTAMP,
			cleanup_candidate_id INTEGER,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			torn_down_at TIMESTAMP
		)
	`); err != nil {
		logSchemaMigrationWarning("preview_expiry_create", err)
		return
	}
	stmts := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_preview_environments_repo_pr ON preview_environments (LOWER(repo), pr_number)`,
		`CREATE INDEX IF NOT EXISTS idx_preview_environments_branch ON preview_environments (LOWER(branch), status)`,
		`ALTER TABLE preview_environments ADD COLUMN IF NOT EXISTS expires_at TIMESTAMP`,
		`ALTER TABLE preview_environments ADD COLUMN IF NOT EXISTS cleanup_candidate_id INTEGER`,
		// Backfill existing live previews so they do not live forever.
		`UPDATE preview_environments SET expires_at = created_at + INTERVAL '72 hours' WHERE expires_at IS NULL AND status = 'live'`,
	}
	for _, stmt := range stmts {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("preview_expiry", err)
		}
	}
}

func startPreviewExpiryWorker() {
	go func() {
		time.Sleep(time.Minute)
		onOneInstance("previews", func() { runPreviewExpiryCycle(time.Now().UTC()) })
		ticker := time.NewTicker(previewExpiryInterval)
		defer ticker.Stop()
		for range ticker.C {
			onOneInstance("previews", func() { runPreviewExpiryCycle(time.Now().UTC()) })
		}
	}()
}

type expiredPreview struct {
	ID        int
	Repo      string
	PRNumber  int
	URL       string
	ChangeID  int
	ProjectID int
	Author    string
	ExpiresAt time.Time
	Cost      float64
}

// runPreviewExpiryCycle enqueues expired live previews into Cleanup; returns how many were queued.
func runPreviewExpiryCycle(now time.Time) int {
	if DB == nil {
		return 0
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT p.id, p.repo, p.pr_number, COALESCE(p.url,''), COALESCE(p.change_id,0), COALESCE(c.project_id,0),
		       COALESCE(c.author,''), p.expires_at, COALESCE(p.estimated_cost_usd,0)
		FROM preview_environments p LEFT JOIN change_requests c ON c.id = p.change_id
		WHERE p.status = 'live' AND p.expires_at IS NOT NULL AND p.expires_at <= $1 AND p.cleanup_candidate_id IS NULL
		ORDER BY p.expires_at LIMIT 100
	`, now.UTC())
	if err != nil {
		if strings.Contains(err.Error(), "preview_environments") && strings.Contains(err.Error(), "does not exist") {
			migratePreviewExpirySchema()
			rows, cancel, err = queryRowsWithTimeout(`
				SELECT p.id, p.repo, p.pr_number, COALESCE(p.url,''), COALESCE(p.change_id,0), COALESCE(c.project_id,0),
				       COALESCE(c.author,''), p.expires_at, COALESCE(p.estimated_cost_usd,0)
				FROM preview_environments p LEFT JOIN change_requests c ON c.id = p.change_id
				WHERE p.status = 'live' AND p.expires_at IS NOT NULL AND p.expires_at <= $1 AND p.cleanup_candidate_id IS NULL
				ORDER BY p.expires_at LIMIT 100
			`, now.UTC())
		}
		if err != nil {
			log.Printf("[Preview Expiry] list failed: %v", err)
			return 0
		}
	}
	var due []expiredPreview
	for rows.Next() {
		var item expiredPreview
		if rows.Scan(&item.ID, &item.Repo, &item.PRNumber, &item.URL, &item.ChangeID, &item.ProjectID, &item.Author, &item.ExpiresAt, &item.Cost) == nil {
			due = append(due, item)
		}
	}
	_ = rows.Close()
	cancel()
	queued := 0
	for _, item := range due {
		if item.ProjectID <= 0 {
			log.Printf("[Preview Expiry] preview=%d has no project; cannot open a Cleanup candidate", item.ID)
			continue
		}
		candidate, _, err := upsertCleanupCandidate(previewCleanupCandidate(item))
		if err != nil {
			log.Printf("[Preview Expiry] preview=%d enqueue failed: %v", item.ID, err)
			continue
		}
		_, _ = execContext(`UPDATE preview_environments SET cleanup_candidate_id = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, item.ID, candidate.ID)
		recordCleanupActivity(item.ProjectID, candidate.ID, 0, 0, "state_transition", "Preview environment expired and was queued for Cleanup.")
		queued++
	}
	return queued
}

func previewCleanupCandidate(item expiredPreview) cleanupCandidate {
	monthly := item.Cost // preview estimate so far; real savings are not claimed
	return cleanupCandidate{
		ProjectID:            item.ProjectID,
		Environment:          "preview",
		Provider:             "preview",
		AccountID:            item.Repo,
		ResourceType:         "preview_environment",
		ResourceID:           fmt.Sprintf("%s#%d", item.Repo, item.PRNumber),
		DisplayName:          fmt.Sprintf("Preview %s PR #%d", item.Repo, item.PRNumber),
		RuleID:               cleanupRulePreviewExpired,
		Reason:               "Preview environment passed its expiry date " + item.ExpiresAt.UTC().Format(time.RFC3339) + ".",
		EvidenceComplete:     true,
		EvidenceSummary:      "Preview expiry date reached; the PR has not been closed or merged.",
		OwnerName:            item.Author,
		EstimatedCostMonthly: &monthly,
		CostConfidence:       "low",
		ReviewState:          cleanupCandOwnerReview,
		SnapshotJSON:         mustCleanupJSON(map[string]any{"preview_id": item.ID, "url": item.URL, "change_id": item.ChangeID}),
	}
}

var decommissionSlugPattern = regexp.MustCompile(`[^a-z0-9]+`)

type decommissionRequest struct {
	ProjectID    int    `json:"project_id"`
	Environment  string `json:"environment"`
	Provider     string `json:"provider"`
	AccountID    string `json:"account_id"`
	Region       string `json:"region"`
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	DisplayName  string `json:"display_name"`
	Reason       string `json:"reason"`
	Component    string `json:"component"`
}

// decommissionPRStub describes the GitOps removal PR. Nothing is pushed yet.
// TODO: open the PR through the GitOps writer once it supports file deletions.
type decommissionPRStub struct {
	Status        string   `json:"status"` // stub
	Opened        bool     `json:"opened"`
	Branch        string   `json:"branch"`
	Title         string   `json:"title"`
	Body          string   `json:"body"`
	FilesToRemove []string `json:"files_to_remove"`
	Note          string   `json:"note"`
}

func buildDecommissionStub(project *ProjectCatalog, req decommissionRequest) decommissionPRStub {
	slug := strings.Trim(decommissionSlugPattern.ReplaceAllString(strings.ToLower(firstNonEmpty(req.DisplayName, req.ResourceID)), "-"), "-")
	if len(slug) > 40 {
		slug = slug[:40]
	}
	files := []string{}
	if project != nil {
		root := BuildGitOpsManagedProjectRoot(project.OwnerTeam, project.Code)
		files = append(files, BuildGitOpsManagedManifestPath(root, req.Environment, firstNonEmpty(req.Component, req.ResourceType)))
	}
	return decommissionPRStub{
		Status: "stub",
		Branch: "decommission/" + firstNonEmpty(slug, "resource"),
		Title:  "Decommission " + firstNonEmpty(req.DisplayName, req.ResourceID),
		Body: fmt.Sprintf("Remove %s %s (%s / %s) from GitOps.\n\nReason: %s\n\nTracked in OpsTrellis Cleanup. Merge only after the owner approves the retirement plan.",
			req.ResourceType, req.ResourceID, req.Provider, req.Environment, firstNonEmpty(req.Reason, "not provided")),
		FilesToRemove: files,
		Note:          "PR stub only: nothing was pushed to Git. Approve the Cleanup plan first, then open this PR.",
	}
}

func serveCleanupDecommission(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body decommissionRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "Invalid JSON body.", errCleanupInvalid)
		return
	}
	body.ResourceID = strings.TrimSpace(body.ResourceID)
	body.Environment = strings.ToLower(strings.TrimSpace(body.Environment))
	if body.ProjectID <= 0 || body.ResourceID == "" || strings.TrimSpace(body.ResourceType) == "" || body.Environment == "" {
		writeAPIError(w, r, http.StatusBadRequest, "Project, environment, resource type, and resource id are required.", errCleanupInvalid)
		return
	}
	if !userCanAccessCleanupProject(userID, body.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "This project is not permitted.", errCleanupDenied)
		return
	}
	if !requireCleanupMutation(w, r, userID, body.ProjectID) {
		return
	}
	owner := ""
	if user, err := GetUserByID(userID); err == nil && user != nil {
		owner = user.Username
	}
	candidate, created, err := upsertCleanupCandidate(cleanupCandidate{
		ProjectID: body.ProjectID, Environment: body.Environment, Provider: firstNonEmpty(strings.ToLower(body.Provider), "aws"),
		AccountID: strings.TrimSpace(body.AccountID), Region: strings.TrimSpace(body.Region), ResourceType: strings.TrimSpace(body.ResourceType),
		ResourceID: body.ResourceID, DisplayName: firstNonEmpty(body.DisplayName, body.ResourceID), RuleID: cleanupRuleDecommission,
		Reason: firstNonEmpty(strings.TrimSpace(body.Reason), "Decommission requested by an operator."), EvidenceComplete: false,
		EvidenceSummary: "Operator-requested decommission. No inactivity evidence was collected.", OwnerName: owner, ReviewState: cleanupCandOwnerReview,
	})
	if err != nil {
		writeAPIError(w, r, http.StatusUnprocessableEntity, "Decommission could not be queued.", err)
		return
	}
	if created {
		recordCleanupActivity(body.ProjectID, candidate.ID, 0, userID, "state_transition", "Decommission requested through the golden path.")
	}
	project, _ := getProjectCatalogByID(body.ProjectID)
	writeJSON(w, http.StatusOK, map[string]any{"candidate": candidate, "created": created, "gitops_pr": buildDecommissionStub(project, body), "status": "ok"})
}
