package main

import (
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- RFC 6238 one-time codes use SHA-1.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Emergency admin access. It is off in production. Elsewhere it needs the secret, a one-time code and
// its own account, and every try is recorded.

const breakGlassLowestID = 1000 // The first accounts have low numbers, which are easy to guess.

var breakGlassCodes = struct {
	sync.Mutex
	last uint64
}{}

func adminBreakGlassUserID(r *http.Request) (int, bool) {
	given := r.Header.Get("X-Admin-Secret")
	if given == "" {
		return 0, false
	}
	id, problem := checkBreakGlass(r, given, time.Now())
	if problem != "" {
		log.Printf("admin break-glass refused (%s) path=%s remote=%s", problem, r.URL.Path, r.RemoteAddr)
		AppendAuditLog(nil, "admin_break_glass_refused", "auth", r.URL.Path, problem+" from "+clientAddress(r))
		return 0, false
	}
	log.Printf("admin break-glass used user_id=%d path=%s remote=%s", id, r.URL.Path, r.RemoteAddr)
	AppendAuditLog(&id, "admin_break_glass", "auth", r.URL.Path, clientAddress(r))
	tellAboutBreakGlass(id, r.Method+" "+r.URL.Path)
	return id, true
}

func checkBreakGlass(r *http.Request, given string, now time.Time) (id int, problem string) {
	secret := strings.TrimSpace(os.Getenv("ADMIN_SECRET"))
	if secret == "" {
		return 0, "no admin secret is set"
	}
	if subtle.ConstantTimeCompare([]byte(given), []byte(secret)) != 1 {
		return 0, "wrong secret"
	}
	if isProductionRuntime() {
		return 0, "off in production"
	}
	if strings.TrimSpace(r.Header.Get("Origin")) != "" {
		return 0, "sent by a browser"
	}
	id, err := strconv.Atoi(strings.TrimSpace(os.Getenv("ADMIN_BREAKGLASS_USER_ID")))
	if err != nil || id <= 0 {
		return 0, "ADMIN_BREAKGLASS_USER_ID is not set"
	}
	if id < breakGlassLowestID {
		return 0, fmt.Sprintf("the emergency account number must be %d or higher", breakGlassLowestID)
	}
	step, ok := matchOneTimeCode(os.Getenv("ADMIN_BREAKGLASS_TOTP_SECRET"), r.Header.Get("X-Admin-Code"), now)
	if !ok {
		return 0, "missing or wrong one-time code"
	}
	breakGlassCodes.Lock()
	defer breakGlassCodes.Unlock()
	if step <= breakGlassCodes.last {
		return 0, "the one-time code was already used"
	}
	breakGlassCodes.last = step
	return id, ""
}

var tellAboutBreakGlass = func(id int, what string) {
	if DB == nil {
		return
	}
	key := fmt.Sprintf("break-glass:%d:%d", id, time.Now().UnixNano())
	if err := dispatchOpsNotification(key, "security", "Emergency admin access was used", "Account "+strconv.Itoa(id)+" used "+what+". Check that this was expected.", nil, nil, maintenanceDevopsManagerIDs(), nil); err != nil {
		log.Printf("admin break-glass: the notice could not be sent: %v", err)
	}
}

// oneTimeCode follows RFC 6238: six digits that change every 30 seconds.
func oneTimeCode(key []byte, step uint64) string {
	counter := make([]byte, 8)
	binary.BigEndian.PutUint64(counter, step)
	mac := hmac.New(sha1.New, key)
	mac.Write(counter)
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[at:at+4])&0x7fffffff)%1_000_000)
}

// matchOneTimeCode allows for a clock that is up to 30 seconds off.
func matchOneTimeCode(secret, code string, now time.Time) (uint64, bool) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""), "=")))
	code = strings.TrimSpace(code)
	if err != nil || len(key) < 16 || len(code) != 6 || now.Unix() < 60 {
		return 0, false
	}
	current := uint64(now.Unix()) / 30 // #nosec G115 -- checked above to be positive.
	for _, step := range []uint64{current, current - 1, current + 1} {
		if subtle.ConstantTimeCompare([]byte(oneTimeCode(key, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}
