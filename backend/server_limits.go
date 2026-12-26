package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

const (
	defaultBodyLimit  = 1 << 20
	requestBodyWithin = 2 * time.Minute
	gitHubTimeout     = 30 * time.Second
)

// largerBodies lists the addresses that receive files, plans or inventories. The first match counts.
var largerBodies = []struct {
	Prefix string
	Limit  int64
}{
	{"/api/webhooks/ci", ciWebhookMaxBytes},
	{"/api/webhooks/github", githubWebhookMaxBytes},
	{"/api/webhooks/jira", 2 << 20},
	{"/api/security/", 8 << 20},
	{"/api/devops/check-targets", 4 << 20},
	{"/api/artifacts/", 8 << 20},
	{"/api/cost", 16 << 20},
	{"/api/otlp/", 2 << 20},
	{"/v1/metrics", 2 << 20},
}

func bodyLimit(r *http.Request) int64 {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		return recordDocumentMaxBytes + 1<<20 // The upload pages check the exact size of the file.
	}
	for _, item := range largerBodies {
		if strings.HasPrefix(r.URL.Path, item.Prefix) {
			return item.Limit
		}
	}
	return defaultBodyLimit
}

// newServer drops callers that send too slowly. Answers have no time limit, because live logs stay open.
func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
}

// withRequestLimits refuses a body that is too large, and stops one that arrives too slowly.
func withRequestLimits(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		limit := bodyLimit(r)
		if r.ContentLength > limit {
			writeAPIError(w, r, http.StatusRequestEntityTooLarge, "This is too large to send. Make it smaller and try again.", nil)
			return
		}
		control := http.NewResponseController(w)
		_ = control.SetReadDeadline(time.Now().Add(requestBodyWithin)) // Not every test writer supports it.
		r.Body = &timedBody{ReadCloser: http.MaxBytesReader(w, r.Body, limit), done: func() { _ = control.SetReadDeadline(time.Time{}) }}
		next.ServeHTTP(w, r)
	})
}

// timedBody removes the time limit once the whole body was read, so a long answer is not cut.
type timedBody struct {
	io.ReadCloser
	done func()
}

func (b *timedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.done()
	}
	return n, err
}

func gitHubHTTPClient(ctx context.Context, tokens oauth2.TokenSource) *http.Client {
	client := oauth2.NewClient(context.WithValue(ctx, oauth2.HTTPClient, httpClient), tokens)
	client.Timeout = gitHubTimeout
	return client
}
