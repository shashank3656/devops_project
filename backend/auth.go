package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func configuredDefaultAdminPassword() (string, error) {
	password := strings.TrimSpace(os.Getenv("DEFAULT_ADMIN_PASSWORD"))
	if password == "" {
		return "", fmt.Errorf("DEFAULT_ADMIN_PASSWORD is unset")
	}
	if password == "admin123" {
		return "", fmt.Errorf("DEFAULT_ADMIN_PASSWORD must not be the well-known default")
	}
	return password, nil
}

func encodeAuthJSON(w http.ResponseWriter, payload interface{}) {
	setSafeJSONResponseHeaders(w.Header())
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("auth response encode failed: %v", err)
	}
}

func normalizeUserNotificationKind(raw string) string {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "":
		return ""
	case "approved":
		return "approved"
	case "rejected":
		return "rejected"
	case "pr_created":
		return "pr_created"
	case "sla_breach":
		return "sla_breach"
	case "assigned":
		return "assigned"
	case "project_assigned":
		return "project_assigned"
	case "project_access_updated":
		return "project_access_updated"
	case "project_access_removed":
		return "project_access_removed"
	case "project_catalog_updated":
		return "project_catalog_updated"
	case "external_status":
		return "external_status"
	case "resource_lifecycle":
		return "resource_lifecycle"
	default:
		return ""
	}
}

func parseRFC3339Query(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

// EnsureDefaultAdmin creates a default admin user if no admin exists (username/password from env)
func EnsureDefaultAdmin() {
	if DB == nil {
		return
	}
	var count int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&count); err != nil || count > 0 {
		return
	}
	username := os.Getenv("DEFAULT_ADMIN_USERNAME")
	if username == "" {
		username = "admin"
	}
	password, err := configuredDefaultAdminPassword()
	if err != nil {
		log.Printf("Skipping default admin: %v", err)
		return
	}
	email := os.Getenv("DEFAULT_ADMIN_EMAIL")
	if email == "" {
		email = "admin@localhost"
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("Failed to hash default admin password: %v", err)
		return
	}
	_, err = DB.Exec(
		`INSERT INTO users (username, email, password, verified, role) VALUES ($1, $2, $3, TRUE, 'admin')`,
		username, email, string(hashed),
	)
	if err != nil {
		log.Printf("Failed to create default admin: %v", err)
		return
	}
	log.Printf("Default admin user created: %s (change password after first login)", username)
}

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Portal   string `json:"portal,omitempty"` // user | devops | admin
}

type AuthResponse struct {
	Token     string    `json:"token"`
	User      User      `json:"user"`
	ExpiresAt time.Time `json:"expires_at"`
}

// signupHandler answers that accounts come from an administrator. People ask for one on the sign-in page.
func signupHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	writeAPIError(w, r, http.StatusForbidden, "accounts are by invitation, ask your administrator", nil)
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	token := strings.TrimSpace(authHeader[7:])
	if err := revokePresentedSession(token); err != nil {
		if strings.Contains(err.Error(), "persist revoked session") {
			writeAPIError(w, r, http.StatusServiceUnavailable, "could not revoke session", nil)
			return
		}
		writeAPIError(w, r, http.StatusUnauthorized, "invalid or expired token", nil)
		return
	}
	encodeAuthJSON(w, map[string]interface{}{"status": "ok", "message": "session revoked"})
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)

	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}

	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}

	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", nil)
		return
	}

	identifier := strings.TrimSpace(req.Username)
	if identifier == "" {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid username or password", nil)
		return
	}
	limits := signInLimits(r, identifier)
	if denyIfTooManyFailures(w, r, limits) {
		return
	}

	found, err := GetUserByEmailOrUsername(identifier)
	if err == sql.ErrNoRows || (err == nil && found == nil) {
		recordFailure(limits)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid username or password", nil)
		return
	} else if err != nil {
		log.Printf("Error querying user: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "database error", nil)
		return
	}
	user := *found

	var hashedPassword string
	if err := DB.QueryRow(`SELECT password FROM users WHERE id = $1`, user.ID).Scan(&hashedPassword); err != nil {
		log.Printf("Error loading password hash: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "database error", nil)
		return
	}

	// Verify password
	if err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(req.Password)); err != nil {
		recordFailure(limits)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid username or password", nil)
		return
	}

	// Load full user (verified, role, totp_enabled) for response
	if fullUser, err := GetUserByID(user.ID); err == nil && fullUser != nil {
		user.Verified = fullUser.Verified
		user.Role = fullUser.Role
		user.TotpEnabled = fullUser.TotpEnabled
		user.UserType = fullUser.UserType
	} else {
		user.Verified = false
		user.Role = "viewer"
	}

	var authSource string
	var ssoActive bool
	if scanErr := DB.QueryRow(`SELECT COALESCE(auth_source,'local'), COALESCE(sso_active, TRUE) FROM users WHERE id = $1`, user.ID).Scan(&authSource, &ssoActive); scanErr == nil {
		if policyErr := enforcePortalSSOPolicyForPasswordLogin(req.Portal, &user, authSource, ssoActive); policyErr != nil {
			writeAPIError(w, r, http.StatusForbidden, policyErr.Error(), policyErr)
			return
		}
	}

	if _, err := personMayAct(user.ID); err != nil {
		writeAPIError(w, r, http.StatusForbidden, "this account is not active, contact your administrator", err)
		return
	}

	// 2FA: if totp_enabled, require OTP before issuing token
	if user.TotpEnabled {
		if denyIfTooManyFailures(w, r, []failureLimit{codeSendKey(user.ID)}) {
			return
		}
		resp, err := beginLoginEmail2FA(user.ID)
		if err != nil {
			msg := "Could not send verification email. Check SMTP settings or contact your administrator."
			if strings.Contains(err.Error(), "no email") {
				msg = "Your account has no email address. Ask an administrator to add one before using 2FA."
			}
			writeAPIError(w, r, http.StatusServiceUnavailable, msg, err)
			return
		}
		writeLogin2FARequired(w, resp)
		return
	}

	token := generateToken(user.ID)
	if token == "" {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to issue session", nil)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, AuthResponse{
		Token:     token,
		User:      user,
		ExpiresAt: time.Now().Add(sessionTimeoutDuration()),
	})
}

// validateTokenOrAPIKey returns (userID, scopes, nil) for valid Bearer token. Token can be session token (scopes "") or API key prefix "ip_xxx" (scopes from DB).
func validateTokenOrAPIKey(token string) (userID int, scopes string, err error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0, "", fmt.Errorf("missing token")
	}
	if strings.HasPrefix(token, APIKeyPrefix) {
		uid, sc, keyID, err := GetUserIDAndScopesByAPIKey(token)
		if err != nil {
			return 0, "", err
		}
		if _, err := personMayAct(uid); err != nil {
			return 0, "", err
		}
		UpdateAPIKeyLastUsed(keyID)
		noteSeen(uid)
		return uid, sc, nil
	}
	uid, err := validateToken(token)
	if err != nil {
		return 0, "", err
	}
	return uid, "", nil
}

var apiKeyScopes = []string{"request:create", "history:read"}

// normalizeAPIKeyScopes refuses a scope no route knows. A key with a misspelled scope would never work.
func normalizeAPIKeyScopes(scopes string) (string, error) {
	kept := make([]string, 0, len(apiKeyScopes))
	for _, part := range strings.Split(scopes, ",") {
		scope := strings.ToLower(strings.TrimSpace(part))
		if scope == "" || slices.Contains(kept, scope) {
			continue
		}
		if !slices.Contains(apiKeyScopes, scope) {
			return "", fmt.Errorf("unknown scope %q: use %s", scope, strings.Join(apiKeyScopes, " or "))
		}
		kept = append(kept, scope)
	}
	if len(kept) == 0 {
		return "", fmt.Errorf("choose at least one scope")
	}
	return strings.Join(kept, ","), nil
}

// hasScope returns true if scope is in the comma-separated scopes list
func hasScope(scopes, need string) bool {
	if scopes == "" {
		return true // session token has all scopes
	}
	for _, s := range strings.Split(scopes, ",") {
		if strings.TrimSpace(s) == need {
			return true
		}
	}
	return false
}

// meHandler returns the current user from the Bearer token
func meHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}

	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	token := strings.TrimSpace(authHeader[7:])
	userID, err := validateToken(token)
	if err != nil {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), nil)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}

	user, err := GetUserByID(userID)
	if err != nil || user == nil {
		writeAPIError(w, r, http.StatusNotFound, "user not found", nil)
		return
	}

	resp := map[string]interface{}{"user": user}
	if user.UserType == "devops_user" {
		if prof, err := GetDevopsProfile(userID); err == nil && prof != nil {
			resp["devops_profile"] = map[string]interface{}{
				"is_manager": prof.IsManager, "position": prof.Position,
				"onboard_date": prof.OnboardDate, "level": prof.Level,
			}
		}
		if teams, err := GetDevopsTeamsForUser(userID); err == nil && len(teams) > 0 {
			resp["teams"] = teams
		} else {
			resp["teams"] = []interface{}{}
		}
	}
	// Portal users: add teams, manager_username for profile
	if user.UserType == "portal_user" || user.Role == "admin" {
		if teams, err := GetTeamsForUserWithDetails(userID); err == nil && len(teams) > 0 {
			resp["teams"] = teams
		} else {
			resp["teams"] = []interface{}{}
		}
		if user.ManagerID != nil && *user.ManagerID > 0 {
			if mgr, err := GetUserByID(*user.ManagerID); err == nil && mgr != nil {
				resp["manager_username"] = mgr.Username
			}
		}
	}
	// Portal managers (and users who can approve as group manager or manager_id) get count of tickets pending their approval
	if user.UserType == "portal_user" || user.IsPortalManager {
		if n, err := GetPendingManagerApprovalCount(userID); err == nil && n > 0 {
			resp["pending_manager_approval_count"] = n
		} else if err == nil {
			resp["pending_manager_approval_count"] = 0
		}
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, resp)
}

// meTeamsHandler returns the current user's teams. An empty list is 200, not 403.
func meTeamsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	token := strings.TrimSpace(authHeader[7:])
	userID, err := validateToken(token)
	if err != nil {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), err)
		return
	}
	teams, err := GetTeamsForUserWithDetails(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to get teams", nil)
		return
	}
	if teams == nil {
		teams = []Team{}
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{
		"teams":  teams,
		"status": "ok",
	})
}

// meAPIKeysHandler GET /api/me/api-keys (list), POST /api/me/api-keys (create). Requires session token (not API key).
func meAPIKeysHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	token := strings.TrimSpace(authHeader[7:])
	if strings.HasPrefix(token, APIKeyPrefix) {
		writeAPIError(w, r, http.StatusForbidden, "use session login to manage API keys", nil)
		return
	}
	userID, err := validateToken(token)
	if err != nil || userID <= 0 {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), err)
		return
	}

	if r.Method == "GET" {
		keys, err := ListAPIKeysForUser(userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to list API keys", nil)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		encodeAuthJSON(w, map[string]interface{}{"api_keys": keys, "status": "ok"})
		return
	}

	// POST: create API key
	var body struct {
		Name   string `json:"name"`
		Scopes string `json:"scopes"` // comma-separated: request:create, history:read
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeAPIError(w, r, http.StatusBadRequest, "name is required", nil)
		return
	}
	scopes := strings.TrimSpace(body.Scopes)
	if scopes != "" {
		if scopes, err = normalizeAPIKeyScopes(scopes); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
			return
		}
	}
	rawKey, rec, err := CreateAPIKey(userID, name, scopes)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, err.Error(), err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{
		"api_key": rec,
		"key":     rawKey,
		"message": "Save this key; it will not be shown again.",
		"status":  "ok",
	})
}

// meAPIKeyDetailHandler DELETE /api/me/api-keys/:id - revoke API key (session token only)
func meAPIKeyDetailHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "DELETE" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/me/api-keys/")
	idStr := strings.Split(path, "/")[0]
	keyID, _ := strconv.Atoi(idStr)
	if keyID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid key id", nil)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	token := strings.TrimSpace(authHeader[7:])
	if strings.HasPrefix(token, APIKeyPrefix) {
		writeAPIError(w, r, http.StatusForbidden, "use session login to revoke API keys", nil)
		return
	}
	userID, err := validateToken(token)
	if err != nil || userID <= 0 {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), err)
		return
	}
	if err := RevokeAPIKey(keyID, userID); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"message": "API key revoked", "status": "ok"})
}

// meNotificationPreferencesHandler GET /api/me/notification-preferences (get), PATCH (update)
func meNotificationPreferencesHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "PATCH" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	userID, err := validateToken(strings.TrimSpace(authHeader[7:]))
	if err != nil || userID <= 0 {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), err)
		return
	}
	if r.Method == "GET" {
		prefs, err := GetUserNotificationPreferences(userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to get preferences", nil)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		encodeAuthJSON(w, map[string]interface{}{"preferences": prefs, "status": "ok"})
		return
	}
	var body struct {
		EmailApproved  *bool `json:"email_approved"`
		EmailRejected  *bool `json:"email_rejected"`
		EmailPRCreated *bool `json:"email_pr_created"`
		EmailAssigned  *bool `json:"email_assigned"`
		EmailSLABreach *bool `json:"email_sla_breach"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	prefs, err := GetUserNotificationPreferences(userID)
	if err != nil || prefs == nil {
		prefs = &UserNotificationPreferences{UserID: userID, EmailApproved: true, EmailRejected: true, EmailPRCreated: true, EmailAssigned: true, EmailSLABreach: true}
	}
	if body.EmailApproved != nil {
		prefs.EmailApproved = *body.EmailApproved
	}
	if body.EmailRejected != nil {
		prefs.EmailRejected = *body.EmailRejected
	}
	if body.EmailPRCreated != nil {
		prefs.EmailPRCreated = *body.EmailPRCreated
	}
	if body.EmailAssigned != nil {
		prefs.EmailAssigned = *body.EmailAssigned
	}
	if body.EmailSLABreach != nil {
		prefs.EmailSLABreach = *body.EmailSLABreach
	}
	if err := UpdateUserNotificationPreferences(prefs); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to update preferences", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"preferences": prefs, "status": "ok"})
}

// meManagedTeamsHandler GET /api/me/managed-teams - portal teams the current user can manage (manager role or is_portal_manager)
func meManagedTeamsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	userID, err := validateToken(strings.TrimSpace(authHeader[7:]))
	if err != nil || userID <= 0 {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid token", nil)
		return
	}
	teams, err := GetPortalTeamsManagedByUser(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, err.Error(), err)
		return
	}
	if teams == nil {
		teams = []Team{}
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"teams": teams, "status": "ok"})
}

// meTeamMembersRouter handles /api/me/teams/:id/members - GET list members, POST add member (portal manager)
func meTeamMembersRouter(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/me/teams/")
	path = strings.Trim(path, "/")
	if path == "" {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) < 2 || parts[1] != "members" {
		http.NotFound(w, r)
		return
	}
	teamID, _ := strconv.Atoi(parts[0])
	if teamID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid team id", nil)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	userID, err := validateToken(strings.TrimSpace(authHeader[7:]))
	if err != nil || userID <= 0 {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid token", nil)
		return
	}
	if !CanUserManagePortalTeam(userID, teamID) {
		writeAPIError(w, r, http.StatusForbidden, "you cannot manage this team", nil)
		return
	}
	if r.Method == "GET" {
		members, err := GetTeamMembers(teamID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, err.Error(), err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		encodeAuthJSON(w, map[string]interface{}{"members": members, "status": "ok"})
		return
	}
	if r.Method == "DELETE" && len(parts) >= 3 {
		targetUserID, _ := strconv.Atoi(parts[2])
		if targetUserID <= 0 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid user id", nil)
			return
		}
		if err := RemoveTeamMember(teamID, targetUserID); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, err.Error(), err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		encodeAuthJSON(w, map[string]interface{}{"status": "ok", "message": "member removed"})
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		Email    string `json:"email"`
		Username string `json:"username"`
		Role     string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	emailOrUsername := strings.TrimSpace(body.Email)
	if emailOrUsername == "" {
		emailOrUsername = strings.TrimSpace(body.Username)
	}
	if emailOrUsername == "" {
		writeAPIError(w, r, http.StatusBadRequest, "email or username required", nil)
		return
	}
	role := strings.TrimSpace(body.Role)
	if role == "" {
		role = "developer"
	}
	if !ValidPortalRole(role) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid role; use developer, senior_developer, lead, or manager", nil)
		return
	}
	targetUser, err := GetUserByEmailOrUsername(emailOrUsername)
	if err != nil || targetUser == nil {
		writeAPIError(w, r, http.StatusNotFound, "user not found", nil)
		return
	}
	member, err := AddTeamMember(teamID, targetUser.ID, role)
	if err != nil {
		writeAPIError(w, r, http.StatusConflict, err.Error(), err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"member": member, "status": "ok"})
}

// mePendingManagerApprovalHandler GET /api/me/pending-manager-approval - count of requests pending the current user's approval (as group manager or creator's manager). For portal manager notification badge.
func mePendingManagerApprovalHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	token := strings.TrimSpace(authHeader[7:])
	userID, err := validateToken(token)
	if err != nil {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), err)
		return
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		encodeAuthJSON(w, map[string]interface{}{"pending_manager_approval_count": 0, "status": "ok"})
		return
	}
	count, _ := GetPendingManagerApprovalCount(userID)
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"pending_manager_approval_count": count, "status": "ok"})
}

// meNotificationsHandler GET /api/me/notifications - list in-app notifications; optional since= for updated_count (badge). POST to mark read.
func meNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	token := strings.TrimSpace(authHeader[7:])
	userID, err := validateToken(token)
	if err != nil {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if DB == nil {
		encodeAuthJSON(w, map[string]interface{}{"notifications": []interface{}{}, "unread_count": 0, "updated_count": 0, "status": "ok"})
		return
	}
	if r.Method == "POST" {
		var body struct {
			MarkRead string `json:"mark_read"`
			IDs      []int  `json:"ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.MarkRead == "all" || body.MarkRead == "true" || len(body.IDs) > 0 {
			_ = MarkUserNotificationsRead(userID, body.IDs)
		}
		encodeAuthJSON(w, map[string]interface{}{"status": "ok"})
		return
	}
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	offset := 0
	if o := r.URL.Query().Get("offset"); o != "" {
		if n, err := strconv.Atoi(o); err == nil && n >= 0 {
			offset = n
		}
	}
	unreadOnly := r.URL.Query().Get("unread_only") == "1" || r.URL.Query().Get("unread_only") == "true"
	kind := normalizeUserNotificationKind(r.URL.Query().Get("kind"))
	list, _ := ListUserNotificationsFiltered(userID, limit, offset, unreadOnly, kind)
	unreadCount, _ := CountUserNotifications(userID, true, "")
	totalCount, _ := CountUserNotifications(userID, unreadOnly, kind)
	countsByKind, _ := CountUserNotificationsByKind(userID)
	sinceStr := strings.TrimSpace(r.URL.Query().Get("since"))
	resp := map[string]interface{}{
		"notifications":  list,
		"unread_count":   unreadCount,
		"total_count":    totalCount,
		"counts_by_kind": countsByKind,
		"offset":         offset,
		"limit":          limit,
		"status":         "ok",
	}
	if sinceTime, ok := parseRFC3339Query(sinceStr); ok {
		count, _ := GetUserRequestsUpdatedSince(userID, sinceTime)
		resp["updated_count"] = count
	}
	encodeAuthJSON(w, sanitizeJSONValue(resp))
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// changePasswordHandler changes the authenticated user's password
func changePasswordHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}

	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	token := strings.TrimSpace(authHeader[7:])
	userID, err := validateToken(token)
	if err != nil {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), nil)
		return
	}

	var req ChangePasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", nil)
		return
	}
	if problem := passwordProblem(req.NewPassword); problem != "" {
		writeAPIError(w, r, http.StatusBadRequest, "new "+problem, nil)
		return
	}
	limits := signInLimits(r, fmt.Sprintf("user %d", userID))
	if denyIfTooManyFailures(w, r, limits) {
		return
	}

	var hashedPassword string
	err = DB.QueryRow("SELECT password FROM users WHERE id = $1", userID).Scan(&hashedPassword)
	if err == sql.ErrNoRows {
		writeAPIError(w, r, http.StatusNotFound, "user not found", nil)
		return
	}
	if err != nil {
		log.Printf("Error querying user: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "database error", nil)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(req.CurrentPassword)); err != nil {
		recordFailure(limits)
		writeAPIError(w, r, http.StatusForbidden, "current password is incorrect", nil)
		return
	}

	newHashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("Error hashing new password: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to update password", nil)
		return
	}
	if err := UpdateUserPassword(userID, string(newHashed)); err != nil {
		log.Printf("Error updating password: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to update password", nil)
		return
	}

	newToken, err := endOtherSessions(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "password updated, but other sessions were not signed out", err)
		return
	}
	AppendAuditLog(&userID, "password_change", "user", strconv.Itoa(userID), "")

	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{
		"message": "password updated successfully",
		"status":  "ok",
		"token":   newToken,
	})
}

// verifyEmailHandler verifies user email via token (GET /api/verify-email?token=xxx)
func verifyEmailHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		writeAPIError(w, r, http.StatusBadRequest, "missing token", nil)
		return
	}
	// A six-digit code is not a link. Accepting one here would allow guessing without a limit.
	if len(token) < 32 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid or expired verification link", nil)
		return
	}
	userID, err := GetUserByVerificationToken(token)
	if err != nil || userID == 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid or expired verification link", nil)
		return
	}
	if err := SetUserVerified(userID); err != nil {
		log.Printf("Error setting user verified: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to verify", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{
		"message": "email verified successfully",
		"status":  "ok",
	})
}

// VerifyOTPRequest for OTP verification
type VerifyOTPRequest struct {
	Email string `json:"email"`
	OTP   string `json:"otp"`
}

// verifyOtpHandler verifies user with OTP (POST /api/verify-otp)
func verifyOtpHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	var req VerifyOTPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	email := strings.TrimSpace(req.Email)
	otp := strings.TrimSpace(req.OTP)
	if email == "" || otp == "" {
		writeAPIError(w, r, http.StatusBadRequest, "email and otp required", nil)
		return
	}
	limits := signInLimits(r, email)
	if denyIfTooManyFailures(w, r, limits) {
		return
	}
	userID := 0
	account, err := GetUserByEmailOrUsername(email)
	if err == nil && account != nil && strings.EqualFold(account.Email, email) {
		userID = account.ID
	}
	accepted, err := tryAccountCode(userID, otp)
	if err != nil || !accepted {
		if err == nil {
			recordFailure(limits)
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid or expired OTP", nil)
		return
	}
	if err := SetUserVerified(userID); err != nil {
		log.Printf("Error setting user verified: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to verify", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"message": "Email verified successfully. You can now log in.", "status": "ok"})
}

// verify2faHandler verifies 2FA OTP and returns session token (POST /api/auth/verify-2fa)
func verify2faHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	var req struct {
		PendingToken string `json:"pending_2fa_token"`
		OTP          string `json:"otp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	token := strings.TrimSpace(req.PendingToken)
	otp := strings.TrimSpace(req.OTP)
	if token == "" || otp == "" {
		writeAPIError(w, r, http.StatusBadRequest, "pending_2fa_token and otp required", nil)
		return
	}
	addressOnly := signInLimits(r, "")
	if denyIfTooManyFailures(w, r, addressOnly) {
		return
	}
	var userID int
	err := DB.QueryRow(
		"SELECT user_id FROM pending_2fa WHERE token = $1 AND expires_at > NOW()",
		token,
	).Scan(&userID)
	if err == sql.ErrNoRows {
		recordFailure(addressOnly)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid or expired 2FA token", nil)
		return
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to validate pending 2FA token", err)
		return
	}
	limits := signInLimits(r, fmt.Sprintf("user %d", userID))
	if denyIfTooManyFailures(w, r, limits) {
		return
	}
	accepted, err := tryAccountCode(userID, otp)
	if err != nil || !accepted {
		if err == nil {
			recordFailure(limits)
		}
		writeAPIError(w, r, http.StatusUnauthorized, "invalid or expired OTP", nil)
		return
	}
	if _, err := DB.Exec("DELETE FROM pending_2fa WHERE user_id = $1", userID); err != nil {
		log.Printf("[Auth] used 2FA sign-in was not cleared: %v", err)
	}
	user, _ := GetUserByID(userID)
	if user == nil {
		writeAPIError(w, r, http.StatusInternalServerError, "user not found after 2FA verification", nil)
		return
	}
	sessionToken := generateToken(userID)
	if sessionToken == "" {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to issue session", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, AuthResponse{
		Token:     sessionToken,
		User:      *user,
		ExpiresAt: time.Now().Add(sessionTimeoutDuration()),
	})
}

// me2faHandler handles /api/me/2fa - GET status, POST enable, DELETE disable
func me2faHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	userID, err := validateToken(strings.TrimSpace(authHeader[7:]))
	if err != nil || userID <= 0 {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid token", nil)
		return
	}
	switch r.Method {
	case "GET":
		user, _ := GetUserByID(userID)
		enabled := user != nil && user.TotpEnabled
		w.Header().Set("Content-Type", "application/json")
		encodeAuthJSON(w, map[string]interface{}{"totp_enabled": enabled, "status": "ok"})
		return
	case "POST":
		if err := UpdateUserTotpEnabled(userID, true); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to enable 2FA", err)
			return
		}
		finishTwoStepChange(w, r, userID, true)
		return
	case "DELETE":
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Password == "" {
			writeAPIError(w, r, http.StatusBadRequest, "enter your password to turn off two-step sign-in", nil)
			return
		}
		limits := signInLimits(r, fmt.Sprintf("user %d", userID))
		if denyIfTooManyFailures(w, r, limits) {
			return
		}
		accepted, err := accountPasswordOK(userID, body.Password)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to check the password", err)
			return
		}
		if !accepted {
			recordFailure(limits)
			writeAPIError(w, r, http.StatusForbidden, "that password is not correct", nil)
			return
		}
		if err := UpdateUserTotpEnabled(userID, false); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "failed to disable 2FA", err)
			return
		}
		finishTwoStepChange(w, r, userID, false)
		return
	default:
		writeMethodNotAllowed(w, r)
	}
}

// finishTwoStepChange signs out the other devices and tells the person, in case it was not them.
func finishTwoStepChange(w http.ResponseWriter, r *http.Request, userID int, enabled bool) {
	word := "turned off"
	if enabled {
		word = "turned on"
	}
	AppendAuditLog(&userID, "two_step_change", "user", strconv.Itoa(userID), word)
	message := "Two-step sign-in was " + word + " for your account. If this was not you, change your password and tell your administrator."
	if err := InsertUserNotification(userID, nil, nil, "account_security", message); err != nil {
		log.Printf("[Auth] two-step notice was not saved user_id=%d: %v", userID, err)
	}
	if user, err := GetUserByID(userID); err == nil && user != nil && user.Email != "" && strings.TrimSpace(os.Getenv("SMTP_HOST")) != "" {
		go func(to string) {
			if err := SendEmail(to, "Two-step sign-in was "+word, message); err != nil {
				log.Printf("[Auth] two-step email was not sent user_id=%d: %v", userID, err)
			}
		}(user.Email)
	}
	token, err := endOtherSessions(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "two-step sign-in was "+word+", but other sessions were not signed out", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"message": "Two-step sign-in was " + word + ".", "status": "ok", "token": token})
}

// resendVerificationHandler sends a new verification token (POST /api/resend-verification, Bearer required)
func resendVerificationHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		writeAPIError(w, r, http.StatusUnauthorized, "missing or invalid authorization", nil)
		return
	}
	userID, err := validateToken(strings.TrimSpace(authHeader[7:]))
	if err != nil {
		writeAPIError(w, r, http.StatusUnauthorized, err.Error(), err)
		return
	}
	user, err := GetUserByID(userID)
	if err != nil || user == nil {
		writeAPIError(w, r, http.StatusNotFound, "user not found", nil)
		return
	}
	if user.Verified {
		w.Header().Set("Content-Type", "application/json")
		encodeAuthJSON(w, map[string]interface{}{
			"message": "email already verified",
			"status":  "ok",
		})
		return
	}
	verifyBytes := make([]byte, 32)
	if _, err := rand.Read(verifyBytes); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to generate token", nil)
		return
	}
	verifyToken := hex.EncodeToString(verifyBytes)
	verifyExpires := time.Now().Add(24 * time.Hour)
	if err := SetUserVerificationToken(userID, verifyToken, verifyExpires); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to resend", nil)
		return
	}
	link := oidcPublicAPIBase() + "/api/verify-email?token=" + verifyToken
	if strings.TrimSpace(os.Getenv("SMTP_HOST")) == "" {
		writeAPIError(w, r, http.StatusServiceUnavailable, "email is not set up, ask your administrator to verify your account", nil)
		return
	}
	if err := SendEmail(user.Email, "Verify your email", "Open this link to verify your email. It works for 24 hours.\n\n"+link); err != nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "the email could not be sent, try again later", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{
		"message": "verification link sent (check your email)",
		"status":  "ok",
	})
}

// setRoleHandler sets a user's role (PATCH /api/users/:id/role). Requires admin Bearer or audited break-glass.
func setRoleHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "PATCH" && r.Method != "PUT" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	actorID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	// Parse user ID from path: /api/users/123/role
	path := strings.TrimPrefix(r.URL.Path, "/api/users/")
	path = strings.TrimSuffix(path, "/role")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		writeAPIError(w, r, http.StatusBadRequest, "user id required", nil)
		return
	}
	var targetID int
	if _, err := fmt.Sscanf(path, "%d", &targetID); err != nil || targetID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid user id", nil)
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Role == "" {
		writeAPIError(w, r, http.StatusBadRequest, "role required (viewer, contributor, admin)", err)
		return
	}
	if err := recordedAccessChange(auditActor(actorID), "user_role_update", "user", strconv.Itoa(targetID), "role="+body.Role, func() error { return UpdateUserRole(targetID, body.Role) }); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{
		"message": "role updated",
		"status":  "ok",
	})
}

// setVerifiedHandler sets a user as verified (PATCH /api/users/:id/verify). Requires admin Bearer or audited break-glass.
func setVerifiedHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "PATCH" && r.Method != "PUT" && r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	actorID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/users/")
	path = strings.TrimSuffix(path, "/verify")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		writeAPIError(w, r, http.StatusBadRequest, "user id required", nil)
		return
	}
	var targetID int
	if _, err := fmt.Sscanf(path, "%d", &targetID); err != nil || targetID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid user id", nil)
		return
	}
	if err := recordedAccessChange(auditActor(actorID), "user_verify", "user", strconv.Itoa(targetID), "", func() error { return SetUserVerified(targetID) }); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to set verified", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"message": "user verified", "status": "ok"})
}

func randomInvitePassword() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// sendSetPasswordInvite emails a 72-hour set-password link. It returns false when mail is not accepted.
func sendSetPasswordInvite(userID int, email string) bool {
	if strings.TrimSpace(os.Getenv("SMTP_HOST")) == "" {
		log.Printf("[Email] SMTP_HOST not set - set-password email skipped user_id=%d", userID)
		return false
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		log.Printf("[Email] set-password token generate failed user_id=%d: %v", userID, err)
		return false
	}
	token := hex.EncodeToString(tokenBytes)
	if err := SavePasswordResetTokenFor(userID, token, 72*time.Hour); err != nil {
		log.Printf("[Email] set-password token save failed user_id=%d: %v", userID, err)
		return false
	}
	base := strings.TrimRight(strings.TrimSpace(DevOpsFrontendURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(FrontendURL), "/")
	}
	if base == "" {
		log.Printf("[Email] set-password skipped: frontend URL is not set user_id=%d", userID)
		return false
	}
	subject, body := EmailTemplateSetPassword(base + "/reset-password?token=" + token)
	if err := SendEmail(strings.TrimSpace(email), subject, body); err != nil {
		log.Printf("[Email] set-password email failed user_id=%d: %v", userID, err)
		return false
	}
	log.Printf("[Email] set-password email sent user_id=%d", userID)
	return true
}

func removeUnsentInvite(userID int) {
	_, _ = DB.Exec(`DELETE FROM password_reset_tokens WHERE user_id = $1`, userID)
	_, _ = DB.Exec(`DELETE FROM devops_profiles WHERE user_id = $1`, userID)
	_, _ = DB.Exec(`DELETE FROM users WHERE id = $1`, userID)
}

// forgotPasswordHandler POST /api/auth/forgot-password - sends reset link to user's email
func forgotPasswordHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	var body struct {
		Email  string `json:"email"`
		Portal string `json:"portal"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	email := strings.TrimSpace(body.Email)
	if email == "" {
		writeAPIError(w, r, http.StatusBadRequest, "email required", nil)
		return
	}
	// Each request counts here, not only failures: this limit is about how many emails go out.
	limits := append(signInLimits(r, ""), failureLimit{failureKey("reset", email), codeSendLimit})
	if denyIfTooManyFailures(w, r, limits) {
		return
	}
	recordFailure(limits)
	user, err := GetUserByEmailOrUsername(email)
	if err != nil && err != sql.ErrNoRows {
		log.Printf("[Auth] Forgot-password: lookup failed: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "Something went wrong. Please try again.", nil)
		return
	}
	if user == nil || user.Email == "" {
		log.Printf("[Auth] Forgot-password: no matching account")
		writeForgotPasswordAccepted(w)
		return
	}
	log.Printf("[Auth] Forgot-password: sending reset link user_id=%d", user.ID)
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to generate password reset token", err)
		return
	}
	token := hex.EncodeToString(tokenBytes)
	if err := SavePasswordResetToken(user.ID, token); err != nil {
		log.Printf("[Auth] SavePasswordResetToken: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to save password reset token", err)
		return
	}
	resetBaseURL := FrontendURL
	if strings.EqualFold(strings.TrimSpace(body.Portal), "devops") {
		resetBaseURL = DevOpsFrontendURL
	}
	resetURL := strings.TrimSuffix(resetBaseURL, "/") + "/reset-password?token=" + token
	subject, bodyText, _ := EmailTemplatePasswordReset(resetURL)
	if err := SendEmail(user.Email, subject, bodyText); err != nil {
		log.Printf("[Auth] SendEmail forgot-password failed: %v", err)
		// Still return success to not reveal user existence
	} else {
		log.Printf("[Auth] Forgot-password email sent user_id=%d", user.ID)
	}
	writeForgotPasswordAccepted(w)
}

// writeForgotPasswordAccepted answers the same way whether or not the account exists.
func writeForgotPasswordAccepted(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"status": "ok", "message": "If an account exists with that email, you will receive a reset link."})
}

// resetPasswordHandler POST /api/auth/reset-password - sets new password using token
func resetPasswordHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}
	var body struct {
		Token           string `json:"token"`
		NewPassword     string `json:"new_password"`
		ConfirmPassword string `json:"confirm_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", err)
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	if token == "" {
		writeAPIError(w, r, http.StatusBadRequest, "token required", nil)
		return
	}
	if problem := passwordProblem(body.NewPassword); problem != "" {
		writeAPIError(w, r, http.StatusBadRequest, problem, nil)
		return
	}
	limits := signInLimits(r, "")
	if denyIfTooManyFailures(w, r, limits) {
		return
	}
	if body.ConfirmPassword == "" {
		writeAPIError(w, r, http.StatusBadRequest, "confirm password is required", nil)
		return
	}
	if body.NewPassword != body.ConfirmPassword {
		writeAPIError(w, r, http.StatusBadRequest, "passwords do not match", nil)
		return
	}
	userID, err := GetUserIDByPasswordResetToken(token)
	if err != nil || userID <= 0 {
		if err == nil {
			recordFailure(limits)
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid or expired token", nil)
		return
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to hash password", err)
		return
	}
	if err := UpdateUserPassword(userID, string(hashed)); err != nil {
		log.Printf("[Auth] Reset-password: UpdateUserPassword failed userID=%d: %v", userID, err)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to update password", err)
		return
	}
	if _, err := endOtherSessions(userID); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "password updated, but other sessions were not signed out", err)
		return
	}
	// Every open link for this person ends, not only the one that was used.
	if _, err := DB.Exec(`DELETE FROM password_reset_tokens WHERE user_id = $1`, userID); err != nil {
		log.Printf("[Auth] Reset-password: links were not cleared userID=%d: %v", userID, err)
	}
	_, _ = DB.Exec(`UPDATE users SET must_set_password = FALSE WHERE id = $1`, userID)
	log.Printf("[Auth] Reset-password: password updated successfully for userID=%d", userID)
	w.Header().Set("Content-Type", "application/json")
	encodeAuthJSON(w, map[string]interface{}{"status": "ok", "message": "Password updated. You can now sign in."})
}
