package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func realBrowser(t *testing.T) string {
	t.Helper()
	for _, name := range []string{os.Getenv("CHECK_BROWSER_PATH"), "google-chrome", "chromium", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if path, err := exec.LookPath(name); name != "" && err == nil {
			return path
		}
	}
	if os.Getenv("CI") != "" {
		t.Fatal("there is no browser on this computer")
	}
	t.Skip("there is no browser on this computer")
	return ""
}

func TestRealBrowser(t *testing.T) {
	browser := realBrowser(t)
	var mu sync.Mutex
	outside, visits := []string{}, []string{}
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		outside = append(outside, r.Method+" "+r.URL.String())
	}))
	defer other.Close()
	// The same computer under another name counts as another site.
	away := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<!doctype html><title>Shop</title>" + body))
		}
	}
	const kept = "localStorage.setItem('login_token', ['eyJhbGciOiJIUzI1NiJ9', 'eyJzdWIiOiIxMjM0NTY3ODkwIn0', 'c2lnbmF0dXJlLW9mLXRoZS1rZXk'].join('.'))"
	mux := http.NewServeMux()
	mux.HandleFunc("/", page(`<a href="/clean?q=shoes">Clean</a><a href="/hash">Hash</a><a href="/search?q=shoes">Search</a><a href="/keys">Keys</a>
		<img src="`+away+`/pixel"><script src="`+away+`/x.js"></script>
		<script>fetch('`+away+`/fetch').catch(() => {}); fetch('/orders', { method: 'POST' }).catch(() => {}); navigator.sendBeacon('`+away+`/beacon', 'x'); try { new WebSocket('`+strings.Replace(away, "http", "ws", 1)+`/socket') } catch {}
		const frame = document.createElement('iframe'); frame.src = '`+away+`/frame'; document.body.append(frame); open('`+away+`/window'); setTimeout(() => { location.href = '`+away+`/move' }, 900)</script>`))
	mux.HandleFunc("/clean", page(`<input name="q"><p id="out"></p><script>const out = document.getElementById('out'), show = (text) => { out.textContent = text };
		show(new URLSearchParams(location.search).get('q') + decodeURIComponent(location.hash)); document.querySelector('input').addEventListener('input', (e) => show(e.target.value)); localStorage.setItem('theme', 'dark')</script>`))
	mux.HandleFunc("/hash", page(`<p id="out"></p><script>document.getElementById('out').innerHTML = decodeURIComponent(location.hash.slice(1))</script>`))
	mux.HandleFunc("/search", page(`<form action="/orders" method="post"><input name="find"><button>Send</button></form><p id="out"></p><p id="word"></p><script>document.querySelector('input').addEventListener('input', (e) => { document.getElementById('out').innerHTML = e.target.value });
		document.getElementById('word').innerHTML = new URLSearchParams(location.search).get('q')</script>`))
	mux.HandleFunc("/keys", page(`<script>`+kept+`; sessionStorage.setItem('step', '2')</script>`))
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		visits = append(visits, r.Method+" "+r.URL.Path)
		mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	defer site.Close()

	check := func(typing bool) (map[string]bool, practiceResult) {
		result := runPractice(t, checkJob{Kind: "web", Target: practiceTarget(site.URL), Private: true, Browser: browser, NoCage: os.Getenv("CI") != "", Typing: typing})
		found := map[string]bool{}
		for _, f := range result.findings {
			if f.Rule == "web.text-runs-as-script" || f.Rule == "web.key-kept-in-browser" {
				found[f.Rule+" "+f.File+" "+f.Print] = true
			}
		}
		return found, result
	}
	found, result := check(true)
	want := []string{"web.text-runs-as-script /hash the part of the address after #", `web.text-runs-as-script /search the field "find"`, `web.text-runs-as-script /search the word "q" in the address`, "web.key-kept-in-browser /keys localStorage|login_token"}
	for _, one := range want {
		if !found[one] {
			t.Errorf("not found: %s", one)
		}
	}
	if len(found) != len(want) {
		t.Errorf("found %v\nskipped %v", found, result.skipped)
	}
	if strings.Contains(result.raw, "eyJzdWIi") {
		t.Error("the key of the page is shown")
	}
	mu.Lock()
	if len(outside) > 0 {
		t.Errorf("another site was opened: %v", outside)
	}
	for _, visit := range visits {
		if !strings.HasPrefix(visit, "GET ") {
			t.Errorf("the check sent something: %s", visit)
		}
	}
	mu.Unlock()

	found, _ = check(false)
	if len(found) != 1 || !found["web.key-kept-in-browser /keys localStorage|login_token"] {
		t.Errorf("without typing: %v", found)
	}
}

func TestWhenABrowserIsUsed(t *testing.T) {
	later := time.Now().Add(time.Hour)
	proven := checkTarget{Environment: "test", Proof: "dns", ProofUntil: &later}
	live := proven
	live.Environment = "production"
	for name, c := range map[string]struct {
		target       checkTarget
		path         string
		open, typing bool
	}{
		"proven test site":  {proven, "/usr/bin/chromium", true, true},
		"proven live site":  {live, "/usr/bin/chromium", true, false},
		"not proven":        {checkTarget{Environment: "test"}, "/usr/bin/chromium", false, false},
		"no browser is set": {proven, "", false, false},
	} {
		t.Setenv(browserSetting, c.path)
		job := checkJob{}
		planBrowser(&job, c.target)
		if (job.Browser != "") != c.open || job.Typing != c.typing || (job.NoLook == "") != c.open {
			t.Errorf("%s: %+v", name, job)
		}
	}
	for _, v := range []struct {
		value keptValue
		kind  string
	}{
		{keptValue{Name: "theme", Value: "dark"}, ""},
		{keptValue{Name: "session_seen", Value: "true"}, ""},
		{keptValue{Name: "access_token", Value: "q8ZtL2vXw0RmB7nKc5Yd3HsJ"}, "possible key"},
	} {
		if kind, _ := keptKey(v.value); kind != v.kind {
			t.Errorf("%s: %q", v.value.Name, kind)
		}
	}
	if u, err := url.Parse("https://shop.example.com/#x"); err != nil || (&siteReader{job: checkJob{Target: checkTarget{Host: "shop.example.com"}}}).inScope(mustURL("https://shop.example.com.bad.net/")) || u.Host == "" {
		t.Error("a longer name counts as the same site")
	}
}
