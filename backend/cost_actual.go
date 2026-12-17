package main

import (
	"log"
	"strings"

	"github.com/lib/pq"
)

// Estimated vs actual cost. When a request completes it is linked to Cloud inventory resources
// (same cloud + environment + team + service, preferring rows that carry the application id) and
// the trailing 30 days of actual spend from the latest cost ingestion revisions is shown next to
// the estimate in cost_check.actual.

type linkedInventoryResource struct {
	ID          int    `json:"id"`
	ResourceID  string `json:"resource_id"`
	DisplayName string `json:"display_name,omitempty"`
	ServiceType string `json:"service_type"`
	Region      string `json:"region,omitempty"`
}

type requestActualSpend struct {
	Status        string                    `json:"status"` // pending | no_inventory | no_cost_data | linked
	Basis         string                    `json:"basis,omitempty"`
	Currency      string                    `json:"currency"`
	ActualLast30D float64                   `json:"actual_last_30d"`
	LineCount     int                       `json:"line_count"`
	Resources     []linkedInventoryResource `json:"resources"`
	Variance      string                    `json:"variance"` // above | within | below | unknown
	Note          string                    `json:"note"`
}

func migrateRequestInventoryLinkSchema() {
	if DB == nil {
		return
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS request_inventory_links (
			request_id INTEGER NOT NULL,
			cloud_resource_id INTEGER NOT NULL,
			basis TEXT NOT NULL DEFAULT '',
			linked_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (request_id, cloud_resource_id)
		)`,
	}
	for _, stmt := range stmts {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("request_inventory_links", err)
		}
	}
}

func environmentAliases(env string) []string {
	switch canonicalEnvironmentKey(env) {
	case "prod":
		return []string{"prod", "production"}
	case "uat":
		return []string{"uat", "stage", "staging"}
	case "dev":
		return []string{"dev", "development"}
	default:
		key := strings.ToLower(strings.TrimSpace(env))
		if key == "" {
			return nil
		}
		return []string{key}
	}
}

func requestCompleted(req *PRRequest) bool {
	return req != nil && strings.EqualFold(strings.TrimSpace(req.Status), "completed")
}

func loadLinkedInventory(requestID int) []linkedInventoryResource {
	out := []linkedInventoryResource{}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT r.id, r.resource_id, r.display_name, r.service_type, r.region
		FROM request_inventory_links l JOIN cloud_resources r ON r.id = l.cloud_resource_id
		WHERE l.request_id = $1 ORDER BY r.id LIMIT 50
	`, requestID)
	if err != nil {
		return out
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var item linkedInventoryResource
		if rows.Scan(&item.ID, &item.ResourceID, &item.DisplayName, &item.ServiceType, &item.Region) == nil {
			out = append(out, item)
		}
	}
	return out
}

// linkRequestInventory finds inventory resources for a completed request and stores the link.
func linkRequestInventory(req *PRRequest) ([]linkedInventoryResource, string) {
	if DB == nil || req == nil {
		return nil, ""
	}
	envs := environmentAliases(req.Env)
	if len(envs) == 0 {
		return nil, ""
	}
	teamSlug := strings.ToLower(strings.TrimSpace(req.Team))
	if team, err := GetTeamByNameOrSlug(req.Team); err == nil && team != nil && strings.TrimSpace(team.Slug) != "" {
		teamSlug = strings.ToLower(strings.TrimSpace(team.Slug))
	}
	const base = `
		SELECT id, resource_id, display_name, service_type, region FROM cloud_resources
		WHERE LOWER(cloud) = LOWER($1) AND LOWER(environment) = ANY($2)
		  AND ($3 = '' OR LOWER(team_slug) = $3)
		  AND LOWER(status) NOT IN ('terminated','deleted','retired')`
	scan := func(query string, args ...any) []linkedInventoryResource {
		out := []linkedInventoryResource{}
		rows, cancel, err := queryRowsWithTimeout(query, args...)
		if err != nil {
			return out
		}
		defer cancel()
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var item linkedInventoryResource
			if rows.Scan(&item.ID, &item.ResourceID, &item.DisplayName, &item.ServiceType, &item.Region) == nil {
				out = append(out, item)
			}
		}
		return out
	}
	basis := ""
	var found []linkedInventoryResource
	if app := strings.TrimSpace(req.ApplicationID); app != "" {
		found = scan(base+` AND (display_name ILIKE '%'||$4||'%' OR resource_id ILIKE '%'||$4||'%') ORDER BY id LIMIT 20`,
			req.Cloud, pq.Array(envs), teamSlug, app)
		basis = "application_id"
	}
	if len(found) == 0 && strings.TrimSpace(req.Service) != "" {
		found = scan(base+` AND LOWER(service_type) = LOWER($4) ORDER BY id LIMIT 20`, req.Cloud, pq.Array(envs), teamSlug, req.Service)
		basis = "service_scope"
	}
	for _, item := range found {
		if _, err := execContext(`
			INSERT INTO request_inventory_links (request_id, cloud_resource_id, basis) VALUES ($1,$2,$3)
			ON CONFLICT (request_id, cloud_resource_id) DO NOTHING`, req.ID, item.ID, basis); err != nil {
			log.Printf("[Cost] link request=%d resource=%d: %v", req.ID, item.ID, err)
		}
	}
	return found, basis
}

// linkChangeInventory runs when a change completes so the request is linked once, early.
func linkChangeInventory(item *changeRequestRecord) {
	if item == nil || item.RequestID == nil || DB == nil {
		return
	}
	req, err := GetPRRequestByID(*item.RequestID)
	if err != nil || !requestCompleted(req) {
		return
	}
	if len(loadLinkedInventory(req.ID)) == 0 {
		linkRequestInventory(req)
	}
}

func loadRequestActualSpend(req *PRRequest, check requestCostCheck) *requestActualSpend {
	if DB == nil || req == nil {
		return nil
	}
	out := &requestActualSpend{Status: "pending", Currency: check.Currency, Resources: []linkedInventoryResource{}, Variance: "unknown",
		Note: "Actual spend appears after the request completes and inventory plus cost data are available."}
	if !requestCompleted(req) {
		return out
	}
	resources := loadLinkedInventory(req.ID)
	basis := "linked"
	if len(resources) == 0 {
		resources, basis = linkRequestInventory(req)
	}
	if len(resources) == 0 {
		out.Status = "no_inventory"
		out.Note = "No Cloud inventory resources match this request yet."
		return out
	}
	out.Resources = resources
	out.Basis = basis
	ids := make([]string, 0, len(resources))
	for _, item := range resources {
		ids = append(ids, item.ResourceID)
	}
	var actual float64
	var lines int
	var currency string
	err := queryRowContext(`
		SELECT COALESCE(SUM(actual_amount),0)::float8, COUNT(*), COALESCE(MAX(currency),'')
		FROM cost_lines
		WHERE resource_id = ANY($1) AND usage_date >= CURRENT_DATE - 30
		  AND revision_id IN (
			SELECT DISTINCT ON (b.connection_id) r.id
			FROM cost_source_revisions r JOIN cost_ingestion_batches b ON b.id = r.batch_id
			ORDER BY b.connection_id, r.imported_at DESC, r.id DESC)
	`, pq.Array(ids)).Scan(&actual, &lines, &currency)
	if err != nil || lines == 0 {
		out.Status = "no_cost_data"
		out.Note = "Resources are linked, but no billing lines were ingested for them in the last 30 days."
		return out
	}
	out.Status = "linked"
	out.ActualLast30D = actual
	out.LineCount = lines
	if currency != "" {
		out.Currency = currency
	}
	out.Variance = actualSpendVariance(actual, check)
	out.Note = "Trailing 30 days of billed spend for the linked inventory resources."
	return out
}

func actualSpendVariance(actual float64, check requestCostCheck) string {
	low, high := float64(check.EstimateLow), float64(check.EstimateHigh)
	if check.HasInfracost && check.MonthlyCost > 0 {
		low, high = check.MonthlyCost*0.75, check.MonthlyCost*1.25
	}
	switch {
	case high <= 0:
		return "unknown"
	case actual > high*1.25:
		return "above"
	case actual < low*0.75:
		return "below"
	default:
		return "within"
	}
}
