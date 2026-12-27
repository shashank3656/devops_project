package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"log"
	"net/http"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Work in the background is marked as alive every minute. When the API stops, unfinished work is handed back.
// When it is stopped without warning, another copy puts the work back after workStoppedAfter.
const (
	workAliveEvery   = time.Minute
	workStoppedAfter = 5 * time.Minute
	workLongestStops = 3
	stopWaitsFor     = 8 * time.Second
)

// recoverableWork is one kind of work that can be put back in its queue.
type recoverableWork struct {
	Table string // a name from this file, never from a request
	Reset string // extra columns to set when it goes back to the queue
	Fail  string // extra columns to set when it stopped too often
}

var (
	scanWork    = recoverableWork{Table: "vuln_scan_jobs", Reset: ", stage = 'queued', started_at = NULL", Fail: ", stage = 'done', error = 'The scan stopped several times before it finished.', finished_at = CURRENT_TIMESTAMP"}
	expiryWork  = recoverableWork{Table: "expiry_check_jobs", Reset: ", started_at = NULL", Fail: ", error_message = 'The check stopped several times before it finished.', finished_at = CURRENT_TIMESTAMP"}
	monitorWork = recoverableWork{Table: "monitor_evaluation_batches", Reset: "", Fail: ", error = 'The run stopped several times before it finished.', finished_at = CURRENT_TIMESTAMP"}
	checkWork   = recoverableWork{Table: "app_checks", Reset: ", started_at = NULL, percent = 0", Fail: ", error = 'The check stopped several times before it finished.', finished_at = CURRENT_TIMESTAMP"}
	cloudWork   = recoverableWork{Table: "cloud_reads", Reset: ", started_at = NULL", Fail: ", error = 'The read stopped several times before it finished.', finished_at = CURRENT_TIMESTAMP"}
	allWork     = []recoverableWork{scanWork, expiryWork, monitorWork, checkWork, cloudWork}
)

var (
	apiStopping atomic.Bool
	currentWork = struct {
		sync.Mutex
		running map[int]workItem
		next    int
	}{running: map[int]workItem{}}
)

type workItem struct {
	kind recoverableWork
	id   int
}

// startWork marks the work as alive until the returned function is called.
func startWork(kind recoverableWork, id int) (finish func()) {
	currentWork.Lock()
	currentWork.next++
	key := currentWork.next
	currentWork.running[key] = workItem{kind, id}
	currentWork.Unlock()
	markWorkAlive(kind, id)
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(workAliveEvery)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				markWorkAlive(kind, id)
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(done)
		currentWork.Lock()
		delete(currentWork.running, key)
		currentWork.Unlock()
	})
}

func markWorkAlive(kind recoverableWork, id int) {
	if DB == nil {
		return
	}
	if _, err := execContext(`UPDATE `+kind.Table+` SET heartbeat_at = CURRENT_TIMESTAMP WHERE id = $1 AND state = 'running'`, id); err != nil {
		log.Printf("[Background] %s %d could not be marked as alive: %v", kind.Table, id, err)
	}
}

// handBackWork puts everything this copy was doing back in its queue.
func handBackWork() {
	currentWork.Lock()
	items := []workItem{}
	for key, item := range currentWork.running {
		items = append(items, item)
		delete(currentWork.running, key)
	}
	currentWork.Unlock()
	for _, item := range items {
		if DB == nil {
			return
		}
		if _, err := execContext(`UPDATE `+item.kind.Table+` SET state = 'queued', heartbeat_at = NULL`+item.kind.Reset+` WHERE id = $1 AND state = 'running'`, item.id); err != nil {
			log.Printf("[Background] %s %d could not be handed back: %v", item.kind.Table, item.id, err)
		}
	}
}

// recoverStoppedWork puts back work whose copy of the API stopped without warning.
func recoverStoppedWork() {
	if DB == nil {
		return
	}
	for _, kind := range allWork {
		// Work without a mark was started by an outside agent or an older version. It gets two hours.
		stopped := `state = 'running' AND CASE WHEN heartbeat_at IS NULL
			THEN COALESCE(started_at, created_at) < CURRENT_TIMESTAMP - INTERVAL '2 hours'
			ELSE heartbeat_at < CURRENT_TIMESTAMP - $1 * INTERVAL '1 second' END`
		for _, change := range []string{
			`UPDATE ` + kind.Table + ` SET state = 'failed'` + kind.Fail + ` WHERE stops >= $2 AND ` + stopped,
			`UPDATE ` + kind.Table + ` SET state = 'queued', stops = stops + 1, heartbeat_at = NULL` + kind.Reset + ` WHERE stops < $2 AND ` + stopped,
		} {
			result, err := execContext(change, int(workStoppedAfter.Seconds()), workLongestStops)
			if err != nil {
				log.Printf("[Background] %s: %v", kind.Table, err)
				continue
			}
			if n, err := result.RowsAffected(); err == nil && n > 0 {
				log.Printf("[Background] %s: %d stopped and were put back or closed", kind.Table, n)
			}
		}
	}
}

func startWorkRecovery() {
	go func() {
		for !apiStopping.Load() {
			recoverStoppedWork()
			time.Sleep(time.Minute)
		}
	}()
}

// serveUntilStopped runs the server. On a stop signal it takes no new work, lets current work finish for a short
// time, and hands back the rest.
func serveUntilStopped(server *http.Server) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Printf("Stopping: no new work is taken")
	apiStopping.Store(true)
	waitCtx, stop := context.WithTimeout(context.Background(), stopWaitsFor)
	defer stop()
	if err := server.Shutdown(waitCtx); err != nil {
		_ = server.Close() // Live streams stay open until they are cut.
	}
	for waitCtx.Err() == nil && workInProgress() > 0 {
		time.Sleep(100 * time.Millisecond)
	}
	handBackWork()
	handBackMessages()
	log.Printf("Stopped")
	return nil
}

func workInProgress() int {
	currentWork.Lock()
	defer currentWork.Unlock()
	return len(currentWork.running) + int(messagesSending.Load())
}

// databaseLockSlots leaves connections free for the work done under a lock.
var databaseLockSlots = make(chan struct{}, 4)

// withDatabaseLock runs one caller at a time for this name, over every copy of the API.
func withDatabaseLock(name string, run func() error) error {
	return withDatabaseLocks([]string{name}, run)
}

// withDatabaseLocks takes the locks in the given order. Every caller must use the same order.
func withDatabaseLocks(names []string, run func() error) error {
	if DB == nil {
		return run()
	}
	databaseLockSlots <- struct{}{}
	defer func() { <-databaseLockSlots }()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	for _, name := range names {
		if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, name); err != nil {
			dropConnection(conn) // It may hold an earlier lock.
			return err
		}
		defer func() {
			if _, err := conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, name); err != nil {
				log.Printf("release the lock %q: %v", name, err)
				dropConnection(conn)
			}
		}()
	}
	return run()
}

// dropConnection keeps a connection that may still hold a lock out of the pool.
func dropConnection(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
}
