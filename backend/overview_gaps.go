package main

import (
	"fmt"
	"log"
	"strings"
)

// overviewGap is one thing missing from the catalogue. A nil count means it could not be checked, never zero.
type overviewGap struct {
	Key    string `json:"key"`
	Count  *int   `json:"count"`
	Detail string `json:"detail"`
}

const (
	costDataLookbackDays = 60
	serviceNoOwnerSQL    = `(LOWER(TRIM(COALESCE(s.team,''))) IN ('', 'unknown'))`
	serviceHasSLOSQL     = `(EXISTS (
			SELECT 1 FROM service_slos o
			WHERE LOWER(o.service) = LOWER(s.service) AND (o.environment = '' OR LOWER(o.environment) = LOWER(COALESCE(s.environment,'')))
			  AND (o.project_id IS NULL OR o.project_id = s.project_id)
		) OR EXISTS (
			SELECT 1 FROM slo_definitions d
			WHERE d.project_id = s.project_id AND LOWER(d.service_key) = LOWER(s.service) AND LOWER(d.environment) = LOWER(COALESCE(s.environment,''))
		))`
)

// overviewScope is what the viewer may see, narrowed by the workspace filter.
type overviewScope struct {
	ProjectID   int
	Environment string
	Visible     []int
	Restrict    bool
}

// where narrows a query by project and environment. A record with no environment always counts, as in the lists.
func (s overviewScope) where(projectColumn, environmentColumn string) (string, []any) {
	parts, args := []string{"TRUE"}, []any{}
	add := func(format string, value any) {
		args = append(args, value)
		parts = append(parts, fmt.Sprintf(format, len(args)))
	}
	if s.Restrict {
		marks := make([]string, len(s.Visible))
		for i, id := range s.Visible {
			args = append(args, id)
			marks[i] = fmt.Sprintf("$%d", len(args))
		}
		if len(marks) == 0 {
			return "FALSE", args
		}
		parts = append(parts, projectColumn+" IN ("+strings.Join(marks, ", ")+")")
	}
	if s.ProjectID > 0 {
		add(projectColumn+" = $%d", s.ProjectID)
	}
	if env := strings.ToLower(strings.TrimSpace(s.Environment)); env != "" && environmentColumn != "" {
		column := "LOWER(COALESCE(" + environmentColumn + ",''))"
		switch env {
		case "prod", "production":
			add("("+column+" = '' OR "+column+" LIKE $%d)", "prod%")
		case "dev", "development":
			add("("+column+" = '' OR "+column+" LIKE $%d)", "dev%")
		default:
			add("("+column+" = '' OR "+column+" = $%d)", env)
		}
	}
	return strings.Join(parts, " AND "), args
}

func serviceGaps(total, noOwner, noSLO int, err error) (overviewGap, overviewGap) {
	owner := overviewGap{Key: "owner", Detail: "Services could not be checked"}
	slo := overviewGap{Key: "slo", Detail: "Services could not be checked"}
	switch {
	case err != nil:
	case total == 0:
		owner.Detail, slo.Detail = "No services are registered", "No services are registered"
	default:
		detail := "Of " + countLabel(total, "service", "services")
		owner.Count, owner.Detail = &noOwner, detail
		slo.Count, slo.Detail = &noSLO, detail
	}
	return owner, slo
}

func certificateGap(tracked, expiring, unchecked int, err error) overviewGap {
	gap := overviewGap{Key: "certificates", Detail: "Certificates could not be checked"}
	switch {
	case err != nil:
	case tracked == 0:
		gap.Detail = "No certificates are tracked"
	case expiring == 0 && unchecked > 0:
		gap.Detail = countLabel(unchecked, "certificate has", "certificates have") + " no recent check"
	default:
		gap.Count = &expiring
		gap.Detail = "Of " + countLabel(tracked, "certificate", "certificates")
		if unchecked > 0 {
			gap.Detail += fmt.Sprintf(", %d not checked recently", unchecked)
		}
	}
	return gap
}

func costGap(projects, missing int, err error) overviewGap {
	gap := overviewGap{Key: "cost", Detail: "Billing data could not be checked"}
	switch {
	case err != nil:
	case projects == 0:
		gap.Detail = "There are no active projects"
	default:
		gap.Count = &missing
		gap.Detail = fmt.Sprintf("Of %s, in the last %d days", countLabel(projects, "project", "projects"), costDataLookbackDays)
	}
	return gap
}

// loadOverviewGaps runs its three counts together, inside the services summary Overview already requests.
func loadOverviewGaps(scope overviewScope) []overviewGap {
	var owner, slo, certificates, cost overviewGap
	logGap := func(name string, err error) {
		if err != nil {
			log.Printf("[overview] %s gap could not be counted: %v", name, err)
		}
	}
	runParallel(3,
		func() {
			var total, noOwner, noSLO int
			where, args := scope.where("s.project_id", "s.environment")
			err := queryRowContext(`SELECT COUNT(*), COUNT(*) FILTER (WHERE `+serviceNoOwnerSQL+`), COUNT(*) FILTER (WHERE NOT `+serviceHasSLOSQL+`)
				FROM service_map s WHERE `+where, args...).Scan(&total, &noOwner, &noSLO)
			logGap("service", err)
			owner, slo = serviceGaps(total, noOwner, noSLO, err)
		},
		func() {
			var tracked, expiring, unchecked int
			where, args := scope.where("e.project_id", "e.environment")
			err := queryRowContext(`
				SELECT COUNT(*), COUNT(*) FILTER (WHERE e.assessment IN ('expired', 'invalid', 'expiring')),
				       COUNT(*) FILTER (WHERE e.assessment NOT IN ('expired', 'invalid', 'expiring') AND (
				         e.assessment IN ('unknown', 'stale') OR e.last_checked_at IS NULL
				         OR e.last_checked_at < CURRENT_TIMESTAMP - INTERVAL '3 minutes' * CASE WHEN e.check_every_minutes > 0 THEN e.check_every_minutes ELSE 360 END))
				FROM expiry_assets e WHERE e.asset_type = 'certificate' AND e.state <> 'archived' AND `+where, args...).Scan(&tracked, &expiring, &unchecked)
			logGap("certificate", err)
			certificates = certificateGap(tracked, expiring, unchecked, err)
		},
		func() {
			var projects, missing int
			where, args := scope.where("p.id", "")
			err := queryRowContext(fmt.Sprintf(`
				SELECT COUNT(*), COUNT(*) FILTER (WHERE COALESCE(p.code,'') = '' OR LOWER(p.code) NOT IN (
				  SELECT LOWER(c.project_code) FROM cost_lines c WHERE c.project_code <> '' AND c.usage_date >= CURRENT_DATE - %d))
				FROM projects p WHERE p.status = 'active' AND `, costDataLookbackDays)+where, args...).Scan(&projects, &missing)
			logGap("cost", err)
			cost = costGap(projects, missing, err)
		},
	)
	return []overviewGap{owner, slo, certificates, cost}
}

// attachServiceSLOFlags leaves HasSLO nil when it could not be read.
func attachServiceSLOFlags(items []serviceMapEntry) {
	if DB == nil || len(items) == 0 {
		return
	}
	rows, cancel, err := queryRowsWithTimeout(`SELECT s.id FROM service_map s WHERE ` + serviceHasSLOSQL)
	if err != nil {
		log.Printf("[services] SLO flags could not be read: %v", err)
		return
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	withSLO := map[int]bool{}
	for rows.Next() {
		var id int
		if rows.Scan(&id) != nil {
			return
		}
		withSLO[id] = true
	}
	if rows.Err() != nil {
		return
	}
	for i := range items {
		has := withSLO[items[i].ID]
		items[i].HasSLO = &has
	}
}
