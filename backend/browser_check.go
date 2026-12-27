package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A few pages of a site are opened in a real browser. It looks for text that runs as a script, and for keys that the
// page keeps in the browser. The browser has no network of its own: every request comes to us, and only a plain visit
// to the approved address is answered. So it can't open another site, send a form or reach something inside.

const (
	browserMostPages    = 5
	browserMostRequests = 60 // for one page
	browserPageTime     = 12 * time.Second
	browserMostFields   = 12
	browserSetting      = "CHECK_BROWSER_PATH"
)

// planBrowser decides whether this site may be opened in a real browser. The proof of ownership is always needed.
func planBrowser(job *checkJob, target checkTarget) {
	now, program := time.Now(), strings.TrimSpace(os.Getenv(browserSetting))
	switch {
	case !target.proven(now):
		job.NoLook = "A real browser was not used. Prove that you own this site first."
	case program == "":
		job.NoLook = "A real browser is not set up on this server, so scripts that run from typed text were not looked for."
	default:
		job.Browser, job.NoCage = program, os.Getenv("CHECK_BROWSER_NO_SANDBOX") == "true"
		job.Typing = checkProblem(target, checkActive, true, 0, now) == ""
	}
}

type browserMessage struct {
	ID      int             `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Session string          `json:"sessionId,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// browserPipe talks to the browser over two pipes, so no port is opened on the server.
type browserPipe struct {
	out     io.Writer
	mu      sync.Mutex
	next    int
	waiting map[int]chan browserMessage
	ended   chan struct{}
	event   func(browserMessage)
}

func (b *browserPipe) read(in io.Reader) {
	defer close(b.ended)
	from := bufio.NewReaderSize(in, 64<<10)
	for {
		raw, err := from.ReadBytes(0)
		if err != nil {
			return
		}
		var m browserMessage
		if json.Unmarshal(raw[:len(raw)-1], &m) != nil {
			continue
		}
		if m.ID == 0 {
			b.event(m)
			continue
		}
		b.mu.Lock()
		answer := b.waiting[m.ID]
		delete(b.waiting, m.ID)
		b.mu.Unlock()
		if answer != nil {
			answer <- m
		}
	}
}

func (b *browserPipe) send(session, method string, params any) (chan browserMessage, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	answer := make(chan browserMessage, 1)
	b.waiting[b.next] = answer
	line, err := json.Marshal(browserMessage{ID: b.next, Method: method, Session: session, Params: raw})
	if err != nil {
		return nil, err
	}
	_, err = b.out.Write(append(line, 0))
	return answer, err
}

func (b *browserPipe) call(ctx context.Context, session, method string, params, out any) error {
	answer, err := b.send(session, method, params)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-b.ended:
		return errors.New("the browser ended")
	case m := <-answer:
		if m.Error != nil {
			return errors.New(m.Error.Message)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(m.Result, out)
	}
}

type pausedRequest struct {
	ID      string `json:"requestId"`
	Request struct {
		URL    string `json:"url"`
		Method string `json:"method"`
	} `json:"request"`
	Type string `json:"resourceType"`
}

type siteBrowser struct {
	pipe    *browserPipe
	site    *siteReader
	fetch   sync.Mutex // one request at a time, at the agreed speed
	left    atomic.Int64
	refused atomic.Int64
	marks   sync.Map
	saved   sync.Map // files that were read already, by address
}

// answer gives the browser one file, or refuses it.
func (b *siteBrowser) answer(ctx context.Context, session string, p pausedRequest) {
	refuse := func() {
		b.refused.Add(1)
		_, _ = b.pipe.send(session, "Fetch.failRequest", map[string]any{"requestId": p.ID, "errorReason": "BlockedByClient"})
	}
	u, err := url.Parse(p.Request.URL)
	if err != nil || p.Request.Method != http.MethodGet || !b.site.inScope(u) || changingLinkPattern.MatchString(u.Path) || b.left.Add(-1) < 0 {
		refuse()
		return
	}
	u.Fragment = ""
	page, known := sitePage{}, false
	if value, ok := b.saved.Load(u.String()); ok {
		page, known = value.(sitePage)
	}
	if !known {
		b.fetch.Lock()
		page, err = b.site.get(u.String())
		b.fetch.Unlock()
		if err != nil || page.Cut {
			refuse()
			return
		}
		if p.Type != "Document" && p.Type != "XHR" && p.Type != "Fetch" {
			b.saved.Store(u.String(), page)
		}
	}
	headers := []map[string]string{}
	for name, values := range page.Header {
		switch strings.ToLower(name) {
		case "content-length", "content-encoding", "transfer-encoding", "connection", "location":
			continue
		}
		for _, value := range values {
			headers = append(headers, map[string]string{"name": name, "value": value})
		}
	}
	status := page.Status
	if status >= 300 && status < 400 {
		status = http.StatusNoContent // a move to another place is not followed
	}
	if _, err := b.pipe.send(session, "Fetch.fulfillRequest", map[string]any{"requestId": p.ID, "responseCode": status, "responseHeaders": headers, "body": base64.StdEncoding.EncodeToString([]byte(page.Body))}); err != nil && ctx.Err() == nil {
		refuse()
	}
}

func (b *siteBrowser) onEvent(ctx context.Context, m browserMessage) {
	switch m.Method {
	case "Fetch.requestPaused":
		var p pausedRequest
		if json.Unmarshal(m.Params, &p) == nil {
			go b.answer(ctx, m.Session, p)
		}
	case "Page.javascriptDialogOpening":
		go func() { _, _ = b.pipe.send(m.Session, "Page.handleJavaScriptDialog", map[string]any{"accept": false}) }()
	case "Runtime.bindingCalled":
		var ran struct {
			Name    string `json:"name"`
			Payload string `json:"payload"`
		}
		if json.Unmarshal(m.Params, &ran) == nil && ran.Name == browserMarkName {
			b.marks.Store(ran.Payload, true)
		}
	}
}

const browserMarkName = "opstrellisRan"

// markText only tells us that it ran. It changes nothing and sends nothing.
func markText(mark string) string {
	return `"'><img src="data:," onerror="` + browserMarkName + `('` + mark + `')">`
}

// openPage uses a new, empty browser profile for every page.
func (b *siteBrowser) openPage(ctx context.Context, address string, use func(session string) error) error {
	ctx, cancel := context.WithTimeout(ctx, browserPageTime+20*time.Second)
	defer cancel()
	var profile struct {
		ID string `json:"browserContextId"`
	}
	if err := b.pipe.call(ctx, "", "Target.createBrowserContext", map[string]any{"disposeOnDetach": true}, &profile); err != nil {
		return err
	}
	defer func() {
		_, _ = b.pipe.send("", "Target.disposeBrowserContext", map[string]any{"browserContextId": profile.ID})
	}()
	var target struct {
		ID string `json:"targetId"`
	}
	if err := b.pipe.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "browserContextId": profile.ID}, &target); err != nil {
		return err
	}
	var attached struct {
		Session string `json:"sessionId"`
	}
	if err := b.pipe.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target.ID, "flatten": true}, &attached); err != nil {
		return err
	}
	b.left.Store(browserMostRequests)
	for _, step := range []struct {
		method string
		params any
	}{
		{"Fetch.enable", map[string]any{"patterns": []map[string]string{{"urlPattern": "*"}}}},
		{"Network.enable", struct{}{}},
		{"Network.setBypassServiceWorker", map[string]any{"bypass": true}},
		{"Page.enable", struct{}{}},
		{"Runtime.enable", struct{}{}},
		{"Runtime.addBinding", map[string]any{"name": browserMarkName}},
		{"Page.navigate", map[string]any{"url": address}},
	} {
		if err := b.pipe.call(ctx, attached.Session, step.method, step.params, nil); err != nil {
			return err
		}
	}
	b.settle(ctx, attached.Session)
	return use(attached.Session)
}

// settle waits until the page has loaded and gives its scripts a moment.
func (b *siteBrowser) settle(ctx context.Context, session string) {
	for end := time.Now().Add(browserPageTime); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(150 * time.Millisecond) {
		state := ""
		if b.run(ctx, session, `location.href === "about:blank" ? "" : document.readyState`, &state) == nil && state == "complete" {
			break
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(700 * time.Millisecond):
	}
}

func (b *siteBrowser) run(ctx context.Context, session, script string, out any) error {
	var answer struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Problem *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := b.pipe.call(ctx, session, "Runtime.evaluate", map[string]any{"expression": script, "returnByValue": true}, &answer); err != nil {
		return err
	}
	if answer.Problem != nil {
		return errors.New(answer.Problem.Text)
	}
	return json.Unmarshal(answer.Result.Value, out)
}

func (b *siteBrowser) ran(mark string) bool {
	_, ok := b.marks.Load(mark)
	return ok
}

var (
	keptKeyNames = regexp.MustCompile(`(?i)(token|jwt|secret|passw|api[_-]?key|credential|session|auth)`)
	keptKeyText  = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)
)

type keptValue struct {
	Place string `json:"place"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// keptKey says what kind of key a page keeps where every script of the page can read it. The value is never shown.
func keptKey(v keptValue) (kind, state string) {
	for _, found := range findSecrets(v.Value) {
		return found.Name, findingProven
	}
	if keptKeyText.MatchString(v.Value) {
		return "sign-in key", findingProven
	}
	value := strings.Trim(v.Value, `"`)
	if keptKeyNames.MatchString(v.Name) && len(value) >= 20 && !strings.ContainsAny(value, " {[") && randomness(value) >= 3 {
		return "possible key", findingReview
	}
	return "", ""
}

const readKeptValues = `(() => {
	const out = [];
	const add = (place, name, value) => { if (out.length < 200) out.push({ place, name: String(name).slice(0, 100), value: String(value).slice(0, 5000) }); };
	for (const [place, box] of [["localStorage", () => localStorage], ["sessionStorage", () => sessionStorage]]) {
		try { const store = box(); for (let i = 0; i < store.length; i++) add(place, store.key(i), store.getItem(store.key(i))); } catch { /* the page has none */ }
	}
	return out;
})()`

// typeIntoFields writes text as a person would. It never presses a button and never sends a form.
const typeIntoFields = `((texts) => {
	const fields = [...document.querySelectorAll('input:not([type]),input[type=text],input[type=search],input[type=url],textarea')].filter((f) => !f.disabled && !f.readOnly).slice(0, texts.length);
	return fields.map((field, i) => {
		const box = field instanceof HTMLTextAreaElement ? HTMLTextAreaElement : HTMLInputElement;
		field.focus();
		Object.getOwnPropertyDescriptor(box.prototype, 'value').set.call(field, texts[i]);
		for (const name of ['input', 'keyup', 'change']) field.dispatchEvent(new Event(name, { bubbles: true }));
		field.blur();
		return (field.name || field.id || field.placeholder || 'field ' + (i + 1)).slice(0, 60);
	});
})`

func (b *siteBrowser) look(ctx context.Context, address string, typing bool, number int, out *checkOut) error {
	u := mustURL(address)
	found := func(where string) {
		out.finding(checkFinding{Part: "web", Rule: "web.text-runs-as-script", Title: "Text from a visitor runs as a script", Severity: "high", State: findingProven, File: u.Path, Print: where, CWE: "CWE-79",
			Proof: "Harmless test text ran as a script. It came from " + where + ".", Why: "Someone can send a link or text that runs their script in the browser of another person, with that person's rights.",
			Fix: "Show such text with textContent, not innerHTML. If HTML is needed, clean it first."})
	}
	fields, marks := []string{}, []string{}
	err := b.openPage(ctx, address, func(session string) error {
		kept := []keptValue{}
		if err := b.run(ctx, session, readKeptValues, &kept); err != nil {
			return err
		}
		for _, v := range kept {
			if kind, state := keptKey(v); kind != "" {
				out.finding(checkFinding{Part: "web", Rule: "web.key-kept-in-browser", Title: "The page keeps a key where every script can read it", Severity: "medium", State: state, File: u.Path, Print: v.Place + "|" + v.Name, CWE: "CWE-922",
					Proof: fmt.Sprintf("%s holds %q (%s). The value is not shown.", v.Place, maskSecrets(v.Name), kind), Why: "One bad script on the page is enough to copy the key and use it elsewhere.",
					Fix: "Keep sign-in keys in a cookie with HttpOnly, Secure and SameSite. Never send a server key to the browser."})
			}
		}
		if !typing {
			return nil
		}
		texts := []string{}
		for i := range browserMostFields {
			marks = append(marks, fmt.Sprintf("field-%d-%d", number, i))
			texts = append(texts, markText(marks[i]))
		}
		raw, err := json.Marshal(texts)
		if err != nil {
			return err
		}
		if err := b.run(ctx, session, typeIntoFields+"("+string(raw)+")", &fields); err != nil {
			return err
		}
		time.Sleep(700 * time.Millisecond)
		return nil
	})
	if err != nil || !typing {
		return err
	}
	for i, name := range fields {
		if i < len(marks) && b.ran(marks[i]) {
			found("the field \"" + name + "\"")
		}
	}
	// The part after # never reaches the server, so only a real browser can find this.
	mark := fmt.Sprintf("hash-%d", number)
	withHash := *u
	withHash.Fragment = markText(mark)
	if err := b.openPage(ctx, withHash.String(), func(string) error { return nil }); err != nil {
		return err
	}
	if b.ran(mark) {
		found("the part of the address after #")
	}
	if query := u.Query(); len(query) > 0 {
		named := map[string]string{}
		for name := range query {
			if len(named) < browserMostFields {
				named[name] = fmt.Sprintf("query-%d-%d", number, len(named))
				query.Set(name, markText(named[name]))
			}
		}
		withQuery := *u
		withQuery.RawQuery = query.Encode()
		if err := b.openPage(ctx, withQuery.String(), func(string) error { return nil }); err != nil {
			return err
		}
		for name, mark := range named {
			if b.ran(mark) {
				found("the word \"" + name + "\" in the address")
			}
		}
	}
	return nil
}

func checkInBrowser(ctx context.Context, site *siteReader, first sitePage, pages []string, out *checkOut) {
	if site.job.Browser == "" {
		out.skipped(firstNonEmpty(site.job.NoLook, "A real browser was not used."))
		return
	}
	out.progress(90, "Opening pages in a real browser")
	folder, err := os.MkdirTemp("", "check-browser-")
	if err != nil {
		out.missed("The real browser could not start.")
		return
	}
	defer func() { _ = os.RemoveAll(folder) }()
	b, stop, err := startSiteBrowser(ctx, site, folder)
	if err != nil {
		out.missed("The real browser could not start.")
		return
	}
	defer stop()
	if len(pages) == 0 {
		pages = []string{first.URL.String()}
	}
	seen, opened := map[string]bool{}, 0
	for _, address := range pages {
		if place := mustURL(address).Path; seen[place] || notAPage(place) || strings.HasSuffix(place, ".json") || strings.HasSuffix(place, ".js") || opened >= browserMostPages {
			continue
		} else {
			seen[place] = true
		}
		if err := b.look(ctx, address, site.job.Typing, opened, out); err != nil {
			out.missed("Page " + mustURL(address).Path + " could not be opened in a real browser.")
			if ctx.Err() != nil {
				break
			}
			continue
		}
		opened++
	}
	if opened == 0 {
		return
	}
	out.checked(fmt.Sprintf("%d pages in a real browser: keys that the page keeps", opened))
	if site.job.Typing {
		out.checked("Text typed into fields and addresses, in a real browser. No form was sent.")
	} else {
		out.skipped("Typing test text into the page. That is only done on a site marked as a test environment, in its allowed hours.")
	}
	if n := b.refused.Load(); n > 0 {
		out.skipped(fmt.Sprintf("%d requests of the pages were blocked in the real browser, because they go to another address or change something. Some parts of the pages may not have loaded.", n))
	}
}

func startSiteBrowser(ctx context.Context, site *siteReader, folder string) (*siteBrowser, func(), error) {
	fromUs, toBrowser, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	fromBrowser, toUs, err := os.Pipe()
	if err != nil {
		_, _ = fromUs.Close(), toBrowser.Close()
		return nil, nil, err
	}
	args := []string{"--headless=new", "--remote-debugging-pipe", "--user-data-dir=" + filepath.Join(folder, "profile"), "--no-first-run", "--no-default-browser-check",
		"--disable-extensions", "--disable-background-networking", "--disable-component-update", "--disable-sync", "--disable-default-apps", "--disable-gpu", "--disable-dev-shm-usage", "--mute-audio",
		// There is no way out: the only proxy is a closed port, and names are not looked up.
		"--proxy-server=http://127.0.0.1:9", "--proxy-bypass-list=<-loopback>", "--host-resolver-rules=MAP * ~NOTFOUND", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "about:blank"}
	if site.job.NoCage {
		args = append([]string{"--no-sandbox"}, args...)
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, site.job.Browser, args...) // #nosec G204 -- the program comes from a setting of the server.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + folder, "TMPDIR=" + folder}
	cmd.Dir, cmd.ExtraFiles, cmd.WaitDelay = folder, []*os.File{fromUs, toUs}, 3*time.Second
	err = cmd.Start()
	_, _ = fromUs.Close(), toUs.Close()
	stop := func() {
		cancel()
		_ = cmd.Wait()
		_, _ = toBrowser.Close(), fromBrowser.Close()
	}
	if err != nil {
		cancel()
		_, _ = toBrowser.Close(), fromBrowser.Close()
		return nil, nil, err
	}
	b := &siteBrowser{site: site}
	b.pipe = &browserPipe{out: toBrowser, waiting: map[int]chan browserMessage{}, ended: make(chan struct{}), event: func(m browserMessage) { b.onEvent(ctx, m) }}
	go b.pipe.read(fromBrowser)
	hello, done := context.WithTimeout(ctx, 20*time.Second)
	defer done()
	if err := b.pipe.call(hello, "", "Browser.getVersion", struct{}{}, nil); err != nil {
		stop()
		return nil, nil, err
	}
	return b, stop, nil
}
