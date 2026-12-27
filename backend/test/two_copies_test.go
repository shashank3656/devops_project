package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDatabaseTextFromFixedParts(t *testing.T) {
	for name, c := range map[string]struct {
		file, text string
		found      int
	}{
		"fixed columns":        {"a.go", "const cols = `id, total`\nfunc f() { db.Query(\"SELECT \"+cols+\" FROM orders\") }", 0},
		"fixed table":          {"a.py", "table = \"orders\"\ncursor.execute(f\"SELECT * FROM {table}\")", 0},
		"one of two":           {"a.js", "const by = req.query.sort === 'total' ? 'total' : 'id';\ndb.query(`SELECT * FROM orders ORDER BY ${by}`);", 0},
		"a parameter":          {"a.py", "table = \"orders\"\ndef f(cursor, table):\n    cursor.execute(f\"SELECT * FROM {table}\")", 1},
		"changed later":        {"a.js", "let by = 'id';\nby = req.query.sort;\ndb.query(`SELECT * FROM orders ORDER BY ${by}`);", 1},
		"added to later":       {"a.py", "where = \"1=1\"\nwhere += request.args['w']\ncursor.execute(f\"SELECT * FROM orders WHERE {where}\")", 1},
		"unpacked":             {"a.js", "const by = 'id';\nfunction f(req) { const {by} = req.query; db.query(`SELECT * FROM orders ORDER BY ${by}`); }", 1},
		"unpacked parameter":   {"a.js", "const by = 'id';\nconst f = ({by}) => db.query(`SELECT * FROM orders ORDER BY ${by}`);", 1},
		"fixed and typed text": {"a.go", "const cols = `id`\nfunc f() { db.Query(\"SELECT \"+cols+\" FROM orders WHERE name = '\"+r.FormValue(\"n\")+\"'\") }", 1},
		"goes on below":        {"a.go", "const cols = `id`\nfunc f() { db.Query(\"SELECT \"+cols+\n\" FROM orders WHERE name = '\"+name+\"'\") }", 1},
		"unknown name":         {"a.js", "db.query(`SELECT * FROM orders WHERE id = ${id}`);", 1},
	} {
		var lines bytes.Buffer
		checkCodeText(c.file, c.text, &checkOut{out: &lines, seen: map[string]bool{}})
		if got := strings.Count(lines.String(), "sql-text"); got != c.found {
			t.Errorf("%s: found %d, want %d: %s", name, got, c.found, lines.String())
		}
	}
	for address, sample := range map[string]bool{
		"postgres://user:password@localhost:5432/shop":  true,
		"postgres://user:password@db.shop.net/db":       false,
		"postgres://user:kT9vQ2xLm4@localhost:5432/one": false,
	} {
		if got := len(findSecrets(address)) == 0; got != sample {
			t.Errorf("%s: sample %v", address, got)
		}
	}
}

type serverCopy struct {
	address string
	process *exec.Cmd
	log     *os.File
	ended   chan error
}

func (c *serverCopy) call(method, path, token string, body any) (int, map[string]any) {
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(context.Background(), method, c.address+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return 0, nil
	}
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// Two real servers share one real database, as with two copies on a live site. They start at the same moment.
func TestTwoCopiesAgainstPostgres(t *testing.T) {
	const space, password = "two_copies", "only-for-this-test-4821"
	useTestSchema(t, space) // empty: both copies want to create the tables
	secret := "a-long-enough-secret-for-the-tests"
	t.Setenv("SESSION_SECRET", secret)
	folder := t.TempDir() // away from every .env file
	program := filepath.Join(folder, "server")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	address, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	query := address.Query()
	query.Set("search_path", space)
	address.RawQuery = query.Encode()

	copies := make([]*serverCopy, 2)
	for i := range copies {
		free, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := free.Addr().(*net.TCPAddr).Port
		_ = free.Close()
		file, err := os.Create(filepath.Join(folder, fmt.Sprintf("copy-%d.log", i+1)))
		if err != nil {
			t.Fatal(err)
		}
		command := exec.Command(program) //nolint:noctx // stopped below with the signal a host uses
		command.Dir, command.Stdout, command.Stderr = folder, file, file
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + folder, "APP_ENV=development", "DATABASE_URL=" + address.String(), fmt.Sprintf("PORT=%d", port),
			"SESSION_SECRET=" + secret, "API_KEY_HASH_SECRET=" + secret, "DEFAULT_ADMIN_USERNAME=first-admin", "DEFAULT_ADMIN_PASSWORD=" + password}
		copies[i] = &serverCopy{address: fmt.Sprintf("http://127.0.0.1:%d", port), process: command, log: file, ended: make(chan error, 1)}
	}
	for _, c := range copies {
		if err := c.process.Start(); err != nil {
			t.Fatal(err)
		}
		go func() { c.ended <- c.process.Wait() }()
		t.Cleanup(func() {
			_ = c.process.Process.Kill()
			_ = c.log.Close()
			if raw, err := os.ReadFile(c.log.Name()); err == nil && t.Failed() {
				t.Logf("%s:\n%s", filepath.Base(c.log.Name()), raw[max(0, len(raw)-6000):])
			}
		})
	}
	for i, c := range copies {
		waitFor(t, 2*time.Minute, fmt.Sprintf("copy %d to start", i+1), func() bool {
			select {
			case err := <-c.ended:
				t.Fatalf("copy %d stopped while it started: %v", i+1, err)
			default:
			}
			status, _ := c.call(http.MethodGet, "/health", "", nil)
			return status == http.StatusOK
		})
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM users WHERE role = 'admin'`); n != 1 {
		t.Errorf("%d first administrators", n)
	}

	// Signed in on one copy means signed in on both, and signed out on one means signed out on both.
	status, answer := copies[0].call(http.MethodPost, "/api/auth/login", "", map[string]string{"username": "first-admin", "password": password})
	token, _ := answer["token"].(string)
	if status != http.StatusOK || token == "" {
		t.Fatalf("sign in: %d", status)
	}
	for i, c := range copies {
		if status, _ := c.call(http.MethodGet, "/api/me", token, nil); status != http.StatusOK {
			t.Errorf("copy %d does not know the person: %d", i+1, status)
		}
	}
	if status, _ := copies[0].call(http.MethodPost, "/api/auth/logout", token, nil); status != http.StatusOK {
		t.Fatalf("sign out: %d", status)
	}
	if status, _ := copies[1].call(http.MethodGet, "/api/me", token, nil); status != http.StatusUnauthorized {
		t.Errorf("signed out on copy 1, but copy 2 answers %d", status)
	}

	// Both copies send waiting messages. The address does not exist, so each message has exactly one failed try.
	for range 30 {
		if err := saveOutboundMessage("webhook", WebhookJob{URL: "https://nobody.invalid", Event: "approved"}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, time.Minute, "every message to be tried", func() bool {
		return readOne[int](t, `SELECT COUNT(*) FROM outbound_messages WHERE last_error <> ''`) == 30
	})
	tried := 0
	for i, c := range copies {
		raw, err := os.ReadFile(c.log.Name())
		if err != nil {
			t.Fatal(err)
		}
		n := strings.Count(string(raw), "try 1:")
		t.Logf("copy %d tried %d messages", i+1, n)
		tried += n
	}
	if tried != 30 {
		t.Errorf("30 messages had %d first tries", tried)
	}

	// One copy stops, as during a release. The other one keeps working.
	if err := copies[0].process.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-copies[0].ended:
		if err != nil {
			t.Errorf("copy 1 did not stop cleanly: %v", err)
		}
	case <-time.After(time.Minute):
		t.Error("copy 1 did not stop")
	}
	if status, _ := copies[1].call(http.MethodPost, "/api/auth/login", "", map[string]string{"username": "first-admin", "password": password}); status != http.StatusOK {
		t.Errorf("copy 2 cannot sign a person in after copy 1 stopped: %d", status)
	}
}

func TestEveryAnswerNamesTheServerCopy(t *testing.T) {
	names := map[string]bool{}
	for range 2 {
		w := httptest.NewRecorder()
		withObservability(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
		names[w.Header().Get("X-Server-Copy")] = true
	}
	if len(names) != 1 || names[""] || len(serverCopyName) != 8 {
		t.Errorf("names: %v", names)
	}
}

func waitFor(t *testing.T, limit time.Duration, what string, ready func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if ready() {
			return
		}
	}
	t.Fatalf("waited %s for %s", limit, what)
}
