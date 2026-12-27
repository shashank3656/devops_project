package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The log lines and failed requests around an incident or a release. They are read from the tool the team already has,
// at the moment a person asks. Keys and personal details are hidden first. No line is saved.

const (
	logLinesEachSide = 100
	logLongestLine   = 1000
	logWindow        = 10 * time.Minute
)

var (
	logKeyPattern   = regexp.MustCompile(`^LOG_KEY_[A-Z0-9_]{1,60}$`)
	logServiceNames = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,120}$`)
	logWarnWords    = regexp.MustCompile(`(?i)\bwarn(ing)?\b`)
	logErrorWords   = regexp.MustCompile(`(?i)\b(error|err|fatal|panic|critical|exception|traceback)\b`)

	// Tests replace this to reach a practice tool on this computer.
	logClient = publicOnlyClient(isCheckableIP, func(*url.URL) bool { return false }, 15*time.Second)
)

type logSource struct {
	ProjectID     int    `json:"project_id"`
	LogsAddress   string `json:"logs_address"`
	LogsKey       string `json:"logs_key"`
	LogsQuery     string `json:"logs_query"`
	TracesAddress string `json:"traces_address"`
	TracesKey     string `json:"traces_key"`
}

type logLine struct {
	At    time.Time `json:"at"`
	Text  string    `json:"text"`
	Level string    `json:"level"` // error, warning or ""
}

type failedRequest struct {
	At      time.Time `json:"at"`
	Name    string    `json:"name"`
	Service string    `json:"service"`
	Millis  int       `json:"ms"`
	ID      string    `json:"id"`
}

// logPlace is what a person looks at: one service around one time.
type logPlace struct {
	Kind        string
	ID          int
	ProjectID   int
	Service     string
	Environment string
	At          time.Time
}

// ---- hiding ----

var personalPatterns = []struct {
	pattern *regexp.Regexp
	instead string
}{
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{6,}`), "$1 [hidden]"},
	{regexp.MustCompile(`(?i)(["']?[a-z0-9_.-]*(?:password|passwd|pwd|passphrase|secret|token|api[_-]?key|apikey|authorization|credential|cookie|session[_-]?id|otp|pin[_-]?code)[a-z0-9_.-]*\\?["']?\s*(?:=>|[:=])\s*)(?:\\"[^"\\]*\\"|"(?:[^"\\]|\\.)*"|'[^']*'|[^\s,;&}\]]+)`), "${1}[hidden]"},
	{regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/\s:@]*:[^/\s@]+@`), "${1}[hidden]@"},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.?[A-Za-z0-9_-]*`), "[hidden]"},
	{regexp.MustCompile(`(?i)[a-z0-9._%+-]+(?:@|%40)[a-z0-9-]+(?:\.[a-z0-9-]+)+`), "[email hidden]"},
	{regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){3,7}(?: ?[A-Z0-9]{1,3})?\b`), "[account hidden]"},
	{regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`), "[number hidden]"},
	{regexp.MustCompile(`(?:\+|\b00)\d{1,3}[ ().-]?(?:\d[ ().-]?){7,12}\d\b`), "[phone hidden]"},
	{regexp.MustCompile(`\(\d{3}\) ?\d{3}[ .-]\d{4}\b|\b\d{3}[ .-]\d{3}[ .-]\d{4}\b`), "[phone hidden]"},
}

var (
	cardPattern    = regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`)
	addressPattern = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	keyTextPattern = regexp.MustCompile(`[A-Za-z0-9+/_=-]{40,}`)
	plainIDPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`) // the number of a commit or an image
)

func isCardNumber(text string) bool {
	sum, n := 0, 0
	for i := len(text) - 1; i >= 0; i-- {
		if text[i] < '0' || text[i] > '9' {
			continue
		}
		d := int(text[i] - '0')
		if n%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		n++
	}
	return n >= 13 && sum%10 == 0
}

// hidePersonal hides keys, passwords, emails, phone, card and account numbers, and public addresses of visitors. It
// can't know the names of people.
func hidePersonal(text string) string {
	text = maskSecrets(text)
	for _, one := range personalPatterns {
		text = one.pattern.ReplaceAllString(text, one.instead)
	}
	text = cardPattern.ReplaceAllStringFunc(text, func(found string) string {
		if isCardNumber(found) {
			return "[card hidden]"
		}
		return found
	})
	text = keyTextPattern.ReplaceAllStringFunc(text, func(found string) string {
		if plainIDPattern.MatchString(found) || randomness(found) < 4 || strings.Count(found, "/") > 3 {
			return found
		}
		return "[hidden]"
	})
	return addressPattern.ReplaceAllStringFunc(text, func(found string) string {
		if ip := net.ParseIP(found); ip != nil && isPublicIP(ip) {
			return "[address hidden]"
		}
		return found
	})
}

func cleanLogLine(text string) string {
	// It is hidden before it is cut, so half a key at the end is not left over.
	const mostRead = 16 << 10
	cut := len(text) > mostRead
	text = hidePersonal(cutText(text, mostRead))
	if cut || len(text) > logLongestLine {
		text = cutText(text, logLongestLine) + "…"
	}
	return text
}

// ---- the tool ----

func logKey(name string) (string, error) {
	if !logKeyPattern.MatchString(name) {
		return "", errors.New("The name of the key is not allowed.")
	}
	key := strings.TrimSpace(os.Getenv(name))
	if key == "" {
		return "", errors.New("The read-only key is not set on the server.")
	}
	return key, nil
}

func readLogTool(address, keyName string, query url.Values, out any) error {
	key, err := logKey(keyName)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodGet, address+"?"+query.Encode(), nil)
	if err != nil {
		return errors.New("The address of the log tool is not valid.")
	}
	if user, password, both := strings.Cut(key, ":"); both {
		req.SetBasicAuth(user, password)
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := logClient.Do(req)
	if err != nil {
		return errors.New("The log tool did not answer.")
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return errors.New("The log tool refused the key.")
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("The log tool answered with an error (%d).", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out) != nil {
		return errors.New("The answer of the log tool could not be read.")
	}
	return nil
}

func logLevel(label, text string) string {
	word := firstNonEmpty(label, cutText(text, 300))
	switch {
	case logErrorWords.MatchString(word):
		return "error"
	case logWarnWords.MatchString(word):
		return "warning"
	}
	return ""
}

func (s logSource) readLines(place logPlace) ([]logLine, error) {
	query := strings.NewReplacer("{service}", place.Service, "{environment}", place.Environment).Replace(s.LogsQuery)
	out := []logLine{}
	read := func(from, to time.Time, direction string) error {
		var answer struct {
			Data struct {
				Result []struct {
					Stream map[string]string `json:"stream"`
					Values [][]any           `json:"values"`
				} `json:"result"`
			} `json:"data"`
		}
		err := readLogTool(s.LogsAddress+"/loki/api/v1/query_range", s.LogsKey, url.Values{"query": {query}, "direction": {direction}, "limit": {strconv.Itoa(logLinesEachSide)},
			"start": {strconv.FormatInt(from.UnixNano(), 10)}, "end": {strconv.FormatInt(to.UnixNano(), 10)}}, &answer)
		if err != nil {
			return err
		}
		for _, stream := range answer.Data.Result {
			for _, value := range stream.Values {
				if len(value) < 2 {
					continue
				}
				nanos, err := strconv.ParseInt(fmt.Sprint(value[0]), 10, 64)
				text, isText := value[1].(string)
				if err != nil || !isText {
					continue
				}
				out = append(out, logLine{At: time.Unix(0, nanos).UTC(), Text: cleanLogLine(text), Level: logLevel(firstNonEmpty(stream.Stream["level"], stream.Stream["detected_level"]), text)})
			}
		}
		return nil
	}
	// The lines nearest to the time come first, on both sides of it.
	if err := read(place.At.Add(-logWindow), place.At, "backward"); err != nil {
		return nil, err
	}
	if err := read(place.At, place.At.Add(logWindow), "forward"); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b logLine) int { return a.At.Compare(b.At) })
	return out[:min(len(out), 2*logLinesEachSide)], nil
}

func (s logSource) readFailedRequests(place logPlace) ([]failedRequest, error) {
	var answer struct {
		Traces []struct {
			ID      string `json:"traceID"`
			Service string `json:"rootServiceName"`
			Name    string `json:"rootTraceName"`
			Start   string `json:"startTimeUnixNano"`
			Millis  int    `json:"durationMs"`
		} `json:"traces"`
	}
	err := readLogTool(s.TracesAddress+"/api/search", s.TracesKey, url.Values{"q": {fmt.Sprintf("{resource.service.name=%q && status=error}", place.Service)}, "limit": {"20"},
		"start": {strconv.FormatInt(place.At.Add(-logWindow).Unix(), 10)}, "end": {strconv.FormatInt(place.At.Add(logWindow).Unix(), 10)}}, &answer)
	if err != nil {
		return nil, err
	}
	out := []failedRequest{}
	for _, one := range answer.Traces[:min(len(answer.Traces), 20)] {
		nanos, err := strconv.ParseInt(one.Start, 10, 64)
		if err != nil {
			continue
		}
		out = append(out, failedRequest{At: time.Unix(0, nanos).UTC(), Name: cleanLogLine(one.Name), Service: cleanLogLine(one.Service), Millis: one.Millis, ID: cutText(one.ID, 40)})
	}
	slices.SortStableFunc(out, func(a, b failedRequest) int { return a.At.Compare(b.At) })
	return out, nil
}

func loadLogSource(project int) (logSource, bool) {
	s := logSource{ProjectID: project}
	if DB == nil || project <= 0 {
		return s, false
	}
	err := queryRowContext(`SELECT logs_address, logs_key, logs_query, traces_address, traces_key FROM log_sources WHERE project_id = $1`, project).Scan(&s.LogsAddress, &s.LogsKey, &s.LogsQuery, &s.TracesAddress, &s.TracesKey)
	return s, err == nil
}

// ---- addresses ----

// serveLogs answers GET …/{id}/logs for an incident and for a change. ?what=requests gives the failed requests.
func serveLogs(w http.ResponseWriter, r *http.Request, userID int, place logPlace) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	if place.ProjectID > 0 && !vulnProjectVisibleToUser(userID, place.ProjectID) {
		writeAPIError(w, r, http.StatusForbidden, "Only people of this project can read its logs.", nil)
		return
	}
	source, set := loadLogSource(place.ProjectID)
	requests := r.URL.Query().Get("what") == "requests"
	answer := map[string]any{"status": "ok", "lines": []logLine{}, "requests": []failedRequest{}, "why": "", "at": place.At,
		"link": logsAddress(logPattern(place.ProjectID), place.Service, place.At), "has_logs": set && source.LogsAddress != "", "has_requests": set && source.TracesAddress != "",
		"project_id": place.ProjectID, "admin": k8sSeesAll(userID)}
	finish := func(why string) {
		answer["why"] = why
		_ = writeJSONResponse(w, http.StatusOK, answer)
	}
	if r.URL.Query().Get("look") == "true" { // what can be read, without reading it
		finish("")
		return
	}
	switch {
	case place.ProjectID <= 0:
		finish("This record has no project, so we don't know where its logs are.")
		return
	case !set || (requests && source.TracesAddress == "") || (!requests && source.LogsAddress == ""):
		finish("No log tool is connected to this project.")
		return
	case !logServiceNames.MatchString(place.Service) || (place.Environment != "" && !logServiceNames.MatchString(place.Environment)):
		finish("This record does not name a service that we can search for.")
		return
	}
	// A view that can't be recorded is refused.
	what := map[bool]string{true: "failed requests", false: "log lines"}[requests]
	if err := saveAuditLog(&userID, "logs_viewed", place.Kind, strconv.Itoa(place.ID), fmt.Sprintf("what=%s project_id=%d service=%s ai=%t", what, place.ProjectID, place.Service, r.URL.Query().Get("ai") == "true")); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "This view could not be recorded, so nothing is shown.", err)
		return
	}
	if requests {
		found, err := source.readFailedRequests(place)
		if err != nil {
			finish(err.Error())
			return
		}
		answer["requests"] = found
		if len(found) == 0 {
			finish("The tool knows no failed request of this service at that time. The name of the service there may be different.")
			return
		}
		finish("")
		return
	}
	lines, err := source.readLines(place)
	if err != nil {
		finish(err.Error())
		return
	}
	answer["lines"] = lines
	if len(lines) == 0 {
		finish("The tool has no lines of this service at that time. The name of the service there may be different.")
		return
	}
	if r.URL.Query().Get("ai") == "true" {
		var words causeWords
		outcome := askModelForm(aiReliability, userID, "log lines", `"data" holds log lines of one service around a problem. Say in two or three sentences what stands out in the lines, and which one check to do first. Nothing is proven, so use words like "may" and never say what the cause is. Form: {"summary":"","first_check":""}.`,
			map[string]any{"service": place.Service, "problem_at": place.At}, []modelData{{Text: linesForModel(lines, place.At)}}, &words, func() error { return checkCauseWords(&words) })
		answer["ai_note"] = aiNote(outcome)
		if outcome == assistantOutcomeAnswered {
			answer["ai"] = words
		}
	}
	finish("")
}

// linesForModel sends the errors first and then what is nearest to the problem. Every line is hidden already.
func linesForModel(lines []logLine, at time.Time) string {
	chosen := slices.Clone(lines)
	far := func(l logLine) time.Duration { return l.At.Sub(at).Abs() }
	slices.SortStableFunc(chosen, func(a, b logLine) int {
		if (a.Level == "error") != (b.Level == "error") {
			return map[bool]int{true: -1, false: 1}[a.Level == "error"]
		}
		return int(far(a).Milliseconds() - far(b).Milliseconds())
	})
	chosen = chosen[:min(len(chosen), 40)]
	slices.SortStableFunc(chosen, func(a, b logLine) int { return a.At.Compare(b.At) })
	text := &strings.Builder{}
	for _, l := range chosen {
		_, _ = fmt.Fprintf(text, "%s %s\n", l.At.Format(time.TimeOnly), cutText(l.Text, 300))
	}
	return text.String()
}

func cleanToolAddress(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || len(raw) > 500 {
		return "", errors.New("Enter an address that starts with https:// and has no key in it.")
	}
	return raw, nil
}

// logSourceHandler: GET and PUT /api/devops/log-source. The key itself is never sent here, only the name of the server
// setting that holds it. Only an administrator sets it, because the server sends the key to this address.
func logSourceHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	if !k8sSeesAll(userID) {
		writeAPIError(w, r, http.StatusForbidden, "Only an administrator can connect a log tool.", nil)
		return
	}
	switch r.Method {
	case http.MethodGet:
		project, _ := strconv.Atoi(r.URL.Query().Get("project_id"))
		source, set := loadLogSource(project)
		ready := func(name string) bool { _, err := logKey(name); return err == nil }
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "source": source, "set": set, "logs_key_ready": ready(source.LogsKey), "traces_key_ready": ready(source.TracesKey)})
	case http.MethodPut:
		var s logSource
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 10_000)).Decode(&s) != nil {
			writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
			return
		}
		if problem := saveLogSource(userID, s); problem != "" {
			writeAPIError(w, r, http.StatusBadRequest, problem, nil)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok"})
	default:
		writeMethodNotAllowed(w, r)
	}
}

func saveLogSource(userID int, s logSource) string {
	if !slices.Contains(openProjectIDs(userID), s.ProjectID) {
		return "Choose a project."
	}
	var errA, errB error
	s.LogsAddress, errA = cleanToolAddress(s.LogsAddress)
	s.TracesAddress, errB = cleanToolAddress(s.TracesAddress)
	if err := errors.Join(errA, errB); err != nil {
		return "Enter an address that starts with https:// and has no key in it."
	}
	s.LogsKey, s.TracesKey, s.LogsQuery = strings.TrimSpace(s.LogsKey), strings.TrimSpace(s.TracesKey), strings.TrimSpace(s.LogsQuery)
	if (s.LogsAddress != "" && !logKeyPattern.MatchString(s.LogsKey)) || (s.TracesAddress != "" && !logKeyPattern.MatchString(s.TracesKey)) {
		return "Enter the name of a server setting that starts with LOG_KEY_. Never enter the key itself."
	}
	if s.LogsAddress != "" && (!strings.Contains(s.LogsQuery, `"{service}"`) || !strings.HasPrefix(s.LogsQuery, "{") || len(s.LogsQuery) > 500) {
		return `The search must hold "{service}" with the quotes, for example {app="{service}"}.`
	}
	change := func() error {
		_, err := execContext(`DELETE FROM log_sources WHERE project_id = $1`, s.ProjectID)
		return err
	}
	if s.LogsAddress != "" || s.TracesAddress != "" {
		change = func() error {
			_, err := execContext(`INSERT INTO log_sources (project_id, logs_address, logs_key, logs_query, traces_address, traces_key, updated_by) VALUES ($1,$2,$3,$4,$5,$6,$7)
				ON CONFLICT (project_id) DO UPDATE SET logs_address = $2, logs_key = $3, logs_query = $4, traces_address = $5, traces_key = $6, updated_by = $7, updated_at = NOW()`,
				s.ProjectID, s.LogsAddress, s.LogsKey, s.LogsQuery, s.TracesAddress, s.TracesKey, userID)
			return err
		}
	}
	if recordedAccessChange(&userID, "log_source_set", "project", strconv.Itoa(s.ProjectID), fmt.Sprintf("logs=%s traces=%s", s.LogsAddress, s.TracesAddress), change) != nil {
		return "The log tool could not be saved."
	}
	return ""
}
