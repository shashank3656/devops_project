package main

import (
	"strings"
	"testing"
	"time"
)

func TestSlowAndUnreliableBuildsAreFound(t *testing.T) {
	now := time.Now().UTC()
	runs := []buildRun{} // the newest first
	add := func(workflow, commit, result string, minutes float64) {
		runs = append(runs, buildRun{ID: int64(1000 - len(runs)), Workflow: workflow, Commit: commit, Result: result, Minutes: minutes, Attempt: 1, StartedAt: now})
	}
	for i := range 20 {
		minutes := 5.0
		if i < 10 {
			minutes = 9
		}
		add("Slow", string(rune('a'+i)), "success", minutes)
	}
	add("Shaky", "x", "success", 3)
	add("Shaky", "x", "failure", 3)
	add("Shaky", "y", "failure", 3)
	add("Shaky", "z", "running", 0)
	got := map[string]buildHealth{}
	for _, h := range summarizeBuilds(runs) {
		got[h.Workflow] = h
	}
	if s := got["Slow"]; !s.Slower || *s.Minutes != 9 || *s.WasMinutes != 5 || s.Failed != 0 {
		t.Errorf("%+v", s)
	}
	s := got["Shaky"]
	if s.Unreliable != 1 || s.Runs != 3 || s.Failed != 2 || s.Slower || s.WasMinutes != nil || !strings.HasPrefix(s.Signs[0], "1 commit passed only after another try") {
		t.Errorf("%+v", s)
	}
	if s.LastFailed == nil || *s.LastFailed != 979 {
		t.Errorf("the newest failed run: %v", s.LastFailed)
	}
}

func TestBuildLogsAreExplained(t *testing.T) {
	for want, log := range map[string]string{
		"The machine ran out of memory.":                          "2026-01-02T03:04:05.1234567Z FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory\nnpm error code 1",
		"The disk of the build machine is full.":                  "write /tmp/x: no space left on device",
		"The code does not compile.":                              "src/a.ts(3,5): error TS2322: Type 'string' is not assignable",
		"A test failed.":                                          "ok   shop/a\n--- FAIL: TestPrice (0.00s)\n    price_test.go:9: 3, want 4\nFAIL",
		"Packages do not fit together.":                           "npm error code ERESOLVE\nnpm error ERESOLVE unable to resolve dependency tree",
		"Another service did not answer.":                         "dial tcp 10.0.0.1:443: connect: connection refused",
		"The cause is not known.":                                 "all good\nsomething odd\n##[error]Process completed with exit code 1.",
		"A style or rule check failed.":                           "✖ 3 problems (3 errors, 0 warnings)",
		"A secret or setting is missing.":                         "Error: Input required and not supplied: token",
		"It took too long.":                                       "The job running on runner has exceeded the maximum execution time of 360 minutes.",
		"The build was not allowed to use a registry or service.": "denied: requested access to the resource is denied",
	} {
		got := explainBuildLog(cleanBuildLog(log))
		if got.Cause != want || len(got.Lines) == 0 || got.Known != (want != "The cause is not known.") {
			t.Errorf("%q: %+v", want, got)
		}
	}
	if got := explainBuildLog(cleanBuildLog("downloading, 30 second timeout set\nok 12 tests\n0 failed")); got.Known {
		t.Errorf("a normal log got a cause: %+v", got)
	}
	// The words of other steps and of the command itself are not the cause.
	step := "##[group]Run npm ci\nnpm error code ERESOLVE\n##[endgroup]\n##[group]Run ./deploy.sh || echo 'no space left on device'\nshell: bash\n##[endgroup]\nreading the plan\nbucket name is empty\n##[error]Process completed with exit code 1.\n##[group]Run report\n--arg status \"failed\"\n##[endgroup]\nconnection refused"
	if got := explainBuildLog(cleanBuildLog(step)); got.Known || !strings.Contains(strings.Join(got.Lines, "\n"), "bucket name is empty") || strings.Contains(strings.Join(got.Lines, "\n"), "status") {
		t.Errorf("the lines are not from the failed step: %+v", got)
	}
	if got := explainBuildLog(nil); got.Known || len(got.Lines) != 0 {
		t.Errorf("an empty log: %+v", got)
	}
	lines := cleanBuildLog("\x1b[31mred\x1b[0m\n--- FAIL: TestPrice (0.00s)")
	if lines[0] != "red" {
		t.Errorf("colors stay: %q", lines[0])
	}
	if checkBuildAnswer(&buildAnswer{Cause: "a", Suggestion: "b", Line: "--- FAIL: TestOther"}, lines) == nil {
		t.Error("a line that is not in the log was accepted as proof")
	}
	if err := checkBuildAnswer(&buildAnswer{Cause: "a", Suggestion: "b", Line: "--- FAIL: TestPrice"}, lines); err != nil {
		t.Error(err)
	}
}

func TestReleaseRiskIsCountedTheSameWay(t *testing.T) {
	yes, no := true, false
	small := []releaseFile{{"web/button.tsx", 10, 2}, {"web/button.test.tsx", 10, 0}}
	for name, c := range map[string]struct {
		facts releaseFacts
		risk  string
	}{
		"small":           {releaseFacts{Files: small, Checks: "passed", Reviewed: &yes}, "low"},
		"facts missing":   {releaseFacts{Files: small, Checks: "unknown"}, "unknown"},
		"check failed":    {releaseFacts{Files: small, Checks: "failed", Reviewed: &yes}, "high"},
		"releases paused": {releaseFacts{Files: small, Checks: "passed", Reviewed: &yes, Freeze: "holiday"}, "high"},
		"database":        {releaseFacts{Files: append(small, releaseFile{"db/migrations/7_add.sql", 5, 0}), Checks: "passed", Reviewed: &yes}, "medium"},
		"nobody looked":   {releaseFacts{Files: []releaseFile{{"auth/login.go", 900, 400}}, Checks: "passed", Reviewed: &no}, "high"},
		"open incident":   {releaseFacts{Files: small, Checks: "passed", Reviewed: &yes, Incidents: ptr(1), OpenHigh: ptr(2)}, "medium"},
	} {
		if got := judgeRelease(c.facts); got.Risk != c.risk || got.Words == "" || len(got.After) == 0 {
			t.Errorf("%s: %+v, want %s", name, got, c.risk)
		}
	}
}
