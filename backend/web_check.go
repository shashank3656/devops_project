package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// The web check reads what any visitor sees. It sends no form, tries no sign-in, sends no attack text and
// guesses no hidden address.

const (
	checkRulesVersion = "1.0"
	webMostPages      = 50
	webMostScripts    = 200
	webLargestBody    = 5 << 20
	webTimeLimit      = 4*time.Minute + 30*time.Second
)

type siteReader struct {
	ctx    context.Context
	job    checkJob
	client *http.Client
	tick   *time.Ticker
	sent   int
}

type sitePage struct {
	URL    *url.URL
	Status int
	Header http.Header
	Body   string
	TLS    *tls.ConnectionState
	Cut    bool
}

func newSiteReader(ctx context.Context, job checkJob) *siteReader {
	allowed := isCheckableIP
	if job.Private {
		allowed = func(ip net.IP) bool { return ip != nil }
	}
	speed := job.Target.Speed
	if speed < 1 || (job.Kind == "web" && speed > 2) {
		speed = 2
	}
	if job.Private {
		speed = 200
	}
	r := &siteReader{ctx: ctx, job: job, tick: time.NewTicker(time.Second / time.Duration(speed))}
	r.client = publicOnlyClient(allowed, r.inScope, 20*time.Second)
	return r
}

func (r *siteReader) close() { r.tick.Stop() }

func (r *siteReader) inScope(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	ours := host == r.job.Target.Host || host == "www."+r.job.Target.Host || "www."+host == r.job.Target.Host || slices.Contains(r.job.Target.Hosts, host)
	return ours && r.job.Target.allowedPath(u.Path)
}

// send makes one request at the agreed speed. Every request of a check goes through here.
func (r *siteReader) send(method, address string, header http.Header) (sitePage, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return sitePage{}, err
	}
	if !r.inScope(parsed) {
		return sitePage{}, errors.New("outside the agreed scope")
	}
	select {
	case <-r.ctx.Done():
		return sitePage{}, r.ctx.Err()
	case <-r.tick.C:
	}
	r.sent++
	req, err := http.NewRequestWithContext(r.ctx, method, parsed.String(), nil)
	if err != nil {
		return sitePage{}, err
	}
	req.Header.Set("User-Agent", targetAgent)
	req.Header.Set("Accept", "text/html,application/json,*/*")
	for name, values := range header {
		req.Header[name] = values
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return sitePage{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, webLargestBody+1))
	if err != nil {
		return sitePage{}, err
	}
	page := sitePage{URL: resp.Request.URL, Status: resp.StatusCode, Header: resp.Header, TLS: resp.TLS}
	if len(body) > webLargestBody {
		body, page.Cut = body[:webLargestBody], true
	}
	page.Body = string(body)
	return page, nil
}

func (r *siteReader) get(address string) (sitePage, error) {
	return r.send(http.MethodGet, address, nil)
}

// A link like this can change something even with a plain visit, so it is never followed.
var changingLinkPattern = regexp.MustCompile(`(?i)(log-?out|sign-?out|delete|remove|unsubscribe|cancel|checkout|/buy|add-to-cart|action=|confirm)`)

type pageLinks struct {
	Links, Scripts, Mixed, Hints []string
	Inline                       []string
	PasswordForms                []string // where a form with a password goes
}

func readPageLinks(base *url.URL, body string) pageLinks {
	out := pageLinks{}
	tokens := html.NewTokenizer(strings.NewReader(body))
	form, inScript := "", false
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return out
		case html.TextToken:
			if inScript {
				out.Inline = append(out.Inline, string(tokens.Raw()))
			}
		case html.EndTagToken:
			if name, _ := tokens.TagName(); string(name) == "script" {
				inScript = false
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			attr := map[string]string{}
			for _, a := range token.Attr {
				attr[a.Key] = strings.TrimSpace(a.Val)
			}
			full := func(value string) string {
				if value == "" {
					return ""
				}
				u, err := base.Parse(value)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
					return ""
				}
				u.Fragment = ""
				return u.String()
			}
			switch token.Data {
			case "a", "link":
				if link := full(attr["href"]); link != "" {
					out.Hints = append(out.Hints, link)
					if token.Data == "a" {
						out.Links = append(out.Links, link)
					} else if base.Scheme == "https" && strings.HasPrefix(link, "http://") && attr["rel"] == "stylesheet" {
						out.Mixed = append(out.Mixed, link)
					}
				}
			case "script":
				if src := full(attr["src"]); src != "" {
					out.Scripts = append(out.Scripts, src)
					if base.Scheme == "https" && strings.HasPrefix(src, "http://") {
						out.Mixed = append(out.Mixed, src)
					}
				} else {
					inScript = true
				}
			case "form":
				form = full(firstNonEmpty(attr["action"], base.String()))
			case "input":
				if strings.EqualFold(attr["type"], "password") {
					out.PasswordForms = append(out.PasswordForms, firstNonEmpty(form, base.String()))
				}
			}
		}
	}
}

func runWebCheck(ctx context.Context, job checkJob, out *checkOut) error {
	ctx, cancel := context.WithTimeout(ctx, webTimeLimit)
	defer cancel()
	site := newSiteReader(ctx, job)
	defer site.close()
	out.progress(2, "Opening "+job.Target.Host)
	first, err := site.get(job.Target.Address)
	if err != nil {
		if errors.Is(err, errPrivateTarget) {
			return errPrivateTarget
		}
		return errors.New("The site did not answer: " + shortNetworkError(err))
	}
	if !site.inScope(first.URL) || (first.Status >= 300 && first.Status < 400) {
		return fmt.Errorf("The address sends visitors to another place (%s). Check that address instead.", redirectPlace(first))
	}
	checkTransport(site, first, out)
	checkHeaders(first, out)
	checkOtherSites(site, first, out)

	queue, seen := []sitePage{first}, map[string]bool{normalPage(first.URL): true, normalPage(mustURL(job.Target.Address)): true}
	waiting, scripts, pages, hints := []string{}, []string{}, 0, map[string]bool{}
	cookies, opened := map[string]bool{}, []string{}
	for len(queue) > 0 || len(waiting) > 0 {
		var page sitePage
		if len(queue) > 0 {
			page, queue = queue[0], queue[1:]
		} else {
			next := waiting[0]
			waiting = waiting[1:]
			if page, err = site.get(next); err != nil {
				if ctx.Err() != nil {
					break
				}
				out.missed("Page " + mustURL(next).Path + " did not answer.")
				continue
			}
		}
		pages++
		opened = append(opened, page.URL.String())
		out.progress(min(75, 10+pages*65/webMostPages), fmt.Sprintf("Page %d: %s", pages, page.URL.Path))
		checkCookies(page, cookies, out)
		checkPageText(page, out)
		if strings.Contains(page.Header.Get("Content-Type"), "html") || strings.Contains(page.Body[:min(len(page.Body), 500)], "<") {
			found := readPageLinks(page.URL, page.Body)
			checkPageParts(page, found, out)
			scripts = append(scripts, found.Scripts...)
			for _, hint := range found.Hints {
				hints[hint] = true
			}
			for _, link := range found.Links {
				u, err := url.Parse(link)
				if err != nil || !site.inScope(u) || changingLinkPattern.MatchString(link) || notAPage(u.Path) || seen[normalPage(u)] {
					continue
				}
				seen[normalPage(u)] = true
				if pages+len(waiting) < webMostPages {
					waiting = append(waiting, link)
				}
			}
		}
		if pages >= webMostPages {
			break
		}
	}
	out.checked(fmt.Sprintf("%d pages were read", pages))
	if len(seen) > webMostPages {
		out.missed(fmt.Sprintf("The site links to more than %d pages. The others were not read.", webMostPages))
	}
	for _, place := range job.Look {
		if u, err := first.URL.Parse((&url.URL{Path: place}).String()); err == nil && strings.HasSuffix(place, ".js") {
			scripts = append([]string{u.String()}, scripts...)
		}
	}
	checkScripts(site, scripts, hints, out)
	checkHints(site, hints, out)
	for _, text := range []string{"HTTPS and certificate", "Browser protection headers", "Cookie settings", "Which other sites may read the answers", "Known weak versions of page libraries", "Keys in page code", "Linked API descriptions, debug pages and source maps"} {
		out.checked(text)
	}
	checkInBrowser(ctx, site, first, opened, out)
	if ctx.Err() != nil {
		out.missed("The time limit was reached, so some linked files were not read.")
	}
	out.skipped("Pages behind a sign-in, forms and hidden addresses. This check only reads what a visitor sees.")
	return nil
}

func mustURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		return &url.URL{}
	}
	return u
}

func normalPage(u *url.URL) string {
	return strings.TrimPrefix(strings.ToLower(u.Host), "www.") + path.Clean("/"+u.Path) + "?" + u.RawQuery
}

func notAPage(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".pdf", ".zip", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".mp4", ".mp3", ".css", ".ico", ".woff", ".woff2", ".gz", ".exe", ".dmg", ".csv", ".xlsx", ".docx":
		return true
	}
	return false
}

func redirectPlace(page sitePage) string {
	if u, err := page.URL.Parse(page.Header.Get("Location")); err == nil && u.Host != "" {
		return u.Host
	}
	return page.URL.Host
}

func shortNetworkError(err error) string {
	var slow net.Error
	var name *net.DNSError
	switch {
	case errors.As(err, &name):
		return "the name was not found."
	case errors.As(err, &slow) && slow.Timeout():
		return "it took too long."
	case strings.Contains(err.Error(), "certificate"):
		return "the certificate is not valid for this address."
	}
	return "the connection failed."
}

func checkTransport(site *siteReader, page sitePage, out *checkOut) {
	at := page.URL.Path
	if page.URL.Scheme != "https" {
		out.finding(checkFinding{Part: "web", Rule: "web.no-https", Title: "The site works without encryption", Severity: "high", State: findingProven, File: at, CWE: "CWE-319",
			Proof: "The page was sent over plain http://", Why: "Anyone on the same network can read or change what visitors send and see.", Fix: "Get a certificate and send every http:// visit to https://."})
		return
	}
	if page.TLS != nil {
		if page.TLS.Version < tls.VersionTLS12 {
			out.finding(checkFinding{Part: "web", Rule: "web.old-tls", Title: "The site uses an old encryption version", Severity: "medium", State: findingProven, File: at, CWE: "CWE-327",
				Proof: "Connected with " + tls.VersionName(page.TLS.Version), Why: "Old versions have known weaknesses.", Fix: "Allow only TLS 1.2 and TLS 1.3 on the server or load balancer."})
		}
		if len(page.TLS.PeerCertificates) > 0 {
			ends := page.TLS.PeerCertificates[0].NotAfter
			if days := int(time.Until(ends).Hours() / 24); days < 14 {
				out.finding(checkFinding{Part: "web", Rule: "web.certificate-ends", Title: "The certificate ends soon", Severity: map[bool]string{true: "high", false: "medium"}[days < 4], State: findingProven, File: at, CWE: "CWE-298",
					Proof: "It ends on " + ends.UTC().Format("2 January 2006"), Why: "After that day browsers show a warning in place of the site.", Fix: "Renew the certificate and turn on automatic renewal."})
			}
		}
	}
	plain := *page.URL
	plain.Scheme, plain.Host = "http", page.URL.Hostname()
	if site.job.Private {
		return
	}
	if answer, err := site.get(plain.String()); err == nil && answer.URL.Scheme == "http" && answer.Status == http.StatusOK {
		out.finding(checkFinding{Part: "web", Rule: "web.http-stays-open", Title: "Visits without encryption are not moved to https", Severity: "medium", State: findingProven, File: at, CWE: "CWE-319",
			Proof: "http:// answered with status 200", Why: "A person who types the address without https:// stays on an open connection.", Fix: "Answer every http:// visit with a redirect to https://."})
	}
}

func checkHeaders(page sitePage, out *checkOut) {
	at := page.URL.Path
	add := func(rule, title, severity, proof, why, fix, cwe string) {
		out.finding(checkFinding{Part: "web", Rule: rule, Title: title, Severity: severity, State: findingProven, File: at, Proof: proof, Why: why, Fix: fix, CWE: cwe})
	}
	policy := strings.ToLower(page.Header.Get("Content-Security-Policy"))
	directives := map[string]string{}
	for _, part := range strings.Split(policy, ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), " ")
		directives[name] = value
	}
	switch scripts := firstNonEmpty(directives["script-src"], directives["default-src"]); {
	case policy == "":
		add("web.no-script-policy", "The site has no rule about which scripts may run", "medium", "The Content-Security-Policy header is missing", "If someone gets a script into a page, the browser will run it.", "Add a Content-Security-Policy header. Start with report-only mode, then allow only your own scripts.", "CWE-1021")
	case strings.Contains(scripts, "'unsafe-inline'") && !strings.Contains(scripts, "'nonce-") && !strings.Contains(scripts, "'sha") && !strings.Contains(scripts, "'strict-dynamic'"), slices.Contains(strings.Fields(scripts), "*"), scripts == "":
		add("web.weak-script-policy", "The rule about scripts lets any inline script run", "low", "script-src: "+firstNonEmpty(scripts, "not set"), "The rule gives little protection against an injected script.", "Remove 'unsafe-inline' and * from script-src. Use a nonce for inline scripts.", "CWE-1021")
	}
	if page.URL.Scheme == "https" && page.Header.Get("Strict-Transport-Security") == "" {
		add("web.no-hsts", "Browsers are not told to always use https", "low", "The Strict-Transport-Security header is missing", "The first visit can be moved to an open connection by someone on the network.", "Add Strict-Transport-Security: max-age=31536000; includeSubDomains.", "CWE-319")
	}
	if page.Header.Get("X-Frame-Options") == "" && directives["frame-ancestors"] == "" {
		add("web.can-be-framed", "Other sites can show this site inside their own page", "medium", "X-Frame-Options and frame-ancestors are missing", "A hostile page can put the site under a fake button, so a person clicks something they don't see.", "Add frame-ancestors 'self' to the Content-Security-Policy header.", "CWE-1021")
	}
	if !strings.EqualFold(strings.TrimSpace(page.Header.Get("X-Content-Type-Options")), "nosniff") {
		add("web.no-nosniff", "Browsers may guess the type of a file", "low", "X-Content-Type-Options: nosniff is missing", "An uploaded file can be run as a script.", "Add X-Content-Type-Options: nosniff.", "CWE-693")
	}
}

func checkOtherSites(site *siteReader, page sitePage, out *checkOut) {
	const stranger = "https://check.opstrellis.invalid"
	answer, err := site.send(http.MethodGet, page.URL.String(), http.Header{"Origin": {stranger}})
	if err != nil {
		out.missed("Which other sites may read the answers: the site did not answer.")
		return
	}
	allowed, signedIn := answer.Header.Get("Access-Control-Allow-Origin"), strings.EqualFold(answer.Header.Get("Access-Control-Allow-Credentials"), "true")
	if allowed == stranger || (allowed == "null" && signedIn) {
		severity, state := "medium", findingReview
		if signedIn {
			severity, state = "high", findingProven
		}
		out.finding(checkFinding{Part: "web", Rule: "web.any-site-may-read", Title: "Any other site may read the answers of this site", Severity: severity, State: state, File: page.URL.Path, CWE: "CWE-942",
			Proof: "A made-up site was allowed: Access-Control-Allow-Origin: " + allowed, Why: "A hostile page can read data in the name of a visitor who is signed in.", Fix: "Allow only a fixed list of your own sites, and never copy the Origin header into the answer."})
	}
}

var sessionCookiePattern = regexp.MustCompile(`(?i)(sess|sid|auth|token|jwt|login|remember)`)

func checkCookies(page sitePage, seen map[string]bool, out *checkOut) {
	for _, cookie := range (&http.Response{Header: page.Header}).Cookies() {
		if seen[cookie.Name] {
			continue
		}
		seen[cookie.Name] = true
		missing := []string{}
		if !cookie.Secure {
			missing = append(missing, "Secure")
		}
		if !cookie.HttpOnly {
			missing = append(missing, "HttpOnly")
		}
		if cookie.SameSite == 0 || cookie.SameSite == http.SameSiteDefaultMode {
			missing = append(missing, "SameSite")
		}
		if len(missing) == 0 {
			continue
		}
		severity, state := "low", findingReview
		if sessionCookiePattern.MatchString(cookie.Name) && (!cookie.Secure || !cookie.HttpOnly) {
			severity, state = "medium", findingProven
		}
		out.finding(checkFinding{Part: "web", Rule: "web.open-cookie", Title: "A cookie is missing its protection", Severity: severity, State: state, File: page.URL.Path, Print: cookie.Name, CWE: "CWE-1004",
			Proof: "Cookie " + cookie.Name + " is set without " + strings.Join(missing, ", "), Why: "A cookie without protection can be read by a script or sent over an open connection. With a sign-in cookie, someone can use the account.", Fix: "Set the cookie with Secure, HttpOnly and SameSite=Lax."})
	}
}

var debugPagePattern = regexp.MustCompile(`Traceback \(most recent call last\)|Werkzeug Debugger|<title>phpinfo\(\)|DEBUG = True</code>|Whoops, looks like something went wrong|at [\w.$]+\([\w]+\.java:\d+\)|goroutine \d+ \[running\]|Symfony Profiler`)

func checkPageText(page sitePage, out *checkOut) {
	if found := debugPagePattern.FindString(page.Body); found != "" {
		out.finding(checkFinding{Part: "web", Rule: "web.debug-page", Title: "A page shows internal details of the program", Severity: "medium", State: findingProven, File: page.URL.Path, CWE: "CWE-215",
			Proof: found, Why: "File names, settings and code parts help an attacker plan the next step.", Fix: "Turn off debug mode on this site and show a plain error page."})
	}
	reportSecrets(page.URL.Path, page.Body, "web", out)
}

func reportSecrets(file, text, part string, out *checkOut) {
	for _, s := range findSecrets(text) {
		severity, state := "critical", findingProven
		if !s.Sure {
			severity, state = "high", findingReview
		}
		if s.Rule == "google-key" {
			severity = "medium"
		}
		line := 1 + strings.Count(text[:s.Start], "\n")
		where := "the code"
		if part == "web" {
			where = "a page that anyone can open"
		}
		out.finding(checkFinding{Part: map[bool]string{true: "web", false: "secret"}[part == "web"], Rule: "secret." + s.Rule, Title: s.Name + " saved in " + where, Severity: severity, State: state, File: file, Line: line, Print: shortPrint(s.Value), CWE: "CWE-798",
			Proof: s.Name + " " + hiddenSecret(s.Value), Why: "Anyone who can read this can use the key. It was not tried against the real service.", Fix: "Replace the key at its provider first. Then take it out of the code and read it from a server setting."})
	}
}

func checkPageParts(page sitePage, found pageLinks, out *checkOut) {
	for _, mixed := range found.Mixed {
		out.finding(checkFinding{Part: "web", Rule: "web.open-script", Title: "A protected page loads a file over an open connection", Severity: "medium", State: findingProven, File: page.URL.Path, Print: mixed, CWE: "CWE-319",
			Proof: mixed, Why: "Someone on the network can change that file, and it then runs in the page.", Fix: "Load the file over https://."})
	}
	for _, form := range found.PasswordForms {
		if strings.HasPrefix(form, "http://") && !strings.HasPrefix(page.URL.String(), "http://127.0.0.1") {
			out.finding(checkFinding{Part: "web", Rule: "web.open-password", Title: "A password is sent without encryption", Severity: "high", State: findingProven, File: page.URL.Path, CWE: "CWE-319",
				Proof: "The form sends to " + strings.SplitN(form, "?", 2)[0], Why: "Anyone on the same network can read the password.", Fix: "Send the form to an https:// address."})
		}
	}
}

// weakLibraries lists page libraries with a public security note and the first version without it.
var weakLibraries = []struct {
	Name, Fixed, Note, Severity string
	File, Text                  *regexp.Regexp
}{
	{"jQuery", "3.5.0", "CVE-2020-11022", "medium", regexp.MustCompile(`(?i)jquery[-.@/]v?(\d+\.\d+\.\d+)(?:[/.\-]|$)`), regexp.MustCompile(`jQuery (?:JavaScript Library )?v(\d+\.\d+\.\d+)`)},
	{"Bootstrap 3", "3.4.1", "CVE-2019-8331", "medium", regexp.MustCompile(`(?i)bootstrap[-.@/]v?(3\.\d+\.\d+)`), regexp.MustCompile(`Bootstrap v(3\.\d+\.\d+)`)},
	{"Bootstrap 4", "4.3.1", "CVE-2019-8331", "medium", regexp.MustCompile(`(?i)bootstrap[-.@/]v?(4\.\d+\.\d+)`), regexp.MustCompile(`Bootstrap v(4\.\d+\.\d+)`)},
	{"Lodash", "4.17.21", "CVE-2021-23337", "high", regexp.MustCompile(`(?i)lodash(?:\.js)?[-.@/]v?(4\.\d+\.\d+)`), regexp.MustCompile(`(?s)lodash.{0,400}?VERSION\s*=\s*['"](4\.\d+\.\d+)['"]`)},
	{"Moment", "2.29.4", "CVE-2022-31129", "high", regexp.MustCompile(`(?i)moment(?:\.js)?[-.@/]v?(2\.\d+\.\d+)`), regexp.MustCompile(`//! version : (2\.\d+\.\d+)`)},
	{"Handlebars", "4.7.7", "CVE-2021-23369", "critical", regexp.MustCompile(`(?i)handlebars(?:\.js)?[-.@/]v?([1-4]\.\d+\.\d+)`), regexp.MustCompile(`(?i)handlebars v([1-4]\.\d+\.\d+)`)},
	{"AngularJS", "99.0.0", "no more security updates since January 2022", "medium", regexp.MustCompile(`(?i)angular(?:\.js|js)?[-.@/]v?(1\.\d+\.\d+)`), regexp.MustCompile(`AngularJS v(1\.\d+\.\d+)`)},
}

func checkLibraries(address, body string, out *checkOut) {
	for _, lib := range weakLibraries {
		m := lib.File.FindStringSubmatch(address)
		if m == nil {
			m = lib.Text.FindStringSubmatch(body[:min(len(body), 200_000)])
		}
		if m == nil || cmpVersion(m[1], lib.Fixed) >= 0 {
			continue
		}
		fix := "Update to version " + lib.Fixed + " or later."
		if lib.Fixed == "99.0.0" {
			fix = "Plan a move to a library that still gets updates."
		}
		out.finding(checkFinding{Part: "web", Rule: "web.weak-library", Title: lib.Name + " " + m[1] + " has a known weakness", Severity: lib.Severity, State: findingReview, File: mustURL(address).Path, Print: lib.Name, CWE: "CWE-1395",
			Proof: lib.Name + " " + m[1] + " (" + lib.Note + ")", Why: "The weakness is public. Whether it can be used depends on how the page uses the library.", Fix: fix})
	}
}

var sourceMapPattern = regexp.MustCompile(`(?m)[#@]\s*sourceMappingURL=([^\s'"*]+)`)

func checkScripts(site *siteReader, scripts []string, hints map[string]bool, out *checkOut) {
	seen, outside, read := map[string]bool{}, 0, 0
	for _, address := range scripts {
		if seen[address] {
			continue
		}
		seen[address] = true
		u := mustURL(address)
		if !site.inScope(u) {
			outside++
			checkLibraries(address, "", out)
			continue
		}
		if read >= webMostScripts {
			out.missed(fmt.Sprintf("Only the first %d script files were read.", webMostScripts))
			break
		}
		read++
		out.progress(min(92, 76+read/3), "Script "+u.Path)
		file, err := site.get(address)
		if err == nil && slices.Contains(site.job.Look, u.Path) && (file.Status == http.StatusNotFound || file.Status == http.StatusGone) {
			out.read(u.Path) // an older file that was taken off the site
			continue
		}
		if err != nil || file.Status != http.StatusOK {
			out.missed("Script " + u.Path + " could not be read.")
			continue
		}
		if !file.Cut {
			out.read(u.Path)
		} else {
			out.skipped("Script " + u.Path + " is very large. Only the first 5 MB were read.")
		}
		checkLibraries(address, file.Body, out)
		reportSecrets(u.Path, file.Body, "web", out)
		if m := sourceMapPattern.FindAllStringSubmatch(file.Body, -1); len(m) > 0 && !strings.HasPrefix(m[len(m)-1][1], "data:") {
			if link, err := u.Parse(m[len(m)-1][1]); err == nil {
				hints[link.String()] = true
			}
		}
	}
	if outside > 0 {
		out.skipped(strconv.Itoa(outside) + " scripts come from other sites. Only their version in the address was looked at.")
	}
}

var (
	apiFilePattern   = regexp.MustCompile(`(?i)(openapi|swagger)[\w.\-]*\.(json|ya?ml)$|/(api-docs|swagger|openapi)/?$`)
	debugLinkPattern = regexp.MustCompile(`(?i)/(phpinfo(\.php)?|actuator(/env|/heapdump)?|_profiler|debug(/pprof)?|server-status|__debug__|elmah\.axd|telescope)/?$`)
)

// checkHints opens only addresses that the pages themselves point to.
func checkHints(site *siteReader, hints map[string]bool, out *checkOut) {
	addresses := []string{}
	for address := range hints {
		addresses = append(addresses, address)
	}
	slices.Sort(addresses)
	for _, address := range addresses {
		u := mustURL(address)
		isMap := strings.HasSuffix(strings.ToLower(u.Path), ".map")
		if !site.inScope(u) || (!isMap && !apiFilePattern.MatchString(u.Path) && !debugLinkPattern.MatchString(u.Path)) {
			continue
		}
		page, err := site.get(address)
		if err != nil || page.Status != http.StatusOK {
			continue
		}
		switch {
		case isMap && strings.Contains(page.Body, `"sources"`):
			severity := "low"
			if strings.Contains(page.Body, `"sourcesContent"`) {
				severity = "medium"
			}
			out.finding(checkFinding{Part: "web", Rule: "web.source-map", Title: "The original source code of the page is public", Severity: severity, State: findingProven, File: u.Path, CWE: "CWE-540",
				Proof: "The source map can be opened", Why: "Anyone can read the code with its names and comments.", Fix: "Don't publish .map files, or allow them only for your own team."})
			reportSecrets(u.Path, page.Body, "web", out)
		case apiFilePattern.MatchString(u.Path) && (strings.Contains(page.Body, "openapi") || strings.Contains(page.Body, "swagger")):
			out.finding(checkFinding{Part: "web", Rule: "web.api-description", Title: "The API description is public", Severity: "low", State: findingReview, File: u.Path, CWE: "CWE-200",
				Proof: "The file can be opened by anyone", Why: "It lists every address of the API. That is fine for a public API, and a help for attackers with a private one.", Fix: "If the API is not public, ask for a sign-in before showing this file."})
		case debugLinkPattern.MatchString(u.Path):
			out.finding(checkFinding{Part: "web", Rule: "web.debug-page", Title: "A page shows internal details of the program", Severity: "high", State: findingProven, File: u.Path, CWE: "CWE-215",
				Proof: "The page " + u.Path + " can be opened by anyone", Why: "Settings, memory and code parts help an attacker plan the next step.", Fix: "Close this address on the public site."})
		}
	}
}
