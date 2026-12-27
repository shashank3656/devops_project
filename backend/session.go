package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	devSessionSecretFallback = "opstrellis-dev-session-secret-not-for-production"
	legacySessionTokenSep    = ":"
	sessionHMACAlg           = "HS256"
)

// sessionNow is the clock used for issue and expiry checks. Tests replace it.
var sessionNow = time.Now

type sessionClaims struct {
	UserID int    `json:"uid"`
	Iat    int64  `json:"iat"`
	Exp    int64  `json:"exp"`
	JTI    string `json:"jti,omitempty"`
}

var revokedSessions = struct {
	sync.Mutex
	until map[string]int64
}{until: map[string]int64{}}

func isProductionRuntime() bool {
	env := strings.ToLower(strings.TrimSpace(firstNonEmptyEnv("APP_ENV", "OPSTRELLIS_ENV", "SETUOPS_ENV", "GO_ENV")))
	return env == "production" || env == "prod"
}

func declaredAppEnv() string {
	env := strings.TrimSpace(firstNonEmptyEnv("APP_ENV", "OPSTRELLIS_ENV", "SETUOPS_ENV", "GO_ENV"))
	if env == "" {
		return "(unset)"
	}
	return env
}

func runningOnRailwayProduction() bool {
	env := strings.ToLower(strings.TrimSpace(firstNonEmptyEnv("RAILWAY_ENVIRONMENT", "RAILWAY_ENVIRONMENT_NAME")))
	return env == "production" || env == "prod"
}

func configuredDatabaseHost() string {
	if dsn := strings.TrimSpace(os.Getenv("DATABASE_URL")); dsn != "" {
		if strings.Contains(dsn, "://") {
			if u, err := url.Parse(dsn); err == nil {
				if host := strings.TrimSpace(u.Hostname()); host != "" {
					return host
				}
			}
		}
		for _, field := range strings.Fields(dsn) {
			if strings.HasPrefix(strings.ToLower(field), "host=") {
				return strings.TrimSpace(field[len("host="):])
			}
		}
	}
	for _, key := range []string{"DB_HOST", "POSTGRES_HOST"} {
		if host := strings.TrimSpace(os.Getenv(key)); host != "" {
			return host
		}
	}
	return ""
}

func isLoopbackOrComposeDatabaseHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	switch host {
	case "", "localhost", "127.0.0.1", "::1", "postgres", "db", "database", "host.docker.internal":
		return true
	}
	return strings.HasSuffix(host, ".local")
}

func looksLikeProductionDatabaseHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || isLoopbackOrComposeDatabaseHost(host) {
		return false
	}
	tier := strings.ToLower(strings.TrimSpace(firstNonEmptyEnv("DATABASE_ENV", "DB_ENV", "DATABASE_TIER")))
	if tier == "production" || tier == "prod" {
		return true
	}
	markers := []string{
		"supabase.com",
		"supabase.co",
		"railway.app",
		"railway.internal",
		"neon.tech",
		"rds.amazonaws.com",
		"amazonaws.com",
		"azure.com",
		"cloudsql",
		"production",
		"pooler",
	}
	for _, marker := range markers {
		if strings.Contains(host, marker) {
			return true
		}
	}
	return false
}

// validateRuntimeEnvironment refuses unsafe APP_ENV mismatches (SHA-8).
// Production Railway / managed databases must not run with APP_ENV=local.
func validateRuntimeEnvironment() error {
	if runningOnRailwayProduction() && !isProductionRuntime() {
		return fmt.Errorf("RAILWAY_ENVIRONMENT is production but APP_ENV=%s; set APP_ENV=production on the Railway service", declaredAppEnv())
	}
	if isProductionRuntime() {
		return nil
	}
	host := configuredDatabaseHost()
	if !looksLikeProductionDatabaseHost(host) {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB")), "true") {
		log.Printf("WARNING: ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB=true with production-like database host %q and APP_ENV=%s", host, declaredAppEnv())
		return nil
	}
	return fmt.Errorf("database host %q looks like a production/managed database but APP_ENV=%s; set APP_ENV=production, use a local database for non-prod, or set ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB=true only for exceptional break-glass", host, declaredAppEnv())
}

func firstNonEmptyEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func sessionTimeoutDuration() time.Duration {
	mins := 24 * 60
	if raw := strings.TrimSpace(os.Getenv("SESSION_TIMEOUT_MINUTES")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			mins = n
		}
	}
	return time.Duration(mins) * time.Minute
}

func sessionSigningKey() ([]byte, error) {
	if secret := strings.TrimSpace(os.Getenv("SESSION_SECRET")); secret != "" {
		return []byte(secret), nil
	}
	if secret := strings.TrimSpace(os.Getenv("JWT_SECRET")); secret != "" {
		return []byte(secret), nil
	}
	if isProductionRuntime() {
		return nil, fmt.Errorf("SESSION_SECRET or JWT_SECRET is required in production")
	}
	return []byte(devSessionSecretFallback), nil
}

// missingWebhookSecrets names the settings a webhook needs before it accepts anything.
func missingWebhookSecrets() []string {
	missing := []string{}
	for _, name := range []string{"GITHUB_WEBHOOK_SECRET", "CI_WEBHOOK_SECRET", "SLACK_SIGNING_SECRET", "TEAMS_OUTGOING_SECRET"} {
		if strings.TrimSpace(os.Getenv(name)) == "" {
			missing = append(missing, name)
		}
	}
	return missing
}

func validateRuntimeSecrets() error {
	if !isProductionRuntime() {
		return nil
	}
	if _, err := sessionSigningKey(); err != nil {
		return err
	}
	if strings.TrimSpace(os.Getenv("API_KEY_HASH_SECRET")) == "" && strings.TrimSpace(os.Getenv("API_KEY_PEPPER")) == "" {
		return fmt.Errorf("API_KEY_HASH_SECRET is required in production")
	}
	return nil
}

func allowTestOTP() bool {
	if isProductionRuntime() {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("ALLOW_TEST_OTP")), "true")
}

func maybeAttachTestOTP(payload map[string]interface{}, otp string) {
	if payload == nil || !allowTestOTP() || strings.TrimSpace(otp) == "" {
		return
	}
	payload["otp_for_testing"] = otp
}

func isLegacySessionToken(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" || strings.Contains(token, ".") {
		return false
	}
	parts := strings.Split(token, legacySessionTokenSep)
	if len(parts) != 2 {
		return false
	}
	if _, err := strconv.Atoi(parts[0]); err != nil {
		return false
	}
	if _, err := strconv.ParseInt(parts[1], 10, 64); err != nil {
		return false
	}
	return true
}

func jwtBase64Encode(raw []byte) string {
	return base64.RawURLEncoding.EncodeToString(raw)
}

func jwtBase64Decode(raw string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(raw)
}

func signSessionToken(userID int) (string, error) {
	if userID <= 0 {
		return "", fmt.Errorf("invalid user id")
	}
	now := sessionStart(userID)
	return signSessionClaims(sessionClaims{
		UserID: userID,
		Iat:    now,
		Exp:    now + int64(sessionTimeoutDuration().Seconds()),
		JTI:    newSessionID(),
	})
}

func newSessionID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("session-%d", sessionNow().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func revokePresentedSession(token string) error {
	claims, err := parseSessionToken(token)
	if err != nil {
		return err
	}
	if strings.TrimSpace(claims.JTI) == "" {
		return fmt.Errorf("session cannot be revoked")
	}
	revokedSessions.Lock()
	revokedSessions.until[claims.JTI] = claims.Exp
	revokedSessions.Unlock()
	if err := persistRevocation(claims.JTI, claims.Exp); err != nil {
		return err
	}
	return nil
}

func persistRevokedSession(jti string, exp int64) error {
	if DB == nil {
		return nil
	}
	_, err := DB.Exec(
		`INSERT INTO revoked_sessions (jti, expires_at) VALUES ($1, $2)
		 ON CONFLICT (jti) DO UPDATE SET expires_at = EXCLUDED.expires_at`,
		jti, time.Unix(exp, 0).UTC(),
	)
	if err != nil {
		return fmt.Errorf("persist revoked session: %w", err)
	}
	return nil
}

var persistRevocation = persistRevokedSession

func lookupRevokedExpiry(jti string) (int64, bool) {
	if DB == nil {
		return 0, false
	}
	var expires time.Time
	err := DB.QueryRow(`SELECT expires_at FROM revoked_sessions WHERE jti = $1`, jti).Scan(&expires)
	if err != nil {
		if err != sql.ErrNoRows {
			logSessionRevocation(err)
		}
		return 0, false
	}
	return expires.Unix(), true
}

var revocationLookup = lookupRevokedExpiry

func logSessionRevocation(err error) {
	fmt.Printf("revoked session lookup failed: %v\n", err)
}

func migrateRevokedSessionsSchema() {
	if DB == nil {
		return
	}
	tableChange(`
		CREATE TABLE IF NOT EXISTS revoked_sessions (
			jti VARCHAR(64) PRIMARY KEY,
			expires_at TIMESTAMP NOT NULL
		)
	`)
	tableChange(`CREATE INDEX IF NOT EXISTS idx_revoked_sessions_expires ON revoked_sessions(expires_at)`)
	tableChange(`DELETE FROM revoked_sessions WHERE expires_at <= NOW()`)
}

func loadRevokedSessions() {
	if DB == nil {
		return
	}
	rows, err := DB.Query(`SELECT jti, expires_at FROM revoked_sessions WHERE expires_at > NOW()`)
	if err != nil {
		logSessionRevocation(err)
		return
	}
	defer func() { _ = rows.Close() }()
	revokedSessions.Lock()
	defer revokedSessions.Unlock()
	for rows.Next() {
		var jti string
		var expires time.Time
		if err := rows.Scan(&jti, &expires); err != nil {
			continue
		}
		revokedSessions.until[jti] = expires.Unix()
	}
}

func sessionRevoked(jti string) bool {
	jti = strings.TrimSpace(jti)
	if jti == "" {
		return false
	}
	now := sessionNow().Unix()
	revokedSessions.Lock()
	exp, ok := revokedSessions.until[jti]
	if ok && exp > 0 && now >= exp {
		delete(revokedSessions.until, jti)
		ok = false
	}
	revokedSessions.Unlock()
	if ok {
		return true
	}
	exp, ok = revocationLookup(jti)
	if !ok || exp <= 0 || now >= exp {
		return false
	}
	revokedSessions.Lock()
	revokedSessions.until[jti] = exp
	revokedSessions.Unlock()
	return true
}

func signSessionClaims(claims sessionClaims) (string, error) {
	if claims.UserID <= 0 {
		return "", fmt.Errorf("invalid user id")
	}
	key, err := sessionSigningKey()
	if err != nil {
		return "", err
	}
	header, err := json.Marshal(map[string]string{"alg": sessionHMACAlg, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := jwtBase64Encode(header) + "." + jwtBase64Encode(payload)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(signingInput))
	return signingInput + "." + jwtBase64Encode(mac.Sum(nil)), nil
}

func generateToken(userID int) string {
	token, err := signSessionToken(userID)
	if err != nil {
		return ""
	}
	return token
}

func parseSessionToken(token string) (sessionClaims, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	if isLegacySessionToken(token) {
		return sessionClaims{}, fmt.Errorf("session expired, please sign in again")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	key, err := sessionSigningKey()
	if err != nil {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	headerRaw, err := jwtBase64Decode(parts[0])
	if err != nil {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerRaw, &header); err != nil || header.Alg != sessionHMACAlg {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	signingInput := parts[0] + "." + parts[1]
	sig, err := jwtBase64Decode(parts[2])
	if err != nil {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(signingInput))
	if !hmac.Equal(mac.Sum(nil), sig) {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	payloadRaw, err := jwtBase64Decode(parts[1])
	if err != nil {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	var claims sessionClaims
	if err := json.Unmarshal(payloadRaw, &claims); err != nil || claims.UserID <= 0 {
		return sessionClaims{}, fmt.Errorf("invalid or expired token")
	}
	return claims, nil
}

func validateToken(token string) (int, error) {
	claims, err := parseSessionToken(token)
	if err != nil {
		return 0, err
	}
	// exp is required and exclusive: a token is expired at the exp instant.
	if claims.Exp <= 0 || sessionNow().Unix() >= claims.Exp {
		return 0, fmt.Errorf("token expired")
	}
	if sessionRevoked(claims.JTI) {
		return 0, fmt.Errorf("session revoked")
	}
	state, err := personMayAct(claims.UserID)
	if err != nil {
		return 0, err
	}
	if claims.Iat < state.ValidFrom {
		return 0, fmt.Errorf("session expired, please sign in again")
	}
	noteSeen(claims.UserID)
	return claims.UserID, nil
}
