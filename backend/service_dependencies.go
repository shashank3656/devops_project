package main

import (
	"sort"
	"strings"

	"github.com/lib/pq"
)

// Service catalog governance columns on service_map:
//   depends_on                 services this one calls (upstream dependencies, by service name)
//   auto_rollback              opt-in: watcher may prepare/execute a rollback on change_regression
//   auto_rollback_nonprod_only when true the opt-in is ignored for production
// Downstream services (the blast radius) are the entries whose depends_on names this service.

type serviceDownstream struct {
	ID          int    `json:"id"`
	Service     string `json:"service"`
	Environment string `json:"environment,omitempty"`
	ProjectID   *int   `json:"project_id,omitempty"`
	Team        string `json:"team,omitempty"`
	SupportTeam string `json:"support_team,omitempty"`
	Hops        int    `json:"hops"`
}

func migrateServiceGovernanceSchema() {
	if DB == nil {
		return
	}
	stmts := []string{
		`ALTER TABLE service_map ADD COLUMN IF NOT EXISTS auto_rollback BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE service_map ADD COLUMN IF NOT EXISTS auto_rollback_nonprod_only BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE service_map ADD COLUMN IF NOT EXISTS depends_on TEXT[] NOT NULL DEFAULT '{}'`,
	}
	for _, stmt := range stmts {
		if _, err := DB.Exec(stmt); err != nil {
			logSchemaMigrationWarning("service_map_governance", err)
		}
	}
}

func normalizeDependsOn(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if value == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	return out
}

// attachServiceGovernance hydrates auto-rollback flags and depends_on onto catalog entries.
func attachServiceGovernance(items []serviceMapEntry) {
	if DB == nil || len(items) == 0 {
		return
	}
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, int64(item.ID))
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT id, auto_rollback, auto_rollback_nonprod_only, depends_on FROM service_map WHERE id = ANY($1)
	`, pq.Array(ids))
	if err != nil {
		return
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	type flags struct {
		auto, nonprod bool
		deps          []string
	}
	byID := map[int]flags{}
	for rows.Next() {
		var id int
		var f flags
		var deps pq.StringArray
		if rows.Scan(&id, &f.auto, &f.nonprod, &deps) != nil {
			continue
		}
		f.deps = []string(deps)
		byID[id] = f
	}
	for i := range items {
		f := byID[items[i].ID]
		auto, nonprod := f.auto, f.nonprod
		items[i].AutoRollback = &auto
		items[i].AutoRollbackNonprodOnly = &nonprod
		items[i].DependsOn = f.deps
	}
}

// saveServiceGovernance persists only the fields the caller supplied (nil = unchanged).
func saveServiceGovernance(id int, item serviceMapEntry) error {
	if DB == nil || id <= 0 {
		return nil
	}
	if item.AutoRollback != nil {
		if _, err := execContext(`UPDATE service_map SET auto_rollback = $2 WHERE id = $1`, id, *item.AutoRollback); err != nil {
			return err
		}
	}
	if item.AutoRollbackNonprodOnly != nil {
		if _, err := execContext(`UPDATE service_map SET auto_rollback_nonprod_only = $2 WHERE id = $1`, id, *item.AutoRollbackNonprodOnly); err != nil {
			return err
		}
	}
	if item.DependsOn != nil {
		if _, err := execContext(`UPDATE service_map SET depends_on = $2 WHERE id = $1`, id, pq.Array(normalizeDependsOn(item.DependsOn))); err != nil {
			return err
		}
	}
	return nil
}

// downstreamServices walks depends_on edges backwards (up to maxHops) and returns every service
// that would be affected when `service` degrades, with its owning team.
func downstreamServices(service string, maxHops int) []serviceDownstream {
	service = strings.TrimSpace(service)
	out := []serviceDownstream{}
	if DB == nil || service == "" {
		return out
	}
	if maxHops <= 0 {
		maxHops = 3
	}
	seen := map[string]bool{strings.ToLower(service): true}
	frontier := []string{service}
	for hop := 1; hop <= maxHops && len(frontier) > 0; hop++ {
		lowered := make([]string, len(frontier))
		for i, name := range frontier {
			lowered[i] = strings.ToLower(name)
		}
		rows, cancel, err := queryRowsWithTimeout(`
			SELECT s.id, s.project_id, s.service, COALESCE(s.environment,''), COALESCE(s.team,''), COALESCE(s.support_team,'')
			FROM service_map s
			WHERE EXISTS (SELECT 1 FROM unnest(s.depends_on) d WHERE LOWER(d) = ANY($1))
			ORDER BY s.service, s.environment LIMIT 100
		`, pq.Array(lowered))
		if err != nil {
			return out
		}
		next := []string{}
		for rows.Next() {
			var d serviceDownstream
			var pid *int
			if rows.Scan(&d.ID, &pid, &d.Service, &d.Environment, &d.Team, &d.SupportTeam) != nil {
				continue
			}
			d.ProjectID = pid
			d.Hops = hop
			out = append(out, d)
			if key := strings.ToLower(d.Service); !seen[key] {
				seen[key] = true
				next = append(next, d.Service)
			}
		}
		_ = rows.Close()
		cancel()
		frontier = next
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Hops < out[j].Hops })
	return out
}

// downstreamOwningTeams lists the distinct owning teams across downstream services.
func downstreamOwningTeams(items []serviceDownstream) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, item := range items {
		team := strings.TrimSpace(firstNonEmpty(item.SupportTeam, item.Team))
		if team == "" || seen[strings.ToLower(team)] {
			continue
		}
		seen[strings.ToLower(team)] = true
		out = append(out, team)
	}
	return out
}

func formatDownstreamBlastRadius(items []serviceDownstream) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		label := "downstream: " + item.Service
		if item.Environment != "" {
			label += " (" + item.Environment + ")"
		}
		if team := firstNonEmpty(item.SupportTeam, item.Team); team != "" {
			label += " · team " + team
		}
		out = append(out, label)
	}
	return out
}
