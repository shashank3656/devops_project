package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The API check reads an OpenAPI description and tests the running API. It sends GET requests only, uses
// harmless marks in place of attack text, and never sends many requests at once.

type apiCheck struct {
	Description string            `json:"description"`       // OpenAPI 3 or Swagger 2, as JSON
	Base        string            `json:"base"`              // where the API answers
	First       string            `json:"first,omitempty"`   // Authorization value of test user 1
	Second      string            `json:"second,omitempty"`  // Authorization value of test user 2
	Samples     map[string]string `json:"samples,omitempty"` // a value for each path or query name, owned by user 1
	Active      bool              `json:"active"`
}

type apiParameter struct {
	Name, In string
	Required bool
	Example  string
}

type apiOperation struct {
	Method, Path string
	Signed       bool // the description says that a sign-in is needed
	Told         bool // the description says anything about a sign-in
	Parameters   []apiParameter
}

const apiMostOperations = 200

func readAPIDescription(raw string) ([]apiOperation, []string, error) {
	var doc struct {
		OpenAPI  string                                `json:"openapi"`
		Swagger  string                                `json:"swagger"`
		Security []map[string]any                      `json:"security"`
		Servers  []struct{ URL string }                `json:"servers"`
		Schemes  []string                              `json:"schemes"`
		Paths    map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, nil, errors.New("The API file could not be read. Upload an OpenAPI file in JSON form.")
	}
	if (doc.OpenAPI == "" && doc.Swagger == "") || len(doc.Paths) == 0 {
		return nil, nil, errors.New("This is not an OpenAPI file, or it lists no addresses.")
	}
	open := []string{}
	for _, server := range doc.Servers {
		if strings.HasPrefix(server.URL, "http://") {
			open = append(open, server.URL)
		}
	}
	if slices.Contains(doc.Schemes, "http") {
		open = append(open, "schemes: http")
	}
	type rawParameter struct {
		Name     string `json:"name"`
		In       string `json:"in"`
		Required bool   `json:"required"`
		Example  any    `json:"example"`
		Schema   struct {
			Example any `json:"example"`
			Default any `json:"default"`
		} `json:"schema"`
	}
	convert := func(list []rawParameter) []apiParameter {
		out := []apiParameter{}
		for _, p := range list {
			example := ""
			for _, value := range []any{p.Example, p.Schema.Example, p.Schema.Default} {
				if value != nil && example == "" {
					example = fmt.Sprint(value)
				}
			}
			if p.Name != "" {
				out = append(out, apiParameter{p.Name, p.In, p.Required, example})
			}
		}
		return out
	}
	operations := []apiOperation{}
	for address, methods := range doc.Paths {
		shared := []rawParameter{}
		_ = json.Unmarshal(methods["parameters"], &shared)
		for method, body := range methods {
			if !slices.Contains([]string{"get", "post", "put", "patch", "delete"}, method) {
				continue
			}
			var one struct {
				Security   *[]map[string]any `json:"security"`
				Parameters []rawParameter    `json:"parameters"`
			}
			if json.Unmarshal(body, &one) != nil {
				continue
			}
			security, told := doc.Security, doc.Security != nil
			if one.Security != nil {
				security, told = *one.Security, true
			}
			signed := len(security) > 0 && !slices.ContainsFunc(security, func(s map[string]any) bool { return len(s) == 0 })
			operations = append(operations, apiOperation{strings.ToUpper(method), address, signed, told, convert(append(shared, one.Parameters...))})
		}
	}
	slices.SortFunc(operations, func(a, b apiOperation) int { return strings.Compare(a.Path+" "+a.Method, b.Path+" "+b.Method) })
	return operations, open, nil
}

var pathNamePattern = regexp.MustCompile(`\{([^}]+)\}`)

// address fills in the names. It answers false when a needed value is missing.
func (o apiOperation) address(base string, samples map[string]string, change map[string]string) (string, bool) {
	ok := true
	value := func(name string) string {
		if v, has := change[name]; has {
			return v
		}
		if v := samples[name]; v != "" {
			return v
		}
		for _, p := range o.Parameters {
			if p.Name == name {
				return p.Example
			}
		}
		return ""
	}
	filled := pathNamePattern.ReplaceAllStringFunc(o.Path, func(match string) string {
		v := value(match[1 : len(match)-1])
		if v == "" {
			ok = false
		}
		return url.PathEscape(v)
	})
	query := url.Values{}
	for _, p := range o.Parameters {
		if p.In != "query" {
			continue
		}
		if v := value(p.Name); v != "" {
			query.Set(p.Name, v)
		} else if p.Required {
			ok = false
		}
	}
	full := strings.TrimRight(base, "/") + filled
	if len(query) > 0 {
		full += "?" + query.Encode()
	}
	return full, ok
}

var (
	databaseErrorPattern = regexp.MustCompile(`(?i)SQL syntax|syntax error at or near|unterminated quoted string|SQLSTATE|ORA-\d{5}|sqlite3?\.OperationalError|unclosed quotation mark|psycopg2\.errors|SequelizeDatabaseError`)
	redirectNamePattern  = regexp.MustCompile(`(?i)^(next|url|redirect|redirect_ur[il]|return|return_to|returnurl|continue|dest|destination|goto|callback)$`)
	objectNamePattern    = regexp.MustCompile(`(?i)(^id$|_id$|Id$|uuid|number$|slug$|key$)`)
)

func runAPICheck(ctx context.Context, job checkJob, out *checkOut) error {
	if job.API == nil {
		return errors.New("The API file is missing.")
	}
	operations, open, err := readAPIDescription(job.API.Description)
	if err != nil {
		return err
	}
	if len(operations) > apiMostOperations {
		out.skipped(fmt.Sprintf("The file lists %d addresses. Only the first %d were checked.", len(operations), apiMostOperations))
		operations = operations[:apiMostOperations]
	}
	checkAPIFile(operations, open, out)
	out.checked(fmt.Sprintf("The API file with %d addresses", len(operations)))
	if !job.API.Active {
		out.missed("The running API. An active test needs proof that you own it.")
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	site := newSiteReader(ctx, job)
	defer site.close()
	noValue, other := []string{}, 0
	for i, operation := range operations {
		if ctx.Err() != nil {
			out.missed("The time limit was reached. The rest of the addresses were not tested.")
			break
		}
		out.progress(10+i*85/len(operations), operation.Method+" "+operation.Path)
		if operation.Method != http.MethodGet {
			other++
			continue
		}
		address, ok := operation.address(job.API.Base, job.API.Samples, nil)
		if !ok {
			noValue = append(noValue, operation.Path)
			continue
		}
		testAPIOperation(site, job, operation, address, out)
	}
	out.checked("Sign-in on each GET address, access between two users, unsafe database commands, text put into pages, redirects, and errors that show details")
	if other > 0 {
		out.skipped(fmt.Sprintf("%d addresses that change data. This check only reads.", other))
	}
	if len(noValue) > 0 {
		out.skipped(fmt.Sprintf("%d addresses need a sample value, for example %s.", len(noValue), noValue[0]))
	}
	if job.API.Second == "" || job.API.First == "" {
		out.skipped("Access between two users. Add two test users to check it.")
	}
	out.skipped("Requests from the server to other addresses, business rules and overload. These need a person or their own setup.")
	return nil
}

func checkAPIFile(operations []apiOperation, open []string, out *checkOut) {
	for _, server := range open {
		out.finding(checkFinding{Part: "api", Rule: "api.open-server", Title: "The API is offered without encryption", Severity: "high", State: findingReview, File: "API file", Print: server, CWE: "CWE-319",
			Proof: server, Why: "Keys and data can be read on the way.", Fix: "List only https:// addresses and close http://."})
	}
	for _, o := range operations {
		if o.Signed || !(o.Method != http.MethodGet || pathNamePattern.MatchString(o.Path)) {
			continue
		}
		severity := "medium"
		if o.Method != http.MethodGet {
			severity = "high"
		}
		note := "The file says that no sign-in is needed"
		if !o.Told {
			note = "The file does not say whether a sign-in is needed"
		}
		out.finding(checkFinding{Part: "api", Rule: "api.no-sign-in-described", Title: "An address that changes data or shows one record has no sign-in in the API file", Severity: severity, State: findingReview, File: o.Method + " " + o.Path, CWE: "CWE-306",
			Proof: note, Why: "If the API works as described, anyone can use this address.", Fix: "Ask for a sign-in on this address, and write it in the API file."})
	}
}

func testAPIOperation(site *siteReader, job checkJob, o apiOperation, address string, out *checkOut) {
	at := o.Method + " " + o.Path
	signed := http.Header{}
	if job.API.First != "" {
		signed.Set("Authorization", job.API.First)
	}
	normal, err := site.send(http.MethodGet, address, signed)
	if err != nil {
		out.missed(at + " did not answer.")
		return
	}
	if debugPagePattern.MatchString(normal.Body) {
		out.finding(checkFinding{Part: "api", Rule: "api.error-details", Title: "An answer shows internal details of the program", Severity: "medium", State: findingProven, File: at, CWE: "CWE-209",
			Proof: debugPagePattern.FindString(normal.Body), Why: "File names and code parts help an attacker plan the next step.", Fix: "Answer with a short message and keep the details in the log."})
	}
	works := normal.Status >= 200 && normal.Status < 300
	if works && o.Signed {
		if stranger, err := site.send(http.MethodGet, address, nil); err == nil && stranger.Status >= 200 && stranger.Status < 300 && sameAnswer(normal.Body, stranger.Body) {
			out.finding(checkFinding{Part: "api", Rule: "api.no-sign-in", Title: "An address answers without a sign-in", Severity: "critical", State: findingProven, File: at, CWE: "CWE-306",
				Proof: fmt.Sprintf("Status %d and the same answer without a sign-in", stranger.Status), Why: "Anyone can read this data.", Fix: "Check the sign-in before this address answers."})
		}
	}
	hasObject := slices.ContainsFunc(pathNamePattern.FindAllStringSubmatch(o.Path, -1), func(m []string) bool { return objectNamePattern.MatchString(m[1]) })
	if works && hasObject && job.API.First != "" && job.API.Second != "" {
		if second, err := site.send(http.MethodGet, address, http.Header{"Authorization": {job.API.Second}}); err == nil && second.Status >= 200 && second.Status < 300 && sameAnswer(normal.Body, second.Body) {
			out.finding(checkFinding{Part: "api", Rule: "api.other-persons-record", Title: "One user can read a record of another user", Severity: "critical", State: findingProven, File: at, CWE: "CWE-639",
				Proof: "Test user 2 got the same record as its owner", Why: "Any signed-in person can read the data of others by changing a number.", Fix: "Check for each record that it belongs to the person or to their team."})
		}
	}
	for _, p := range o.Parameters {
		if p.In != "query" {
			continue
		}
		testAPIParameter(site, job, o, p.Name, normal, signed, out)
	}
}

func testAPIParameter(site *siteReader, job checkJob, o apiOperation, name string, normal sitePage, signed http.Header, out *checkOut) {
	at := o.Method + " " + o.Path
	send := func(value string) (sitePage, bool) {
		address, ok := o.address(job.API.Base, job.API.Samples, map[string]string{name: value})
		if !ok {
			return sitePage{}, false
		}
		page, err := site.send(http.MethodGet, address, signed)
		return page, err == nil
	}
	if redirectNamePattern.MatchString(name) {
		const away = "https://check.opstrellis.invalid/"
		if page, ok := send(away); ok && page.Status >= 300 && page.Status < 400 && strings.HasPrefix(page.Header.Get("Location"), away) {
			out.finding(checkFinding{Part: "api", Rule: "api.open-redirect", Title: "A visitor can be sent to any address", Severity: "medium", State: findingProven, File: at, Print: name, CWE: "CWE-601",
				Proof: "The value of " + name + " was used as the next address", Why: "A link to your site can end on a fake sign-in page.", Fix: "Allow only paths on your own site or a fixed list."})
		}
		return
	}
	// One quote mark is harmless. It only shows whether the text reaches the database unchanged.
	if page, ok := send("otcheck'"); ok && databaseErrorPattern.MatchString(page.Body) && !databaseErrorPattern.MatchString(normal.Body) {
		out.finding(checkFinding{Part: "api", Rule: "api.sql", Title: "Text from a request reaches the database as a command", Severity: "critical", State: findingProven, File: at, Print: name, CWE: "CWE-89",
			Proof: "A single quote in " + name + " gave a database error: " + databaseErrorPattern.FindString(page.Body), Why: "Someone can read or change all data in the database.", Fix: "Use placeholders and pass the value as an argument."})
	}
	const mark = `otcheck<i data-ot="1">`
	if page, ok := send(mark); ok && strings.Contains(page.Header.Get("Content-Type"), "html") && strings.Contains(page.Body, mark) {
		out.finding(checkFinding{Part: "api", Rule: "api.text-in-page", Title: "Text from the address is put into the page as HTML", Severity: "high", State: findingProven, File: at, Print: name, CWE: "CWE-79",
			Proof: "The mark in " + name + " came back unchanged", Why: "A link can carry a script that runs for the person who opens it.", Fix: "Escape the value before it is put into the page."})
	}
}

// sameAnswer ignores an empty answer, which proves nothing.
func sameAnswer(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a == b && len(a) > 2 && a != "null"
}
