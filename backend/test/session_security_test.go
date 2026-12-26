package main

import (
	"encoding/base32"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLegacySessionTokenIsRejected(t *testing.T) {
	t.Setenv("SESSION_SECRET", "brd01-test-secret")
	t.Setenv("APP_ENV", "local")

	if _, err := validateToken("1:1710000000"); err == nil {
		t.Fatal("expected forgeable userID:unix token to be rejected")
	}

	token := generateToken(7)
	if token == "" {
		t.Fatal("expected signed session token")
	}
	if isLegacySessionToken(token) {
		t.Fatalf("signed token looked legacy: %s", token)
	}
	userID, err := validateToken(token)
	if err != nil {
		t.Fatalf("validateToken(signed) = %v", err)
	}
	if userID != 7 {
		t.Fatalf("validateToken(signed) userID = %d, want 7", userID)
	}
}

func TestForgedAndExpiredSessionsAreDenied(t *testing.T) {
	t.Setenv("SESSION_SECRET", "brd01-test-secret")
	t.Setenv("APP_ENV", "local")

	originalNow := sessionNow
	t.Cleanup(func() { sessionNow = originalNow })
	issuedAt := time.Unix(1_700_000_000, 0)
	sessionNow = func() time.Time { return issuedAt }

	token := generateToken(7)
	if token == "" {
		t.Fatal("expected signed session token")
	}

	sessionNow = func() time.Time { return issuedAt.Add(time.Second) }
	if userID, err := validateToken(token); err != nil || userID != 7 {
		t.Fatalf("fresh token userID=%d err=%v", userID, err)
	}

	sessionNow = func() time.Time { return issuedAt.Add(sessionTimeoutDuration()) }
	if _, err := validateToken(token); err == nil {
		t.Fatal("token at exact expiry must be denied")
	}

	sessionNow = func() time.Time { return issuedAt }
	open, err := signSessionClaims(sessionClaims{UserID: 7, Iat: issuedAt.Unix(), Exp: 0})
	if err != nil {
		t.Fatalf("signSessionClaims: %v", err)
	}
	if _, err := validateToken(open); err == nil {
		t.Fatal("token with no expiry must be denied")
	}

	parts := strings.Split(token, ".")
	forgedSig := []byte(parts[2])
	if forgedSig[0] == 'A' {
		forgedSig[0] = 'B'
	} else {
		forgedSig[0] = 'A'
	}
	if _, err := validateToken(parts[0] + "." + parts[1] + "." + string(forgedSig)); err == nil {
		t.Fatal("tampered signature must be denied")
	}

	none := jwtBase64Encode([]byte(`{"alg":"none","typ":"JWT"}`)) + "." +
		jwtBase64Encode([]byte(`{"uid":7,"iat":1700000000,"exp":1800000000}`)) + "."
	if _, err := validateToken(none); err == nil {
		t.Fatal("alg none must be denied")
	}

	t.Setenv("SESSION_SECRET", "different-secret")
	sessionNow = func() time.Time { return issuedAt.Add(time.Second) }
	if _, err := validateToken(token); err == nil {
		t.Fatal("token signed with another secret must be denied")
	}
}

func TestSessionDenialReturnsUnauthorized(t *testing.T) {
	t.Setenv("SESSION_SECRET", "brd01-test-secret")
	t.Setenv("APP_ENV", "local")

	originalNow := sessionNow
	t.Cleanup(func() { sessionNow = originalNow })
	issuedAt := time.Unix(1_700_000_000, 0)
	sessionNow = func() time.Time { return issuedAt }

	token := generateToken(9)
	if token == "" {
		t.Fatal("expected signed session token")
	}

	assertDenied := func(name, bearer string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		meHandler(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s status = %d, want 401 body=%s", name, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `"user"`) {
			t.Fatalf("%s response included a user payload: %s", name, rec.Body.String())
		}
	}

	assertDenied("missing", "")
	assertDenied("legacy", "1:1710000000")

	sessionNow = func() time.Time { return issuedAt.Add(sessionTimeoutDuration()) }
	assertDenied("expired", token)

	sessionNow = func() time.Time { return issuedAt.Add(time.Second) }
	parts := strings.Split(token, ".")
	forgedSig := []byte(parts[2])
	if forgedSig[0] == 'A' {
		forgedSig[0] = 'B'
	} else {
		forgedSig[0] = 'A'
	}
	assertDenied("forged", parts[0]+"."+parts[1]+"."+string(forgedSig))
}

func TestTestOTPIsGated(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("ALLOW_TEST_OTP", "true")
	allowed := map[string]interface{}{}
	maybeAttachTestOTP(allowed, "123456")
	if allowed["otp_for_testing"] != "123456" {
		t.Fatal("expected otp_for_testing when ALLOW_TEST_OTP=true outside production")
	}

	t.Setenv("APP_ENV", "production")
	blocked := map[string]interface{}{}
	maybeAttachTestOTP(blocked, "123456")
	if _, ok := blocked["otp_for_testing"]; ok {
		t.Fatal("production responses must never include otp_for_testing")
	}

	t.Setenv("APP_ENV", "local")
	t.Setenv("ALLOW_TEST_OTP", "false")
	hidden := map[string]interface{}{}
	maybeAttachTestOTP(hidden, "123456")
	if _, ok := hidden["otp_for_testing"]; ok {
		t.Fatal("otp_for_testing must stay off unless ALLOW_TEST_OTP=true")
	}
}

func TestCORSAllowListRejectsUnknownOrigin(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("FRONTEND_URL", "http://localhost:3000")
	t.Setenv("ADMIN_FRONTEND_URL", "http://localhost:3001")
	t.Setenv("DEVOPS_FRONTEND_URL", "http://localhost:3002")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	reloadConfigFromEnv()

	unknown := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
	unknown.Header.Set("Origin", "https://evil.example")
	unknownRec := httptest.NewRecorder()
	handleOptions(unknownRec, unknown)
	if unknownRec.Code != http.StatusForbidden {
		t.Fatalf("unknown origin OPTIONS = %d, want 403", unknownRec.Code)
	}
	if got := unknownRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("unknown origin should not receive ACAO, got %q", got)
	}

	allowed := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
	allowed.Header.Set("Origin", "http://localhost:3000")
	allowedRec := httptest.NewRecorder()
	handleOptions(allowedRec, allowed)
	if allowedRec.Code != http.StatusOK {
		t.Fatalf("allowed origin OPTIONS = %d, want 200", allowedRec.Code)
	}
	if got := allowedRec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("ACAO = %q, want http://localhost:3000", got)
	}
	allowedHeaders := strings.ToLower(allowedRec.Header().Get("Access-Control-Allow-Headers"))
	if !strings.Contains(allowedHeaders, "idempotency-key") {
		t.Fatalf("Allow-Headers = %q, want Idempotency-Key included", allowedRec.Header().Get("Access-Control-Allow-Headers"))
	}
}

func TestProductionCORSStripsLocalhostOrigins(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("FRONTEND_URL", "https://devopsproject-frontend-production.up.railway.app")
	t.Setenv("ADMIN_FRONTEND_URL", "https://devopsproject-admin-frontend-production.up.railway.app")
	t.Setenv("DEVOPS_FRONTEND_URL", "https://devopsproject-devops-frontend-production.up.railway.app")
	t.Setenv("CORS_ALLOWED_ORIGINS", "http://localhost:3000,http://127.0.0.1:3002,https://evil.example")
	reloadConfigFromEnv()

	origins := corsAllowedOrigins()
	for _, origin := range origins {
		if isLocalDevCORSOrigin(origin) {
			t.Fatalf("production CORS allowlist must not include loopback origin %q (got %v)", origin, origins)
		}
	}
	want := map[string]bool{
		"https://devopsproject-frontend-production.up.railway.app":        true,
		"https://devopsproject-admin-frontend-production.up.railway.app":  true,
		"https://devopsproject-devops-frontend-production.up.railway.app": true,
		"https://evil.example": true,
	}
	if len(origins) != len(want) {
		t.Fatalf("production origins = %v, want %d entries", origins, len(want))
	}
	for _, origin := range origins {
		if !want[origin] {
			t.Fatalf("unexpected production origin %q in %v", origin, origins)
		}
	}

	local := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
	local.Header.Set("Origin", "http://localhost:3000")
	localRec := httptest.NewRecorder()
	handleOptions(localRec, local)
	if localRec.Code != http.StatusForbidden {
		t.Fatalf("localhost origin in production OPTIONS = %d, want 403", localRec.Code)
	}
	if got := localRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("localhost must not receive ACAO in production, got %q", got)
	}

	railway := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
	railway.Header.Set("Origin", "https://devopsproject-frontend-production.up.railway.app")
	railwayRec := httptest.NewRecorder()
	handleOptions(railwayRec, railway)
	if railwayRec.Code != http.StatusOK {
		t.Fatalf("railway origin OPTIONS = %d, want 200", railwayRec.Code)
	}
	if got := railwayRec.Header().Get("Access-Control-Allow-Origin"); got != "https://devopsproject-frontend-production.up.railway.app" {
		t.Fatalf("ACAO = %q, want railway frontend", got)
	}
}

func TestProdDatabaseRejectsNonProdAppEnv(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("RAILWAY_ENVIRONMENT", "")
	t.Setenv("RAILWAY_ENVIRONMENT_NAME", "")
	t.Setenv("ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB", "")
	t.Setenv("DATABASE_URL", "postgresql://user:pass@aws-1-ap-south-1.pooler.supabase.com:5432/postgres")
	t.Setenv("DB_HOST", "")
	if err := validateRuntimeEnvironment(); err == nil {
		t.Fatal("expected non-prod APP_ENV with Supabase host to fail startup")
	}

	t.Setenv("APP_ENV", "production")
	if err := validateRuntimeEnvironment(); err != nil {
		t.Fatalf("production APP_ENV with managed DB should be allowed: %v", err)
	}

	t.Setenv("APP_ENV", "local")
	t.Setenv("DATABASE_URL", "postgresql://postgres:postgres@localhost:5432/infra_portal")
	if err := validateRuntimeEnvironment(); err != nil {
		t.Fatalf("local APP_ENV with localhost DB should be allowed: %v", err)
	}

	t.Setenv("APP_ENV", "local")
	t.Setenv("DATABASE_URL", "postgresql://user:pass@aws-1-ap-south-1.pooler.supabase.com:5432/postgres")
	t.Setenv("ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB", "true")
	if err := validateRuntimeEnvironment(); err != nil {
		t.Fatalf("break-glass flag should allow exceptional local+remote DB: %v", err)
	}
}

func TestRailwayProductionRejectsLocalAppEnv(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("RAILWAY_ENVIRONMENT", "production")
	t.Setenv("DATABASE_URL", "postgresql://postgres:postgres@localhost:5432/infra_portal")
	t.Setenv("ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB", "")
	if err := validateRuntimeEnvironment(); err == nil {
		t.Fatal("expected Railway production + APP_ENV=local to fail startup")
	}

	t.Setenv("APP_ENV", "production")
	if err := validateRuntimeEnvironment(); err != nil {
		t.Fatalf("Railway production + APP_ENV=production should be allowed: %v", err)
	}
}

func TestProductionSecretsAreRequired(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("SESSION_SECRET", "")
	t.Setenv("JWT_SECRET", "")
	t.Setenv("API_KEY_HASH_SECRET", "")
	t.Setenv("API_KEY_PEPPER", "")
	if err := validateRuntimeSecrets(); err == nil {
		t.Fatal("expected production boot to fail without SESSION_SECRET")
	}

	t.Setenv("SESSION_SECRET", "prod-session-secret")
	if err := validateRuntimeSecrets(); err == nil {
		t.Fatal("expected production boot to fail without API_KEY_HASH_SECRET")
	}

	t.Setenv("API_KEY_HASH_SECRET", "prod-api-key-hash")
	if err := validateRuntimeSecrets(); err != nil {
		t.Fatalf("validateRuntimeSecrets() = %v, want nil", err)
	}
}

func TestRevokedSessionIsDenied(t *testing.T) {
	t.Setenv("SESSION_SECRET", "brd01-test-secret")
	t.Setenv("APP_ENV", "local")
	token := generateToken(7)
	if token == "" {
		t.Fatal("expected signed session token")
	}
	if userID, err := validateToken(token); err != nil || userID != 7 {
		t.Fatalf("fresh token userID=%d err=%v", userID, err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	logoutHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout status = %d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := validateToken(token); err == nil {
		t.Fatal("revoked session must be denied")
	}
	meReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+token)
	meRec := httptest.NewRecorder()
	meHandler(meRec, meReq)
	if meRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked /api/me status = %d body=%s", meRec.Code, meRec.Body.String())
	}
}

func TestRevocationSurvivesProcessRestart(t *testing.T) {
	t.Setenv("SESSION_SECRET", "brd01-test-secret")
	t.Setenv("APP_ENV", "local")

	durable := map[string]int64{}
	originalPersist := persistRevocation
	originalLookup := revocationLookup
	persistRevocation = func(jti string, exp int64) error {
		durable[jti] = exp
		return nil
	}
	revocationLookup = func(jti string) (int64, bool) {
		exp, ok := durable[jti]
		return exp, ok
	}
	t.Cleanup(func() {
		persistRevocation = originalPersist
		revocationLookup = originalLookup
	})

	token := generateToken(11)
	if err := revokePresentedSession(token); err != nil {
		t.Fatalf("revokePresentedSession: %v", err)
	}
	revokedSessions.Lock()
	revokedSessions.until = map[string]int64{}
	revokedSessions.Unlock()

	if _, err := validateToken(token); err == nil {
		t.Fatal("revoked session must stay denied after the in-memory list is cleared")
	}
}

func TestBrowserMutationRejectsForeignOrigin(t *testing.T) {
	t.Setenv("FRONTEND_URL", "http://localhost:3000")
	t.Setenv("ADMIN_FRONTEND_URL", "http://localhost:3001")
	t.Setenv("DEVOPS_FRONTEND_URL", "http://localhost:3002")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	reloadConfigFromEnv()

	var called bool
	handler := withBrowserCSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))

	evil := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	evil.Header.Set("Origin", "https://evil.example")
	evilRec := httptest.NewRecorder()
	handler.ServeHTTP(evilRec, evil)
	if evilRec.Code != http.StatusForbidden || called {
		t.Fatalf("foreign origin status=%d called=%v", evilRec.Code, called)
	}

	crossSite := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	crossRec := httptest.NewRecorder()
	handler.ServeHTTP(crossRec, crossSite)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("cross-site status = %d, want 403", crossRec.Code)
	}

	allowed := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	allowed.Header.Set("Origin", "http://localhost:3000")
	allowedRec := httptest.NewRecorder()
	handler.ServeHTTP(allowedRec, allowed)
	if allowedRec.Code != http.StatusNoContent {
		t.Fatalf("allowed origin status = %d, want 204", allowedRec.Code)
	}
}

func TestDefaultAdminPasswordIsNotWellKnown(t *testing.T) {
	t.Setenv("DEFAULT_ADMIN_PASSWORD", "")
	if _, err := configuredDefaultAdminPassword(); err == nil {
		t.Fatal("unset DEFAULT_ADMIN_PASSWORD must not fall back to a known password")
	}
	t.Setenv("DEFAULT_ADMIN_PASSWORD", "admin123")
	if _, err := configuredDefaultAdminPassword(); err == nil {
		t.Fatal("admin123 must be rejected")
	}
	t.Setenv("DEFAULT_ADMIN_PASSWORD", "a-unique-bootstrap-secret")
	got, err := configuredDefaultAdminPassword()
	if err != nil || got != "a-unique-bootstrap-secret" {
		t.Fatalf("configured password = %q err=%v", got, err)
	}
}

func TestAdminBreakGlassRules(t *testing.T) {
	const totp = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	now := time.Unix(1_790_000_000, 0)
	key, _ := base32.StdEncoding.DecodeString(totp)
	good := oneTimeCode(key, uint64(now.Unix())/30)
	for _, item := range []struct{ name, account, code, env, secret, want string }{
		{"no account", "", good, "local", "break-glass", "not set"},
		{"easy to guess account", "1", good, "local", "break-glass", "1000 or higher"},
		{"wrong secret", "904211", good, "local", "no", "wrong secret"},
		{"no code", "904211", "", "local", "break-glass", "one-time code"},
		{"wrong code", "904211", "000000", "local", "break-glass", "one-time code"},
		{"production", "904211", good, "production", "break-glass", "off in production"},
		{"all correct", "904211", good, "local", "break-glass", ""},
		{"same code again", "904211", good, "local", "break-glass", "already used"},
	} {
		t.Setenv("ADMIN_SECRET", "break-glass")
		t.Setenv("ADMIN_BREAKGLASS_TOTP_SECRET", totp)
		t.Setenv("ADMIN_BREAKGLASS_USER_ID", item.account)
		t.Setenv("APP_ENV", item.env)
		req := httptest.NewRequest(http.MethodGet, "/api/admin/users", nil)
		req.Header.Set("X-Admin-Code", item.code)
		id, problem := checkBreakGlass(req, item.secret, now)
		if (item.want == "") != (problem == "") || !strings.Contains(problem, item.want) || (item.want == "" && id != 904211) {
			t.Errorf("%s: %d %q", item.name, id, problem)
		}
	}
}

// The example codes from RFC 6238, shortened to six digits.
func TestOneTimeCode(t *testing.T) {
	for at, want := range map[uint64]string{59: "287082", 1111111109: "081804", 20000000000: "353130"} {
		if got := oneTimeCode([]byte("12345678901234567890"), at/30); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}
