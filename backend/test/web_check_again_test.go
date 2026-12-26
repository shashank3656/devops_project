package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A file with an open problem is read again, also when it was taken off the pages or off the site.
func TestWebCheckReadsOpenPlacesAgain(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<script src="/new.js"></script>`))
	})
	for _, name := range []string{"/new.js", "/unlinked.js"} {
		mux.HandleFunc(name, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("let a = 1")) })
	}
	mux.HandleFunc("/broken.js", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	site := httptest.NewServer(mux)
	defer site.Close()
	raw := runPractice(t, checkJob{Kind: "web", Target: practiceTarget(site.URL), Private: true, Look: []string{"/unlinked.js", "/gone.js", "/broken.js"}}).raw
	for name, want := range map[string]bool{"/new.js": true, "/unlinked.js": true, "/gone.js": true, "/broken.js": false} {
		if got := strings.Contains(raw, `{"type":"read","text":"`+name+`"}`); got != want {
			t.Errorf("%s counts as read: %v", name, got)
		}
	}
}
