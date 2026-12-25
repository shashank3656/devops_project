package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type requestCreateReplay struct {
	done   bool
	status int
	body   []byte
}

func claimRequestCreate(userID int, key string) (memoKey string, replay requestCreateReplay, claimed bool, unknown bool) {
	key = strings.TrimSpace(key)
	if userID <= 0 || !validIdempotencyKey(key) {
		return "", requestCreateReplay{}, false, false
	}
	claim, err := claimDurableIdempotency(userID, "request", key)
	if err != nil || claim.claimed {
		if err != nil {
			return "", requestCreateReplay{}, false, false
		}
		return key, requestCreateReplay{}, true, false
	}
	if claim.done {
		return key, requestCreateReplay{done: true, status: claim.status, body: claim.body}, false, false
	}
	return key, requestCreateReplay{}, false, claim.unknown
}

type InfraRequest map[string]interface{}

func isLocalDevCORSOrigin(origin string) bool {
	origin = strings.ToLower(strings.TrimRight(strings.TrimSpace(origin), "/"))
	if origin == "" {
		return false
	}
	return origin == "http://localhost" ||
		origin == "http://127.0.0.1" ||
		strings.HasPrefix(origin, "http://localhost:") ||
		strings.HasPrefix(origin, "http://127.0.0.1:") ||
		strings.HasPrefix(origin, "https://localhost:") ||
		strings.HasPrefix(origin, "https://127.0.0.1:")
}

func corsAllowedOrigins() []string {
	raw := []string{
		strings.TrimRight(strings.TrimSpace(FrontendURL), "/"),
		strings.TrimRight(strings.TrimSpace(AdminFrontendURL), "/"),
		strings.TrimRight(strings.TrimSpace(DevOpsFrontendURL), "/"),
	}
	for _, part := range strings.Split(os.Getenv("CORS_ALLOWED_ORIGINS"), ",") {
		part = strings.TrimRight(strings.TrimSpace(part), "/")
		if part == "" || part == "*" {
			continue
		}
		raw = append(raw, part)
	}
	if !isProductionRuntime() {
		raw = append(raw, "http://localhost:3002", "http://127.0.0.1:3002")
	}
	seen := map[string]bool{}
	origins := make([]string, 0, len(raw))
	for _, origin := range raw {
		if origin == "" || seen[strings.ToLower(origin)] {
			continue
		}
		// Production never trusts loopback origins, even if mis-set in env.
		if isProductionRuntime() && isLocalDevCORSOrigin(origin) {
			continue
		}
		seen[strings.ToLower(origin)] = true
		origins = append(origins, origin)
	}
	return origins
}

func corsOriginAllowed(origin string) bool {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		return false
	}
	for _, allowed := range corsAllowedOrigins() {
		if strings.EqualFold(origin, allowed) {
			return true
		}
	}
	return false
}

func applyCORSHeaders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Idempotency-Key, X-Admin-Secret")
	if r == nil {
		return
	}
	origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	if origin != "" && corsOriginAllowed(origin) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
	}
}

func enableCORS(w http.ResponseWriter) {
	applyCORSHeaders(w, nil)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		applyCORSHeaders(w, r)
		if r.Method == http.MethodOptions {
			origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
			if origin != "" && !corsOriginAllowed(origin) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func browserMutation(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func browserMutationAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		return corsOriginAllowed(origin)
	}
	return !strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site")
}

func withBrowserCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if browserMutation(r.Method) && !browserMutationAllowed(r) {
			writeAPIError(w, r, http.StatusForbidden, "cross-site request blocked", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func handleOptions(w http.ResponseWriter, r *http.Request) {
	applyCORSHeaders(w, r)
	origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	if origin != "" && !corsOriginAllowed(origin) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// validatePayload checks if required fields are present
func validatePayload(payload InfraRequest) error {
	required := []string{"team", "env", "cloud", "service"}
	for _, field := range required {
		val, ok := payload[field]
		if !ok || val == nil {
			return fmt.Errorf("missing required field: %s", field)
		}
		str, ok := val.(string)
		if !ok || strings.TrimSpace(str) == "" {
			return fmt.Errorf("field %s must be a non-empty string", field)
		}
	}
	return nil
}

// adminUsersHandler dispatches /api/users/:id/role and /api/users/:id/verify to the appropriate handler
func adminUsersHandler(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/verify") {
		setVerifiedHandler(w, r)
		return
	}
	setRoleHandler(w, r)
}

// checkCanCreatePR returns (userID, true) if the request has a valid Bearer token (or API key with request:create scope) and the user is verified and has role contributor or admin
func checkCanCreatePR(r *http.Request) (userID int, ok bool) {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		return 0, false
	}
	token := strings.TrimSpace(authHeader[7:])
	id, scopes, err := validateTokenOrAPIKey(token)
	if err != nil || id <= 0 {
		return 0, false
	}
	if scopes != "" && !hasScope(scopes, "request:create") {
		return 0, false
	}
	user, err := GetUserByID(id)
	if err != nil || user == nil {
		return 0, false
	}
	if !user.Verified {
		return id, false
	}
	if user.Role != "contributor" && user.Role != "admin" {
		return id, false
	}
	return id, true
}

// checkPortalUser returns a verified portal user (viewer, contributor, or admin). Used for history, manager approval, and read-only request actions.
func checkPortalUser(r *http.Request) (userID int, ok bool) {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		return 0, false
	}
	token := strings.TrimSpace(authHeader[7:])
	id, scopes, err := validateTokenOrAPIKey(token)
	if err != nil || id <= 0 {
		return 0, false
	}
	if scopes != "" && !hasScope(scopes, "history:read") && !hasScope(scopes, "request:create") {
		return 0, false
	}
	user, err := GetUserByID(id)
	if err != nil || user == nil {
		return 0, false
	}
	if !user.Verified {
		return id, false
	}
	if user.Role != "contributor" && user.Role != "admin" && user.Role != "viewer" {
		return id, false
	}
	return id, true
}

func createPRHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)

	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}

	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}

	// Require auth and user-based access: verified + role contributor or admin
	userID, canCreate := checkCanCreatePR(r)
	if !canCreate {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		encodeJSON(w, map[string]interface{}{
			"error":  "you do not have permission to create PRs. Verify your email and ensure your account has contributor or admin role.",
			"status": "error",
		})
		return
	}

	var payload InfraRequest
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		log.Printf("Error decoding JSON: %v", err)
		w.Header().Set("Content-Type", "application/json")
		errorResponse := map[string]interface{}{
			"error":  fmt.Sprintf("invalid json: %v", err),
			"status": "error",
		}
		w.WriteHeader(http.StatusBadRequest)
		encodeJSON(w, errorResponse)
		return
	}
	serviceBundleEntries, err := canonicalizeRequestBundlePayload(payload)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "request failed", err)
		return
	}

	// Validate required fields
	if err := validatePayload(payload); err != nil {
		log.Printf("Validation error: %v", err)
		w.Header().Set("Content-Type", "application/json")
		errorResponse := map[string]interface{}{
			"error":  err.Error(),
			"status": "error",
		}
		w.WriteHeader(http.StatusBadRequest)
		encodeJSON(w, errorResponse)
		return
	}
	if err := applyTemplateRender(payload); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if err := recordSandboxVerification(payload, "9c7c3a7a", listSandboxObservations()); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	// Ensure user can only create PRs for a team they belong to
	if userID > 0 && DB != nil {
		userTeams, err := GetTeamsForUserWithDetails(userID)
		if err == nil && len(userTeams) > 0 {
			teamStr, _ := payload["team"].(string)
			allowed := false
			for _, t := range userTeams {
				if t.Slug == teamStr || t.Name == teamStr {
					allowed = true
					break
				}
			}
			if !allowed {
				writeAPIError(w, r, http.StatusForbidden, "you can only create PRs for a team you belong to", nil)
				return
			}
		}
	}

	// Safely extract fields with type checking
	team, ok := payload["team"].(string)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		errorResponse := map[string]interface{}{
			"error":  "team must be a string",
			"status": "error",
		}
		w.WriteHeader(http.StatusBadRequest)
		encodeJSON(w, errorResponse)
		return
	}
	env, ok := payload["env"].(string)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		errorResponse := map[string]interface{}{
			"error":  "env must be a string",
			"status": "error",
		}
		w.WriteHeader(http.StatusBadRequest)
		encodeJSON(w, errorResponse)
		return
	}
	if normalizedEnv, envErr := validateSingleEnvironment(env); envErr != nil {
		writeAPIError(w, r, http.StatusBadRequest, envErr.Error(), envErr)
		return
	} else {
		env = normalizedEnv
		payload["env"] = env
	}
	cloud, ok := payload["cloud"].(string)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		errorResponse := map[string]interface{}{
			"error":  "cloud must be a string",
			"status": "error",
		}
		w.WriteHeader(http.StatusBadRequest)
		encodeJSON(w, errorResponse)
		return
	}
	service, ok := payload["service"].(string)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		errorResponse := map[string]interface{}{
			"error":  "service must be a string",
			"status": "error",
		}
		w.WriteHeader(http.StatusBadRequest)
		encodeJSON(w, errorResponse)
		return
	}
	projectID := parseProjectIDFromPayload(payload)
	clientName, _ := payload["client_name"].(string)
	payload["client_name"] = clientName

	log.Printf("Creating PR for: team=%s, env=%s, cloud=%s, service=%s", team, env, cloud, service)

	appID, appErr := GenerateApplicationID()
	if appErr != nil {
		log.Printf("GenerateApplicationID: %v", appErr)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to generate application id", nil)
		return
	}
	filePath, branchName := BuildRequestGitArtifacts(func() *int {
		if projectID > 0 {
			id := projectID
			return &id
		}
		return nil
	}(), team, cloud, env, service, appID)

	// Save to database (use authenticated user ID)
	var userIDPtr *int
	if userID > 0 {
		userIDPtr = &userID
	}
	if projectID > 0 {
		if _, err := validateProjectBundleRequestForUser(userID, projectID, team, env, cloud, service, serviceBundleEntries); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "request failed", err)
			return
		}
	}
	ensureRequestPayloadApplicationID(payload, appID)

	// Marshal payload with indentation for readability after defaults/validation are applied.
	content, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		log.Printf("Error marshaling JSON: %v", err)
		w.Header().Set("Content-Type", "application/json")
		errorResponse := map[string]interface{}{
			"error":  "error processing request",
			"status": "error",
		}
		w.WriteHeader(http.StatusInternalServerError)
		encodeJSON(w, errorResponse)
		return
	}

	prURL, err := CreateGitHubPR(branchName, filePath, content, appID)
	if err != nil {
		log.Printf("Error creating PR: %v", err)
		w.Header().Set("Content-Type", "application/json")
		errorResponse := map[string]interface{}{
			"error":  fmt.Sprintf("failed to create PR: %v", err),
			"status": "error",
		}
		w.WriteHeader(http.StatusInternalServerError)
		encodeJSON(w, errorResponse)
		return
	}

	prRequest := &PRRequest{
		ProjectID: func() *int {
			if projectID > 0 {
				id := projectID
				return &id
			}
			return nil
		}(),
		Team:          team,
		Env:           env,
		Cloud:         cloud,
		Service:       service,
		ClientName:    clientName,
		ApplicationID: appID,
		PRURL:         prURL,
		Branch:        branchName,
		FilePath:      filePath,
		Status:        "pending",
		Config:        string(content),
		CreatedBy:     userIDPtr,
	}
	applyRequestBundleEntries(prRequest, serviceBundleEntries)

	if err := SavePRRequest(prRequest); err != nil {
		log.Printf("Warning: failed to save PR request to database: %v", err)
		// Don't fail the request, just log the warning
	}
	AppendUserActivity(userIDPtr, "request_create", "pr_request", strconv.Itoa(prRequest.ID), "direct PR created")

	w.Header().Set("Content-Type", "application/json")
	response := map[string]interface{}{
		"pr_url": prURL,
		"status": "created",
		"branch": branchName,
		"id":     prRequest.ID,
	}

	if err := json.NewEncoder(w).Encode(response); err != nil {
		requestID := requestIDFromContext(r.Context())
		traceID, spanID := traceAndSpanIDs(r.Context())
		log.Printf(
			"[HTTP] error_response_encode_failed request_id=%s trace_id=%s span_id=%s method=%s path=%s err=%v",
			requestID,
			traceID,
			spanID,
			r.Method,
			r.URL.Path,
			err,
		)
		return
	}
}

// createRequestHandler creates a request in pending_approval state (no PR yet). Admin must approve to create PR.
func createRequestHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}

	userID, canCreate := checkCanCreatePR(r)
	if !canCreate {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		encodeJSON(w, map[string]interface{}{
			"error":  "you do not have permission to create requests. Verify your email and ensure your account has contributor or admin role.",
			"status": "error",
		})
		return
	}

	var payload InfraRequest
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", nil)
		return
	}
	serviceBundleEntries, err := canonicalizeRequestBundlePayload(payload)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "request failed", err)
		return
	}
	if err := validatePayload(payload); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "request failed", err)
		return
	}
	if err := applyTemplateRender(payload); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if err := recordSandboxVerification(payload, "9c7c3a7a", listSandboxObservations()); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	// Ensure user can only submit requests for a team they belong to
	if userID > 0 && DB != nil {
		userTeams, err := GetTeamsForUserWithDetails(userID)
		if err == nil && len(userTeams) > 0 {
			teamStr, _ := payload["team"].(string)
			allowed := false
			for _, t := range userTeams {
				if t.Slug == teamStr || t.Name == teamStr {
					allowed = true
					break
				}
			}
			if !allowed {
				writeAPIError(w, r, http.StatusForbidden, "you can only create requests for a team you belong to", nil)
				return
			}
		}
	}

	team, _ := payload["team"].(string)
	env, _ := payload["env"].(string)
	if normalizedEnv, envErr := validateSingleEnvironment(env); envErr != nil {
		writeAPIError(w, r, http.StatusBadRequest, envErr.Error(), envErr)
		return
	} else {
		env = normalizedEnv
		payload["env"] = env
	}
	cloud, _ := payload["cloud"].(string)
	service, _ := payload["service"].(string)
	projectID := parseProjectIDFromPayload(payload)
	clientName, _ := payload["client_name"].(string)
	payload["client_name"] = clientName
	priority, _ := payload["priority"].(string)
	if priority == "" {
		priority = "medium"
	}
	if priority != "low" && priority != "medium" && priority != "high" && priority != "critical" {
		priority = "medium"
	}
	var dueDate *time.Time
	if d, ok := payload["due_date"].(string); ok && d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			dueDate = &t
		}
	}
	draft, _ := payload["draft"].(bool)

	appID, appErr := GenerateApplicationID()
	if appErr != nil {
		log.Printf("GenerateApplicationID: %v", appErr)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to generate application id", nil)
		return
	}
	filePath, branchName := BuildRequestGitArtifacts(func() *int {
		if projectID > 0 {
			id := projectID
			return &id
		}
		return nil
	}(), team, cloud, env, service, appID)
	if DB == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "database not available", nil)
		return
	}

	var userIDPtr *int
	if userID > 0 {
		userIDPtr = &userID
	}
	if projectID > 0 {
		validation, err := validateProjectBundleRequestForUser(userID, projectID, team, env, cloud, service, serviceBundleEntries)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "request failed", err)
			return
		}
		if clientName == "" && validation != nil {
			clientName = validation.Project.Name
			payload["client_name"] = clientName
		}
	}
	ensureRequestPayloadApplicationID(payload, appID)
	content, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "error processing request", nil)
		return
	}
	status := "pending_devops_approval"
	if !draft && userID > 0 {
		status = determineApprovalStatusForRequest(intPointerIfPositive(projectID), userID, team, env)
	}
	if draft {
		status = "draft"
	}
	prRequest := &PRRequest{
		ProjectID: func() *int {
			if projectID > 0 {
				id := projectID
				return &id
			}
			return nil
		}(),
		Team:          team,
		Env:           env,
		Cloud:         cloud,
		Service:       service,
		ClientName:    clientName,
		ApplicationID: appID,
		Priority:      priority,
		DueDate:       dueDate,
		PRURL:         "",
		Branch:        branchName,
		FilePath:      filePath,
		Status:        status,
		Config:        string(content),
		CreatedBy:     userIDPtr,
	}
	applyRequestBundleEntries(prRequest, serviceBundleEntries)
	memoKey, replay, claimed, unknown := claimRequestCreate(userID, r.Header.Get("Idempotency-Key"))
	if memoKey != "" && !claimed {
		if !replay.done {
			message := "This attempt is still being saved. Wait, then retry the same submission."
			if unknown {
				message = "The first attempt did not confirm a result. It was not submitted again."
			}
			writeAPIError(w, r, http.StatusConflict, message, nil)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(replay.status)
		_, _ = w.Write(replay.body)
		return
	}
	if err := SavePRRequest(prRequest); err != nil {
		if memoKey != "" {
			releaseDurableIdempotency(userID, "request", memoKey)
		}
		log.Printf("Failed to save request: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to save request", nil)
		return
	}
	applyProjectDefaultLifetimeIfEligible(prRequest.ID, prRequest.ProjectID, prRequest.Env)
	AppendUserActivity(userIDPtr, "request_create", "pr_request", strconv.Itoa(prRequest.ID), status)
	if key := catalogueTemplateKey(fmt.Sprint(payload["catalogue_template"])); key != "" {
		version := strings.TrimSpace(fmt.Sprint(payload["catalogue_version"]))
		if version == "" || version == "<nil>" {
			version = "1"
		}
		recordRequestActivityOnce(userIDPtr, prRequest.ID, "request_catalogue_template", "template="+key+" version="+version)
	}
	if !draft {
		NotifyRequestRaised(prRequest)
	}

	// Optional initial comment when raising the PR (saved as first request comment)
	if userID > 0 {
		if ic, ok := payload["initial_comment"].(string); ok && strings.TrimSpace(ic) != "" {
			_ = AddRequestComment(prRequest.ID, userID, strings.TrimSpace(ic))
		} else if ic, ok := payload["comment"].(string); ok && strings.TrimSpace(ic) != "" {
			_ = AddRequestComment(prRequest.ID, userID, strings.TrimSpace(ic))
		}
	}

	msg := "Request submitted. An admin will approve it and the PR will be created."
	if draft {
		msg = "Draft saved. You can edit or submit it from History."
	}
	responseBody, err := json.Marshal(map[string]interface{}{
		"id":      prRequest.ID,
		"status":  status,
		"message": msg,
	})
	if err != nil {
		if memoKey != "" {
			releaseDurableIdempotency(userID, "request", memoKey)
		}
		writeAPIError(w, r, http.StatusInternalServerError, "error processing request", nil)
		return
	}
	if memoKey != "" {
		completeDurableIdempotency(userID, "request", memoKey, http.StatusCreated, responseBody)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(responseBody)
}

// registerRoutes adds every address the API answers. A test calls each one
// without a sign-in, so a new address needs an access check or a place on that
// test's short list of open addresses.
func registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/create-pr", createPRHandler)
	mux.HandleFunc("/api/request", createRequestHandler)
	mux.HandleFunc("/api/request/", requestDetailHandler)
	mux.HandleFunc("/api/history", historyHandler)
	mux.HandleFunc("/api/history/", historyDetailHandler)
	mux.HandleFunc("/api/stats", statsHandler)
	mux.HandleFunc("/api/auth/signup", signupHandler)
	mux.HandleFunc("/api/auth/login", loginHandler)
	mux.HandleFunc("/api/auth/logout", logoutHandler)
	mux.HandleFunc("/api/auth/sso/login", authSSOLoginHandler)
	mux.HandleFunc("/api/auth/oidc/start", oidcStartHandler)
	mux.HandleFunc("/api/auth/oidc/callback", oidcCallbackHandler)
	mux.HandleFunc("/api/auth/workload/github", workloadGitHubHandler)
	mux.HandleFunc("/api/auth/workload/gitlab", workloadGitLabHandler)
	mux.HandleFunc("/api/public/sso/options", publicSSOOptionsHandler)
	mux.HandleFunc("/api/public/access-requests", publicAccessRequestHandler)
	mux.HandleFunc("/api/auth/forgot-password", forgotPasswordHandler)
	mux.HandleFunc("/api/auth/reset-password", resetPasswordHandler)
	mux.HandleFunc("/api/me", meHandler)
	mux.HandleFunc("/api/me/workspace", meWorkspaceHandler)
	mux.HandleFunc("/api/search", searchHandler)
	mux.HandleFunc("/api/golden-paths", goldenPathsHandler)
	mux.HandleFunc("/api/cost-guardrail", costGuardrailHandler)
	mux.HandleFunc("/api/copilot", copilotHandler)
	mux.HandleFunc("/api/copilot/feedback", assistantFeedbackHandler)
	mux.HandleFunc("/api/copilot/brief", assistantBriefHandler)
	mux.HandleFunc("/api/devops/assistant", assistantAdminHandler)
	mux.HandleFunc("/api/me/projects", meProjectsHandler)
	mux.HandleFunc("/api/me/projects/", meProjectDetailHandler)
	mux.HandleFunc("/api/me/incidents", meIncidentsHandler)
	mux.HandleFunc("/api/me/incidents/", meIncidentDetailHandler)
	mux.HandleFunc("/api/me/changes", meChangesHandler)
	mux.HandleFunc("/api/me/changes/", meChangeDetailHandler)
	mux.HandleFunc("/api/me/scorecards", meScorecardsHandler)
	mux.HandleFunc("/api/me/teams", meTeamsHandler)
	mux.HandleFunc("/api/me/ticket-audience", meTicketAudienceHandler)
	mux.HandleFunc("/api/me/teams/", meTeamMembersRouter)
	mux.HandleFunc("/api/me/managed-teams", meManagedTeamsHandler)
	mux.HandleFunc("/api/me/notifications", meNotificationsHandler)
	mux.HandleFunc("/api/me/notification-preferences", meNotificationPreferencesHandler)
	mux.HandleFunc("/api/cost-estimate", costEstimateHandler)
	mux.HandleFunc("/api/me/pending-manager-approval", mePendingManagerApprovalHandler)
	mux.HandleFunc("/api/me/saved-configs", savedConfigsHandler)
	mux.HandleFunc("/api/me/saved-configs/", savedConfigDetailHandler)
	mux.HandleFunc("/api/me/api-keys", meAPIKeysHandler)
	mux.HandleFunc("/api/me/api-keys/", meAPIKeyDetailHandler)
	mux.HandleFunc("/api/me/2fa", me2faHandler)
	mux.HandleFunc("/api/change-password", changePasswordHandler)
	mux.HandleFunc("/api/templates", templatesListHandler)
	mux.HandleFunc("/api/templates/", templatesDetailHandler)
	mux.HandleFunc("/api/verify-email", verifyEmailHandler)
	mux.HandleFunc("/api/verify-otp", verifyOtpHandler)
	mux.HandleFunc("/api/auth/verify-2fa", verify2faHandler)
	mux.HandleFunc("/api/auth/resend-2fa", resend2faHandler)
	mux.HandleFunc("/api/resend-verification", resendVerificationHandler)
	mux.HandleFunc("/api/users/", adminUsersHandler)
	mux.HandleFunc("/api/admin/users", adminUsersRouter)
	mux.HandleFunc("/api/admin/users/", adminUserDetailHandler)
	mux.HandleFunc("/api/admin/access-requests", adminAccessRequestsHandler)
	mux.HandleFunc("/api/admin/teams", adminTeamsRouter)
	mux.HandleFunc("/api/admin/teams/", adminTeamsRouter)
	mux.HandleFunc("/api/admin/requests", adminRequestsHandler)
	mux.HandleFunc("/api/admin/requests/", adminRequestActionHandler)
	mux.HandleFunc("/api/admin/devops-users", adminDevopsUsersHandler)
	mux.HandleFunc("/api/admin/notifications", adminNotificationsHandler)
	mux.HandleFunc("/api/admin/stats", adminStatsHandler)
	mux.HandleFunc("/api/admin/workspace", adminWorkspaceHandler)
	mux.HandleFunc("/api/admin/dashboard-stats", adminDashboardStatsHandler)
	mux.HandleFunc("/api/admin/analytics/requests", adminAnalyticsHandler)
	mux.HandleFunc("/api/admin/sla-breach-check", adminSLABreachCheckHandler)
	mux.HandleFunc("/api/admin/audit-log", adminAuditLogHandler)
	mux.HandleFunc("/api/admin/cloud/accounts", adminCloudAccountsHandler)
	mux.HandleFunc("/api/admin/access-review", adminAccessReviewHandler)
	mux.HandleFunc("/api/admin/team-ownership", adminTeamOwnershipHandler)
	mux.HandleFunc("/api/admin/user-activity", adminUserActivityHandler)
	mux.HandleFunc("/api/admin/sso/settings", adminSSOSettingsHandler)
	mux.HandleFunc("/api/admin/sso/sync", adminSSOSyncHandler)
	mux.HandleFunc("/api/admin/sso/audit", adminSSOAuditHandler)
	mux.HandleFunc("/api/admin/webhooks", adminWebhooksHandler)
	mux.HandleFunc("/api/admin/webhooks/", adminWebhookDetailHandler)
	mux.HandleFunc("/api/admin/inbound-sources", adminInboundSourcesHandler)
	mux.HandleFunc("/api/admin/inbound-sources/", adminInboundSourceDetailHandler)
	mux.HandleFunc("/api/devops/inbound-sources", devopsInboundSourcesHandler)
	mux.HandleFunc("/api/devops/inbound-sources/", devopsInboundSourceDetailHandler)
	mux.HandleFunc("/api/devops/integrations/health", integrationHealthHandler)
	mux.HandleFunc("/api/devops/external-status", externalStatusHandler)
	mux.HandleFunc("/api/devops/external-status/", externalStatusHandler)
	mux.HandleFunc("/api/devops/k8s-failures", k8sFailureRecorderHandler)
	mux.HandleFunc("/api/devops/k8s-failures/", k8sFailureRecorderHandler)
	mux.HandleFunc("/api/connectivity", connectivityHandler)
	mux.HandleFunc("/api/connectivity/", connectivityHandler)
	mux.HandleFunc("/api/devops/connectivity", connectivityHandler)
	mux.HandleFunc("/api/devops/connectivity/", connectivityHandler)
	mux.HandleFunc("/api/cleanup", cleanupHandler)
	mux.HandleFunc("/api/cleanup/", cleanupHandler)
	mux.HandleFunc("/api/devops/cleanup", cleanupHandler)
	mux.HandleFunc("/api/devops/cleanup/", cleanupHandler)
	mux.HandleFunc("/api/devops/integrations/jira", jiraIntegrationsHandler)
	mux.HandleFunc("/api/devops/integrations/jira/", jiraIntegrationsHandler)
	mux.HandleFunc("/api/integrations/jira/oauth/callback", jiraOAuthCallbackHandler)
	mux.HandleFunc("/api/webhooks/jira", jiraWebhookHandler)
	mux.HandleFunc("/api/admin/changes", adminChangesHandler)
	mux.HandleFunc("/api/admin/changes/", adminChangeDetailHandler)
	mux.HandleFunc("/api/admin/scorecards", adminScorecardsHandler)
	mux.HandleFunc("/api/admin/evidence", adminEvidenceHandler)
	mux.HandleFunc("/api/admin/incidents", adminIncidentsHandler)
	mux.HandleFunc("/api/admin/incidents/", adminIncidentDetailHandler)
	mux.HandleFunc("/api/admin/projects", adminProjectsHandler)
	mux.HandleFunc("/api/admin/project-analytics", adminProjectAnalyticsHandler)
	mux.HandleFunc("/api/admin/projects/", adminProjectDetailHandler)
	mux.HandleFunc("/api/admin/templates", adminTemplatesRouter)
	mux.HandleFunc("/api/admin/templates/", adminTemplatesRouter)
	mux.HandleFunc("/api/admin/request-bundle-normalization", adminRequestBundleNormalizationHandler)
	mux.HandleFunc("/api/admin/saved-views", adminSavedFilterViewsHandler)
	mux.HandleFunc("/api/admin/saved-views/", adminSavedFilterViewsHandler)
	mux.HandleFunc("/api/admin/deploy-intelligence/feed", adminDeployIntelligenceFeedHandler)
	mux.HandleFunc("/api/devops/workspace", devopsWorkspaceHandler)
	mux.HandleFunc("/api/devops/workspace/day", overviewDayHandler)
	mux.HandleFunc("/api/devops/alert-suggestions", alertSuggestionsHandler)
	mux.HandleFunc("/api/devops/pr-impact", devopsPRImpactHandler)
	mux.HandleFunc("/api/devops/deploy-intelligence", devopsDeployIntelligenceHandler)
	mux.HandleFunc("/api/devops/deploy-intelligence/repos", devopsDeployIntelReposHandler)
	mux.HandleFunc("/api/devops/deploy-intelligence/suggest-ticket", devopsDeployIntelSuggestTicketHandler)
	mux.HandleFunc("/api/devops/deploy-intelligence/protect-branch", devopsDeployIntelProtectBranchHandler)
	mux.HandleFunc("/api/devops/saved-views", devopsSavedFilterViewsHandler)
	mux.HandleFunc("/api/devops/saved-views/", devopsSavedFilterViewsHandler)
	mux.HandleFunc("/api/devops/prs/", devopsPRNumberImpactHandler)
	mux.HandleFunc("/api/devops/oncall", devopsOncallHandler)
	mux.HandleFunc("/api/oncall/coverage", oncallCoverageHandler)
	mux.HandleFunc("/api/oncall/schedules", oncallScheduleHandler)
	mux.HandleFunc("/api/oncall/schedules/", oncallScheduleDetailHandler)
	mux.HandleFunc("/api/oncall/team-members", oncallTeamMembersHandler)
	mux.HandleFunc("/api/oncall/flags", oncallFlagHandler)
	mux.HandleFunc("/api/oncall/roster", oncallRosterHandler)
	mux.HandleFunc("/api/oncall/days", oncallDaysHandler)
	mux.HandleFunc("/api/oncall/project-teams", oncallProjectTeamsHandler)
	mux.HandleFunc("/api/oncall/covers", oncallCoverHandler)
	mux.HandleFunc("/api/oncall/covers/", oncallCoverHandler)
	mux.HandleFunc("/api/oncall/handovers", oncallHandoverHandler)
	mux.HandleFunc("/api/oncall/handovers/", oncallHandoverHandler)
	mux.HandleFunc("/api/oncall/workload", oncallWorkloadHandler)
	mux.HandleFunc("/api/oncall/page-load", oncallPageLoadHandler)
	mux.HandleFunc("/api/cost/collector/", costK8sCollectorHandler)
	mux.HandleFunc("/api/cost/", costAPIHandler)
	mux.HandleFunc("/api/expiry/assets", expiryAssetsHandler)
	mux.HandleFunc("/api/expiry/assets/", expiryAssetsHandler)
	mux.HandleFunc("/api/expiry/collectors", expiryCollectorsRoute)
	mux.HandleFunc("/api/expiry/collector/", expiryCollectorAgentHandler)
	mux.HandleFunc("/api/maintenance/notices", maintenanceNoticeHandler)
	mux.HandleFunc("/api/maintenance/windows", maintenanceWindowsHandler)
	mux.HandleFunc("/api/maintenance/windows/", maintenanceWindowDetailHandler)
	mux.HandleFunc("/api/devops/freezes", devopsFreezesHandler)
	mux.HandleFunc("/api/devops/me", devopsMeHandler)
	mux.HandleFunc("/api/devops/my-teams", devopsMyTeamsHandler)
	mux.HandleFunc("/api/devops/teams/", devopsTeamsRouter)
	mux.HandleFunc("/api/devops/tickets", devopsTicketsHandler)
	mux.HandleFunc("/api/devops/users", devopsUsersHandler)
	mux.HandleFunc("/api/devops/workload", devopsWorkloadHandler)
	mux.HandleFunc("/api/devops/dashboard-stats", devopsDashboardStatsHandler)
	mux.HandleFunc("/api/devops/notifications", devopsNotificationsHandler)
	mux.HandleFunc("/api/devops/pending-approvals", devopsPendingApprovalsHandler)
	mux.HandleFunc("/api/devops/approval-queue", devopsApprovalQueueHandler)
	mux.HandleFunc("/api/devops/deployment-gate-approvals", devopsDeploymentGateApprovalsHandler)
	mux.HandleFunc("/api/devops/notification-settings", devopsNotificationSettingsHandler)
	mux.HandleFunc("/api/devops/approval-notification-analytics", devopsApprovalNotificationAnalyticsHandler)
	mux.HandleFunc("/api/devops/requests", devopsRequestsListHandler)
	mux.HandleFunc("/api/devops/requests/", devopsRequestActionHandler)
	mux.HandleFunc("/api/devops/cloud/accounts", devopsCloudAccountsRouter)
	mux.HandleFunc("/api/devops/cloud/accounts/", devopsCloudAccountsRouter)
	mux.HandleFunc("/api/devops/environment-catalog", devopsEnvironmentCatalogHandler)
	mux.HandleFunc("/api/devops/guarded-action-context", devopsGuardedActionContextHandler)
	mux.HandleFunc("/api/devops/resource-context", devopsResourceContextHandler)
	mux.HandleFunc("/api/devops/operator-activity", devopsOperatorActivityHandler)
	mux.HandleFunc("/api/devops/cloud/resources", devopsCloudResourcesRouter)
	mux.HandleFunc("/api/devops/cloud/resources/", devopsCloudResourcesRouter)
	mux.HandleFunc("/api/devops/project-options", devopsProjectOptionsHandler)
	mux.HandleFunc("/api/devops/project-analytics", devopsProjectAnalyticsHandler)
	mux.HandleFunc("/api/devops/change-calendar", devopsChangeCalendarHandler)
	mux.HandleFunc("/api/devops/approval-sla", devopsApprovalSLAHandler)
	mux.HandleFunc("/api/devops/service-heatmap", devopsServiceHeatmapHandler)
	mux.HandleFunc("/api/devops/change-risk", devopsChangeRiskHandler)
	mux.HandleFunc("/api/devops/cost-digest", devopsCostDigestHandler)
	mux.HandleFunc("/api/devops/project-dependencies", devopsProjectDependenciesHandler)
	mux.HandleFunc("/api/devops/k8s-connections", devopsK8sConnectionsHandler)
	mux.HandleFunc("/api/devops/k8s-connections/test", devopsK8sConnectionsTestHandler)
	mux.HandleFunc("/api/devops/k8s-overview", devopsK8sOverviewHandler)
	mux.HandleFunc("/api/devops/k8s-clusters", devopsK8sClustersHandler)
	mux.HandleFunc("/api/devops/k8s-cluster-detail", devopsK8sClusterDetailHandler)
	mux.HandleFunc("/api/devops/k8s-workloads", devopsK8sWorkloadsHandler)
	mux.HandleFunc("/api/devops/k8s-rollout-detail", devopsK8sRolloutDetailHandler)
	mux.HandleFunc("/api/devops/k8s-pods", devopsK8sPodsHandler)
	mux.HandleFunc("/api/devops/k8s-pod-detail", devopsK8sPodDetailHandler)
	mux.HandleFunc("/api/devops/k8s-activity", devopsK8sActivityHandler)
	mux.HandleFunc("/api/devops/k8s-pod-exec-profile", devopsK8sPodExecProfileHandler)
	mux.HandleFunc("/api/devops/k8s-logs", devopsK8sLogsHandler)
	mux.HandleFunc("/api/devops/k8s-log-stream", devopsK8sLogStreamHandler)
	mux.HandleFunc("/api/devops/k8s-log-attach", devopsK8sLogAttachHandler)
	mux.HandleFunc("/api/devops/k8s-services", devopsK8sServicesHandler)
	mux.HandleFunc("/api/devops/k8s-ingresses", devopsK8sIngressesHandler)
	mux.HandleFunc("/api/devops/k8s-ingress-detail", devopsK8sIngressDetailHandler)
	mux.HandleFunc("/api/devops/k8s-secrets", devopsK8sSecretsHandler)
	mux.HandleFunc("/api/devops/k8s-configmaps", devopsK8sConfigMapsHandler)
	mux.HandleFunc("/api/devops/k8s-storage", devopsK8sStorageHandler)
	mux.HandleFunc("/api/devops/k8s-events", devopsK8sEventsHandler)
	mux.HandleFunc("/api/devops/k8s-certificates", devopsK8sCertificatesHandler)
	mux.HandleFunc("/api/devops/k8s-workload-actions", devopsK8sWorkloadActionsHandler)
	mux.HandleFunc("/api/devops/k8s-terminal-launch", devopsK8sTerminalLaunchHandler)
	mux.HandleFunc("/api/devops/k8s-terminal-session", devopsK8sTerminalSessionHandler)
	mux.HandleFunc("/api/devops/k8s-terminal-attach", devopsK8sTerminalAttachHandler)
	mux.HandleFunc("/api/devops/k8s-terminal-command", devopsK8sTerminalCommandHandler)
	mux.HandleFunc("/api/devops/runbooks/diagnostic", devopsRunbookDiagnosticHandler)
	mux.HandleFunc("/api/devops/runbooks", devopsRunbooksHandler)
	mux.HandleFunc("/api/devops/runbooks/", devopsRunbookDetailHandler)
	mux.HandleFunc("/api/devops/iam", iamHandler)
	mux.HandleFunc("/api/devops/iam/", iamHandler)
	mux.HandleFunc("/api/devops/incidents", devopsIncidentsHandler)
	// Detail routes include GET .../recent-changes and POST .../link-change (SHA-54).
	mux.HandleFunc("/api/devops/incidents/", devopsIncidentDetailHandler)
	mux.HandleFunc("/api/devops/changes", devopsChangesHandler)
	mux.HandleFunc("/api/devops/changes/", devopsChangeDetailHandler)
	mux.HandleFunc("/api/devops/slos", devopsSLOsHandler)
	mux.HandleFunc("/api/devops/services", devopsServiceMapHandler)
	mux.HandleFunc("/api/devops/services/", devopsServiceMapDetailHandler)
	mux.HandleFunc("/api/devops/monitor-findings", devopsMonitorFindingsHandler)
	mux.HandleFunc("/api/devops/observability/connectors", devopsObservabilityConnectorsHandler)
	mux.HandleFunc("/api/devops/observability/connectors/", devopsObservabilityConnectorDetailHandler)
	mux.HandleFunc("/api/devops/monitoring/templates", devopsMonitoringTemplatesHandler)
	mux.HandleFunc("/api/devops/monitoring/evaluations/", devopsMonitoringEvaluationHandler)
	mux.HandleFunc("/api/devops/monitoring/guardrail-decisions/", devopsGuardrailDecisionHandler)
	mux.HandleFunc("/api/connections", connectionListHandler)
	mux.HandleFunc("/api/connections/", connectionDetailHandler)
	mux.HandleFunc("/api/outbox/events", outboxEventsHandler)
	mux.HandleFunc("/api/jobs/", jobActionHandler)
	mux.HandleFunc("/api/webhooks/inbox/", webhookInboxHandler)
	mux.HandleFunc("/api/webhooks/activity", webhookActivityHandler)
	mux.HandleFunc("/api/webhooks/mappings", webhookMappingHandler)
	mux.HandleFunc("/api/webhooks/mappings/", webhookMappingHandler)
	mux.HandleFunc("/api/templates/requests", templateRequestsHandler)
	mux.HandleFunc("/api/templates/certify", templateCertifyHandler)
	mux.HandleFunc("/api/templates/catalog", templateCatalogHandler)
	mux.HandleFunc("/api/approvals/subjects", approvalSubjectHandler)
	mux.HandleFunc("/api/approvals/exceptions", promotionExceptionHandler)
	mux.HandleFunc("/api/approvals/preflight", promotionPreflightHandler)
	mux.HandleFunc("/api/approvals/release", promotionReleaseHandler)
	mux.HandleFunc("/api/deployments/attempts", deploymentAttemptHandler)
	mux.HandleFunc("/api/deployments/callbacks", deploymentCallbackHandler)
	mux.HandleFunc("/api/deployments/runtime", deploymentRuntimeHandler)
	mux.HandleFunc("/api/changes", changeSubmitHandler)
	mux.HandleFunc("/api/changes/webhook", lifecycleChangeWebhookHandler)
	mux.HandleFunc("/api/changes/approval", changeApprovalHandler)
	mux.HandleFunc("/api/changes/close", changeCloseHandler)
	mux.HandleFunc("/api/changes/release", changeReleaseHandler)
	mux.HandleFunc("/api/scans/profiles", scanProfileHandler)
	mux.HandleFunc("/api/scans/assume", scanAssumeHandler)
	mux.HandleFunc("/api/scans/jobs", scanJobHandler)
	mux.HandleFunc("/api/scans/jobs/progress", scanProgressReportHandler)
	mux.HandleFunc("/api/findings/observations", findingObservationHandler)
	mux.HandleFunc("/api/findings", findingDetailHandler)
	mux.HandleFunc("/api/findings/close", findingCloseHandler)
	mux.HandleFunc("/api/coverage/pack", policyPackHandler)
	mux.HandleFunc("/api/coverage/native", nativeFindingHandler)
	mux.HandleFunc("/api/coverage/gaps", coverageGapHandler)
	mux.HandleFunc("/api/coverage", coverageReportHandler)
	mux.HandleFunc("/api/devops/security/", devopsSecurityVulnHandler)
	mux.HandleFunc("/api/security/agent/", securityVulnAgentHandler)
	mux.HandleFunc("/api/security/webhooks/github", githubWebhookHandler)
	mux.HandleFunc("/api/security/vulnerabilities/", securityVulnAliasHandler)
	mux.HandleFunc("/api/security/advisories", securityVulnAliasHandler)
	mux.HandleFunc("/api/security/advisories/", securityVulnAliasHandler)
	mux.HandleFunc("/api/security/reports", securityReportHandler)
	mux.HandleFunc("/api/artifacts/sboms", sbomHandler)
	mux.HandleFunc("/api/artifacts/exposures", artifactExposureHandler)
	mux.HandleFunc("/api/artifacts/findings", artifactFindingHandler)
	mux.HandleFunc("/api/artifacts/context", artifactContextHandler)
	mux.HandleFunc("/api/security/gates/policies", securityGatePolicyHandler)
	mux.HandleFunc("/api/security/gates/summaries", securityGateSummaryHandler)
	mux.HandleFunc("/api/security/gates/overrides", securityGateOverrideHandler)
	mux.HandleFunc("/api/remediation/assignments", findingAssignmentHandler)
	mux.HandleFunc("/api/remediation/assignments/reassign", findingReassignHandler)
	mux.HandleFunc("/api/remediation/assignments/due", findingDueHandler)
	mux.HandleFunc("/api/remediation/triage", findingTriageHandler)
	mux.HandleFunc("/api/remediation/links", remediationLinkHandler)
	mux.HandleFunc("/api/remediation/links/delivery", remediationDeliveryHandler)
	mux.HandleFunc("/api/remediation/links/verification", remediationVerificationHandler)
	mux.HandleFunc("/api/remediation/exceptions", riskExceptionHandler)
	mux.HandleFunc("/api/remediation/exceptions/renew", riskExceptionRenewHandler)
	mux.HandleFunc("/api/remediation/exceptions/review", riskExceptionReviewHandler)
	mux.HandleFunc("/api/sre/slo/definitions", sloDefinitionHandler)
	mux.HandleFunc("/api/sre/slo/evaluations", sloEvaluationHandler)
	mux.HandleFunc("/api/sre/watches", serviceWatchHandler)
	mux.HandleFunc("/api/sre/watches/samples", serviceWatchSampleHandler)
	mux.HandleFunc("/api/sre/watches/freeze", serviceWatchFreezeHandler)
	mux.HandleFunc("/api/sre/health", serviceHealthHandler)
	mux.HandleFunc("/api/sre/failures", podFailureHandler)
	mux.HandleFunc("/api/sre/failures/events", podFailureEventHandler)
	mux.HandleFunc("/api/sre/failures/logs", podFailureLogHandler)
	mux.HandleFunc("/api/sre/failures/gaps", podFailureGapHandler)
	mux.HandleFunc("/api/sre/failures/retention", podFailureRetentionHandler)
	mux.HandleFunc("/api/sre/failures/history", podFailureHistoryHandler)
	mux.HandleFunc("/api/sre/incidents", sreIncidentHandler)
	mux.HandleFunc("/api/sre/incidents/timeline", sreIncidentTimelineHandler)
	mux.HandleFunc("/api/sre/incidents/runbooks", sreIncidentRunbookHandler)
	mux.HandleFunc("/api/sre/incidents/close", sreIncidentCloseHandler)
	mux.HandleFunc("/api/sre/incidents/reviews", sreIncidentReviewHandler)
	mux.HandleFunc("/api/sre/incidents/followups", sreIncidentFollowUpHandler)
	mux.HandleFunc("/api/sre/episodes", alertEpisodeHandler)
	mux.HandleFunc("/api/sre/episodes/manual", alertEpisodeManualHandler)
	mux.HandleFunc("/api/sre/problems", sreProblemHandler)
	mux.HandleFunc("/api/sre/problems/link", sreProblemLinkHandler)
	mux.HandleFunc("/api/sre/problems/known-error", sreProblemKnownErrorHandler)
	mux.HandleFunc("/api/sre/problems/verify", sreProblemVerifyHandler)
	mux.HandleFunc("/api/workspace", workspaceHandler)
	mux.HandleFunc("/api/workspace/work", workspaceWorkHandler)
	mux.HandleFunc("/api/workspace/away", awayDismissHandler)
	mux.HandleFunc("/api/requests/describe", describeRequestHandler)
	mux.HandleFunc("/api/workspace/services", workspaceServiceHandler)
	mux.HandleFunc("/api/automation/rules", automationRuleHandler)
	mux.HandleFunc("/api/automation/rules/disable", automationDisableHandler)
	mux.HandleFunc("/api/automation/runs", automationRunHandler)
	mux.HandleFunc("/api/automation/runs/retry", automationRetryHandler)
	mux.HandleFunc("/api/reports/definitions", reportDefinitionHandler)
	mux.HandleFunc("/api/reports/views", reportViewHandler)
	mux.HandleFunc("/api/reports/drafts", reportDraftHandler)
	mux.HandleFunc("/api/reports/drafts/publish", reportPublishHandler)
	mux.HandleFunc("/api/outbound-sync/gate", outboundSyncGateHandler)
	mux.HandleFunc("/api/outbound-sync/deliver", outboundSyncDeliverHandler)
	mux.HandleFunc("/api/outbound-sync/reconcile", outboundSyncReconcileHandler)
	mux.HandleFunc("/api/devops/problems", devopsProblemsHandler)
	mux.HandleFunc("/api/devops/problems/", devopsProblemDetailHandler)
	mux.HandleFunc("/api/devops/itsm-catalog", devopsITSMCatalogHandler)
	mux.HandleFunc("/api/devops/knowledge", devopsKnowledgeHandler)
	mux.HandleFunc("/api/devops/knowledge/", devopsKnowledgeDetailHandler)
	mux.HandleFunc("/api/devops/release-notes", devopsReleaseNotesHandler)
	mux.HandleFunc("/api/devops/incident-workspace", devopsIncidentWorkspaceHandler)
	mux.HandleFunc("/api/devops/promotions", devopsPromotionsHandler)
	mux.HandleFunc("/api/devops/promotions/", devopsPromotionsHandler)
	mux.HandleFunc("/api/devops/retry-center", devopsRetryCenterHandler)
	mux.HandleFunc("/api/devops/retry-center/", devopsRetryCenterDetailHandler)
	mux.HandleFunc("/api/devops/projects/bulk", devopsProjectsBulkHandler)
	mux.HandleFunc("/api/devops/projects/team-access/bulk", devopsProjectBulkTeamAccessHandler)
	mux.HandleFunc("/api/devops/projects", devopsProjectsHandler)
	mux.HandleFunc("/api/devops/projects/", devopsProjectDetailHandler)
	mux.HandleFunc("/api/devops/gitops/projects", devopsGitOpsProjectsHandler)
	mux.HandleFunc("/api/devops/gitops/preview", devopsGitOpsPreviewHandler)
	mux.HandleFunc("/api/devops/gitops/manage", devopsGitOpsManagementHandler)
	mux.HandleFunc("/api/devops/gitops/manage/projects", devopsGitOpsProjectCreateHandler)
	mux.HandleFunc("/api/devops/gitops/manage/projects/", devopsGitOpsProjectUpdateHandler)
	mux.HandleFunc("/api/devops/gitops/manage/project-files", devopsGitOpsProjectFileCreateHandler)
	mux.HandleFunc("/api/devops/gitops/manage/access", devopsGitOpsAccessCreateHandler)
	mux.HandleFunc("/api/devops/gitops/manage/access/", devopsGitOpsAccessDeleteHandler)
	mux.HandleFunc("/api/devops/templates", devopsTemplatesRouter)
	mux.HandleFunc("/api/devops/templates/", devopsTemplatesRouter)
	mux.HandleFunc("/api/devops/previews", devopsPreviewsHandler)
	mux.HandleFunc("/api/devops/previews/", devopsPreviewsHandler)
	mux.HandleFunc("/api/devops/pipelines", devopsPipelinesHandler)
	mux.HandleFunc("/api/devops/scorecards", devopsScorecardsHandler)
	mux.HandleFunc("/api/devops/evidence", devopsEvidenceHandler)
	mux.HandleFunc("/api/devops/credential-audit", devopsCredentialAuditHandler)
	mux.HandleFunc("/api/devops/expiry-tracker/actions", devopsExpiryTrackerActionsHandler)
	mux.HandleFunc("/api/webhooks/github", githubWebhookHandler)
	mux.HandleFunc("/api/webhooks/ci", ciWebhookHandler)
	mux.HandleFunc("/api/webhooks/change", changeWebhookHandler)
	mux.HandleFunc("/api/webhooks/alerts", alertWebhookHandler)
	mux.HandleFunc("/api/webhooks/monitoring", monitoringAlertWebhookHandler)
	mux.HandleFunc("/api/webhooks/monitoring-samples", monitoringSampleWebhookHandler)
	mux.HandleFunc("/api/webhooks/iam-access", iamAccessWebhookHandler)
	mux.HandleFunc("/api/webhooks/irm", irmWebhookHandler)
	mux.HandleFunc("/api/webhooks/irm/", irmWebhookHandler)
	mux.HandleFunc("/api/webhooks/pagerduty", irmWebhookHandler)
	mux.HandleFunc("/api/webhooks/zenduty", irmWebhookHandler)
	mux.HandleFunc("/api/webhooks/flags", flagWebhookHandler)
	mux.HandleFunc("/api/otlp/v1/metrics", otlpMetricsHandler)
	mux.HandleFunc("/v1/metrics", otlpMetricsHandler)
	mux.HandleFunc("/mcp", mcpHandler)
	mux.HandleFunc("/api/webhooks/watch-metrics", watchMetricsWebhookHandler)
	mux.HandleFunc("/api/webhooks/slack", slackCommandsHandler)
	mux.HandleFunc("/api/webhooks/teams", teamsCommandsHandler)
	mux.HandleFunc("/health", healthHandler)
	mux.HandleFunc("/ready", readyHandler)
}

func main() {
	loadBackendEnvFiles()
	reloadConfigFromEnv()
	if err := validateRuntimeEnvironment(); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}
	if err := validateRuntimeSecrets(); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}

	otelShutdown, otelErr := initOpenTelemetry(context.Background())
	if otelErr != nil {
		log.Printf("[OTEL] initialization failed: %v", otelErr)
	} else {
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := otelShutdown(shutdownCtx); err != nil {
				log.Printf("[OTEL] shutdown failed: %v", err)
			}
		}()
	}

	allowStartWithoutDB := strings.EqualFold(strings.TrimSpace(os.Getenv("ALLOW_START_WITHOUT_DB")), "true")

	// Initialize database
	if err := InitDB(); err != nil {
		if !allowStartWithoutDB {
			log.Fatalf("Database initialization failed: %v", err)
		}
		log.Printf("Warning: Database initialization failed: %v", err)
		log.Println("ALLOW_START_WITHOUT_DB=true, continuing without database - database-backed features will fail")
	} else {
		// Run migration to update schema if needed
		if err := MigrateDatabase(); err != nil {
			log.Printf("Warning: Database migration failed: %v", err)
			log.Println("Continuing - some features may not work correctly")
		}
		// Verify user_activity table exists (for admin activity feed)
		if DB != nil {
			var n int
			if err := DB.QueryRow("SELECT COUNT(*) FROM user_activity").Scan(&n); err != nil {
				log.Printf("Warning: user_activity table check failed (%v) - User activity feed will not work", err)
			} else {
				log.Printf("user_activity table OK (%d rows)", n)
			}
		}
		// Ensure default admin exists only when DEFAULT_ADMIN_PASSWORD is set to a non-default value.
		EnsureDefaultAdmin()
		startLifecycleScheduler()
		startCostDigestScheduler()
		startDriftAutomationScheduler()
		startDeployIntelSlackDigestScheduler()
		startChangeWatcherScheduler()
		startSSOSyncScheduler()
		startMonitorEvaluationWorker()
		startVulnSecurityWorker()
		startOncallHandoverWorker()
		startExpiryAssetWorker()
		startExternalStatusWorker()
		startK8sFailureRecorderWorker()
		startConnectivityWorker()
		startCleanupWorker()
		startJiraWorkerScheduler()
		startIAMExpiryWorker()
		startPreviewExpiryWorker()
		startIncidentEscalationWorker()
	}
	InitRuntimeResilience()

	// Log email configuration status
	if os.Getenv("SMTP_HOST") != "" {
		log.Printf("[Email] SMTP configured: host=%s port=%s from=%s", os.Getenv("SMTP_HOST"), os.Getenv("SMTP_PORT"), os.Getenv("SMTP_FROM"))
		log.Printf("[Email] Password reset links will use FRONTEND_URL=%s", os.Getenv("FRONTEND_URL"))
	} else {
		log.Printf("[Email] SMTP not configured (SMTP_HOST empty) - notification emails disabled")
	}

	registerRoutes(http.DefaultServeMux)

	addr := listenAddr()
	log.Printf("Backend server starting on %s", addr)
	log.Printf("Public API URL: %s", strings.TrimRight(os.Getenv("NEXT_PUBLIC_API_URL"), "/"))
	log.Printf("Frontend URL: %s", FrontendURL)
	log.Printf("Admin frontend URL: %s", AdminFrontendURL)
	log.Printf("DevOps frontend URL: %s", DevOpsFrontendURL)
	if SlackWebhookURL != "" {
		log.Println("Slack notifications: enabled")
	} else {
		log.Println("Slack notifications: disabled (set SLACK_WEBHOOK_URL to enable)")
	}
	if githubWebhookSecret() == "" {
		log.Println("GitHub webhook: every event is refused until GITHUB_WEBHOOK_SECRET is set")
	}
	log.Println("Endpoints:")
	log.Println("  POST /create-pr      - Create infrastructure PR directly (verified contributor/admin only)")
	log.Println("  POST /api/request    - Submit request for approval (pending_approval; admin approves to create PR)")
	log.Println("  GET  /api/history     - Get PR request history")
	log.Println("  GET  /api/history/:id - Get single PR request details")
	log.Println("  GET  /api/stats       - Get dashboard statistics")
	log.Println("  POST /api/auth/signup - User signup")
	log.Println("  POST /api/auth/login  - User login")
	log.Println("  GET  /api/me         - Current user (auth required)")
	log.Println("  GET  /api/me/teams   - Current user's teams (auth required; empty = not in any team)")
	log.Println("  GET  /api/me/changes - Change requests on the user's projects")
	log.Println("  GET  /api/me/incidents - Incidents assigned to the user or on their projects")
	log.Println("  GET  /api/admin/changes - Change request catalog (admin, read-only)")
	log.Println("  GET  /api/admin/incidents - Incident catalog (admin, read-only)")
	log.Println("  POST /api/change-password - Change password (auth required)")
	log.Println("  GET  /api/verify-email?token= - Verify email")
	log.Println("  POST /api/verify-otp - Verify OTP (email + otp)")
	log.Println("  POST /api/resend-verification - Resend verification (auth required)")
	log.Println("  PATCH /api/users/:id/role - Set user role (admin Bearer or break-glass)")
	log.Println("  PATCH /api/users/:id/verify - Set user verified (admin Bearer or break-glass)")
	log.Println("  GET  /api/admin/users - List users (admin only)")
	log.Println("  POST /api/admin/users - Create user (admin only)")
	log.Println("  GET  /api/admin/users/:id - Get user (admin only)")
	log.Println("  PATCH /api/admin/users/:id - Update user profile (admin only)")
	log.Println("  DELETE /api/admin/users/:id - Delete user (admin only)")
	log.Println("  GET  /api/admin/access-review - Access review directory (admin only)")
	log.Println("  GET  /api/admin/teams - List teams (admin only)")
	log.Println("  POST /api/admin/teams - Create team (admin only)")
	log.Println("  GET  /api/admin/teams/:id - Team detail + members (admin only)")
	log.Println("  POST /api/admin/teams/:id/members - Add member (admin only)")
	log.Println("  PATCH  /api/admin/teams/:id/members/:user_id - Update member role (admin only)")
	log.Println("  DELETE /api/admin/teams/:id/members/:user_id - Remove member (admin only)")
	log.Println("  GET  /api/admin/requests     - List all PR requests (admin only)")
	log.Println("  POST /api/admin/requests/:id/approve - Approve request, create PR (admin only)")
	log.Println("  POST /api/admin/requests/:id/reject  - Reject request (admin only)")
	log.Println("  PATCH /api/admin/requests/:id/status - Set status in_progress|completed|rejected (admin only)")
	log.Println("  GET  /api/admin/request-bundle-normalization - Preview legacy bundle normalization (admin only)")
	log.Println("  POST /api/admin/request-bundle-normalization - Apply legacy bundle normalization (admin only)")
	log.Println("  GET  /api/admin/stats     - Dashboard stats for all PRs (admin only)")
	log.Println("  GET  /health         - Health check")
	log.Println("  GET  /api-docs       - Swagger UI")

	if err := http.ListenAndServe(addr, withCORS(withBrowserCSRF(withCanonicalWebhookPath(withObservability(withRecovery(withSectionGate(http.DefaultServeMux))))))); err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}
}

func listenAddr() string {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	if strings.HasPrefix(port, ":") {
		return port
	}
	return ":" + port
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	status := map[string]interface{}{
		"status": "ok",
		"time":   time.Now().Format(time.RFC3339),
	}
	dependencies := map[string]healthDependency{}
	// Database
	if DB != nil {
		ctx, cancel := dbTimeoutContext()
		err := DB.PingContext(ctx)
		cancel()
		if err == nil {
			status["database"] = "connected"
			dependencies["database"] = healthDependency{Status: "connected"}
			if n, err := GetPendingApprovalCount(); err == nil {
				status["pending_approval_count"] = n
			}
		} else {
			status["database"] = "disconnected"
			dependencies["database"] = healthDependency{Status: "disconnected", Error: err.Error()}
			status["status"] = "degraded"
		}
	} else {
		status["database"] = "not_initialized"
		dependencies["database"] = healthDependency{Status: "not_initialized"}
		status["status"] = "degraded"
	}
	if redisClient != nil && redisClient.enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := redisClient.Ping(ctx)
		cancel()
		if err == nil {
			status["cache"] = "connected"
			dependencies["cache"] = healthDependency{Status: "connected"}
		} else {
			status["cache"] = "disconnected"
			dependencies["cache"] = healthDependency{Status: "disconnected", Error: err.Error()}
			status["status"] = "degraded"
		}
	} else {
		status["cache"] = "disabled"
		dependencies["cache"] = healthDependency{Status: "disabled"}
	}
	// GitHub (optional)
	if ok, err := CheckGitHubConnectivity(); err != nil {
		status["github"] = "error"
		status["github_error"] = err.Error()
		dependencies["github"] = healthDependency{Status: "error", Error: err.Error()}
	} else if !ok {
		status["github"] = "disabled"
		dependencies["github"] = healthDependency{Status: "disabled"}
	} else {
		status["github"] = "ok"
		dependencies["github"] = healthDependency{Status: "ok"}
	}
	status["dependencies"] = dependencies
	w.Header().Set("Content-Type", "application/json")
	encodeJSON(w, status)
}

// readyHandler GET /ready - readiness probe (DB must be up)
func readyHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if DB == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "not_ready", "reason": "database not initialized"})
		return
	}
	ctx, cancel := dbTimeoutContext()
	err := DB.PingContext(ctx)
	cancel()
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "not_ready", "reason": "database ping failed"})
		return
	}
	cacheStatus := "disabled"
	if redisClient != nil && redisClient.enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := redisClient.Ping(ctx)
		cancel()
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Header().Set("Content-Type", "application/json")
			encodeJSON(w, map[string]string{"status": "not_ready", "reason": "cache ping failed"})
			return
		}
		cacheStatus = "ready"
	}
	w.Header().Set("Content-Type", "application/json")
	encodeJSON(w, map[string]string{"status": "ready", "cache": cacheStatus})
}
