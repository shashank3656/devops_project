package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestAPackageProblemClosesOnlyWithProof(t *testing.T) {
	crypto := func(version, file string) vulnComponent {
		return vulnComponent{Ecosystem: "go", PackageName: "golang.org/x/crypto", Version: version, Path: file, ModulePath: "backend", Resolved: true}
	}
	other := vulnComponent{Ecosystem: "go", PackageName: "example.com/other", Version: "1.0.0", Path: "backend/go.mod", ModulePath: "backend", Resolved: true}
	open := openPackage{ID: 1, Module: "backend", Ecosystem: "go", Package: "golang.org/x/crypto", Version: "0.49.0", Path: "backend/go.mod", Rule: "CVE-1"}
	unpinned := crypto("0.62.0", "backend/go.mod")
	unpinned.Resolved = false
	for name, c := range map[string]struct {
		read    vulnParsedInventory
		matches []vulnMatch
		want    string
	}{
		"updated":             {vulnParsedInventory{Components: []vulnComponent{crypto("0.62.0", "backend/go.mod")}}, nil, "The package was updated from 0.49.0 to 0.62.0"},
		"removed":             {vulnParsedInventory{Components: []vulnComponent{other}}, nil, "The package is no longer used"},
		"same version":        {vulnParsedInventory{Components: []vulnComponent{crypto("0.49.0", "backend/go.mod")}}, nil, ""},
		"old version remains": {vulnParsedInventory{Components: []vulnComponent{crypto("0.62.0", "backend/go.mod"), crypto("0.49.0", "backend/go.mod")}}, nil, ""},
		"new version is weak": {vulnParsedInventory{Components: []vulnComponent{crypto("0.50.0", "backend/go.mod")}}, []vulnMatch{{Component: crypto("0.50.0", "backend/go.mod"), CanonicalID: "CVE-1"}}, ""},
		"file not read":       {vulnParsedInventory{}, nil, ""},
		"file read in part":   {vulnParsedInventory{Components: []vulnComponent{other}, Coverage: []vulnCoverageGap{{Path: "backend/go.mod"}}}, nil, ""},
		"version not known":   {vulnParsedInventory{Components: []vulnComponent{unpinned}}, nil, ""},
	} {
		if got := packageGone(open, &c.read, c.matches); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestAScanClosesUpdatedPackagesAgainstPostgres(t *testing.T) {
	useFullSchema(t, "package_gone_test")
	before := postVulnFeed
	defer func() { postVulnFeed = before }()
	answers := true
	postVulnFeed = func(address string, payload any) ([]byte, error) {
		if !answers {
			return nil, errors.New("no answer")
		}
		if strings.HasSuffix(address, "/query") {
			return []byte(`{"vulns":[{"id":"GHSA-aaaa-bbbb-cccc","summary":"weak","affected":[{"package":{"ecosystem":"Go","name":"example.com/lib"},"ranges":[{"events":[{"introduced":"0"},{"fixed":"1.1.0"}]}]}]}]}`), nil
		}
		results := []map[string]any{}
		for _, q := range payload.(map[string]any)["queries"].([]map[string]any) {
			one := map[string]any{}
			if q["version"] == "1.0.0" {
				one["vulns"] = []map[string]string{{"id": "GHSA-aaaa-bbbb-cccc"}}
			}
			results = append(results, one)
		}
		return json.Marshal(map[string]any{"results": results})
	}
	repo := readOne[int](t, `INSERT INTO vuln_repositories (provider, owner, name, branch) VALUES ('github','acme','shop','main') RETURNING id`)
	scan := func(version string, own bool) string {
		job, err := enqueueVulnScan(repo, 0, 0, 0, "check", "")
		if err != nil {
			t.Fatal(err)
		}
		parsed := parseGoMod("backend/go.mod", "backend", "require example.com/lib v"+version+"\n")
		parsed.OwnRead = own
		if err := saveInventoryAndCorrelate(job, repo, "abc123", &parsed); err != nil {
			t.Fatal(err)
		}
		mustExec(t, `UPDATE vuln_scan_jobs SET state = 'succeeded' WHERE id = $1`, job)
		return readOne[string](t, `SELECT lifecycle FROM vuln_findings`)
	}
	if got := scan("1.0.0", true); got != vulnLifeOpen {
		t.Fatalf("a weak package: %s", got)
	}
	if got := scan("1.1.0", false); got != vulnLifeOpen {
		t.Errorf("an uploaded list closed a problem: %s", got)
	}
	answers = false
	if got := scan("1.1.0", true); got != vulnLifeOpen {
		t.Errorf("a scan without an answer closed a problem: %s", got)
	}
	answers = true
	if got := scan("1.1.0", true); got != vulnLifeFixed {
		t.Errorf("an updated package is still open: %s", got)
	}
	if note := readOne[string](t, `SELECT detail FROM vuln_finding_events WHERE kind = 'verified'`); !strings.Contains(note, "from 1.0.0 to 1.1.0") {
		t.Errorf("the history does not say why: %s", note)
	}
	if got := scan("1.0.0", true); got != vulnLifeOpen {
		t.Errorf("a problem that came back stays closed: %s", got)
	}
}
