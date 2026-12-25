package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// useFullSchema builds every table the way start-up does, in an empty schema.
func useFullSchema(t *testing.T, name string) {
	t.Helper()
	useTestSchema(t, name)
	if err := createTables(); err != nil {
		t.Fatalf("create tables: %v", err)
	}
	if err := withSchemaLock(prepareSchema); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	personStates.Lock()
	personStates.byID = map[int]cachedPersonState{}
	personStates.Unlock()
}

func addPerson(t *testing.T, name, password, role string) int {
	t.Helper()
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	id := 0
	if err := DB.QueryRow(`INSERT INTO users (username, email, password, verified, role, user_type) VALUES ($1, $2, $3, TRUE, $4, 'devops_user') RETURNING id`,
		name, name+"@example.test", string(hashed), role).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func postJSON(handler http.HandlerFunc, method, path, token, address string, body any) (int, map[string]any) {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	req.RemoteAddr = address + ":4000"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestSchemaStepsAreInOrder(t *testing.T) {
	for i, step := range schemaSteps {
		if step.Number != i+1 || step.Name == "" || (step.SQL == "" && step.Run == nil) {
			t.Fatalf("step %d is out of order or empty: %+v", i+1, step)
		}
	}
}

func TestSchemaStepsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "schema_steps_test")
	if err := withSchemaLock(prepareSchema); err != nil {
		t.Fatalf("a second start: %v", err)
	}
	err := runSchemaSteps([]schemaStep{{Number: 9001, Name: "fine", SQL: `CREATE TABLE step_a (id INT)`}, {Number: 9002, Name: "broken", SQL: `CREATE TABLE step_b (id INT); ALTER TABLE no_such_table ADD COLUMN x INT`}, {Number: 9003, Name: "never", SQL: `CREATE TABLE step_c (id INT)`}})
	if err == nil || !strings.Contains(err.Error(), "9002") {
		t.Fatalf("the broken step was not named: %v", err)
	}
	var a, b, c bool
	if err := DB.QueryRow(`SELECT to_regclass('step_a') IS NOT NULL, to_regclass('step_b') IS NOT NULL, to_regclass('step_c') IS NOT NULL`).Scan(&a, &b, &c); err != nil || !a || b || c {
		t.Fatalf("tables after the failure: %v %v %v %v", a, b, c, err)
	}
}

func TestSignInRulesAgainstPostgres(t *testing.T) {
	useFullSchema(t, "sign_in_rules_test")
	t.Setenv("SESSION_SECRET", "a-long-enough-secret-for-the-tests")
	alice := addPerson(t, "alice", "old", "viewer")
	addPerson(t, "bob", "bob-password", "viewer")
	login := func(name, password, address string) int {
		code, _ := postJSON(loginHandler, "POST", "/api/auth/login", "", address, map[string]string{"username": name, "password": password})
		return code
	}
	if code := login("alice", "old", "192.0.2.1"); code != 200 {
		t.Fatalf("a short password from before stopped working: %d", code)
	}
	for i := range accountAddressLimit {
		if code := login("alice", "wrong", "192.0.2.1"); code != 401 {
			t.Fatalf("try %d: %d", i+1, code)
		}
	}
	if code := login("alice", "old", "192.0.2.1"); code != 429 {
		t.Fatalf("after the limit: %d", code)
	}
	if code := login("bob", "bob-password", "192.0.2.1"); code != 200 {
		t.Fatalf("alice's failures blocked bob: %d", code)
	}
	if code := login("alice", "old", "192.0.2.2"); code != 200 {
		t.Fatalf("alice from her own address: %d", code)
	}

	// The sixth wrong code is refused, and so is the right one after it.
	if err := SetUserVerificationToken(alice, "123456", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for range codeTryLimit {
		if ok, err := tryAccountCode(alice, "000000"); ok || err != nil {
			t.Fatalf("a wrong code: %v %v", ok, err)
		}
	}
	if ok, _ := tryAccountCode(alice, "123456"); ok {
		t.Fatal("the right code worked after five wrong ones")
	}
	// Ten equal answers at once: one wins.
	if err := SetUserVerificationToken(alice, "654321", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	won := make(chan bool, 10)
	for range 10 {
		group.Go(func() {
			if ok, _ := tryAccountCode(alice, "654321"); ok {
				won <- true
			}
		})
	}
	group.Wait()
	if len(won) != 1 {
		t.Fatalf("%d answers were accepted", len(won))
	}

	// Password change: old sessions end, this device stays.
	stolen, mine := generateToken(alice), generateToken(alice)
	code, out := postJSON(changePasswordHandler, "POST", "/api/change-password", mine, "192.0.2.3", map[string]string{"current_password": "old", "new_password": "short"})
	if code != 400 {
		t.Fatalf("a short new password: %d %v", code, out)
	}
	code, out = postJSON(changePasswordHandler, "POST", "/api/change-password", mine, "192.0.2.3", map[string]string{"current_password": "old", "new_password": "a longer password"})
	fresh, _ := out["token"].(string)
	if code != 200 || fresh == "" {
		t.Fatalf("change password: %d %v", code, out)
	}
	if _, err := validateToken(stolen); err == nil {
		t.Fatal("an old session works after a password change")
	}
	if id, err := validateToken(fresh); err != nil || id != alice {
		t.Fatalf("this device was signed out: %v", err)
	}

	// Two-step sign-in.
	code, out = postJSON(me2faHandler, "POST", "/api/me/2fa", fresh, "192.0.2.3", nil)
	afterOn, _ := out["token"].(string)
	if _, err := validateToken(fresh); code != 200 || err == nil {
		t.Fatalf("turning on kept the old session: %d", code)
	}
	if code, _ = postJSON(me2faHandler, "DELETE", "/api/me/2fa", afterOn, "192.0.2.3", map[string]string{}); code != 400 {
		t.Fatalf("turned off without a password: %d", code)
	}
	if code, _ = postJSON(me2faHandler, "DELETE", "/api/me/2fa", afterOn, "192.0.2.3", map[string]string{"password": "wrong"}); code != 403 {
		t.Fatalf("turned off with a wrong password: %d", code)
	}
	code, out = postJSON(me2faHandler, "DELETE", "/api/me/2fa", afterOn, "192.0.2.3", map[string]string{"password": "a longer password"})
	last, _ := out["token"].(string)
	if code != 200 || last == "" {
		t.Fatalf("turn off: %d %v", code, out)
	}
	notices := 0
	if err := DB.QueryRow(`SELECT COUNT(*) FROM user_notifications WHERE user_id = $1 AND kind = 'account_security'`, alice).Scan(&notices); err != nil || notices != 2 {
		t.Fatalf("notices: %d %v", notices, err)
	}

	// Reset by link.
	if err := SavePasswordResetToken(alice, "reset-token"); err != nil {
		t.Fatal(err)
	}
	if code, out = postJSON(resetPasswordHandler, "POST", "/api/auth/reset-password", "", "192.0.2.4", map[string]string{"token": "reset-token", "new_password": "another long one", "confirm_password": "another long one"}); code != 200 {
		t.Fatalf("reset: %d %v", code, out)
	}
	if _, err := validateToken(last); err == nil {
		t.Fatal("an old session works after a reset")
	}

	// Turned off by directory sync.
	if _, err := DB.Exec(`UPDATE users SET auth_source = 'sso', sso_provider = 'oidc', sso_external_id = 'gone' WHERE id = $1`, alice); err != nil {
		t.Fatal(err)
	}
	current := generateToken(alice)
	if _, err := validateToken(current); err != nil {
		t.Fatal(err)
	}
	if n, err := deprovisionMissingSSOUsers("oidc", map[string]struct{}{}); err != nil || n != 1 {
		t.Fatalf("deprovision: %d %v", n, err)
	}
	if _, err := validateToken(current); err == nil {
		t.Fatal("a turned-off person still has a session")
	}
	if _, err := personMayAct(alice); err == nil {
		t.Fatal("a turned-off person may still act")
	}
}

func TestLastKnownPersonStateIsUsedInAnOutage(t *testing.T) {
	useFakeDB(t)
	before := personStateLookup
	defer func() { personStateLookup = before; forgetPersonState(501); forgetPersonState(502) }()
	personStates.Lock()
	personStates.byID[501] = cachedPersonState{personState{Exists: true, Active: true, ValidFrom: 5}, time.Now().Add(-time.Hour)}
	personStates.Unlock()
	personStateLookup = func(int) (personState, error) { return personState{}, errors.New("down") }
	if state, err := personMayAct(501); err != nil || state.ValidFrom != 5 {
		t.Fatalf("a short outage signs people out: %v", err)
	}
	if _, err := personMayAct(502); err == nil {
		t.Fatal("an unknown person was accepted without a check")
	}
}

func TestClientAddress(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.9:1"
	req.Header.Set("X-Real-IP", "198.51.100.7")
	req.Header.Set("X-Forwarded-For", "1.1.1.1, 198.51.100.8")
	t.Setenv("RAILWAY_ENVIRONMENT", "")
	for mode, want := range map[string]string{"": "10.0.0.9", "real-ip": "198.51.100.7", "forwarded-for": "198.51.100.8"} {
		t.Setenv("TRUSTED_PROXY", mode)
		if got := clientAddress(req); got != want {
			t.Errorf("%q: got %s, want %s", mode, got, want)
		}
	}
}

func TestPasswordRule(t *testing.T) {
	for password, ok := range map[string]bool{"": false, "elevenchars": false, "twelve chars": true, strings.Repeat("a", 72): true, strings.Repeat("a", 73): false} {
		if (passwordProblem(password) == "") != ok {
			t.Errorf("%d characters: %s", len(password), passwordProblem(password))
		}
	}
}

func TestSignUpIsClosed(t *testing.T) {
	if code, _ := postJSON(signupHandler, "POST", "/api/auth/signup", "", "192.0.2.1", map[string]string{}); code != 403 {
		t.Fatalf("sign-up answered %d", code)
	}
}

func idToken(claims map[string]any) string {
	raw, _ := json.Marshal(claims)
	return "e30." + base64.RawURLEncoding.EncodeToString(raw) + ".x"
}

func TestIdentityToken(t *testing.T) {
	now := time.Now()
	good := func() map[string]any {
		return map[string]any{"iss": "https://id.test/", "aud": "us", "exp": now.Add(time.Minute).Unix(), "nonce": "n", "sub": "42"}
	}
	if _, err := checkedIDToken(idToken(good()), "https://id.test", "us", "n", now); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]any{"iss": "https://other.test", "aud": []string{"them"}, "exp": now.Add(-time.Hour).Unix(), "nonce": "other", "sub": ""} {
		claims := good()
		claims[name] = change
		if _, err := checkedIDToken(idToken(claims), "https://id.test", "us", "n", now); err == nil {
			t.Errorf("a wrong %s was accepted", name)
		}
	}
	if _, err := checkedIDToken("", "https://id.test", "us", "n", now); err == nil {
		t.Error("a missing token was accepted")
	}
	info := map[string]any{"sub": "43", "email": "other@example.test"}
	if merged := withUserInfo(good(), info); merged["email"] != nil {
		t.Error("another person's details were used")
	}
}

func TestCompanyEmail(t *testing.T) {
	t.Setenv("OIDC_EMAIL_TRUSTED", "")
	for _, c := range []struct {
		claims   map[string]any
		email    string
		verified bool
	}{
		{map[string]any{"email": "A@x.test", "email_verified": true}, "a@x.test", true},
		{map[string]any{"email": "a@x.test", "email_verified": "true"}, "a@x.test", true},
		{map[string]any{"email": "a@x.test", "email_verified": false}, "a@x.test", false},
		{map[string]any{"email": "a@x.test"}, "a@x.test", false},
		{map[string]any{"preferred_username": "boss@x.test", "email_verified": true}, "boss@x.test", false},
		{map[string]any{"preferred_username": "boss"}, "", false},
	} {
		if email, verified := oidcEmail(c.claims); email != c.email || verified != c.verified {
			t.Errorf("%v: %q %v", c.claims, email, verified)
		}
	}
}

func TestCompanySignInStaysInItsBrowser(t *testing.T) {
	raw, err := encodeOIDCState("devops", "n", sha256Hex("mine"), strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	state, err := decodeOIDCState(raw)
	if err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]bool{"mine": true, "theirs": false, "": false} {
		req := httptest.NewRequest("GET", "/api/auth/oidc/callback", nil)
		if value != "" {
			req.AddCookie(&http.Cookie{Name: oidcCookieName, Value: value})
		}
		if _, ok := oidcVerifierFromBrowser(req, state); ok != want {
			t.Errorf("cookie %q: %v", value, ok)
		}
	}
}

func TestCompanySignInWithoutASecretIsRefused(t *testing.T) {
	useFakeDB(t)
	for _, secret := range []string{"", "right"} {
		t.Setenv("SSO_AUTH_SHARED_SECRET", secret)
		if code, _ := postJSON(authSSOLoginHandler, "POST", "/api/auth/sso/login", "", "192.0.2.1", map[string]string{"email": "admin@example.test"}); code != 401 {
			t.Errorf("secret %q: %d", secret, code)
		}
	}
}

func TestCompanyAccountsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "company_accounts_test")
	addPerson(t, "root", "x", "admin")
	carol := addPerson(t, "carol", "x", "viewer")
	settings := ssoSettings{Provider: "oidc"}
	policy := parseSSOPolicy(settings)
	join := func(name, sub string, unverified bool) (int, error) {
		id, _, err := upsertSSODirectoryUser(settings, policy, ssoDirectoryUser{ExternalID: sub, Username: name, Email: name + "@example.test", Role: "viewer", UserType: "devops_user", EmailUnverified: unverified}, true)
		return id, err
	}
	if id, err := join("root", "s1", false); err == nil || id != 0 {
		t.Fatalf("a local administrator was joined: %d", id)
	}
	if id, err := join("carol", "s2", true); err == nil || id != 0 {
		t.Fatalf("an unverified email took an account: %d", id)
	}
	if id, err := join("carol", "s2", false); err != nil || id != carol {
		t.Fatalf("a verified email: %d %v", id, err)
	}

	code, err := saveSSOLoginCode(carol, sha256Hex("page"))
	if err != nil {
		t.Fatal(err)
	}
	if id, err := useSSOLoginCode(code, "page"); err != nil || id != carol {
		t.Fatalf("the code: %d %v", id, err)
	}
	if id, _ := useSSOLoginCode(code, "page"); id != 0 {
		t.Fatal("the code worked twice")
	}
	code, err = saveSSOLoginCode(carol, sha256Hex("page"))
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := useSSOLoginCode(code, "another page"); id != 0 {
		t.Fatal("another page used the code")
	}
}
