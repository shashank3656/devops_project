package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// What the internet can reach, what fills up, restore tests, and where the logs are.

// moreCloudTables is schema step 16.
const moreCloudTables = `
	CREATE TABLE IF NOT EXISTS capacity_points (
		cloud_account_id INTEGER NOT NULL REFERENCES cloud_accounts(id) ON DELETE CASCADE,
		resource_id TEXT NOT NULL,
		day DATE NOT NULL,
		used_gb DOUBLE PRECISION NOT NULL,
		size_gb DOUBLE PRECISION NOT NULL,
		PRIMARY KEY (cloud_account_id, resource_id, day)
	);
	CREATE TABLE IF NOT EXISTS restore_tests (
		id SERIAL PRIMARY KEY,
		resource_ref INTEGER NOT NULL REFERENCES cloud_resources(id) ON DELETE CASCADE,
		tested_on DATE NOT NULL,
		worked BOOLEAN NOT NULL,
		minutes INTEGER NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		created_by INTEGER NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_restore_tests_resource ON restore_tests (resource_ref, tested_on DESC);
	CREATE TABLE IF NOT EXISTS log_addresses (
		project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
		address TEXT NOT NULL,
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS timer_runs (
		name TEXT PRIMARY KEY,
		ran_at TIMESTAMPTZ NOT NULL
	);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS leaves_on DATE`

const (
	forecastNeedsDays = 14
	restoreTestDays   = 180
)

// ---- What the internet can reach ----

// openToAll lists the ports that a group opens to every address.
func openToAll(group ec2types.SecurityGroup) []string {
	out := []string{}
	for _, rule := range group.IpPermissions {
		all := slices.ContainsFunc(rule.IpRanges, func(r ec2types.IpRange) bool { return aws.ToString(r.CidrIp) == "0.0.0.0/0" }) ||
			slices.ContainsFunc(rule.Ipv6Ranges, func(r ec2types.Ipv6Range) bool { return aws.ToString(r.CidrIpv6) == "::/0" })
		if !all {
			continue
		}
		from, to := aws.ToInt32(rule.FromPort), aws.ToInt32(rule.ToPort)
		word := strconv.Itoa(int(from))
		switch {
		case aws.ToString(rule.IpProtocol) == "-1" || (from == 0 && to == 65535):
			word = "all ports"
		case strings.HasPrefix(aws.ToString(rule.IpProtocol), "icmp"):
			continue // It answers a ping, and gives no program away.
		case from != to:
			word = fmt.Sprintf("%d to %d", from, to)
		}
		if aws.ToString(rule.IpProtocol) == "udp" {
			word += " (UDP)"
		}
		out = addOnce(out, word, 20)
	}
	return out
}

// readAWSDoors gives the open ports of each security group, or nil when they could not be read.
func readAWSDoors(ctx context.Context, api *ec2.Client) (map[string][]string, error) {
	doors := map[string][]string{}
	for pages := ec2.NewDescribeSecurityGroupsPaginator(api, &ec2.DescribeSecurityGroupsInput{}); pages.HasMorePages(); {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, group := range page.SecurityGroups {
			doors[aws.ToString(group.GroupId)] = openToAll(group)
		}
	}
	return doors, nil
}

// reachOf joins a public address with the open ports. A group that is not known makes the answer unknown.
func reachOf(public bool, groups []string, doors map[string][]string) *cloudReach {
	if !public {
		return &cloudReach{Ports: []string{}}
	}
	if doors == nil {
		return nil
	}
	reach := cloudReach{Ports: []string{}}
	for _, group := range groups {
		ports, ok := doors[group]
		if !ok {
			return nil
		}
		for _, port := range ports {
			reach.Ports = addOnce(reach.Ports, port, 20)
		}
	}
	reach.Open = len(reach.Ports) > 0
	return &reach
}

type cloudReach struct {
	Open  bool     `json:"open"`
	Ports []string `json:"ports"`
}

// awsFreeSpace gives the free space of a database in the last day, in GB. Nothing recorded means unknown.
func awsFreeSpace(ctx context.Context, cfg aws.Config, id string) (*float64, error) {
	var out struct {
		Points []struct {
			Average float64 `xml:"Average"`
		} `xml:"GetMetricStatisticsResult>Datapoints>member"`
	}
	now := time.Now().UTC()
	err := awsQuery(ctx, cfg, "monitoring", url.Values{
		"Action": {"GetMetricStatistics"}, "Version": {"2010-08-01"}, "Namespace": {"AWS/RDS"}, "MetricName": {"FreeStorageSpace"}, "Dimensions.member.1.Name": {"DBInstanceIdentifier"}, "Dimensions.member.1.Value": {id},
		"StartTime": {now.AddDate(0, 0, -1).Format(time.RFC3339)}, "EndTime": {now.Format(time.RFC3339)}, "Period": {"86400"}, "Statistics.member.1": {"Average"},
	}, &out)
	if err != nil || len(out.Points) == 0 {
		return nil, err
	}
	free := out.Points[0].Average / (1 << 30)
	return &free, nil
}

// ---- What fills up ----

type capacityPoint struct {
	Day        time.Time
	Used, Size float64
}

type capacityForecast struct {
	Name   string  `json:"name"`
	UsedGB float64 `json:"used_gb"`
	SizeGB float64 `json:"size_gb"`
	Days   *int    `json:"days"`  // until it is full, when it goes on like this
	State  string  `json:"state"` // soon, later, steady, unknown
	Words  string  `json:"words"`
}

// forecastSpace draws a straight line through the days since the size last changed. The points are in order.
func forecastSpace(points []capacityPoint) capacityForecast {
	if len(points) == 0 {
		return capacityForecast{State: "unknown", Words: "No numbers yet."}
	}
	last := points[len(points)-1]
	out := capacityForecast{UsedGB: round2(last.Used), SizeGB: round2(last.Size), State: "unknown"}
	from := len(points) - 1
	for from > 0 && points[from-1].Size == last.Size {
		from--
	}
	points = points[from:]
	if len(points) < forecastNeedsDays {
		out.Words = fmt.Sprintf("A forecast needs %d days of numbers. We have %s.", forecastNeedsDays, countOf(len(points), "day", "days"))
		return out
	}
	n, sumX, sumY, sumXY, sumXX := float64(len(points)), 0.0, 0.0, 0.0, 0.0
	for _, p := range points {
		x := p.Day.Sub(points[0].Day).Hours() / 24
		sumX, sumY, sumXY, sumXX = sumX+x, sumY+p.Used, sumXY+x*p.Used, sumXX+x*x
	}
	below := n*sumXX - sumX*sumX
	if below == 0 {
		out.Words = "The numbers are all from one day."
		return out
	}
	perDay := (n*sumXY - sumX*sumY) / below
	left := last.Size - last.Used
	if perDay*365 < left {
		out.State, out.Words = "steady", "It will not fill up within a year, if it goes on like this."
		return out
	}
	days := max(0, int(left/perDay))
	out.Days, out.State = &days, "later"
	if days < 30 {
		out.State = "soon"
	}
	out.Words = fmt.Sprintf("Full in about %s, if it goes on like this. It grows by %.1f GB a week.", countOf(days, "day", "days"), perDay*7)
	return out
}

func listForecasts(projects []int) ([]capacityForecast, error) {
	points, names := map[string][]capacityPoint{}, map[string]string{}
	err := eachRow(`SELECT p.cloud_account_id::text || '|' || p.resource_id, r.display_name, p.day, p.used_gb, p.size_gb FROM capacity_points p
		JOIN cloud_accounts a ON a.id = p.cloud_account_id JOIN cloud_resources r ON r.cloud_account_ref = a.id AND r.resource_id = p.resource_id AND r.gone_at IS NULL
		WHERE a.project_id = ANY(string_to_array($1, ',')::int[]) AND p.day > CURRENT_DATE - 60 ORDER BY p.day`, []any{joinNumbers(projects)}, func(scan func(...any) error) error {
		key, name, p := "", "", capacityPoint{}
		if err := scan(&key, &name, &p.Day, &p.Used, &p.Size); err != nil {
			return err
		}
		points[key], names[key] = append(points[key], p), name
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := []capacityForecast{}
	for _, key := range sortedKeys(points) {
		one := forecastSpace(points[key])
		one.Name = names[key]
		out = append(out, one)
	}
	order := []string{"soon", "later", "unknown", "steady"}
	slices.SortStableFunc(out, func(a, b capacityForecast) int { return slices.Index(order, a.State) - slices.Index(order, b.State) })
	return out, nil
}

// ---- Restore tests ----

func saveRestoreTest(w http.ResponseWriter, r *http.Request, userID int) {
	if !devopsUserIsManager(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only a manager can record a restore test.", nil)
		return
	}
	var body struct {
		ResourceID int    `json:"resource_id"`
		TestedOn   string `json:"tested_on"`
		Worked     bool   `json:"worked"`
		Minutes    int    `json:"minutes"`
		Note       string `json:"note"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 20_000)).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	day, err := time.Parse(time.DateOnly, body.TestedOn)
	if err != nil || day.After(time.Now().UTC().AddDate(0, 0, 1)) || day.Before(time.Now().AddDate(-5, 0, 0)) {
		writeAPIError(w, r, http.StatusBadRequest, "Choose the day of the test. It can't be in the future.", nil)
		return
	}
	if body.Minutes < 1 || body.Minutes > 20_000 {
		writeAPIError(w, r, http.StatusBadRequest, "Say how many minutes the restore took.", nil)
		return
	}
	result, err := execContext(`INSERT INTO restore_tests (resource_ref, tested_on, worked, minutes, note, created_by)
		SELECT r.id, $2, $3, $4, $5, $6 FROM cloud_resources r JOIN cloud_accounts a ON a.id = r.cloud_account_ref WHERE r.id = $1 AND r.service_type = 'database' AND a.project_id = ANY(string_to_array($7, ',')::int[])`,
		body.ResourceID, body.TestedOn, body.Worked, body.Minutes, cutText(strings.TrimSpace(body.Note), 500), userID, joinNumbers(openProjectIDs(userID)))
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The test could not be saved.", err)
		return
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		writeAPIError(w, r, http.StatusNotFound, "This database was not found.", err)
		return
	}
	AppendAuditLog(&userID, "restore_test", "cloud_resource", strconv.Itoa(body.ResourceID), fmt.Sprintf("worked=%t minutes=%d day=%s", body.Worked, body.Minutes, body.TestedOn))
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}

// ---- Where the logs are ----

// logsAddress fills the search address of a project for one service and one time.
func logsAddress(pattern, service string, at time.Time) string {
	if pattern == "" {
		return ""
	}
	from, to := at.Add(-30*time.Minute).UTC(), at.Add(30*time.Minute).UTC()
	return strings.NewReplacer(
		"{service}", url.QueryEscape(service),
		"{from_ms}", strconv.FormatInt(from.UnixMilli(), 10), "{to_ms}", strconv.FormatInt(to.UnixMilli(), 10),
		"{from}", url.QueryEscape(from.Format(time.RFC3339)), "{to}", url.QueryEscape(to.Format(time.RFC3339)),
	).Replace(pattern)
}

func logPattern(project int) string {
	pattern := ""
	if DB == nil || project <= 0 || queryRowContext(`SELECT address FROM log_addresses WHERE project_id = $1`, project).Scan(&pattern) != nil {
		return ""
	}
	return pattern
}

// logAddressHandler: POST /api/devops/log-address sets the address for one project. An empty address removes it.
func logAddressHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if !devopsUserIsManager(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only a manager can set where the logs are.", nil)
		return
	}
	var body struct {
		ProjectID int    `json:"project_id"`
		Address   string `json:"address"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 10_000)).Decode(&body) != nil || !slices.Contains(openProjectIDs(userID), body.ProjectID) {
		writeAPIError(w, r, http.StatusNotFound, "This project was not found.", nil)
		return
	}
	address := strings.TrimSpace(body.Address)
	var err error
	if address == "" {
		_, err = execContext(`DELETE FROM log_addresses WHERE project_id = $1`, body.ProjectID)
	} else {
		parsed, parseErr := url.Parse(address)
		if parseErr != nil || parsed.Scheme != "https" || parsed.Host == "" || strings.ContainsAny(parsed.Host, "{}") || parsed.User != nil || len(address) > 2000 {
			writeAPIError(w, r, http.StatusBadRequest, "The address must start with https:// and hold no password.", nil)
			return
		}
		_, err = execContext(`INSERT INTO log_addresses (project_id, address, updated_by) VALUES ($1,$2,$3) ON CONFLICT (project_id) DO UPDATE SET address = $2, updated_by = $3, updated_at = CURRENT_TIMESTAMP`, body.ProjectID, address, userID)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The address could not be saved.", err)
		return
	}
	AppendAuditLog(&userID, "log_address_set", "project", strconv.Itoa(body.ProjectID), map[bool]string{true: "removed", false: "set"}[address == ""])
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}

// ---- Timers with two copies of the server ----

// onceEvery runs a timer that sends something. The database remembers the last run, so neither a second copy of the
// server nor a restart sends it again too early.
func onceEvery(name string, every time.Duration, run func()) {
	onOneInstance(name, func() {
		result, err := execContext(`INSERT INTO timer_runs (name, ran_at) VALUES ($1, CURRENT_TIMESTAMP) ON CONFLICT (name) DO UPDATE SET ran_at = CURRENT_TIMESTAMP
			WHERE timer_runs.ran_at <= CURRENT_TIMESTAMP - $2 * INTERVAL '1 second'`, name, int(every.Seconds()))
		if err != nil {
			log.Printf("[Timers] %s: %v", name, err)
			return
		}
		if n, err := result.RowsAffected(); err == nil && n > 0 {
			run()
		}
	})
}
