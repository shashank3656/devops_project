package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// A build can send the result of another scanner (Semgrep, Gitleaks, Trivy) as SARIF. The results join the same
// list. When our own check already found the same weakness on the same line, it stays one problem.

func parseSARIFFindings(raw []byte) []checkFinding {
	var doc struct {
		Runs []struct {
			Tool struct {
				Driver struct {
					Name    string `json:"name"`
					Version string `json:"version"`
					Rules   []struct {
						ID         string            `json:"id"`
						Name       string            `json:"name"`
						Short      map[string]string `json:"shortDescription"`
						Help       map[string]string `json:"help"`
						Properties struct {
							Tags     []string `json:"tags"`
							Severity string   `json:"security-severity"`
						} `json:"properties"`
						Default struct {
							Level string `json:"level"`
						} `json:"defaultConfiguration"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []struct {
				RuleID     string            `json:"ruleId"`
				Level      string            `json:"level"`
				Message    map[string]string `json:"message"`
				Properties map[string]any    `json:"properties"`
				Locations  []struct {
					Physical struct {
						Artifact struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
						Region struct {
							Line    int               `json:"startLine"`
							Snippet map[string]string `json:"snippet"`
						} `json:"region"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	out := []checkFinding{}
	if json.Unmarshal(raw, &doc) != nil {
		return out
	}
	for _, run := range doc.Runs {
		tool := strings.TrimSpace(run.Tool.Driver.Name + " " + run.Tool.Driver.Version)
		part := "code"
		switch lower := strings.ToLower(tool); {
		case strings.Contains(lower, "gitleaks"), strings.Contains(lower, "trufflehog"):
			part = "secret"
		case strings.Contains(lower, "trivy"), strings.Contains(lower, "checkov"), strings.Contains(lower, "kics"):
			part = "config"
		}
		for _, result := range run.Results {
			if len(result.Locations) == 0 || result.RuleID == "" || len(out) >= checkMostFindings {
				continue
			}
			if _, pkg, _, _ := sarifPackageIdentity(result.Properties); pkg != "" || looksLikeAdvisoryID(result.RuleID) {
				continue // The package list takes these.
			}
			place := result.Locations[0].Physical
			f := checkFinding{Part: part, Rule: cutText(result.RuleID, 70), Title: cutText(firstNonEmpty(result.Message["text"], result.RuleID), 300), State: findingReview, File: strings.TrimPrefix(place.Artifact.URI, "file:///"), Line: place.Region.Line, Tool: tool, Fix: "Follow the advice of " + firstNonEmpty(tool, "the scanner") + " for this rule."}
			level, score := result.Level, ""
			for _, rule := range run.Tool.Driver.Rules {
				if rule.ID != result.RuleID {
					continue
				}
				level, score = firstNonEmpty(level, rule.Default.Level), rule.Properties.Severity
				f.Title = cutText(firstNonEmpty(rule.Short["text"], f.Title), 300)
				f.Why = cutText(firstNonEmpty(result.Message["text"], rule.Help["text"]), 600)
				for _, tag := range rule.Properties.Tags {
					if i := strings.Index(strings.ToUpper(tag), "CWE-"); i >= 0 && f.CWE == "" {
						f.CWE = strings.TrimRight(strings.SplitN(strings.ToUpper(tag[i:]), ":", 2)[0], " ")
					}
				}
			}
			f.Severity = map[string]string{"error": "high", "warning": "medium", "note": "low", "none": "low"}[level]
			value := 0.0
			if n, err := fmt.Sscanf(score, "%f", &value); err == nil && n == 1 {
				f.Severity = severityFromScore(value, "")
			}
			if part == "secret" {
				f.Severity = "critical"
			}
			if f.Severity == "" || f.Severity == vulnSevUnknown {
				f.Severity = "medium"
			}
			snippet := place.Region.Snippet["text"]
			f.Proof = cutText(maskSecrets(snippet), 600)
			if part == "secret" {
				f.Proof = "A saved key on this line" // The scanner may have sent the key itself.
				f.Title = "Saved key in the code"
			}
			f.Print = shortPrint(firstNonEmpty(strings.Join(strings.Fields(snippet), " "), fmt.Sprintf("line %d", f.Line)))
			out = append(out, f)
		}
	}
	return out
}

// sameProblem reports whether two tools saw one weakness.
func sameProblem(a, b checkFinding) bool {
	return a.File == b.File && a.Line-b.Line <= 1 && b.Line-a.Line <= 1 && a.Line > 0 && (a.Part == "secret" && b.Part == "secret" || a.CWE != "" && a.CWE == b.CWE)
}

func importSARIFFindings(repoID, projectID, userID int, commit string, raw []byte) {
	found := parseSARIFFindings(raw)
	if len(found) == 0 {
		return
	}
	id := 0
	if err := queryRowContext(`INSERT INTO app_checks (project_id, repo_id, kind, state, percent, commit_sha, trigger, created_by, started_at, finished_at, checked_json) VALUES ($1,$2,'imported','done',100,$3,'ci',$4,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$5) RETURNING id`,
		nullIfZero(projectID), repoID, commit, userID, encodeJSONString([]string{"The result of " + firstNonEmpty(found[0].Tool, "another scanner") + ", sent by a build"})).Scan(&id); err != nil {
		log.Printf("[Checks] the result of a build was not saved: %v", err)
		return
	}
	known, err := listProblems(userID, problemFilter{RepoID: repoID})
	if err != nil {
		log.Printf("[Checks] the result of a build was not compared: %v", err)
	}
	check := appCheck{ID: id, RepoID: repoID, ProjectID: projectID, Kind: "imported", CreatedBy: userID}
	seen := []int{}
	for _, f := range found {
		same := 0
		for _, k := range known {
			if k.Kind == "code" && sameProblem(checkFinding{File: k.File, Line: k.Line, Part: k.Part, CWE: k.CWE}, f) {
				same = k.ID
			}
		}
		if same > 0 {
			noteFinding(same, userID, "detected", f.Tool+" found it too")
			continue
		}
		if saved, err := saveCheckFinding(check, f); err != nil {
			log.Printf("[Checks] a result of a build was not saved: %v", err)
			return // An unfinished import must not mark anything as fixed.
		} else {
			seen = append(seen, saved)
		}
	}
	closeGoneImports(check, seen, found[0].Tool)
}

// closeGoneImports marks results as fixed when the same tool no longer reports them.
func closeGoneImports(check appCheck, seen []int, tool string) {
	name, _, _ := strings.Cut(tool, " ")
	keep := map[int]bool{}
	for _, id := range seen {
		keep[id] = true
	}
	items, err := listProblems(check.CreatedBy, problemFilter{RepoID: check.RepoID})
	if err != nil {
		return
	}
	for _, p := range items {
		if p.Kind == "imported" && !keep[p.ID] && strings.HasPrefix(p.Tool, name) {
			saveOrLog("A fixed problem", `UPDATE vuln_findings SET lifecycle = 'fixed' WHERE id = $1`, p.ID)
			noteFinding(p.ID, 0, "verified", name+" no longer reports it")
		}
	}
}
