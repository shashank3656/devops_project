package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A check runs in its own process. The process starts without any setting or key of the server, reads one
// job, writes results as lines, and is stopped when it takes too long. A hostile site or repository can
// break that process, but not the API or another check.

const (
	checkWorkerArg     = "check-worker"
	checkWorkerMemory  = 384 << 20
	checkLongest       = 10 * time.Minute
	checkMostFindings  = 500
	checkStopLooksEach = 2 * time.Second
)

type checkJob struct {
	Kind    string      `json:"kind"` // web, code or api
	Target  checkTarget `json:"target"`
	Archive string      `json:"archive,omitempty"` // a .tar.gz file for a code check
	History string      `json:"history,omitempty"` // added lines from earlier commits
	API     *apiCheck   `json:"api,omitempty"`
	Look    []string    `json:"look,omitempty"`    // files with an open problem, read again even when no page links to them now
	Browser string      `json:"browser,omitempty"` // the program of a real browser, when this site may be opened in one
	NoCage  bool        `json:"no_cage,omitempty"` // the host gives the browser no sandbox of its own
	Typing  bool        `json:"typing,omitempty"`  // harmless test text may be typed into the page
	NoLook  string      `json:"no_look,omitempty"` // why there is no real browser in this check
	Private bool        `json:"private,omitempty"` // tests only: allow a local address
}

type checkFinding struct {
	Part     string `json:"part"` // web, code, secret, config or api
	Rule     string `json:"rule"`
	Title    string `json:"title"`
	Severity string `json:"severity"`
	State    string `json:"state"` // proven or review
	File     string `json:"file"`  // a file, or the path of a page
	Line     int    `json:"line"`
	Proof    string `json:"proof"` // what was seen, with every key hidden
	Why      string `json:"why"`
	Fix      string `json:"fix"`
	CWE      string `json:"cwe"`
	Print    string `json:"print"` // stays the same when lines move
	Tool     string `json:"tool"`
}

const (
	findingProven = "proven"
	findingReview = "review"
)

type checkLine struct {
	Type     string        `json:"type"` // progress, finding, checked, skipped, read, facts or done
	Text     string        `json:"text,omitempty"`
	Percent  int           `json:"percent,omitempty"`
	Finding  *checkFinding `json:"finding,omitempty"`
	Detected *repoFacts    `json:"detected,omitempty"`
	Partial  bool          `json:"partial,omitempty"`
}

// checkOut writes one line for each result, and passes each problem on once.
type checkOut struct {
	mu   sync.Mutex
	out  io.Writer
	seen map[string]bool
	// partial is set when something could not be read. Then a missing problem does not count as fixed.
	partial atomic.Bool
}

func (o *checkOut) write(line checkLine) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if raw, err := json.Marshal(line); err == nil {
		_, _ = o.out.Write(append(raw, '\n'))
	}
}

func (o *checkOut) progress(percent int, text string) {
	o.write(checkLine{Type: "progress", Percent: percent, Text: text})
}
func (o *checkOut) checked(text string) { o.write(checkLine{Type: "checked", Text: text}) }
func (o *checkOut) skipped(text string) { o.write(checkLine{Type: "skipped", Text: text}) }

// read names a page or file that was read in full, or that is gone. What is not found there any more is fixed.
func (o *checkOut) read(place string) { o.write(checkLine{Type: "read", Text: place}) }

// missed is for something that should have been read but was not.
func (o *checkOut) missed(text string) {
	o.partial.Store(true)
	o.skipped(text)
}

func (o *checkOut) finding(f checkFinding) {
	f.Proof = maskSecrets(strings.ToValidUTF8(f.Proof, ""))
	if len(f.Proof) > 600 {
		f.Proof = strings.ToValidUTF8(f.Proof[:600], "") + "…"
	}
	if f.Tool == "" {
		f.Tool = "OpsTrellis rules " + checkRulesVersion
	}
	key := f.Rule + "|" + f.File + "|" + f.Print
	o.mu.Lock()
	again := o.seen[key] || len(o.seen) >= checkMostFindings
	o.seen[key] = true
	o.mu.Unlock()
	if !again {
		o.write(checkLine{Type: "finding", Finding: &f})
	}
}

// checkWorkerMain is the whole program when the server binary is started with checkWorkerArg.
func checkWorkerMain() int {
	debug.SetMemoryLimit(checkWorkerMemory)
	ctx, cancel := context.WithTimeout(context.Background(), checkLongest)
	defer cancel()
	if err := runCheckJob(ctx, os.Stdin, os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runCheckJob(ctx context.Context, in io.Reader, out io.Writer) (err error) {
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("the check broke: %v", problem)
		}
	}()
	var job checkJob
	if err := json.NewDecoder(in).Decode(&job); err != nil {
		return errors.New("the job could not be read")
	}
	results := &checkOut{out: out, seen: map[string]bool{}}
	switch job.Kind {
	case "web":
		err = runWebCheck(ctx, job, results)
	case "code":
		err = runCodeCheck(ctx, job, results)
	case "api":
		err = runAPICheck(ctx, job, results)
	default:
		err = errors.New("unknown kind of check")
	}
	if err == nil {
		results.write(checkLine{Type: "done", Partial: results.partial.Load()})
	}
	return err
}

var errCheckStopped = errors.New("stopped")

// startCheckWorker starts the process and hands over each line. stop is asked every 2 seconds.
var startCheckWorker = func(ctx context.Context, job checkJob, stop func() bool, each func(checkLine)) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(job)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, checkLongest+30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, checkWorkerArg) // #nosec G204 -- our own binary with a fixed word.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "TMPDIR=" + os.TempDir(), "SSL_CERT_FILE=" + os.Getenv("SSL_CERT_FILE")}
	cmd.Dir = os.TempDir()
	cmd.Stdin = strings.NewReader(string(raw))
	cmd.WaitDelay = 3 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	problem := &strings.Builder{}
	cmd.Stderr = &shortWriter{out: problem, left: 2000}
	if err := cmd.Start(); err != nil {
		return err
	}
	stopped := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		ticker := time.NewTicker(checkStopLooksEach)
		defer ticker.Stop()
		for {
			select {
			case <-finished:
				return
			case <-ticker.C:
				if stop() {
					close(stopped)
					cancel()
					return
				}
			}
		}
	}()
	done := false
	lines := bufio.NewScanner(stdout)
	lines.Buffer(make([]byte, 64<<10), 4<<20)
	for lines.Scan() {
		var line checkLine
		if json.Unmarshal(lines.Bytes(), &line) != nil {
			continue
		}
		done = done || line.Type == "done"
		each(line)
	}
	err = cmd.Wait()
	close(finished)
	select {
	case <-stopped:
		return errCheckStopped
	default:
	}
	if ctx.Err() != nil {
		return errors.New("The check took too long and was ended.")
	}
	if err != nil || !done {
		return errors.New(firstNonEmpty(strings.TrimSpace(strings.SplitN(problem.String(), "\n", 2)[0]), "The check ended early."))
	}
	return nil
}

type shortWriter struct {
	out  *strings.Builder
	left int
}

func (s *shortWriter) Write(p []byte) (int, error) {
	n := min(len(p), s.left)
	s.out.Write(p[:n])
	s.left -= n
	return len(p), nil
}
