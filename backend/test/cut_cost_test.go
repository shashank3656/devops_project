package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func billFor(now time.Time, days int, lines map[string][3]float64) []billDay {
	out := []billDay{}
	for i := 0; i < days; i++ {
		day := now.AddDate(0, 0, -i-1).Format(time.DateOnly)
		for usage, v := range lines { // amount and quantity a day
			out = append(out, billDay{Day: day, Service: "Amazon Elastic Compute Cloud", Usage: usage, Amount: v[0], Quantity: v[1]})
		}
	}
	return out
}

func ptr[T any](v T) *T { return &v }

func TestSavingsComeFromTheBill(t *testing.T) {
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	old := now.AddDate(-1, 0, 0)
	facts := cloudFacts{Currency: "USD", Bill: billFor(now, 40, map[string][3]float64{
		"USE2-BoxUsage:m5.large": {4.8, 48}, "USE2-EBS:VolumeUsage.gp2": {1, 10}, "USE2-EBS:VolumeUsage.gp3": {.8, 10}, "USE2-PublicIPv4:IdleAddress": {.12, 24},
		"USE2-AmazonEKS-Hours:extendedSupport": {12, 24}, "USE2-DataTransfer-Out-Bytes": {5, 60},
	}),
		Instances: []cloudInstance{
			{ID: "i-idle", Type: "m5.large", Region: "us-east-2", State: "running", AverageCPU: ptr(.5), HighestCPU: ptr(2.0)},
			{ID: "i-big", Type: "m5.large", Region: "us-east-2", State: "running", AverageCPU: ptr(6.0), HighestCPU: ptr(22.0), Tags: map[string]string{"Env": "Staging", "owner": "Payments"}},
			{ID: "i-busy", Type: "m5.large", Region: "us-east-2", State: "running", AverageCPU: ptr(60.0), HighestCPU: ptr(95.0)},
			{ID: "i-unknown", Type: "m5.large", Region: "us-east-2", State: "running"},
			{ID: "i-off", Type: "m5.large", Region: "us-east-2", State: "stopped", Stopped: now.AddDate(0, -3, 0), Disks: []string{"vol-off"}},
		},
		Volumes: []cloudVolume{
			{ID: "vol-free", Type: "gp3", Region: "us-east-2", SizeGB: 100, Created: old}, {ID: "vol-new", Type: "gp3", Region: "us-east-2", SizeGB: 100, Created: now},
			{ID: "vol-old-type", Type: "gp2", Region: "us-east-2", SizeGB: 100, Created: old, Instance: "i-busy"}, {ID: "vol-off", Type: "gp3", Region: "us-east-2", SizeGB: 50, Created: old, Instance: "i-off"},
			{ID: "vol-elsewhere", Type: "gp3", Region: "eu-west-1", SizeGB: 100, Created: old},
		},
		Snapshots: []cloudSnapshot{
			{ID: "snap-old", Volume: "vol-1", Region: "us-east-2", Started: old}, {ID: "snap-newer", Volume: "vol-1", Region: "us-east-2", Started: old.AddDate(0, 1, 0)},
			{ID: "snap-only", Volume: "vol-2", Region: "us-east-2", Started: old}, {ID: "snap-image", Volume: "vol-1", Region: "us-east-2", Started: old, UsedByImage: true},
		},
		Others: []cloudPlainResource{{ID: "eip-1", Name: "192.0.2.1", Kind: "address", Region: "us-east-2", Idle: ptr(true)}, {ID: "eip-2", Kind: "address", Region: "us-east-2", Idle: ptr(false)}, {ID: "nat-1", Kind: "nat", Region: "us-east-2"}},
	}
	got := map[string]foundSaving{}
	for _, s := range findSavings(facts, now) {
		got[s.Kind+" "+s.Resource] = s
		if s.Steps == "" || s.Undo == "" || s.Risk == "" || s.Counted == "" {
			t.Errorf("%s has no steps, way back, risk or count", s.Title)
		}
	}
	for key, want := range map[string]float64{
		"idle server i-idle": 73, "oversized server i-big": 36.5, "runs at night i-big": 73 * 108.0 / 168, "unused disk vol-free": 8, "older disk type vol-old-type": 2, "stopped server i-off": 4,
		"unused address eip-1": 3.65, "old version fee bill:USE2-AmazonEKS-Hours:extendedSupport": 12 * daysInMonth,
	} {
		if s, ok := got[key]; !ok || s.Monthly == nil || math.Abs(*s.Monthly-want) > .02 {
			t.Errorf("%s: %+v, want %.2f", key, s.Monthly, want)
		}
	}
	for _, key := range []string{"unused disk vol-elsewhere", "old snapshot snap-old", "steady use bill:USE2-BoxUsage:m5.large", "data transfer bill:data-transfer"} {
		if s, ok := got[key]; !ok || s.Monthly != nil {
			t.Errorf("%s must be found with an unknown amount: %+v", key, s)
		}
	}
	// The last backup, new disks, busy servers and things without facts are never offered.
	if len(got) != 12 {
		t.Errorf("found %d: %v", len(got), sortedKeys(got))
	}
	if s := got["oversized server i-big"]; s.Environment != "staging" || s.Owner != "Payments" || !strings.Contains(s.Code, "m5.medium") {
		t.Errorf("%+v", s)
	}
}

func TestASavingIsProvenOnlyByTheBill(t *testing.T) {
	now, changed := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	bill := []billDay{}
	for day := changed.AddDate(0, 0, -20); day.Before(now); day = day.AddDate(0, 0, 1) {
		bill = append(bill, billDay{Day: day.Format(time.DateOnly), Usage: "other", Amount: 1})
		if day.Before(changed) {
			bill = append(bill, billDay{Day: day.Format(time.DateOnly), Usage: "disk", Amount: 2})
		}
	}
	if got := provenSaving(bill, "disk", ptr(100.0), changed, now, false); got.Monthly == nil || *got.Monthly != 60.8 {
		t.Errorf("%+v", got)
	}
	if got := provenSaving(bill, "disk", ptr(10.0), changed, now, false); got.Monthly == nil || *got.Monthly != 10 {
		t.Errorf("only the expected part counts: %+v", got)
	}
	for name, got := range map[string]savingProof{
		"same bill": provenSaving(bill, "other", ptr(10.0), changed, now, false), "still there": provenSaving(bill, "disk", ptr(10.0), changed, now, true),
		"too early": provenSaving(bill, "disk", ptr(10.0), now.AddDate(0, 0, -5), now, false), "no line": provenSaving(bill, "", nil, changed, now, false),
	} {
		if got.Monthly != nil || got.Words == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestBillSummary(t *testing.T) {
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	lines := billFor(now, 40, map[string][3]float64{"a": {10, 1}})
	for i := range lines {
		if lines[i].Day == "2026-11-17" {
			lines[i].Amount = 40
		}
	}
	got := summarizeBill(lines, "USD", now)
	if !got.Known || got.To != "2026-11-17" || got.Total != 330 || len(got.Rises) != 1 || got.Rises[0].Usual != 10 {
		t.Errorf("%+v", got)
	}
	if got.Forecast == nil || *got.Forecast < 320 || *got.Forecast > 390 {
		t.Errorf("forecast %v", got.Forecast)
	}
	if empty := summarizeBill(nil, "USD", now); empty.Known || empty.Forecast != nil {
		t.Errorf("no bill must stay unknown: %+v", empty)
	}
	items := []savingView{{AccountID: 1, Resource: "i-1", State: "found", Monthly: ptr(30.0)}, {AccountID: 1, Resource: "i-1", State: "found", Monthly: ptr(50.0)}, {AccountID: 1, Resource: "i-2", State: "dismissed", Monthly: ptr(9.0)}, {AccountID: 1, Resource: "i-3", State: "found"}}
	if sum := bestSavings(items, possibleSaving); sum != 50 {
		t.Errorf("one server counts once: %v", sum)
	}
}

func TestTheModelNeverInventsAnAmount(t *testing.T) {
	facts := `{"last_30_days":2140.5,"services":[{"name":"EC2","amount":1200}]}`
	for answer, ok := range map[string]bool{"You paid 2,140.50 USD, and EC2 was 1200.": true, "You can save 900 USD.": false, "EC2 went up a lot.": true} {
		if err := onlyKnownNumbers(answer, facts); (err == nil) != ok {
			t.Errorf("%q: %v", answer, err)
		}
	}
}

func TestReadAWSAnswers(t *testing.T) {
	days, next, unit, err := parseAWSBill([]byte(`{"NextPageToken":"n","ResultsByTime":[{"TimePeriod":{"Start":"2026-11-01"},"Groups":[{"Keys":["Amazon RDS","USE2-x"],"Metrics":{"UnblendedCost":{"Amount":"1.5","Unit":"USD"},"UsageQuantity":{"Amount":"3","Unit":"N/A"}}}]}]}`))
	if err != nil || next != "n" || unit != "USD" || len(days) != 1 || days[0] != (billDay{"2026-11-01", "Amazon RDS", "USE2-x", 1.5, 3}) {
		t.Errorf("%+v %v", days, err)
	}
	if _, _, _, err := parseAWSBill([]byte(`{"ResultsByTime":[{"Groups":[{"Keys":["a","b"],"Metrics":{}}]}]}`)); err == nil {
		t.Error("a line without an amount must not count as zero")
	}
	if at := stoppedAt("User initiated (2026-10-02 08:11:00 GMT)"); at.Format(time.DateTime) != "2026-10-02 08:11:00" {
		t.Error(at)
	}
}

func TestCutMyCloudCostAgainstPostgres(t *testing.T) {
	useFullSchema(t, "cut_cost")
	first, second := addPerson(t, "cost.one", "cost-one-pass-1", "devops"), addPerson(t, "cost.two", "cost-two-pass-1", "devops")
	outsider := addPerson(t, "cost.out", "cost-out-pass-1", "devops")
	project := readOne[int](t, `INSERT INTO projects (name, code) VALUES ('Cost shop', 'COSTSHOP') RETURNING id`)
	// One team opens the DevOps pages, and the other one opens the project.
	staff := readOne[int](t, `INSERT INTO teams (name, slug, team_type) VALUES ('Cost team', 'cost-team', 'devops') RETURNING id`)
	team := readOne[int](t, `INSERT INTO teams (name, slug) VALUES ('Cost people', 'cost-people') RETURNING id`)
	mustExec(t, `INSERT INTO team_members (team_id, user_id) VALUES ($1,$3), ($1,$4), ($2,$3), ($2,$4)`, team, staff, first, second)
	mustExec(t, `INSERT INTO project_team_access (project_id, team_id) VALUES ($1,$2)`, project, team)
	account := readOne[int](t, `INSERT INTO cloud_accounts (provider, account_id, display_name, team_slug, project_id, status) VALUES ('aws', '210987654321', 'Shop', 'cost-team', $1, 'connected') RETURNING id`, project)
	now := time.Now().UTC()
	before := readCloudAccount
	t.Cleanup(func() { readCloudAccount = before })
	volumes := []cloudVolume{{ID: "vol-1", Type: "gp3", Region: "us-east-1", SizeGB: 100, Created: now.AddDate(-1, 0, 0), Tags: map[string]string{"owner": "Shop team"}}}
	bill := billFor(now, 45, map[string][3]float64{"EBS:VolumeUsage.gp3": {.8, 10}, "BoxUsage:t3.small": {.5, 24}})
	readCloudAccount = func(context.Context, int) (cloudFacts, error) {
		return cloudFacts{Account: "210987654321", Currency: "USD", Bill: bill, Volumes: volumes, Regions: []string{"us-east-1"}}, nil
	}
	call := func(person int, method, path string, body any) (int, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		token, err := signSessionToken(person)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		costAPIHandler(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if status, _ := call(outsider, http.MethodPost, "/api/cost/cut/read", map[string]any{"account_id": account, "now": true}); status != http.StatusNotFound {
		t.Fatalf("an outsider started a read: %d", status)
	}
	if status, body := call(first, http.MethodPost, "/api/cost/cut/read", map[string]any{"account_id": account, "now": true, "daily": true}); status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	readNextCloudAccount()
	status, page := call(first, http.MethodGet, "/api/cost/cut", nil)
	savings, _ := page["savings"].([]any)
	if status != http.StatusOK || len(savings) != 1 || page["possible_monthly"].(float64) != 8 {
		t.Fatalf("%d %v", status, page)
	}
	if status, page := call(outsider, http.MethodGet, "/api/cost/cut", nil); status == http.StatusOK && len(page["savings"].([]any)) != 0 {
		t.Fatal("an outsider sees savings")
	}
	path := "/api/cost/cut/savings/" + strconv.Itoa(int(savings[0].(map[string]any)["id"].(float64)))
	step := func(person int, action string, want int) {
		t.Helper()
		if status, body := call(person, http.MethodPost, path, map[string]any{"action": action}); status != want {
			t.Fatalf("%s: %d %v, want %d", action, status, body, want)
		}
	}
	step(first, "changed", http.StatusConflict)
	step(first, "plan", http.StatusOK)
	step(first, "approve", http.StatusForbidden)
	step(second, "approve", http.StatusOK)
	step(first, "changed", http.StatusOK)
	// Twelve days later the disk is gone from the list and from the bill.
	mustExec(t, `UPDATE cloud_savings SET changed_at = $1`, now.AddDate(0, 0, -15))
	volumes = nil
	kept := bill[:0:0]
	for _, line := range bill {
		if !strings.HasPrefix(line.Usage, "EBS") || line.Day < now.AddDate(0, 0, -15).Format(time.DateOnly) {
			kept = append(kept, line)
		} else {
			line.Amount = 0
			kept = append(kept, line)
		}
	}
	bill = kept
	if _, body := call(first, http.MethodPost, "/api/cost/cut/read", map[string]any{"account_id": account, "now": true}); body["status"] != "ok" {
		t.Fatal(body)
	}
	readNextCloudAccount()
	if state := readOne[string](t, `SELECT state FROM cloud_savings`); state != "proven" {
		t.Fatalf("%s: %s", state, readOne[string](t, `SELECT proof FROM cloud_savings`))
	}
	if gone := readOne[int](t, `SELECT COUNT(*) FROM cloud_resources WHERE cloud_account_ref = $1 AND gone_at IS NOT NULL`, account); gone != 1 {
		t.Errorf("the removed disk is still on the map: %d", gone)
	}
}
