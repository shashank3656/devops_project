package main

import (
	"log"
	"net/http"
	"time"
)

// The helpers draft, group and suggest. What people did with each suggestion is counted here, so a manager can see
// which helper is worth keeping. No text is saved.

// helperTables is schema step 17.
const helperTables = `
	CREATE TABLE IF NOT EXISTS helper_choices (
		id SERIAL PRIMARY KEY,
		helper TEXT NOT NULL,
		choice TEXT NOT NULL,
		record_id TEXT NOT NULL,
		project_id INTEGER,
		user_id INTEGER NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_helper_choices ON helper_choices (helper, created_at);
	CREATE TABLE IF NOT EXISTS incident_alerts (
		id SERIAL PRIMARY KEY,
		incident_id INTEGER NOT NULL REFERENCES request_incidents(id) ON DELETE CASCADE,
		source TEXT NOT NULL,
		fingerprint TEXT NOT NULL,
		service TEXT NOT NULL DEFAULT '',
		environment TEXT NOT NULL DEFAULT '',
		severity TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL DEFAULT '',
		firing BOOLEAN NOT NULL DEFAULT TRUE,
		why TEXT NOT NULL DEFAULT '',
		started_at TIMESTAMPTZ NOT NULL,
		last_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		times INTEGER NOT NULL DEFAULT 1,
		UNIQUE (incident_id, source, fingerprint)
	);
	CREATE INDEX IF NOT EXISTS idx_incident_alerts_print ON incident_alerts (source, fingerprint);
	CREATE TABLE IF NOT EXISTS incident_alert_moves (
		incident_id INTEGER NOT NULL REFERENCES request_incidents(id) ON DELETE CASCADE,
		source TEXT NOT NULL,
		fingerprint TEXT NOT NULL,
		moved_by INTEGER NOT NULL,
		moved_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (incident_id, source, fingerprint)
	);
	CREATE TABLE IF NOT EXISTS alert_group_settings (
		project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
		minutes INTEGER NOT NULL,
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS code_change_repositories (
		repo_id INTEGER PRIMARY KEY REFERENCES vuln_repositories(id) ON DELETE CASCADE,
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS code_changes (
		id SERIAL PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES vuln_repositories(id) ON DELETE CASCADE,
		project_id INTEGER NOT NULL,
		source TEXT NOT NULL,
		source_id TEXT NOT NULL,
		title TEXT NOT NULL,
		file TEXT NOT NULL,
		before_text TEXT NOT NULL,
		after_text TEXT NOT NULL,
		branch TEXT NOT NULL DEFAULT '',
		pr_number INTEGER NOT NULL DEFAULT 0,
		pr_url TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL DEFAULT 'opening',
		created_by INTEGER NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		merged_at TIMESTAMPTZ
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_code_changes_one_open ON code_changes (repo_id, source, source_id) WHERE state IN ('opening', 'open');
	CREATE INDEX IF NOT EXISTS idx_code_changes_source ON code_changes (source, source_id)`

const (
	helperRunbook   = "runbook_draft"
	helperAlerts    = "alert_group"
	helperAccess    = "access_answer"
	helperCrash     = "crash_fix"
	helperTerraform = "terraform_fix"
	helperPackage   = "package_fix"

	helperCountDays = 90
)

type helperChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type helperCount struct {
	ID      string         `json:"id"`
	Label   string         `json:"label"`
	Choices []helperChoice `json:"choices"`
}

// helperCatalog holds every choice that may be saved.
func helperCatalog() []helperCount {
	return []helperCount{
		{helperRunbook, "Runbook drafts", []helperChoice{{ID: "saved", Label: "Saved as drafted"}, {ID: "changed", Label: "Changed, then saved"}, {ID: "thrown_away", Label: "Thrown away"}}},
		{helperAlerts, "Joined alerts", []helperChoice{{ID: "joined", Label: "Joined to an incident"}, {ID: "moved_out", Label: "Moved out by a person"}}},
		{helperAccess, "Access requests", []helperChoice{{ID: "followed", Label: "Suggestion followed"}, {ID: "not_followed", Label: "Decided differently"}, {ID: "asked", Label: "Question sent"}}},
		{helperCrash, "Kubernetes crashes", []helperChoice{{ID: "pull_request", Label: "Pull request opened"}, {ID: "copied", Label: "Text copied"}, {ID: "not_useful", Label: "Not useful"}}},
		{helperTerraform, "Terraform differences", []helperChoice{{ID: "keep_cloud", Label: "Kept the cloud's version"}, {ID: "back_to_code", Label: "Went back to the code"}, {ID: "import", Label: "Copied the import text"}}},
		{helperPackage, "Package updates", []helperChoice{{ID: "pull_request", Label: "Pull request opened"}}},
	}
}

func knownHelperChoice(helper, choice string) bool {
	for _, h := range helperCatalog() {
		for _, c := range h.Choices {
			if h.ID == helper && c.ID == choice {
				return true
			}
		}
	}
	return false
}

// countHelperChoice never stops the work of a person when it fails.
func countHelperChoice(helper, choice, record string, project, userID int) {
	if DB == nil || !knownHelperChoice(helper, choice) {
		return
	}
	if _, err := execContext(`INSERT INTO helper_choices (helper, choice, record_id, project_id, user_id) VALUES ($1,$2,$3,$4,$5)`, helper, choice, record, nullIfZero(project), userID); err != nil {
		log.Printf("[Helpers] the choice %s of %s was not counted: %v", choice, helper, err)
	}
}

// helperCountsHandler serves GET /api/devops/helper-counts for managers.
func helperCountsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	if _, ok := requireDevopsManager(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r, http.MethodGet)
		return
	}
	out := helperCatalog()
	err := eachRow(`SELECT helper, choice, COUNT(*) FROM helper_choices WHERE created_at > $1 GROUP BY helper, choice`, []any{time.Now().AddDate(0, 0, -helperCountDays)}, func(scan func(...any) error) error {
		helper, choice, n := "", "", 0
		if err := scan(&helper, &choice, &n); err != nil {
			return err
		}
		for i := range out {
			for j := range out[i].Choices {
				if out[i].ID == helper && out[i].Choices[j].ID == choice {
					out[i].Choices[j].Count = n
				}
			}
		}
		return nil
	})
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The counts could not be loaded.", err)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "helpers": out, "days": helperCountDays})
}
