package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	oidcCookieName    = "opst_oidc"
	oidcCookiePath    = "/api/auth/oidc"
	ssoCodeLifetime   = time.Minute
	oidcCookieSeconds = 600
)

// pageChallengePattern is a SHA-256 in hex, made by the sign-in page from a value it keeps.
var pageChallengePattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func randomURLValue() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// setOIDCCookie ties this sign-in to the browser that started it. It holds the PKCE secret.
func setOIDCCookie(w http.ResponseWriter, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{
		Name: oidcCookieName, Value: value, Path: oidcCookiePath, MaxAge: seconds,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: strings.HasPrefix(oidcRedirectURL(), "https://"),
	})
}

// oidcVerifierFromBrowser returns the PKCE secret if this browser started the sign-in.
func oidcVerifierFromBrowser(r *http.Request, state oidcStatePayload) (string, bool) {
	cookie, err := r.Cookie(oidcCookieName)
	if err != nil || cookie.Value == "" || state.Browser == "" {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(sha256Hex(cookie.Value)), []byte(state.Browser)) != 1 {
		return "", false
	}
	return cookie.Value, true
}

// checkedIDToken reads the identity token. It came straight from the provider over TLS, so
// OpenID Connect allows using it without checking the signature again. The rest is checked.
func checkedIDToken(raw, issuer, clientID, nonce string, now time.Time) (map[string]interface{}, error) {
	claims, err := decodeJWTPayloadUnverified(raw)
	if err != nil {
		return nil, fmt.Errorf("the provider sent no identity token")
	}
	if strings.TrimRight(stringFromAny(claims["iss"]), "/") != strings.TrimRight(issuer, "/") {
		return nil, fmt.Errorf("identity token is from another provider")
	}
	forUs := false
	for _, audience := range stringSliceFromAny(claims["aud"]) {
		forUs = forUs || audience == clientID
	}
	if !forUs {
		return nil, fmt.Errorf("identity token is for another app")
	}
	if exp, ok := claims["exp"].(float64); !ok || now.Unix() > int64(exp)+60 {
		return nil, fmt.Errorf("identity token has ended")
	}
	if nonce == "" || stringFromAny(claims["nonce"]) != nonce {
		return nil, fmt.Errorf("identity token is not for this sign-in")
	}
	if stringFromAny(claims["sub"]) == "" {
		return nil, fmt.Errorf("identity token names nobody")
	}
	return claims, nil
}

// withUserInfo adds what the provider's user page says, only when it is about the same person.
func withUserInfo(claims, info map[string]interface{}) map[string]interface{} {
	if stringFromAny(info["sub"]) != stringFromAny(claims["sub"]) {
		return claims
	}
	merged := map[string]interface{}{}
	for key, value := range info {
		merged[key] = value
	}
	for key, value := range claims {
		merged[key] = value
	}
	return merged
}

// oidcEmail returns the email and whether it is known to belong to this person. Some company
// directories never send email_verified; OIDC_EMAIL_TRUSTED=true says the company controls it.
func oidcEmail(claims map[string]interface{}) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(stringFromAny(claims["email"])))
	if email != "" {
		verified := false
		switch value := claims["email_verified"].(type) {
		case bool:
			verified = value
		case string:
			verified = strings.EqualFold(value, "true")
		}
		return email, verified || strings.EqualFold(strings.TrimSpace(os.Getenv("OIDC_EMAIL_TRUSTED")), "true")
	}
	name := strings.ToLower(strings.TrimSpace(stringFromAny(claims["preferred_username"])))
	if strings.Contains(name, "@") {
		return name, false
	}
	return "", false
}

func saveSSOLoginCode(userID int, challenge string) (string, error) {
	code, err := randomURLValue()
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	if _, err := DB.Exec(`DELETE FROM sso_login_codes WHERE expires_at < $1`, now); err != nil {
		return "", err
	}
	_, err = DB.Exec(`INSERT INTO sso_login_codes (code_hash, user_id, page_challenge, expires_at) VALUES ($1, $2, $3, $4)`,
		sha256Hex(code), userID, challenge, now+int64(ssoCodeLifetime.Seconds()))
	return code, err
}

// useSSOLoginCode deletes the code as it reads it, so it works once. A wrong page value also uses it up.
func useSSOLoginCode(code, verifier string) (int, error) {
	userID, challenge := 0, ""
	err := DB.QueryRow(`DELETE FROM sso_login_codes WHERE code_hash = $1 AND expires_at >= $2 RETURNING user_id, page_challenge`,
		sha256Hex(code), time.Now().Unix()).Scan(&userID, &challenge)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if verifier == "" || subtle.ConstantTimeCompare([]byte(sha256Hex(verifier)), []byte(challenge)) != 1 {
		return 0, nil
	}
	return userID, nil
}

// oidcExchangeHandler POST /api/auth/oidc/exchange swaps the single-use code for a session.
func oidcExchangeHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	limits := signInLimits(r, "")
	if denyIfTooManyFailures(w, r, limits) {
		return
	}
	var body struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Code == "" {
		writeAPIError(w, r, http.StatusBadRequest, "code required", nil)
		return
	}
	userID, err := useSSOLoginCode(body.Code, body.Verifier)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to finish sign-in", err)
		return
	}
	if userID <= 0 {
		recordFailure(limits)
		writeAPIError(w, r, http.StatusUnauthorized, "this sign-in has ended, start again", nil)
		return
	}
	forgetPersonState(userID)
	if _, err := personMayAct(userID); err != nil {
		writeAPIError(w, r, http.StatusForbidden, "this account is not active, contact your administrator", err)
		return
	}
	token := generateToken(userID)
	if token == "" {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to issue session", nil)
		return
	}
	encodeAuthJSON(w, map[string]interface{}{"status": "ok", "token": token})
}

func ssoReturnURL(portal, name, value string) string {
	return portalFrontendURL(portal) + "/login?" + name + "=" + url.QueryEscape(value)
}
