package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The service map joins what OpsTrellis knows about each service. It reads only. What is not known stays empty, and
// the page says "Unknown".

type mappedService struct {
	ProjectID    int              `json:"project_id"`
	Project      string           `json:"project"`
	Service      string           `json:"service"`
	Team         string           `json:"team"`
	Environments []string         `json:"environments"`
	Repo         string           `json:"repo"`
	Needs        []string         `json:"needs"`
	Release      *mappedRelease   `json:"release"`
	Incidents    int              `json:"open_incidents"`
	Problems     int              `json:"open_problems"`
	Resources    []mappedResource `json:"resources"`
	Runbook      bool             `json:"runbook"`
	Goal         bool             `json:"goal"`
	Risks        []string         `json:"risks"`
}

type mappedRelease struct {
	ID     int       `json:"id"`
	Number string    `json:"number"`
	State  string    `json:"state"`
	At     time.Time `json:"at"`
}

type restoreTest struct {
	On      time.Time `json:"on"`
	Worked  bool      `json:"worked"`
	Minutes int       `json:"minutes"`
}

type mappedResource struct {
	ID          int          `json:"id"`
	Name        string       `json:"name"`
	Kind        string       `json:"kind"`
	Region      string       `json:"region"`
	State       string       `json:"state"`
	Environment string       `json:"environment"`
	Owner       string       `json:"owner"`
	Service     string       `json:"service"`
	Confirmed   bool         `json:"confirmed"`
	SeenAt      *time.Time   `json:"seen_at"`
	Network     string       `json:"network"`
	Reach       *cloudReach  `json:"reach"` // nothing means that it is not known
	Restored    *restoreTest `json:"restored"`
	backupDays  *int
	projectID   int
}

// serviceRisks answers "Will we survive a failure?" with fixed questions.
func serviceRisks(s mappedService) []string {
	out := []string{}
	if s.Team == "" {
		out = append(out, "No owner. Nobody is told when it breaks.")
	}
	if !s.Runbook {
		out = append(out, "No runbook.")
	}
	if !s.Goal {
		out = append(out, "No service level goal, so nobody knows when it is too slow.")
	}
	servers := 0
	for _, r := range s.Resources {
		if r.State == "removed" || isTestPlace(r.Environment) {
			continue
		}
		switch r.Kind {
		case "server":
			servers++
		case "database":
			if r.backupDays != nil && *r.backupDays == 0 {
				out = append(out, "The database "+r.Name+" has no automatic backup.")
			}
			switch {
			case r.Restored == nil:
				out = append(out, "No restore test of the database "+r.Name+" is recorded.")
			case !r.Restored.Worked:
				out = append(out, "The last restore test of the database "+r.Name+" failed.")
			case time.Since(r.Restored.On) > restoreTestDays*24*time.Hour:
				out = append(out, "The last restore test of the database "+r.Name+" is older than half a year.")
			}
			if r.Reach != nil && r.Reach.Open {
				out = append(out, "The database "+r.Name+" can be reached from the internet.")
			}
		}
	}
	if servers == 1 {
		out = append(out, "It runs on one server. If that server stops, the service stops.")
	}
	return out
}

func loadServiceMap(projects []int) ([]mappedService, []mappedResource, error) {
	list := joinNumbers(projects)
	services := []mappedService{}
	index := map[string]int{}
	key := func(project int, service string) string {
		return strconv.Itoa(project) + "|" + strings.ToLower(service)
	}
	err := eachRow(`SELECT m.project_id, p.name, m.service, COALESCE(NULLIF(m.support_team, ''), m.team), m.environment, m.repo, COALESCE(array_to_string(m.depends_on, ','), ''),
			EXISTS (SELECT 1 FROM project_runbooks b WHERE b.project_id = m.project_id AND (b.service = '' OR LOWER(b.service) = LOWER(m.service))), EXISTS (SELECT 1 FROM service_slos g WHERE LOWER(g.service) = LOWER(m.service) AND (g.project_id IS NULL OR g.project_id = m.project_id))
		FROM service_map m JOIN projects p ON p.id = m.project_id WHERE m.project_id = ANY(string_to_array($1, ',')::int[]) ORDER BY p.name, LOWER(m.service), m.environment`, []any{list}, func(scan func(...any) error) error {
		var s mappedService
		environment, needs := "", ""
		if err := scan(&s.ProjectID, &s.Project, &s.Service, &s.Team, &environment, &s.Repo, &needs, &s.Runbook, &s.Goal); err != nil {
			return err
		}
		s.Team, _, _ = strings.Cut(s.Team, "@") // An owner saved as an email address is shown by name only.
		at, ok := index[key(s.ProjectID, s.Service)]
		if !ok {
			s.Environments, s.Needs, s.Resources = []string{}, []string{}, []mappedResource{}
			at = len(services)
			index[key(s.ProjectID, s.Service)] = at
			services = append(services, s)
		}
		one := &services[at]
		one.Team, one.Repo = firstNonEmpty(one.Team, s.Team), firstNonEmpty(one.Repo, s.Repo)
		if environment != "" {
			one.Environments = append(one.Environments, environment)
		}
		for _, need := range strings.Split(needs, ",") {
			if need != "" && !slices.Contains(one.Needs, need) {
				one.Needs = append(one.Needs, need)
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	err = eachRow(`SELECT DISTINCT ON (project_id, LOWER(service)) project_id, service, id, change_number, status, updated_at FROM change_requests WHERE project_id = ANY(string_to_array($1, ',')::int[]) AND service <> '' ORDER BY project_id, LOWER(service), updated_at DESC`, []any{list}, func(scan func(...any) error) error {
		project, service, release := 0, "", mappedRelease{}
		if err := scan(&project, &service, &release.ID, &release.Number, &release.State, &release.At); err != nil {
			return err
		}
		if at, ok := index[key(project, service)]; ok {
			services[at].Release = &release
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for _, count := range []struct {
		query string
		put   func(*mappedService, int)
	}{
		{`SELECT project_id, service, COUNT(*) FROM request_incidents WHERE project_id = ANY(string_to_array($1, ',')::int[]) AND service <> '' AND status NOT IN ('resolved','closed') GROUP BY project_id, service`, func(s *mappedService, n int) { s.Incidents += n }},
		{`SELECT m.project_id, m.service, COUNT(DISTINCT f.id) FROM vuln_findings f JOIN service_map m ON m.id = f.service_id OR EXISTS (SELECT 1 FROM vuln_service_repos l WHERE l.repo_id = f.repo_id AND l.service_id = m.id) WHERE m.project_id = ANY(string_to_array($1, ',')::int[]) AND f.lifecycle IN ('open','acknowledged','in_remediation') GROUP BY m.project_id, m.service`, func(s *mappedService, n int) { s.Problems += n }},
	} {
		if err := eachRow(count.query, []any{list}, func(scan func(...any) error) error {
			project, service, n := 0, "", 0
			if err := scan(&project, &service, &n); err != nil {
				return err
			}
			if at, ok := index[key(project, service)]; ok {
				count.put(&services[at], n)
			}
			return nil
		}); err != nil {
			return nil, nil, err
		}
	}
	loose := []mappedResource{}
	err = eachRow(`SELECT r.id, a.project_id, r.display_name, r.service_type, r.region, r.status, r.environment, r.owner_name, r.service_name, r.service_confirmed, r.seen_at, COALESCE(r.facts_json, '{}'), t.tested_on, t.worked, t.minutes
		FROM cloud_resources r JOIN cloud_accounts a ON a.id = r.cloud_account_ref LEFT JOIN LATERAL (SELECT * FROM restore_tests x WHERE x.resource_ref = r.id ORDER BY x.tested_on DESC, x.id DESC LIMIT 1) t ON TRUE WHERE a.project_id = ANY(string_to_array($1, ',')::int[]) AND r.gone_at IS NULL AND r.service_type <> 'snapshot' ORDER BY r.service_type, r.display_name LIMIT 3000`, []any{list}, func(scan func(...any) error) error {
		var r mappedResource
		facts := ""
		var tested *time.Time
		var worked *bool
		var minutes *int
		if err := scan(&r.ID, &r.projectID, &r.Name, &r.Kind, &r.Region, &r.State, &r.Environment, &r.Owner, &r.Service, &r.Confirmed, &r.SeenAt, &facts, &tested, &worked, &minutes); err != nil {
			return err
		}
		var known struct {
			Backup  string      `json:"backup_days"`
			Network string      `json:"network"`
			Reach   *cloudReach `json:"reach"`
		}
		if tested != nil && worked != nil && minutes != nil {
			r.Restored = &restoreTest{*tested, *worked, *minutes}
		}
		if json.Unmarshal([]byte(facts), &known) == nil {
			r.Network, r.Reach = known.Network, known.Reach
			if days, err := strconv.Atoi(known.Backup); err == nil {
				r.backupDays = &days
			}
		}
		if at, ok := index[key(r.projectID, r.Service)]; ok && r.Service != "" {
			services[at].Resources = append(services[at].Resources, r)
		} else if len(loose) < 200 {
			loose = append(loose, r)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for i := range services {
		services[i].Risks = serviceRisks(services[i])
	}
	return services, loose, nil
}

func eachRow(query string, args []any, take func(func(...any) error) error) error {
	rows, cancel, err := queryRowsWithTimeout(query, args...)
	if err != nil {
		return err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := take(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// serviceMapHandler: GET /api/devops/service-map, and POST with a resource and its service.
func serviceMapHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if strings.HasSuffix(r.URL.Path, "/restore-tests") {
		if r.Method != http.MethodPost {
			writeMethodNotAllowed(w, r)
			return
		}
		saveRestoreTest(w, r, userID)
		return
	}
	projects := openProjectIDs(userID)
	switch r.Method {
	case http.MethodGet:
		services, loose, err := loadServiceMap(projects)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The map could not be loaded.", err)
			return
		}
		space, err := listForecasts(projects)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The forecast could not be loaded.", err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "services": services, "loose": loose, "space": space, "manager": devopsUserIsManager(userID)})
	case http.MethodPost:
		if !devopsUserIsManager(userID) {
			writeAPIError(w, r, http.StatusForbidden, "Only a manager can change the map.", nil)
			return
		}
		var body struct {
			ResourceID int    `json:"resource_id"`
			Service    string `json:"service"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
			return
		}
		result, err := execContext(`UPDATE cloud_resources r SET service_name = m.service, service_confirmed = TRUE FROM cloud_accounts a, service_map m
			WHERE r.id = $1 AND a.id = r.cloud_account_ref AND a.project_id = ANY(string_to_array($3, ',')::int[]) AND m.project_id = a.project_id AND LOWER(m.service) = LOWER($2)`, body.ResourceID, strings.TrimSpace(body.Service), joinNumbers(projects))
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The map could not be saved.", err)
			return
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			writeAPIError(w, r, http.StatusNotFound, "The resource and the service must be in the same project.", err)
			return
		}
		AppendAuditLog(&userID, "resource_service_set", "cloud_resource", strconv.Itoa(body.ResourceID), body.Service)
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
	default:
		writeMethodNotAllowed(w, r)
	}
}
