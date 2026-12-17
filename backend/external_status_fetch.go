package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	errExternalStatusURLUnsafe = errors.New("status URL is not allowed")
	errExternalStatusTooLarge  = errors.New("status response is too large")
)

const externalStatusMaxBody = 2 << 20 // 2 MiB

func externalStatusURLAllowed(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed == nil {
		return errExternalStatusURLUnsafe
	}
	if parsed.Scheme != "https" {
		return errExternalStatusURLUnsafe
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") {
		return errExternalStatusURLUnsafe
	}
	if host == "metadata.google.internal" || host == "metadata" {
		return errExternalStatusURLUnsafe
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return errExternalStatusURLUnsafe
	}
	for _, ip := range ips {
		if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsPrivate() || ip.IsMulticast() {
			return errExternalStatusURLUnsafe
		}
		if ip.Equal(net.ParseIP("169.254.169.254")) {
			return errExternalStatusURLUnsafe
		}
	}
	return nil
}

func fetchExternalStatusURL(ctx context.Context, raw string) ([]byte, string, error) {
	if err := externalStatusURLAllowed(raw); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(raw), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/json, application/atom+xml, application/rss+xml, text/xml, text/plain")
	req.Header.Set("User-Agent", "OpsTrellis-ExternalStatus/1.0")
	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many redirects")
			}
			return externalStatusURLAllowed(req.URL.String())
		},
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, "", fmt.Errorf("status feed returned HTTP %d", res.StatusCode)
	}
	limited := io.LimitReader(res.Body, externalStatusMaxBody+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, "", err
	}
	if len(body) > externalStatusMaxBody {
		return nil, "", errExternalStatusTooLarge
	}
	return body, res.Header.Get("Content-Type"), nil
}

func sanitizeExternalStatusText(value string) string {
	text := strings.TrimSpace(value)
	text = strings.ReplaceAll(text, "\x00", "")
	if len(text) > 4000 {
		text = text[:4000]
	}
	lower := strings.ToLower(text)
	for _, word := range []string{"password", "secret", "token", "database_url", "hmac", "bearer"} {
		if strings.Contains(lower, word) {
			return "[provider description omitted: contains restricted wording]"
		}
	}
	return text
}
