package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func TestSpaceForecastNeedsEnoughDays(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	line := func(days int, first, perDay, size float64) []capacityPoint {
		out := []capacityPoint{}
		for i := range days {
			out = append(out, capacityPoint{start.AddDate(0, 0, i), first + perDay*float64(i), size})
		}
		return out
	}
	if got := forecastSpace(line(13, 50, 1, 100)); got.State != "unknown" || got.Days != nil {
		t.Errorf("13 days: %+v", got)
	}
	if got := forecastSpace(line(20, 50, 1, 100)); got.State != "later" || got.Days == nil || *got.Days < 30 || *got.Days > 31 {
		t.Errorf("one GB a day with 31 GB left: %+v", got)
	}
	if got := forecastSpace(line(20, 70, 1, 100)); got.State != "soon" {
		t.Errorf("11 GB left: %+v", got)
	}
	for name, points := range map[string][]capacityPoint{"no growth": line(20, 50, 0, 100), "shrinks": line(20, 50, -1, 100)} {
		if got := forecastSpace(points); got.State != "steady" || got.Days != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	bigger := line(20, 50, 1, 100)
	bigger[19].Size = 200
	if got := forecastSpace(bigger); got.State != "unknown" {
		t.Errorf("a new size starts a new count: %+v", got)
	}
}

func TestOpenDoorsAreNotGuessed(t *testing.T) {
	rule := func(protocol string, from, to int32, address string) ec2types.IpPermission {
		return ec2types.IpPermission{IpProtocol: aws.String(protocol), FromPort: aws.Int32(from), ToPort: aws.Int32(to), IpRanges: []ec2types.IpRange{{CidrIp: aws.String(address)}}}
	}
	got := openToAll(ec2types.SecurityGroup{IpPermissions: []ec2types.IpPermission{rule("tcp", 443, 443, "0.0.0.0/0"), rule("tcp", 22, 22, "10.0.0.0/8"), rule("udp", 5000, 5010, "0.0.0.0/0"), rule("icmp", -1, -1, "0.0.0.0/0")}})
	if strings.Join(got, "|") != "443|5000 to 5010 (UDP)" {
		t.Error(got)
	}
	doors := map[string][]string{"a": {"22"}, "b": {}}
	if one := reachOf(true, []string{"a", "b"}, doors); one == nil || !one.Open || len(one.Ports) != 1 {
		t.Errorf("%+v", one)
	}
	if one := reachOf(false, []string{"a"}, nil); one == nil || one.Open {
		t.Errorf("no public address: %+v", one)
	}
	if reachOf(true, []string{"a"}, nil) != nil || reachOf(true, []string{"other"}, doors) != nil {
		t.Error("rules that could not be read must stay unknown")
	}
}

// fakeCloud answers for Azure, Google and GitLab.
func fakeCloud(t *testing.T, answers map[string]string) *[]string {
	t.Helper()
	asked := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		asked = append(asked, r.Method+" "+path)
		answer, ok := answers[r.Method+" "+path+"#"+r.URL.Query().Get("pageToken")+r.URL.Query().Get("page")]
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(strings.ReplaceAll(answer, "{{here}}", "http://"+r.Host)))
	}))
	t.Cleanup(server.Close)
	was := []string{azureSignIn, azureAPI, googleSignIn, googleAssetAPI, googleComputeAPI}
	azureSignIn, azureAPI, googleSignIn, googleAssetAPI, googleComputeAPI = server.URL, server.URL, server.URL+"/token", server.URL, server.URL
	t.Cleanup(func() {
		azureSignIn, azureAPI, googleSignIn, googleAssetAPI, googleComputeAPI = was[0], was[1], was[2], was[3], was[4]
	})
	t.Setenv("GITLAB_URL", server.URL)
	return &asked
}

const practiceSubscription = "11111111-2222-3333-4444-555555555555"

func TestAzureUsesTheSameScreens(t *testing.T) {
	fakeCloud(t, map[string]string{
		"POST /" + practiceSubscription + "/oauth2/v2.0/token#": `{"access_token":"t"}`,
		"GET /subscriptions/" + practiceSubscription + "/resources#": `{"value":[{"id":"/vm/1","name":"web","type":"Microsoft.Compute/virtualMachines","location":"westeurope","tags":{"owner":"shop","env":"prod"}},
			{"id":"/x","name":"rule","type":"Microsoft.Network/networkSecurityGroups","location":"westeurope"}],"nextLink":"{{here}}/subscriptions/` + practiceSubscription + `/resources?page=2"}`,
		"GET /subscriptions/" + practiceSubscription + "/resources#2":                                    `{"value":[{"id":"/db/1","name":"main","type":"Microsoft.DBforPostgreSQL/flexibleServers","location":"northeurope"}]}`,
		"POST /subscriptions/" + practiceSubscription + "/providers/Microsoft.CostManagement/query#":     `{"properties":{"columns":[{"name":"Cost"},{"name":"UsageDate"},{"name":"ServiceName"},{"name":"Currency"}],"rows":[[12.5,20261220,"Virtual Machines","EUR"]]}}`,
		"GET /subscriptions/" + practiceSubscription + "/providers/Microsoft.Compute/disks#":             `{"value":[]}`,
		"GET /subscriptions/" + practiceSubscription + "/providers/Microsoft.Network/publicIPAddresses#": `{"value":[]}`,
		"GET /subscriptions/" + practiceSubscription + "/providers/Microsoft.Compute/virtualMachines#":   `{"value":[{"id":"/VM/1","properties":{"instanceView":{"statuses":[{"code":"PowerState/stopped"}]}}}]}`,
	})
	t.Setenv("PRACTICE_AZURE", `{"tenant_id":"`+practiceSubscription+`","client_id":"a","client_secret":"b"}`)
	creds := &cloudAccountCredentials{AuthMode: "static_ref", SecretRef: "PRACTICE_AZURE"}
	client, err := azureClient(context.Background(), creds)
	if err != nil {
		t.Fatal(err)
	}
	facts, err := readAzure(context.Background(), client, practiceSubscription)
	if err != nil || len(facts.Problems) != 0 {
		t.Fatalf("%v %v", err, facts.Problems)
	}
	items := facts.resources()
	if len(items) != 2 || items[0].Kind != "server" || ownerOf(items[0].Tags) != "shop" || items[1].Kind != "database" || items[1].Facts["backup_days"] != "" {
		t.Errorf("%+v", items)
	}
	if items[0].State != "stopped" || len(findSavings(facts, time.Now())) != 1 {
		t.Errorf("a stopped server still costs money: %+v", items[0])
	}
	if len(facts.Bill) != 1 || facts.Bill[0].Day != "2026-12-20" || facts.Bill[0].Amount != 12.5 || facts.Currency != "EUR" {
		t.Errorf("%+v %s", facts.Bill, facts.Currency)
	}
	if err := testOtherCloud("azure", practiceSubscription, creds); err != nil {
		t.Error(err)
	}
	t.Setenv("PRACTICE_AZURE", "not json")
	if _, err := azureClient(context.Background(), creds); err == nil || strings.Contains(err.Error(), "not json") {
		t.Errorf("a wrong key: %v", err)
	}
	if _, err := azureClient(context.Background(), &cloudAccountCredentials{AuthMode: "assume_role"}); err == nil {
		t.Error("access without a key can't read")
	}
}

func TestAzureNeverFollowsAnotherAddress(t *testing.T) {
	fakeCloud(t, map[string]string{
		"GET /subscriptions/" + practiceSubscription + "/resources#": `{"value":[],"nextLink":"https://attacker.example/steal"}`,
	})
	facts, err := readAzure(context.Background(), http.DefaultClient, practiceSubscription)
	if err != nil || len(facts.Problems) != 5 || !strings.Contains(facts.Problems[0], "unknown address") {
		t.Errorf("%v %v", err, facts.Problems)
	}
}

func TestGoogleUsesTheSameScreens(t *testing.T) {
	fakeCloud(t, map[string]string{
		"POST /token#": `{"access_token":"t","token_type":"Bearer","expires_in":3600}`,
		"GET /v1/projects/shop-prod:searchAllResources#":           `{"results":[{"name":"//compute/web","assetType":"compute.googleapis.com/Instance","displayName":"web","location":"europe-west1","state":"RUNNING","labels":{"team":"shop"}}],"nextPageToken":"next"}`,
		"GET /v1/projects/shop-prod:searchAllResources#next":       `{"results":[{"name":"//sql/main","assetType":"sqladmin.googleapis.com/Instance","location":"europe-west1"},{"name":"//iam/x","assetType":"iam.googleapis.com/Role"}]}`,
		"GET /compute/v1/projects/shop-prod/aggregated/disks#":     `{"items":{"zones/a":{"disks":[]}}}`,
		"GET /compute/v1/projects/shop-prod/aggregated/addresses#": `{"items":{"global":{"warning":{}}}}`,
	})
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]string{"client_email": "read@shop-prod.iam.gserviceaccount.com", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})), "token_uri": "https://attacker.example"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PRACTICE_GOOGLE", string(raw))
	client, _, err := googleClient(context.Background(), &cloudAccountCredentials{AuthMode: "static_ref", SecretRef: "PRACTICE_GOOGLE"})
	if err != nil {
		t.Fatal(err)
	}
	facts, err := readGoogle(context.Background(), client, "shop-prod", "")
	if err != nil || len(facts.Problems) != 0 || len(facts.Others) != 2 || facts.Others[0].State != "running" || facts.Others[1].Name != "main" || facts.Others[1].Kind != "database" {
		t.Errorf("%v %+v", err, facts)
	}
}

func TestGitLabBuildsAreRead(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "practice")
	project := "/api/v4/projects/group%2Fpart%2Fshop"
	asked := fakeCloud(t, map[string]string{
		"GET " + project + "/pipelines#":        `[{"id":7,"ref":"main","sha":"abc","status":"failed","created_at":"2026-12-20T10:00:00Z","updated_at":"2026-12-20T10:12:00Z","web_url":"https://gitlab.com/x"},{"id":6,"ref":"main","sha":"abd","status":"manual","created_at":"2026-12-20T09:00:00Z","updated_at":"2026-12-20T09:01:00Z"}]`,
		"GET " + project + "/pipelines/7/jobs#": `[{"id":1,"name":"lint","allow_failure":true},{"id":2,"name":"test","stage":"check","web_url":"https://gitlab.com/j"}]`,
		"GET " + project + "/jobs/2/trace#":     "npm ERR! Cannot find module 'left-pad'",
	})
	repo := checkRepository{Provider: "gitlab", Name: "group/part/shop"}
	runs, err := buildsOf(context.Background(), repo)
	if err != nil || len(runs) != 2 || runs[0].Result != "failure" || runs[0].Minutes != 12 || runs[1].Result != "running" || runs[1].Minutes != 0 {
		t.Fatalf("%v %+v", err, runs)
	}
	step, err := failedStepOf(context.Background(), repo, 7)
	if err != nil || step.Job != "test" || !strings.Contains(step.Log, "left-pad") {
		t.Errorf("%v %+v", err, step)
	}
	if !slices.Contains(*asked, "GET "+project+"/jobs/2/trace") {
		t.Error(*asked)
	}
}

func TestStartedByAPersonIsRecognised(t *testing.T) {
	for text, want := range map[string]bool{"on:\n  workflow_dispatch:\n": true, "on: [push, workflow_dispatch]\n": true, "on: workflow_dispatch\n": true, "on:\n  push:\n# workflow_dispatch later\n": false} {
		if startedByAPerson.MatchString(text) != want {
			t.Errorf("%q", text)
		}
	}
	for text, want := range map[string]bool{"Deploy Prod": true, "run: kubectl apply": true, "npm publish": true, "npm test": false, "product tests": false} {
		if releaseWords.MatchString(text) != want {
			t.Errorf("%q", text)
		}
	}
}

func TestLogAddressIsFilledSafely(t *testing.T) {
	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	got := logsAddress("https://logs.example.com/?q={service}&from={from}&to={to_ms}", "shop api&x=1", at)
	if got != "https://logs.example.com/?q=shop+api%26x%3D1&from=2026-12-26T11%3A30%3A00Z&to=1798288200000" {
		t.Error(got)
	}
	if logsAddress("", "shop", at) != "" {
		t.Error("no address means no link")
	}
}

func TestDraftTestIsChecked(t *testing.T) {
	good := draftTest{Test: "test('x')", Runs: "npm test -- x.test.js"}
	if err := checkDraftTest(&good); err != nil {
		t.Error(err)
	}
	for _, runs := range []string{"", "npm test; rm -rf x", "npm test | sh", "a\nb"} {
		if checkDraftTest(&draftTest{Test: "x", Runs: runs}) == nil {
			t.Errorf("%q", runs)
		}
	}
}

func TestMorePartsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "more_parts")
	person := addPerson(t, "more.boss", "more-boss-pass-1", "admin")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('More shop', 'MORESHOP') RETURNING id`)
	account := readOne[int](t, `INSERT INTO cloud_accounts (provider, account_id, display_name, project_id, status) VALUES ('aws', '1', 'Shop', $1, 'connected') RETURNING id`, project)
	at := time.Now().UTC()
	for day := range 15 {
		facts := cloudFacts{Account: "1", Currency: "USD", Regions: []string{"eu-west-1"}, Others: []cloudPlainResource{{ID: "arn:db", Name: "main", Kind: "database", Region: "eu-west-1", Tags: map[string]string{"opstrellis:backup-days": "7"}, Network: "vpc-1", Reach: &cloudReach{Open: true, Ports: []string{"5432"}}, UsedGB: 50 + float64(day), SizeGB: 70}}}
		if err := saveCloudFacts(account, facts, at.AddDate(0, 0, day-14)); err != nil {
			t.Fatal(err)
		}
	}
	space, err := listForecasts([]int{project})
	if err != nil || len(space) != 1 || space[0].State != "soon" || space[0].Name != "main" || *space[0].Days != 6 {
		t.Fatalf("%v %+v", err, space)
	}
	_, loose, err := loadServiceMap([]int{project})
	if err != nil || len(loose) != 1 || loose[0].Network != "vpc-1" || loose[0].Reach == nil || !loose[0].Reach.Open || loose[0].Restored != nil {
		t.Fatalf("%v %+v", err, loose)
	}
	send := func(handler http.HandlerFunc, path, body string) *httptest.ResponseRecorder {
		token, err := signSessionToken(person)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	ask := func(day string, worked string) int {
		return send(serviceMapHandler, "/api/devops/service-map/restore-tests", `{"resource_id":`+strconv.Itoa(loose[0].ID)+`,"tested_on":"`+day+`","worked":`+worked+`,"minutes":12}`).Code
	}
	if code := ask(at.AddDate(0, 0, 5).Format(time.DateOnly), "true"); code != http.StatusBadRequest {
		t.Errorf("a test in the future: %d", code)
	}
	if code := ask(at.AddDate(0, 0, -3).Format(time.DateOnly), "true"); code != http.StatusOK {
		t.Fatalf("a restore test: %d", code)
	}
	fact := func() string {
		for _, c := range listAuditControls() {
			if c.ID == "restore_tests" {
				return c.State
			}
		}
		return ""
	}
	if fact() != controlProven {
		t.Error("a passed restore test counts")
	}
	if ask(at.Format(time.DateOnly), "false") != http.StatusOK || fact() != controlGap {
		t.Error("a later failed test is a gap")
	}
	if w := send(logAddressHandler, "/api/devops/log-address", `{"project_id":`+strconv.Itoa(project)+`,"address":"http://logs.example.com"}`); w.Code != http.StatusBadRequest {
		t.Errorf("an address without https: %d", w.Code)
	}
	if w := send(logAddressHandler, "/api/devops/log-address", `{"project_id":`+strconv.Itoa(project)+`,"address":"https://logs.example.com/{service}"}`); w.Code != http.StatusOK || logPattern(project) == "" {
		t.Errorf("%d %s", w.Code, w.Body)
	}

	// A build that may release needs an approved change, and nothing is sent without one.
	sent := 0
	wasList, wasSend := readStartable, sendStart
	readStartable = func(context.Context, checkRepository) ([]startableBuild, string, error) {
		return []startableBuild{{ID: 1, Name: "Deploy", Release: true}, {ID: 2, Name: "Tests"}}, "main", nil
	}
	sendStart = func(context.Context, checkRepository, int64, string) error { sent++; return nil }
	t.Cleanup(func() { readStartable, sendStart = wasList, wasSend })
	repo := checkRepository{ID: 1, ProjectID: project, Name: "o/shop", Provider: "github"}
	start := func(body string) int {
		w := httptest.NewRecorder()
		startBuild(context.Background(), w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), person, repo)
		return w.Code
	}
	if code := start(`{"workflow":1,"change":"CHG-NONE"}`); code != http.StatusConflict || sent != 0 {
		t.Errorf("a release without an approved change: %d, sent %d", code, sent)
	}
	if code := start(`{"workflow":2}`); code != http.StatusOK || sent != 1 {
		t.Errorf("tests only: %d, sent %d", code, sent)
	}
	mustExec(t, `INSERT INTO change_requests (change_number, title, project_id, environment, status, cab_approved_by, repo, sha) VALUES ('CHG-77', 'x', $1, 'prod', 'approved', $2, 'o/shop', 'abc')`, project, person)
	if code := start(`{"workflow":1,"change":"chg-77"}`); code != http.StatusOK || sent != 2 {
		t.Errorf("with an approved change: %d, sent %d", code, sent)
	}

	// The last day is over: no sign-in.
	mustExec(t, `UPDATE users SET leaves_on = CURRENT_DATE WHERE id = $1`, person)
	forgetPersonState(person)
	if _, err := personMayAct(person); err != nil {
		t.Errorf("the last day still counts: %v", err)
	}
	mustExec(t, `UPDATE users SET leaves_on = CURRENT_DATE - 1 WHERE id = $1`, person)
	forgetPersonState(person)
	if _, err := personMayAct(person); err == nil {
		t.Error("a person who left can still act")
	}

	ran := 0
	for range 3 {
		onceEvery("practice timer", time.Hour, func() { ran++ })
	}
	if ran != 1 {
		t.Errorf("a timer ran %d times in one hour", ran)
	}
}
