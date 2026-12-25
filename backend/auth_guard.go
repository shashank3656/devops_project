package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	authFailureWindow = 15 * time.Minute
	// One account from one address, one account from everywhere, and one address for every account.
	// An office can share one address, so that limit is the widest.
	accountAddressLimit = 8
	accountLimit        = 40
	addressLimit        = 60
	codeSendLimit       = 5
	codeTryLimit        = 5

	minPasswordLength = 12
	maxPasswordBytes  = 72 // bcrypt reads no more than this
)

type failureLimit struct {
	Key   string
	Limit int
}

// memoryFailures is used only when there is no database to ask.
var memoryFailures = struct {
	sync.Mutex
	at map[string][]int64
}{at: map[string][]int64{}}

func resetAuthFailures() {
	memoryFailures.Lock()
	memoryFailures.at = map[string][]int64{}
	memoryFailures.Unlock()
}

// clientAddress is the address of the person, not of the proxy in front of us. A forwarded
// address is believed only when TRUSTED_PROXY says who adds it: Railway sets X-Real-IP,
// other proxies append to X-Forwarded-For. Anyone can send these headers themselves.
func clientAddress(r *http.Request) string {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("TRUSTED_PROXY")))
	if mode == "" && os.Getenv("RAILWAY_ENVIRONMENT") != "" {
		mode = "real-ip"
	}
	forwarded := ""
	switch mode {
	case "real-ip":
		forwarded = r.Header.Get("X-Real-IP")
	case "forwarded-for":
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		forwarded = hops[len(hops)-1]
	}
	if ip := net.ParseIP(strings.TrimSpace(forwarded)); ip != nil {
		return ip.String()
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		return r.RemoteAddr
	}
	return host
}

// failureKey hides what was typed. People type a password in the name box by mistake.
func failureKey(kind, value string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(value))))
	return kind + ":" + hex.EncodeToString(sum[:24])
}

func signInLimits(r *http.Request, account string) []failureLimit {
	address := clientAddress(r)
	limits := []failureLimit{{failureKey("address", address), addressLimit}}
	if account != "" {
		limits = append(limits,
			failureLimit{failureKey("pair", account+"\x00"+address), accountAddressLimit},
			failureLimit{failureKey("account", account), accountLimit})
	}
	return limits
}

func countFailures(key string) int {
	since := sessionNow().Add(-authFailureWindow).Unix()
	if DB != nil {
		count := 0
		err := DB.QueryRow(`SELECT COUNT(*) FROM auth_failures WHERE failure_key = $1 AND failed_at > $2`, key, since).Scan(&count)
		if err == nil {
			return count
		}
		log.Printf("[Auth] failed sign-in count was not read: %v", err)
	}
	memoryFailures.Lock()
	defer memoryFailures.Unlock()
	count := 0
	for _, at := range memoryFailures.at[key] {
		if at > since {
			count++
		}
	}
	return count
}

func recordFailure(limits []failureLimit) {
	now := sessionNow().Unix()
	for _, limit := range limits {
		if DB != nil {
			_, err := DB.Exec(`INSERT INTO auth_failures (failure_key, failed_at) VALUES ($1, $2)`, limit.Key, now)
			if err == nil {
				continue
			}
			log.Printf("[Auth] failed sign-in was not saved: %v", err)
		}
		memoryFailures.Lock()
		if len(memoryFailures.at) > 10000 {
			memoryFailures.at = map[string][]int64{}
		}
		memoryFailures.at[limit.Key] = append(memoryFailures.at[limit.Key], now)
		memoryFailures.Unlock()
	}
	if DB != nil {
		if _, err := DB.Exec(`DELETE FROM auth_failures WHERE failed_at < $1`, now-int64(2*authFailureWindow/time.Second)); err != nil {
			log.Printf("[Auth] old failed sign-ins were not cleared: %v", err)
		}
	}
}

// denyIfTooManyFailures answers 429 and returns true when any limit is reached.
func denyIfTooManyFailures(w http.ResponseWriter, r *http.Request, limits []failureLimit) bool {
	for _, limit := range limits {
		if countFailures(limit.Key) >= limit.Limit {
			w.Header().Set("Retry-After", fmt.Sprint(int(authFailureWindow/time.Second)))
			writeAPIError(w, r, http.StatusTooManyRequests, "too many failed attempts, try again in 15 minutes", nil)
			return true
		}
	}
	return false
}

// tryAccountCode uses one of the five tries a code has, then compares it. The try is taken in
// the database first, so parallel guesses cannot share one.
func tryAccountCode(userID int, code string) (bool, error) {
	if userID <= 0 || strings.TrimSpace(code) == "" {
		return false, nil
	}
	saved := ""
	err := DB.QueryRow(`
		UPDATE users SET verification_tries = verification_tries + 1
		WHERE id = $1 AND verification_token IS NOT NULL AND verification_token_expires_at > NOW() AND verification_tries < $2
		RETURNING verification_token`, userID, codeTryLimit).Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if subtle.ConstantTimeCompare([]byte(saved), []byte(strings.TrimSpace(code))) != 1 {
		return false, nil
	}
	// One use: the second of two equal answers finds the code gone.
	result, err := DB.Exec(`UPDATE users SET verification_token = NULL, verification_token_expires_at = NULL, verification_tries = 0 WHERE id = $1 AND verification_token = $2`, userID, saved)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

// passwordProblem says what is wrong with a new password, or "". Existing passwords keep working.
func passwordProblem(password string) string {
	if len([]rune(password)) < minPasswordLength {
		return fmt.Sprintf("password must be at least %d characters", minPasswordLength)
	}
	if len(password) > maxPasswordBytes {
		return fmt.Sprintf("password must be at most %d characters", maxPasswordBytes)
	}
	return ""
}

func accountPasswordOK(userID int, password string) (bool, error) {
	hashed := ""
	if err := DB.QueryRow(`SELECT password FROM users WHERE id = $1`, userID).Scan(&hashed); err != nil {
		return false, err
	}
	return bcrypt.CompareHashAndPassword([]byte(hashed), []byte(password)) == nil, nil
}
