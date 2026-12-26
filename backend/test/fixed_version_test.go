package main

import (
	"strings"
	"testing"
)

func TestTheFixIsInTheVersionLineInUse(t *testing.T) {
	body := []byte(`{"vulns":[{"id":"GHSA-aaaa-bbbb-cccc","summary":"weak","affected":[
		{"package":{"ecosystem":"npm","name":"vite"},"ranges":[{"type":"SEMVER","events":[{"introduced":"8.0.0"},{"fixed":"8.3.7"}]}]},
		{"package":{"ecosystem":"npm","name":"vite"},"ranges":[{"type":"GIT","events":[{"introduced":"0"},{"fixed":"abc123"}]},{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"5.7.3"},{"introduced":"6.0.0"},{"fixed":"6.4.6"},{"introduced":"7.0.0"},{"last_affected":"7.2.0"}]}]}]}]}`)
	got := parseOSVQuery(body, "npm", "vite")
	if len(got) != 1 || len(got[0].Ranges) != 4 {
		t.Fatalf("one range for each version line: %+v", got)
	}
	for version, want := range map[string]string{"6.4.3": "6.4.6", "5.1.0": "5.7.3", "8.1.0": "8.3.7", "7.1.0": ""} {
		component := vulnComponent{Ecosystem: "npm", PackageName: "vite", Version: version, Path: "package-lock.json", Resolved: true}
		if match := osvRecordToMatch(component, got[0]); match.FirstFixed != want || match.Recommended != want {
			t.Errorf("%s from the public list: %q, want %q", version, match.FirstFixed, want)
		}
		if saved := correlateInventory([]vulnComponent{component}, got); len(saved) != 1 || saved[0].FirstFixed != want {
			t.Errorf("%s from the saved list: %+v, want %q", version, saved, want)
		}
	}
	for _, safe := range []string{"5.7.3", "6.4.6", "7.2.1", "8.3.7"} {
		if saved := correlateInventory([]vulnComponent{{Ecosystem: "npm", PackageName: "vite", Version: safe, Resolved: true}}, got); len(saved) != 0 {
			t.Errorf("%s is safe but was reported: %+v", safe, saved)
		}
	}
	unknown := vulnComponent{Ecosystem: "npm", PackageName: "vite"}
	if fixed := fixedVersionFor(unknown, got[0]); fixed != "" {
		t.Errorf("a fix without knowing the version in use: %q", fixed)
	}
}

func TestAPackageForDevelopmentIsNotRankedAsAttacked(t *testing.T) {
	items := []problemView{
		{ID: 1, Status: vulnLifeOpen, Severity: "critical", Attacked: true, DevOnly: true, Live: "unknown"},
		{ID: 2, Status: vulnLifeOpen, Severity: "high", Attacked: true, Live: "yes"},
	}
	rankProblems(items)
	if items[0].ID != 2 || !strings.Contains(strings.Join(items[1].Reasons, ". "), "only used to develop") {
		t.Errorf("%+v", items)
	}
}

func TestAnUnfinishedScanCallsNothingGoneAgainstPostgres(t *testing.T) {
	useFullSchema(t, "scan_diff_test")
	repo := readOne[int](t, `INSERT INTO vuln_repositories (provider, owner, name, branch) VALUES ('github','acme','shop','main') RETURNING id`)
	job := func(state string) int {
		return readOne[int](t, `INSERT INTO vuln_scan_jobs (repo_id, state) VALUES ($1,$2) RETURNING id`, repo, state)
	}
	before := job("partial")
	advisory := readOne[int](t, `INSERT INTO vuln_advisories (canonical_id, title, severity) VALUES ('CVE-2026-1','weak','high') RETURNING id`)
	mustExec(t, `INSERT INTO vuln_findings (repo_id, advisory_id, canonical_id, ecosystem, package_name, last_scan_id, dev) VALUES ($1,$2,'CVE-2026-1','npm','vite',$3,TRUE)`, repo, advisory, before)
	for state, gone := range map[string]int{"queued": 0, "running": 0, "failed": 0, "cancelled": 0, "partial": 1, "succeeded": 1} {
		now := job(state)
		diff := diffVulnScan(now)
		if len(diff.Gone) != gone || diff.Ready != (gone == 1) {
			t.Errorf("%s: %+v", state, diff)
		}
		mustExec(t, `DELETE FROM vuln_scan_jobs WHERE id = $1`, now)
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM vuln_findings WHERE lifecycle = 'open'`); n != 1 {
		t.Errorf("open findings: %d", n)
	}
}
