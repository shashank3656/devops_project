package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The keys are put together here, so no scanner takes them for real ones.
var practiceKeys = strings.NewReplacer("{{password}}", "Tr0ub4dor-"+"9xQvLm", "{{stripe}}", "51HqL9x"+"ZkT2vNcRbW8mYpQ3", "{{aws}}", "AKIA"+"Q7ZXW3NVB5KDJR2M")

func practiceArchive(t *testing.T, change func(name, text string) string) string {
	t.Helper()
	return practiceFolder(t, "practice/code", change)
}

func practiceFolder(t *testing.T, folder string, change func(name, text string) string) string {
	t.Helper()
	raw := &bytes.Buffer{}
	zipped := gzip.NewWriter(raw)
	out := tar.NewWriter(zipped)
	add := func(name, text string) {
		if err := out.WriteHeader(&tar.Header{Name: "shop-1/" + name, Mode: 0o600, Size: int64(len(text)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(path), folder+"/"), ".txt")
		content := practiceKeys.Replace(string(text))
		if change != nil {
			content = change(name, content)
		}
		if content != "" {
			add(name, content)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Hostile entries: they must not stop the check, and nothing is written outside.
	add("../../escape.go", "package x")
	for _, link := range []string{"/etc/passwd", "../../../etc/passwd"} {
		if err := out.WriteHeader(&tar.Header{Name: "shop-1/link", Linkname: link, Typeflag: tar.TypeSymlink}); err != nil {
			t.Fatal(err)
		}
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "code.tar.gz")
	if err := os.WriteFile(file, raw.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

type practiceResult struct {
	findings []checkFinding
	checked  []string
	skipped  []string
	partial  bool
	facts    *repoFacts
	raw      string
}

func runPractice(t *testing.T, job checkJob) practiceResult {
	t.Helper()
	in, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := runCheckJob(ctx, bytes.NewReader(in), out); err != nil {
		t.Fatal(err)
	}
	result := practiceResult{raw: out.String()}
	for _, text := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var line checkLine
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatal(err)
		}
		switch line.Type {
		case "finding":
			result.findings = append(result.findings, *line.Finding)
		case "checked":
			result.checked = append(result.checked, line.Text)
		case "skipped":
			result.skipped = append(result.skipped, line.Text)
		case "facts":
			result.facts = line.Detected
		case "done":
			result.partial = line.Partial
		}
	}
	return result
}

func practiceExpected(t *testing.T) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile("practice/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func compareWithExpected(t *testing.T, want, got []string) {
	t.Helper()
	for _, item := range want {
		if !slices.Contains(got, item) {
			t.Errorf("planted but not found: %s", item)
		}
	}
	for _, item := range got {
		if !slices.Contains(want, item) {
			t.Errorf("found but not planted: %s", item)
		}
	}
}

func noKeyShown(t *testing.T, raw string) {
	t.Helper()
	for _, key := range []string{"{{password}}", "{{stripe}}", "{{aws}}"} {
		if strings.Contains(raw, practiceKeys.Replace(key)) {
			t.Errorf("the result shows the key %s", key)
		}
	}
}

func TestPracticeCode(t *testing.T) {
	want := practiceExpected(t)
	result := runPractice(t, checkJob{Kind: "code", Archive: practiceArchive(t, nil), History: "\n### abcdef1234 old.py\nkey = '" + practiceKeys.Replace("{{aws}}") + "'\n"})
	got, review := []string{}, []string{}
	history := false
	for _, f := range result.findings {
		if f.File == "old.py" {
			history = f.Rule == "secret.aws-access-key" && strings.Contains(f.Proof, "abcdef12")
			continue
		}
		name := fmt.Sprintf("%s %s:%d", f.Rule, f.File, f.Line)
		if strings.HasPrefix(f.File, "tests/") {
			if f.State == findingProven || f.Severity != "low" {
				t.Errorf("test code must stay low and unproven: %+v", f)
			}
			review = append(review, name)
			continue
		}
		got = append(got, name)
	}
	compareWithExpected(t, want["code"], got)
	compareWithExpected(t, want["code_review_only"], review)
	if !history || result.partial {
		t.Errorf("a key in an earlier change was missed (%t), or the check says it is incomplete (%t)", history, result.partial)
	}
	noKeyShown(t, result.raw)
	if result.facts == nil || !slices.Contains(result.facts.Frameworks, "Express") || !slices.Contains(result.facts.Languages, "Go") {
		t.Errorf("languages and frameworks: %+v", result.facts)
	}
}

// The clean folder holds everyday safe code of each kind. It was written before anybody looked at which rules
// it would trip, so what is reported there is a false alarm. The goal is fewer than 1 in 10 of all results.
func TestPracticeFalseAlarms(t *testing.T) {
	planted := runPractice(t, checkJob{Kind: "code", Archive: practiceArchive(t, nil)})
	clean := runPractice(t, checkJob{Kind: "code", Archive: practiceFolder(t, "practice/clean", nil)})
	for _, f := range clean.findings {
		t.Logf("false alarm: %s %s:%d (%s, %s) %s", f.Rule, f.File, f.Line, f.Severity, f.State, f.Proof)
	}
	wrong, all := len(clean.findings), len(clean.findings)+len(planted.findings)
	t.Logf("false alarms: %d of %d results", wrong, all)
	if wrong*10 >= all {
		t.Errorf("%d of %d results are false alarms, the goal is fewer than 1 in 10", wrong, all)
	}
}

func TestCheckSaysWhatItDidNotRead(t *testing.T) {
	result := runPractice(t, checkJob{Kind: "code", Archive: practiceArchive(t, func(name, text string) string {
		if name == "web/server.js" {
			return strings.Repeat("x", codeLargestFile+1)
		}
		return text
	})})
	text := strings.Join(result.skipped, "\n")
	if !strings.Contains(text, "web/server.js") || !strings.Contains(text, "history") || !result.partial {
		t.Errorf("not said: %s (partial %t)", text, result.partial)
	}
}

func practiceSite() *httptest.Server {
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			if origin := r.Header.Get("Origin"); origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "practice"})
			_, _ = w.Write([]byte(body))
		}
	}
	home := page(`<a href="/about">About</a><a href="/logout">Sign out</a><a href="/broken">Old</a><a href="/openapi.json">API</a><a href="https://other.example.com/">Other</a><script src="/app.js"></script><script src="/jquery-3.4.1.min.js"></script>`)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		home(w, r)
	})
	mux.HandleFunc("/about", page(`<p>About us. sk_live_your-key-here-example</p>`))
	mux.HandleFunc("/broken", page("Traceback (most recent call last)\n File app.py"))
	mux.HandleFunc("/app.js", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(practiceKeys.Replace("const pay='sk_live_{{stripe}}';\n//# sourceMappingURL=app.js.map")))
	})
	mux.HandleFunc("/app.js.map", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"sources":["app.ts"],"sourcesContent":["const a = 1"]}`))
	})
	mux.HandleFunc("/jquery-3.4.1.min.js", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("/*! jQuery v3.4.1 */")) })
	mux.HandleFunc("/openapi.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"openapi":"3.0.0"}`)) })
	return httptest.NewServer(mux)
}

func practiceTarget(address string) checkTarget {
	parsed, err := url.Parse(address)
	if err != nil {
		panic(err)
	}
	return checkTarget{Address: address + "/", Host: parsed.Hostname(), Speed: 2}
}

func TestPracticeWebsite(t *testing.T) {
	visited := []string{}
	site := practiceSite()
	inner := site.Config.Handler
	site.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visited = append(visited, r.Method+" "+r.URL.Path)
		if r.UserAgent() != targetAgent {
			t.Errorf("the check does not say who it is: %s", r.UserAgent())
		}
		inner.ServeHTTP(w, r)
	})
	defer site.Close()
	result := runPractice(t, checkJob{Kind: "web", Target: practiceTarget(site.URL), Private: true})
	got := []string{}
	for _, f := range result.findings {
		got = append(got, f.Rule+" "+f.File)
	}
	compareWithExpected(t, practiceExpected(t)["web"], got)
	noKeyShown(t, result.raw)
	for _, visit := range visited {
		if !strings.HasPrefix(visit, "GET ") || strings.Contains(visit, "logout") {
			t.Errorf("the check must only read, and never follow a link that changes something: %s", visit)
		}
	}
}

const practiceAPIFile = `{"openapi":"3.0.0","security":[{"bearer":[]}],"paths":{
	"/orders":{"get":{}}, "/orders/{id}":{"get":{"parameters":[{"name":"id","in":"path"}]},"delete":{"security":[]}},
	"/safe/{id}":{"get":{}}, "/search":{"get":{"parameters":[{"name":"q","in":"query"}]}}, "/hello":{"get":{"parameters":[{"name":"name","in":"query"}]}},
	"/safe-hello":{"get":{"parameters":[{"name":"name","in":"query"}]}}, "/go":{"get":{"parameters":[{"name":"next","in":"query"}]}}, "/crash":{"get":{}}, "/profile":{"get":{}}}}`

func practiceAPI(visits *[]string) *httptest.Server {
	mux := http.NewServeMux()
	person := func(r *http.Request) string { return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") }
	signedIn := func(next func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if person(r) == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("/orders", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[{"order":1}]`)) })
	mux.HandleFunc("/orders/{id}", signedIn(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"order":1,"name":"first"}`)) }))
	mux.HandleFunc("/safe/{id}", signedIn(func(w http.ResponseWriter, r *http.Request) {
		if person(r) != "first" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"order":1}`))
	}))
	mux.HandleFunc("/search", signedIn(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Query().Get("q"), "'") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`pq: unterminated quoted string at or near "'"`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	mux.HandleFunc("/hello", signedIn(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<p>Hello " + r.URL.Query().Get("name") + "</p>"))
	}))
	mux.HandleFunc("/safe-hello", signedIn(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(r.URL.Query().Get("name"))
	}))
	mux.HandleFunc("/go", signedIn(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, firstNonEmpty(r.URL.Query().Get("next"), "/orders"), http.StatusFound)
	}))
	mux.HandleFunc("/crash", signedIn(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("goroutine 12 [running]:\nmain.crash()"))
	}))
	mux.HandleFunc("/profile", signedIn(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"me":"` + person(r) + `"}`)) }))
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*visits = append(*visits, r.Method)
		mux.ServeHTTP(w, r)
	}))
}

func TestPracticeAPI(t *testing.T) {
	visits := []string{}
	api := practiceAPI(&visits)
	defer api.Close()
	job := checkJob{Kind: "api", Target: practiceTarget(api.URL), Private: true, API: &apiCheck{Description: practiceAPIFile, Base: api.URL, First: "Bearer first", Second: "Bearer second", Samples: map[string]string{"id": "1"}, Active: true}}
	result := runPractice(t, job)
	got := []string{}
	for _, f := range result.findings {
		got = append(got, f.Rule+" "+f.File)
	}
	compareWithExpected(t, practiceExpected(t)["api"], got)
	if slices.ContainsFunc(visits, func(method string) bool { return method != http.MethodGet }) {
		t.Error("the API check must only read")
	}
	// Without an active test nothing is sent, and no older result counts as fixed.
	sent := len(visits)
	job.API.Active = false
	if result = runPractice(t, job); len(visits) != sent || !result.partial {
		t.Error("reading the API file must not send anything")
	}
}
