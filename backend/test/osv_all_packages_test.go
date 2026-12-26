package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Every package is checked, not only the first ones, and a package that was not checked is counted.
func TestEveryPackageIsChecked(t *testing.T) {
	before := postVulnFeed
	defer func() { postVulnFeed = before }()
	components := []vulnComponent{}
	for i := range 1200 {
		components = append(components, vulnComponent{Ecosystem: "npm", PackageName: fmt.Sprintf("pkg-%d", i), Version: "1.0.0", Path: "package-lock.json", Resolved: true})
	}
	asked, failSecond := 0, false
	postVulnFeed = func(address string, payload any) ([]byte, error) {
		if strings.HasSuffix(address, "/query") {
			return []byte(`{"vulns":[{"id":"GHSA-aaaa-bbbb-cccc","summary":"weak","affected":[{"package":{"ecosystem":"npm","name":"pkg-1150"},"ranges":[{"events":[{"introduced":"0"},{"fixed":"1.0.1"}]}]}]}]}`), nil
		}
		queries := payload.(map[string]any)["queries"].([]map[string]any)
		if failSecond && asked > 0 {
			return nil, errors.New("no answer")
		}
		asked += len(queries)
		results := make([]map[string]any, len(queries))
		for i, q := range queries {
			results[i] = map[string]any{}
			if q["package"].(map[string]string)["name"] == "pkg-1150" {
				results[i]["vulns"] = []map[string]string{{"id": "GHSA-aaaa-bbbb-cccc"}}
			}
		}
		return json.Marshal(map[string]any{"results": results})
	}
	got, _ := askOSV(components)
	if asked != 1200 || got.Queried != 1200 || got.Failed != 0 || len(got.Matches) != 1 || got.Matches[0].Component.PackageName != "pkg-1150" {
		t.Errorf("asked %d: %+v", asked, got)
	}
	asked, failSecond = 0, true
	if got, problem := askOSV(components); got.Failed != 200 || problem != "no answer" {
		t.Errorf("packages without an answer are not counted: %d %s", got.Failed, problem)
	}
}
