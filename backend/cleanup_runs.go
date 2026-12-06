package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	cleanupRunQueued    = "queued"
	cleanupRunRunning   = "running"
	cleanupRunCompleted = "completed"
	cleanupRunPartial   = "partial"
	cleanupRunFailed    = "failed"
)

func listCleanupAccountOptions(projectID, userID int) ([]cleanupAccountOption, error) {
	if DB == nil || projectID <= 0 {
		return nil, errCleanupInvalid
	}
	teamSlugs, err := devopsVisibleTeamSlugs(userID)
	if err != nil {
		return nil, err
	}
	accounts, err := listCloudAccountsForTeams(teamSlugs)
	if err != nil {
		if isMissingDatabaseRelation(err, "cloud_accounts") {
			return []cleanupAccountOption{}, nil
		}
		return nil, err
	}
	out := make([]cleanupAccountOption, 0)
	for _, acct := range accounts {
		if acct.ProjectID > 0 && acct.ProjectID != projectID {
			continue
		}
		regions := cleanupRegionsForAccount(acct)
		out = append(out, cleanupAccountOption{
			ID:           acct.ID,
			Provider:     acct.Provider,
			AccountID:    acct.AccountID,
			DisplayName:  acct.DisplayName,
			Status:       acct.Status,
			ProjectID:    acct.ProjectID,
			Environments: acct.Environments,
			Regions:      regions,
		})
	}
	return out, nil
}

func cleanupRegionsForAccount(acct cloudAccountRecord) []string {
	// Prefer regions seen in inventory for this provider account; fall back to common pilot set.
	rows, err := DB.Query(`
		SELECT DISTINCT region FROM cloud_resources
		WHERE LOWER(cloud) = LOWER($1) AND account_id = $2 AND TRIM(region) <> ''
		ORDER BY region LIMIT 40`, acct.Provider, acct.AccountID)
	if err == nil {
		defer func() { _ = rows.Close() }()
		out := make([]string, 0)
		for rows.Next() {
			var region string
			if scanErr := rows.Scan(&region); scanErr == nil && strings.TrimSpace(region) != "" {
				out = append(out, strings.TrimSpace(region))
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	switch strings.ToLower(acct.Provider) {
	case "gcp":
		return []string{"asia-south1", "us-central1", "europe-west1"}
	case "azure":
		return []string{"centralindia", "eastus", "westeurope"}
	default:
		return []string{"ap-south-1", "us-east-1", "eu-west-1"}
	}
}

func createAndExecuteCleanupRun(projectID int, environment string, accountIDs []int, regions, rules []string, windowDays, userID int) (*cleanupRun, error) {
	if DB == nil || projectID <= 0 || len(accountIDs) == 0 {
		return nil, errCleanupInvalid
	}
	if windowDays <= 0 {
		windowDays = cleanupInactivityDays()
	}
	if len(rules) == 0 {
		rules = []string{cleanupRuleUnattachedVolume, cleanupRuleUnassociatedIP}
	}
	if len(regions) == 0 {
		return nil, fmt.Errorf("%w: at least one region is required", errCleanupInvalid)
	}

	idsJSON, _ := json.Marshal(accountIDs)
	regionsJSON, _ := json.Marshal(regions)
	rulesJSON, _ := json.Marshal(rules)
	var run cleanupRun
	err := DB.QueryRow(`
		INSERT INTO cleanup_runs (
			project_id, environment, status, evidence_window_days,
			cloud_account_ids_json, regions_json, rules_json, created_by, started_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,CURRENT_TIMESTAMP)
		RETURNING id, created_at`,
		projectID, environment, cleanupRunRunning, windowDays, string(idsJSON), string(regionsJSON), string(rulesJSON), cleanupNullInt(userID),
	).Scan(&run.ID, &run.CreatedAt)
	if err != nil {
		return nil, err
	}
	run.ProjectID = projectID
	run.Environment = environment
	run.Status = cleanupRunRunning
	run.EvidenceWindowDays = windowDays
	run.CloudAccountIDs = accountIDs
	run.Regions = regions
	run.Rules = rules
	if userID > 0 {
		run.CreatedBy = &userID
	}
	now := time.Now().UTC()
	run.StartedAt = &now

	createdTotal := 0
	scanned := 0
	skipped := 0
	results := make([]cleanupRunAccountResult, 0)
	partial := false

	for _, acctID := range accountIDs {
		acct, getErr := getCloudAccountByID(acctID)
		if getErr != nil || acct == nil {
			skipped++
			results = append(results, cleanupRunAccountResult{
				RunID: run.ID, CloudAccountID: acctID, AccountLabel: fmt.Sprintf("account %d", acctID),
				Error: "Cloud account not found or inaccessible.", ScannedAt: time.Now().UTC(),
			})
			partial = true
			continue
		}
		if acct.ProjectID > 0 && acct.ProjectID != projectID {
			skipped++
			results = append(results, cleanupRunAccountResult{
				RunID: run.ID, CloudAccountID: acctID, AccountLabel: acct.DisplayName, Provider: acct.Provider, AccountRef: acct.AccountID,
				Error: "Account is not linked to this project.", ScannedAt: time.Now().UTC(),
			})
			partial = true
			continue
		}
		status := strings.ToLower(acct.Status)
		if status == "disabled" || status == "error" {
			skipped++
			results = append(results, cleanupRunAccountResult{
				RunID: run.ID, CloudAccountID: acctID, AccountLabel: firstNonEmptyCleanup(acct.DisplayName, acct.AccountID),
				Provider: acct.Provider, AccountRef: acct.AccountID,
				Error: "Account status is " + acct.Status + " — fix onboarding before scanning.",
				ScannedAt: time.Now().UTC(),
			})
			partial = true
			continue
		}

		for _, region := range regions {
			n, scannedRows, note, discErr := discoverCleanupCandidatesScoped(projectID, environment, run.ID, acct, region, rules, windowDays)
			complete := discErr == nil
			errMsg := ""
			if discErr != nil {
				errMsg = discErr.Error()
				partial = true
			}
			if scannedRows == 0 && errMsg == "" {
				// Empty inventory is partial coverage, not a hard failure.
				partial = true
				errMsg = note
			}
			results = append(results, cleanupRunAccountResult{
				RunID: run.ID, CloudAccountID: acct.ID, AccountLabel: firstNonEmptyCleanup(acct.DisplayName, acct.AccountID),
				Provider: acct.Provider, AccountRef: acct.AccountID, Region: region,
				Complete: complete && scannedRows > 0, ResourceCount: scannedRows, Candidates: n, Error: errMsg, ScannedAt: time.Now().UTC(),
			})
			createdTotal += n
		}
		scanned++
	}

	for _, result := range results {
		_, _ = DB.Exec(`
			INSERT INTO cleanup_run_account_results (
				run_id, cloud_account_id, account_label, provider, account_ref, region,
				complete, resource_count, candidates, error, scanned_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,CURRENT_TIMESTAMP)`,
			result.RunID, result.CloudAccountID, result.AccountLabel, result.Provider, result.AccountRef, result.Region,
			result.Complete, result.ResourceCount, result.Candidates, result.Error,
		)
	}

	status := cleanupRunCompleted
	note := fmt.Sprintf("Manual scan finished. %d candidate(s) created/updated across %d account(s).", createdTotal, scanned)
	if scanned == 0 {
		status = cleanupRunFailed
		note = "No accounts could be scanned. Onboard a healthy cloud account and retry."
	} else if partial {
		status = cleanupRunPartial
		note = "Scan finished with partial coverage. Skipped or incomplete accounts/regions are listed in results."
	}
	coverage, _ := json.Marshal(map[string]interface{}{
		"accounts_requested": len(accountIDs),
		"accounts_scanned":   scanned,
		"accounts_skipped":   skipped,
		"regions":            regions,
		"rules":              rules,
		"candidates":         createdTotal,
	})
	_, _ = DB.Exec(`
		UPDATE cleanup_runs SET status=$2, candidates_created=$3, accounts_scanned=$4, accounts_skipped=$5,
			coverage_json=$6, note=$7, finished_at=CURRENT_TIMESTAMP WHERE id=$1`,
		run.ID, status, createdTotal, scanned, skipped, string(coverage), note,
	)
	_ = insertCleanupInventorySnapshot(cleanupInventorySnapshot{
		ProjectID: projectID, Provider: cleanupPilotProvider(), Complete: status == cleanupRunCompleted,
		ResourceCount: createdTotal, Version: fmt.Sprintf("run-%d", run.ID), Note: note,
	})
	recordCleanupActivity(projectID, 0, 0, userID, "manual_run", note)
	return getCleanupRun(run.ID)
}

func firstNonEmptyCleanup(values ...string) string {
	return cleanupFirstNonEmpty(values...)
}

func getCleanupRun(id int) (*cleanupRun, error) {
	if DB == nil || id <= 0 {
		return nil, errCleanupNotFound
	}
	var run cleanupRun
	var idsJSON, regionsJSON, rulesJSON string
	var createdBy sql.NullInt64
	var started, finished sql.NullTime
	err := DB.QueryRow(`
		SELECT id, project_id, environment, status, evidence_window_days, cloud_account_ids_json, regions_json, rules_json,
			coverage_json, candidates_created, accounts_scanned, accounts_skipped, note, created_by, started_at, finished_at, created_at
		FROM cleanup_runs WHERE id = $1`, id,
	).Scan(
		&run.ID, &run.ProjectID, &run.Environment, &run.Status, &run.EvidenceWindowDays, &idsJSON, &regionsJSON, &rulesJSON,
		&run.CoverageJSON, &run.CandidatesCreated, &run.AccountsScanned, &run.AccountsSkipped, &run.Note, &createdBy,
		&started, &finished, &run.CreatedAt,
	)
	if err != nil {
		return nil, errCleanupNotFound
	}
	_ = json.Unmarshal([]byte(idsJSON), &run.CloudAccountIDs)
	_ = json.Unmarshal([]byte(regionsJSON), &run.Regions)
	_ = json.Unmarshal([]byte(rulesJSON), &run.Rules)
	if createdBy.Valid {
		v := int(createdBy.Int64)
		run.CreatedBy = &v
	}
	if started.Valid {
		t := started.Time
		run.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		run.FinishedAt = &t
	}
	run.AccountResults, _ = listCleanupRunAccountResults(id)
	return &run, nil
}

func listCleanupRunAccountResults(runID int) ([]cleanupRunAccountResult, error) {
	rows, err := DB.Query(`
		SELECT id, run_id, cloud_account_id, account_label, provider, account_ref, region, complete, resource_count, candidates, error, scanned_at
		FROM cleanup_run_account_results WHERE run_id = $1 ORDER BY id`, runID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]cleanupRunAccountResult, 0)
	for rows.Next() {
		var item cleanupRunAccountResult
		if err := rows.Scan(&item.ID, &item.RunID, &item.CloudAccountID, &item.AccountLabel, &item.Provider, &item.AccountRef,
			&item.Region, &item.Complete, &item.ResourceCount, &item.Candidates, &item.Error, &item.ScannedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func listCleanupRuns(projectID int, environment string, limit int) ([]cleanupRun, error) {
	if DB == nil || projectID <= 0 {
		return nil, errCleanupInvalid
	}
	if limit <= 0 {
		limit = 20
	}
	args := []interface{}{projectID}
	q := `SELECT id FROM cleanup_runs WHERE project_id = $1`
	if isConcreteCleanupEnvironment(environment) {
		args = append(args, environment)
		q += fmt.Sprintf(` AND environment = $%d`, len(args))
	}
	args = append(args, limit)
	q += fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d`, len(args))
	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]cleanupRun, 0)
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		run, err := getCleanupRun(id)
		if err != nil {
			continue
		}
		out = append(out, *run)
	}
	return out, rows.Err()
}

func buildCleanupCharts(projectID int, environment string) cleanupChartSeries {
	out := cleanupChartSeries{
		ByType: []cleanupNamedCount{},
		Trend:  []cleanupTrendPoint{},
		Funnel: []cleanupNamedCount{},
	}
	if DB == nil || projectID <= 0 {
		return out
	}
	envClause := ""
	args := []interface{}{projectID}
	if isConcreteCleanupEnvironment(environment) {
		envClause = " AND environment = $2"
		args = append(args, environment)
	}
	fixtureExclude := cleanupFixtureSQLExclude("")
	rows, err := DB.Query(`
		SELECT resource_type, COUNT(*) FROM cleanup_candidates
		WHERE project_id = $1`+envClause+fixtureExclude+` AND review_state NOT IN ('kept','ineligible','retired')
		GROUP BY resource_type ORDER BY COUNT(*) DESC`, args...)
	if err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var name string
			var count int
			if rows.Scan(&name, &count) == nil {
				out.ByType = append(out.ByType, cleanupNamedCount{Name: name, Count: count})
			}
		}
	}

	// 30-day trend by created_at date (unobserved days stay as gaps — no zero fill).
	trendArgs := []interface{}{projectID}
	trendEnv := ""
	if isConcreteCleanupEnvironment(environment) {
		trendArgs = append(trendArgs, environment)
		trendEnv = fmt.Sprintf(" AND environment = $%d", len(trendArgs))
	}
	trows, err := DB.Query(`
		SELECT to_char(date_trunc('day', created_at), 'YYYY-MM-DD') AS day,
			SUM(CASE WHEN review_state IN ('detected','investigating','owner_review') THEN 1 ELSE 0 END) AS detected,
			SUM(CASE WHEN review_state = 'kept' THEN 1 ELSE 0 END) AS kept,
			SUM(CASE WHEN review_state = 'retirement_proposed' THEN 1 ELSE 0 END) AS proposed
		FROM cleanup_candidates
		WHERE project_id = $1`+trendEnv+fixtureExclude+` AND created_at >= CURRENT_DATE - INTERVAL '29 days'
		GROUP BY 1 ORDER BY 1`, trendArgs...)
	if err == nil {
		defer func() { _ = trows.Close() }()
		for trows.Next() {
			var p cleanupTrendPoint
			if trows.Scan(&p.Day, &p.Detected, &p.Kept, &p.Proposed) == nil {
				out.Trend = append(out.Trend, p)
			}
		}
	}

	var awaiting, proposed, verifiedPlans, awaitingPlans int
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_candidates WHERE project_id=$1`+envClause+fixtureExclude+` AND review_state IN ('detected','investigating','owner_review')`, args...).Scan(&awaiting)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_candidates WHERE project_id=$1`+envClause+fixtureExclude+` AND review_state='retirement_proposed'`, args...).Scan(&proposed)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_retirement_plans WHERE project_id=$1`+envClause+` AND status='awaiting_approval'`, args...).Scan(&awaitingPlans)
	_ = DB.QueryRow(`SELECT COUNT(*) FROM cleanup_retirement_plans WHERE project_id=$1`+envClause+` AND savings_state='verified'`, args...).Scan(&verifiedPlans)
	out.Funnel = []cleanupNamedCount{
		{Name: "Open for review", Count: awaiting},
		{Name: "Retirement proposed", Count: proposed},
		{Name: "Plans awaiting approval", Count: awaitingPlans},
		{Name: "Plans with verified savings", Count: verifiedPlans},
	}
	return out
}
