package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func encodeDevopsJSON(w http.ResponseWriter, payload interface{}) {
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("devops response encode failed: %v", err)
	}
}

// requireSessionUser validates a Bearer token for any signed-in account.
// The shared portal shell uses this for identity. DevOps APIs stay on requireDevopsUser.
func requireSessionUser(w http.ResponseWriter, r *http.Request) (userID int, ok bool) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return 0, false
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		encodeDevopsJSON(w, map[string]interface{}{"error": "missing or invalid authorization", "status": "error"})
		return 0, false
	}
	token := authHeader[7:]
	uid, err := validateToken(token)
	if err != nil || uid <= 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		encodeDevopsJSON(w, map[string]interface{}{"error": "invalid or expired token", "status": "error"})
		return 0, false
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		encodeDevopsJSON(w, map[string]interface{}{"error": "database not available", "status": "error"})
		return 0, false
	}
	user, err := GetUserByID(uid)
	if err != nil || user == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		encodeDevopsJSON(w, map[string]interface{}{"error": "user not found", "status": "error"})
		return 0, false
	}
	return uid, true
}

// requireDevopsUser validates Bearer token and ensures user is devops_user or admin. Returns userID and ok.
// Admin users (role=admin) can access DevOps endpoints for template management.
func requireDevopsUser(w http.ResponseWriter, r *http.Request) (userID int, ok bool) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return 0, false
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || len(authHeader) < 8 || authHeader[:7] != "Bearer " {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		encodeDevopsJSON(w, map[string]interface{}{"error": "missing or invalid authorization", "status": "error"})
		return 0, false
	}
	token := authHeader[7:]
	uid, err := validateToken(token)
	if err != nil || uid <= 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		encodeDevopsJSON(w, map[string]interface{}{"error": "invalid or expired token", "status": "error"})
		return 0, false
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		encodeDevopsJSON(w, map[string]interface{}{"error": "database not available", "status": "error"})
		return 0, false
	}
	user, err := GetUserByID(uid)
	if err != nil || user == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		encodeDevopsJSON(w, map[string]interface{}{"error": "user not found", "status": "error"})
		return 0, false
	}
	if !sectionGrantsForUser(user).opensDevopsAPI() {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		encodeDevopsJSON(w, map[string]interface{}{"error": "This section is not included for your group.", "status": "error"})
		return 0, false
	}
	return uid, true
}

// requireDevopsManager validates Bearer token, ensures devops_user and is_manager. Returns userID and ok.
func requireDevopsManager(w http.ResponseWriter, r *http.Request) (userID int, ok bool) {
	uid, ok := requireDevopsUser(w, r)
	if !ok {
		return 0, false
	}
	if user, err := GetUserByID(uid); err == nil && user != nil && strings.EqualFold(user.Role, "admin") {
		return uid, true
	}
	prof, err := GetDevopsProfile(uid)
	if err != nil || prof == nil || !prof.IsManager {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		encodeDevopsJSON(w, map[string]interface{}{"error": "DevOps manager access required", "status": "error"})
		return 0, false
	}
	return uid, true
}

// devopsMeHandler GET /api/devops/me - current DevOps user + profile
func devopsMeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		enableCORS(w)
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	userID, ok := requireSessionUser(w, r)
	if !ok {
		return
	}
	user, _ := GetUserByID(userID)
	prof, _ := GetDevopsProfile(userID)
	resp := map[string]interface{}{
		"id": user.ID, "username": user.Username, "email": user.Email,
		"user_type": user.UserType, "role": user.Role,
	}
	if prof != nil {
		resp["devops_profile"] = map[string]interface{}{
			"is_manager": prof.IsManager, "position": prof.Position,
			"onboard_date": prof.OnboardDate, "level": prof.Level,
		}
	}
	teams, _ := GetDevopsTeamsForUser(userID)
	if len(teams) > 0 {
		resp["teams"] = teams
	} else {
		resp["teams"] = []interface{}{}
	}
	resp["grants"] = sectionGrantsForUser(user)
	resp["maintenance_approver"] = userCanReachMaintenanceWindows(userID)
	token := generateToken(userID)
	if token == "" {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to issue session", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{
		"user":   resp,
		"token":  token,
		"status": "ok",
	})
}

// devopsTicketsHandler GET /api/devops/tickets - my assigned tickets (assigned_to = me)
func devopsTicketsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		enableCORS(w)
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	if _, ok := requireDevopsUser(w, r); !ok {
		return
	}
	requests, err := GetPRRequests("", "", "", 0, "", "", "", 0, 0, nil, 100, 0, "created_at", "desc", false, "", "")
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"tickets": requests, "status": "ok"})
}

// devopsUsersHandler GET /api/devops/users - manager only; list of DevOps users for workload filter
func devopsUsersHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	_, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		encodeDevopsJSON(w, map[string]interface{}{"users": []interface{}{}, "status": "ok"})
		return
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("audience")), "portal") {
		projectID, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("project_id")))
		var users []simpleUserOption
		var err error
		if projectID > 0 {
			users, err = listPortalUsersForProject(projectID)
		} else {
			users, err = listPortalUsers()
		}
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		encodeDevopsJSON(w, map[string]interface{}{"users": users, "status": "ok"})
		return
	}
	users, err := GetDevopsUsers()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"users": users, "status": "ok"})
}

// devopsWorkloadHandler GET /api/devops/workload - manager only; in-progress list + summary by_team and by_person (open, in_progress, completed_this_week)
func devopsWorkloadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		enableCORS(w)
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	_, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	workload, err := GetWorkloadAllInProgress()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
		return
	}
	byTeam, _ := GetWorkloadSummaryByTeam()
	byPerson, _ := GetWorkloadSummaryByPerson()
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{
		"workload":  workload,
		"by_team":   byTeam,
		"by_person": byPerson,
		"status":    "ok",
	})
}

// dueStatus returns "stale", "overdue", "due_soon", or "" for SLA display.
// Clocks older than 72 hours are stale so operators do not treat demo debt as a live breach.
func dueStatus(due *time.Time) string {
	if due == nil {
		return ""
	}
	now := time.Now()
	if due.Before(now.Add(-72 * time.Hour)) {
		return "stale"
	}
	if due.Before(now) {
		return "overdue"
	}
	if due.Before(now.Add(24 * time.Hour)) {
		return "due_soon"
	}
	return ""
}

// devopsRequestsListHandler GET /api/devops/requests - manager only; list tickets with filters (id, team, cloud, status, requester), sort, at_risk
func devopsRequestsListHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		enableCORS(w)
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	userID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		encodeDevopsJSON(w, map[string]interface{}{"error": "database not available", "status": "error"})
		return
	}
	team := strings.TrimSpace(r.URL.Query().Get("team"))
	env := requestQueryEnv(r)
	cloud := strings.TrimSpace(r.URL.Query().Get("cloud"))
	projectID := 0
	if projectStr := strings.TrimSpace(r.URL.Query().Get("project_id")); projectStr != "" {
		if n, err := strconv.Atoi(projectStr); err == nil && n > 0 {
			projectID = n
		}
	}
	if projectID > 0 && !ensureProjectVisible(w, r, userID, projectID) {
		return
	}
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	prID := 0
	if idStr := r.URL.Query().Get("id"); idStr != "" {
		if n, err := strconv.Atoi(idStr); err == nil && n > 0 {
			prID = n
		}
	}
	requesterID := 0
	if reqStr := r.URL.Query().Get("requester"); reqStr != "" {
		if n, err := strconv.Atoi(reqStr); err == nil && n > 0 {
			requesterID = n
		}
	}
	var createdByIn []int
	if requesterID > 0 {
		createdByIn = []int{requesterID}
	}
	sortBy := strings.TrimSpace(r.URL.Query().Get("sort_by"))
	if sortBy != "created_at" && sortBy != "updated_at" && sortBy != "priority" && sortBy != "due_date" {
		sortBy = "created_at"
	}
	sortOrder := strings.TrimSpace(r.URL.Query().Get("sort_order"))
	if sortOrder != "asc" && sortOrder != "desc" {
		sortOrder = "desc"
	}
	atRiskOnly := r.URL.Query().Get("at_risk") == "1" || strings.ToLower(r.URL.Query().Get("at_risk")) == "true"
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
	assignedTo := 0
	if r.URL.Query().Get("mine") == "1" {
		assignedTo = userID
	}
	seeAll := callerSeesEveryProject(userID)
	var restrictProjectIDs []int
	if !seeAll {
		visibleProjects, visErr := getVisibleProjectIDSetForUser(userID)
		if visErr != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			encodeDevopsJSON(w, map[string]interface{}{"error": "request failed", "status": "error"})
			return
		}
		restrictProjectIDs = make([]int, 0, len(visibleProjects))
		for id := range visibleProjects {
			restrictProjectIDs = append(restrictProjectIDs, id)
		}
	}
	requests, err := listPRRequests(team, env, cloud, projectID, statusFilter, "", search, prID, 0, createdByIn, limit, offset, sortBy, sortOrder, atRiskOnly, "", "", assignedTo, restrictProjectIDs)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
		return
	}
	totalCount, _ := countPRRequests(team, env, cloud, projectID, statusFilter, "", search, prID, 0, createdByIn, atRiskOnly, "", "", assignedTo, restrictProjectIDs)
	userIDs := make([]int, 0)
	for _, req := range requests {
		if req.CreatedBy != nil && *req.CreatedBy > 0 {
			userIDs = append(userIDs, *req.CreatedBy)
		}
	}
	usernames, _ := GetUsernamesByUserIDs(userIDs)
	out := make([]map[string]interface{}, 0, len(requests))
	for _, req := range requests {
		obj := map[string]interface{}{
			"id": req.ID, "team": req.Team, "env": req.Env, "cloud": req.Cloud, "service": req.Service,
			"client_name": req.ClientName, "application_id": req.ApplicationID, "priority": req.Priority,
			"due_date": req.DueDate, "pr_url": req.PRURL, "branch": req.Branch, "status": req.Status,
			"project_id": req.ProjectID, "project_name": req.ProjectName, "project_code": req.ProjectCode,
			"created_by": req.CreatedBy, "assigned_to": req.AssignedTo, "created_at": req.CreatedAt, "updated_at": req.UpdatedAt,
		}
		obj["due_status"] = dueStatus(req.DueDate)
		if req.CreatedBy != nil && usernames != nil {
			obj["created_by_username"] = usernames[*req.CreatedBy]
		}
		out = append(out, obj)
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{
		"requests": out, "total_count": totalCount, "limit": limit, "offset": offset, "status": "ok",
	})
}

// devopsDashboardStatsHandler GET /api/devops/dashboard-stats - manager only; counts for DevOps manager dashboard
func devopsDashboardStatsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	_, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		encodeDevopsJSON(w, map[string]interface{}{
			"pending_approval": 0, "in_progress": 0, "status": "ok",
		})
		return
	}
	pending, _ := GetPendingDevopsApprovalCount()
	var inProgress int
	_ = DB.QueryRow("SELECT COUNT(*) FROM pr_requests WHERE status = 'in_progress'").Scan(&inProgress)
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{
		"pending_approval": pending,
		"in_progress":      inProgress,
		"status":           "ok",
	})
}

// devopsNotificationsHandler GET /api/devops/notifications - manager inbox summary and project-aware notification items.
func devopsNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	userID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		encodeDevopsJSON(w, map[string]interface{}{"pending_approval_count": 0, "items": []interface{}{}, "total_count": 0, "counts_by_kind": map[string]int{"all": 0, "pending_approval": 0, "project_event": 0}, "status": "ok"})
		return
	}
	limit, offset, projectID, kind := parseOpsNotificationFilters(
		r.URL.Query().Get("limit"),
		r.URL.Query().Get("offset"),
		r.URL.Query().Get("project_id"),
		r.URL.Query().Get("kind"),
	)
	restrict, err := visibleProjectRestriction(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to fetch notifications", err)
		return
	}
	payload, err := buildDevopsNotifications(limit, offset, projectID, kind, restrict)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "failed to fetch notifications", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, payload)
}

// devopsPendingApprovalsHandler GET /api/devops/pending-approvals - manager only; list of requests pending_devops_approval
func devopsPendingApprovalsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	userID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	restrict, err := visibleProjectRestriction(userID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "request failed", err)
		return
	}
	requests, err := listPRRequests("", "", "", 0, "pending_devops_approval", "", "", 0, 0, nil, 100, 0, "", "", false, "", "", 0, restrict)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
		return
	}
	if requests == nil {
		requests = []PRRequest{}
	}
	for i := range requests {
		requests[i].Config = maskConfigForAdmin(requests[i].Config)
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"requests": requests, "status": "ok"})
}

// devopsMyTeamsHandler GET /api/devops/my-teams - DevOps teams the current user belongs to
func devopsMyTeamsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	teams, err := GetDevopsTeamsForUser(userID)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"teams": teams, "status": "ok"})
}

// devopsTeamsRouter handles /api/devops/teams/:id/members - POST add member (DevOps manager only)
func devopsTeamsRouter(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/devops/teams/")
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
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		encodeDevopsJSON(w, map[string]interface{}{"error": "invalid team id", "status": "error"})
		return
	}
	userID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if !CanUserManageDevopsTeam(userID, teamID) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		encodeDevopsJSON(w, map[string]interface{}{"error": "you cannot manage this team", "status": "error"})
		return
	}
	if r.Method == "GET" {
		members, err := GetTeamMembers(teamID)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		encodeDevopsJSON(w, map[string]interface{}{"members": members, "status": "ok"})
		return
	}
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		UserID int    `json:"user_id"`
		Email  string `json:"email"`
		Role   string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		encodeDevopsJSON(w, map[string]interface{}{"error": "invalid json", "status": "error"})
		return
	}
	var targetUserID int
	if body.UserID > 0 {
		targetUserID = body.UserID
	} else if body.Email != "" {
		u, err := GetUserByEmailOrUsername(strings.TrimSpace(body.Email))
		if err != nil || u == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			encodeDevopsJSON(w, map[string]interface{}{"error": "user not found", "status": "error"})
			return
		}
		targetUserID = u.ID
	}
	if targetUserID <= 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		encodeDevopsJSON(w, map[string]interface{}{"error": "user_id or email required", "status": "error"})
		return
	}
	role := strings.TrimSpace(body.Role)
	if role == "" {
		role = "member"
	}
	if !ValidDevopsRole(role) {
		role = "member"
	}
	member, err := AddTeamMember(teamID, targetUserID, role)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"member": member, "status": "ok"})
}

// devopsTemplatesRouter handles /api/devops/templates - Any devops_user can list, create, update, delete templates
func devopsTemplatesRouter(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	var userIDPtr *int
	if userID > 0 {
		userIDPtr = &userID
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		encodeDevopsJSON(w, map[string]interface{}{"error": "database not available", "status": "error"})
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/devops/templates")
	path = strings.Trim(path, "/")
	w.Header().Set("Content-Type", "application/json")
	if path == "" {
		switch r.Method {
		case "GET":
			list, err := ListRequestTemplates()
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
				return
			}
			encodeDevopsJSON(w, map[string]interface{}{"templates": list, "status": "ok"})
			return
		case "POST":
			var body struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Cloud       string `json:"cloud"`
				Env         string `json:"env"`
				Service     string `json:"service"`
				Config      string `json:"config"`
				Status      string `json:"status"`
				TeamIDs     []int  `json:"team_ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				encodeDevopsJSON(w, map[string]interface{}{"error": "invalid json", "status": "error"})
				return
			}
			name := strings.TrimSpace(body.Name)
			if name == "" || strings.TrimSpace(body.Cloud) == "" || strings.TrimSpace(body.Env) == "" || strings.TrimSpace(body.Service) == "" {
				w.WriteHeader(http.StatusBadRequest)
				encodeDevopsJSON(w, map[string]interface{}{"error": "name, cloud, env, service required", "status": "error"})
				return
			}
			config := body.Config
			if config == "" {
				config = "{}"
			}
			teamIDs, err := ValidatePortalTemplateTeamIDs(body.TeamIDs)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
				return
			}
			t, err := CreateRequestTemplate(name, strings.TrimSpace(body.Description), strings.TrimSpace(body.Cloud), strings.TrimSpace(body.Env), strings.TrimSpace(body.Service), config, body.Status, userIDPtr)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
				return
			}
			if err := SetRequestTemplateTeams(t.ID, teamIDs); err != nil {
				_ = DeleteRequestTemplate(t.ID)
				w.WriteHeader(http.StatusInternalServerError)
				encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
				return
			}
			t, _ = GetRequestTemplateByID(t.ID)
			AppendAuditLog(userIDPtr, "template_create", "request_template", strconv.Itoa(t.ID), "devops:"+name)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			encodeDevopsJSON(w, map[string]interface{}{"template": t, "status": "ok"})
			return
		default:
			writeMethodNotAllowed(w, r)
			return
		}
	}

	id, err := strconv.Atoi(path)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	t, err := GetRequestTemplateByID(id)
	if err != nil || t == nil {
		w.WriteHeader(http.StatusNotFound)
		encodeDevopsJSON(w, map[string]interface{}{"error": "template not found", "status": "error"})
		return
	}

	switch r.Method {
	case "GET":
		encodeDevopsJSON(w, map[string]interface{}{"template": t, "status": "ok"})
		return
	case "PUT", "PATCH":
		var body struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Cloud       string `json:"cloud"`
			Env         string `json:"env"`
			Service     string `json:"service"`
			Config      string `json:"config"`
			Status      string `json:"status"`
			TeamIDs     *[]int `json:"team_ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			encodeDevopsJSON(w, map[string]interface{}{"error": "invalid json", "status": "error"})
			return
		}
		name := strings.TrimSpace(body.Name)
		if name == "" {
			name = t.Name
		}
		cloud, env, service, config := strings.TrimSpace(body.Cloud), strings.TrimSpace(body.Env), strings.TrimSpace(body.Service), body.Config
		if cloud == "" {
			cloud = t.Cloud
		}
		if env == "" {
			env = t.Env
		}
		if service == "" {
			service = t.Service
		}
		if config == "" {
			config = t.Config
		}
		status := body.Status
		if strings.TrimSpace(status) == "" {
			status = t.Status
		}
		if err := UpdateRequestTemplate(id, name, strings.TrimSpace(body.Description), cloud, env, service, config, status, userIDPtr); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
			return
		}
		if body.TeamIDs != nil {
			teamIDs, err := ValidatePortalTemplateTeamIDs(*body.TeamIDs)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
				return
			}
			if err := SetRequestTemplateTeams(id, teamIDs); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
				return
			}
		}
		AppendAuditLog(userIDPtr, "template_update", "request_template", strconv.Itoa(id), "devops:"+name)
		updated, _ := GetRequestTemplateByID(id)
		encodeDevopsJSON(w, map[string]interface{}{"template": updated, "status": "ok"})
		return
	case "DELETE":
		if err := DeleteRequestTemplate(id); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			encodeDevopsJSON(w, map[string]interface{}{"error": err.Error(), "status": "error"})
			return
		}
		AppendAuditLog(userIDPtr, "template_delete", "request_template", strconv.Itoa(id), "devops:"+t.Name)
		encodeDevopsJSON(w, map[string]interface{}{"status": "ok", "message": "deleted"})
		return
	default:
		writeMethodNotAllowed(w, r)
		return
	}
}

// devopsBulkActionHandler handles POST /api/devops/requests/bulk-approve and bulk-reject
func devopsBulkActionHandler(w http.ResponseWriter, r *http.Request, managerID int, action string) {
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		IDs    []int  `json:"ids"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		encodeDevopsJSON(w, map[string]interface{}{"error": "invalid json", "status": "error"})
		return
	}
	if len(body.IDs) == 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		encodeDevopsJSON(w, map[string]interface{}{"error": "ids array is required and must not be empty", "status": "error"})
		return
	}
	if len(body.IDs) > 50 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		encodeDevopsJSON(w, map[string]interface{}{"error": "maximum 50 requests per bulk action", "status": "error"})
		return
	}
	adminIDPtr := &managerID
	approved := 0
	rejected := 0
	var errs []string
	for _, id := range body.IDs {
		if id <= 0 {
			continue
		}
		req, err := GetPRRequestByID(id)
		if err != nil || req == nil {
			errs = append(errs, fmt.Sprintf("#%d: not found", id))
			continue
		}
		if visible, visErr := projectPointerVisible(managerID, req.ProjectID); visErr != nil || !visible {
			errs = append(errs, fmt.Sprintf("#%d: not found", id))
			continue
		}
		if req.Status != "pending_devops_approval" {
			errs = append(errs, fmt.Sprintf("#%d: not pending_devops_approval", id))
			continue
		}
		if action == "bulk-approve" {
			prURL, err := createPullRequestForRequest(req)
			if err != nil {
				errs = append(errs, fmt.Sprintf("#%d: %v", id, err))
				continue
			}
			if err := UpdatePRRequestWithPR(id, prURL); err != nil {
				errs = append(errs, fmt.Sprintf("#%d: update failed", id))
				continue
			}
			_ = AssignRequestByPriority(id)
			updated, _ := GetPRRequestByID(id)
			if updated != nil {
				NotifyPRCreated(updated, prURL)
				p := RequestPayloadForWebhook(updated)
				p["pr_url"] = prURL
				FireOutboundWebhooks("pr_created", p)
				if updated.AssignedTo != nil && *updated.AssignedTo > 0 {
					NotifyTicketAssigned(updated, *updated.AssignedTo)
					FireOutboundWebhooks("assigned", RequestPayloadForWebhook(updated))
				}
			}
			AppendAuditLog(adminIDPtr, "request_approve", "pr_request", strconv.Itoa(id), "devops_manager:"+prURL)
			LogCredentialAuditFromConfig(id, req.Team, req.Env, req.Cloud, req.Config, req.CreatedBy, adminIDPtr)
			approved++
		} else {
			reason := strings.TrimSpace(body.Reason)
			if err := UpdatePRRequestReject(id, reason); err != nil {
				errs = append(errs, fmt.Sprintf("#%d: reject failed", id))
				continue
			}
			NotifyRequestRejected(req, reason)
			p := RequestPayloadForWebhook(req)
			p["reject_reason"] = reason
			FireOutboundWebhooks("rejected", p)
			AppendAuditLog(adminIDPtr, "request_reject", "pr_request", strconv.Itoa(id), "devops_manager:"+reason)
			rejected++
		}
	}
	resp := map[string]interface{}{"status": "ok"}
	if action == "bulk-approve" {
		resp["approved"] = approved
		resp["message"] = fmt.Sprintf("%d request(s) approved", approved)
	} else {
		resp["rejected"] = rejected
		resp["message"] = fmt.Sprintf("%d request(s) rejected", rejected)
	}
	if len(errs) > 0 {
		resp["errors"] = errs
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, resp)
}

func devopsRequestDetailHandler(w http.ResponseWriter, id, viewerID int) {
	req, err := GetPRRequestByID(id)
	if err != nil || req == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		encodeDevopsJSON(w, map[string]interface{}{"error": "request not found", "status": "error"})
		return
	}
	if visible, visErr := projectPointerVisible(viewerID, req.ProjectID); visErr != nil || !visible {
		status := http.StatusNotFound
		if visErr != nil {
			status = http.StatusInternalServerError
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		encodeDevopsJSON(w, map[string]interface{}{"error": "request not found", "status": "error"})
		return
	}
	// Each lookup is a separate database round trip, so the independent ones run together.
	var (
		createdByUsername   string
		costRisk            = BuildCostRiskPreview(req)
		approvalContext     *RequestApprovalContext
		operation           *requestOperation
		dependsOn           []int
		blockedBy           []int
		blockedByWithStatus []BlockedByItem
		facts, scopeFacts   approvalFacts
		delivery            requestDeliveryRecords
		operatorEvents      []operatorAuditRow
	)
	runParallel(requestDetailWorkers,
		func() {
			if req.CreatedBy != nil && *req.CreatedBy > 0 {
				names, _ := GetUsernamesByUserIDs([]int{*req.CreatedBy})
				createdByUsername = names[*req.CreatedBy]
			}
		},
		func() { approvalContext = BuildRequestApprovalContext(req) },
		func() { operation = loadRequestOperation(id) },
		func() { dependsOn, _ = GetRequestDependencies(id) },
		func() { blockedBy, _ = GetRequestsThatDependOn(id) },
		func() { blockedByWithStatus, _ = GetBlockedByWithStatus(id) },
		func() { facts.Plan = buildPlanReview(req) },
		func() { facts.Policy = buildPolicyCheckSummary(id) },
		func() { facts.Cost = buildRequestCostCheck(req) },
		func() { facts.HighRiskMerge = evaluateHighRiskMergeAck(req) },
		func() { facts.Merge, _ = lookupLatestMerge(id, req, latestMergeWindow, false) },
		func() { delivery = loadRequestDeliveryRecords(req) },
		func() {
			if viewerID > 0 {
				operatorEvents, _ = operatorAuditEventsForResource(viewerID, "pr_request", strconv.Itoa(id), 10)
			}
		},
		func() { loadApprovalScopeFacts(&scopeFacts, req, newApprovalLookups()) },
	)
	scopeFacts.Plan, scopeFacts.Policy, scopeFacts.Cost = facts.Plan, facts.Policy, facts.Cost
	scopeFacts.HighRiskMerge, scopeFacts.Merge = facts.HighRiskMerge, facts.Merge

	resp := map[string]interface{}{
		"id": req.ID, "team": req.Team, "env": req.Env, "cloud": req.Cloud, "service": req.Service,
		"client_name": req.ClientName, "application_id": req.ApplicationID, "priority": req.Priority,
		"due_date": req.DueDate, "due_status": dueStatus(req.DueDate), "pr_url": req.PRURL, "branch": req.Branch, "file_path": req.FilePath,
		"status": req.Status, "reject_reason": req.RejectReason,
		"created_at": req.CreatedAt, "updated_at": req.UpdatedAt,
		"created_by": req.CreatedBy, "created_by_username": createdByUsername,
		"assigned_to":           req.AssignedTo,
		"config":                maskConfigForAdmin(req.Config),
		"terraform_plan_output": req.TerraformPlanOutput,
		"jira_ticket_id":        req.JiraTicketID,
		"cost_risk_preview":     costRisk,
		"approval_context":      approvalContext,
		"plan_review":           facts.Plan,
		"policy_checks":         facts.Policy,
		"cost_check":            facts.Cost,
		"operation":             operation,
	}
	resp["depends_on"] = dependsOn
	resp["blocked_by"] = blockedBy
	resp["blocked_by_with_status"] = blockedByWithStatus
	if facts.HighRiskMerge.Required {
		resp["high_risk_merge"] = facts.HighRiskMerge
	}
	if facts.Merge != nil {
		resp["last_merge"] = facts.Merge
	}
	resp["evidence"] = buildApprovalEvidence(scopeFacts)
	resp["delivery"] = requestDeliveryVisibility(req, facts.Plan.HasPlan, facts.Merge, delivery)
	if operatorEvents != nil {
		resp["operator_activity"] = operatorEvents
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"request": resp, "status": "ok"})
}

func devopsRequestCommentsHandler(w http.ResponseWriter, r *http.Request, requestID int, userID int) {
	switch r.Method {
	case "GET":
		comments, err := GetRequestComments(requestID)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			encodeDevopsJSON(w, map[string]interface{}{"error": "failed to fetch comments", "status": "error"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		encodeDevopsJSON(w, map[string]interface{}{"status": "ok", "comments": comments})
		return
	case "POST":
		var body struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Body) == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			encodeDevopsJSON(w, map[string]interface{}{"error": "body is required", "status": "error"})
			return
		}
		if err := AddRequestComment(requestID, userID, strings.TrimSpace(body.Body)); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			encodeDevopsJSON(w, map[string]interface{}{"error": "failed to add comment", "status": "error"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		encodeDevopsJSON(w, map[string]interface{}{"status": "ok", "message": "Comment added"})
		return
	default:
		writeMethodNotAllowed(w, r)
	}
}

func devopsRequestTimelineHandler(w http.ResponseWriter, requestID int) {
	timeline, err := GetRequestTimeline(requestID)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": "failed to fetch timeline", "status": "error"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"status": "ok", "timeline": timeline})
}

func devopsRequestDependenciesHandler(w http.ResponseWriter, requestID int) {
	dependsOn, err := GetRequestDependencies(requestID)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": "failed to fetch dependencies", "status": "error"})
		return
	}
	blockedBy, _ := GetRequestsThatDependOn(requestID)
	blockedByWithStatus, _ := GetBlockedByWithStatus(requestID)
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{
		"status":                 "ok",
		"depends_on":             dependsOn,
		"blocked_by":             blockedBy,
		"blocked_by_with_status": blockedByWithStatus,
	})
}

// devopsRequestActionHandler handles /api/devops/requests/:id/approve, :id/reject, bulk-approve, bulk-reject (DevOps manager only)
func devopsRequestActionHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	managerID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		encodeDevopsJSON(w, map[string]interface{}{"error": "database not available", "status": "error"})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/devops/requests/")
	path = strings.Trim(path, "/")
	parts := strings.Split(path, "/")

	// Bulk actions: /api/devops/requests/bulk-approve, bulk-reject
	if len(parts) >= 1 && (parts[0] == "bulk-approve" || parts[0] == "bulk-reject") {
		devopsBulkActionHandler(w, r, managerID, parts[0])
		return
	}

	if len(parts) == 1 && parts[0] != "" && r.Method == "GET" {
		id, err := strconv.Atoi(parts[0])
		if err == nil && id > 0 {
			devopsRequestDetailHandler(w, id, managerID)
			return
		}
	}

	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	idStr, action := parts[0], parts[1]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		encodeDevopsJSON(w, map[string]interface{}{"error": "invalid request id", "status": "error"})
		return
	}
	req, err := GetPRRequestByID(id)
	if err != nil || req == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		encodeDevopsJSON(w, map[string]interface{}{"error": "request not found", "status": "error"})
		return
	}
	if visible, visErr := projectPointerVisible(managerID, req.ProjectID); visErr != nil || !visible {
		status := http.StatusNotFound
		if visErr != nil {
			status = http.StatusInternalServerError
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		encodeDevopsJSON(w, map[string]interface{}{"error": "request not found", "status": "error"})
		return
	}
	var adminIDPtr *int
	if managerID > 0 {
		adminIDPtr = &managerID
	}
	switch action {
	case "comments":
		devopsRequestCommentsHandler(w, r, id, managerID)
		return
	case "plan-review":
		if len(parts) == 3 && parts[2] == "acknowledge" {
			handlePlanReviewAcknowledge(w, r, req, managerID, "devops_manager")
			return
		}
		http.NotFound(w, r)
		return
	case "timeline":
		if r.Method != "GET" {
			writeMethodNotAllowed(w, r)
			return
		}
		devopsRequestTimelineHandler(w, id)
		return
	case "dependencies":
		if r.Method != "GET" {
			writeMethodNotAllowed(w, r)
			return
		}
		devopsRequestDependenciesHandler(w, id)
		return
	case "approve":
		if r.Method != "POST" {
			writeMethodNotAllowed(w, r)
			return
		}
		if req.Status != "pending_devops_approval" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			encodeDevopsJSON(w, map[string]interface{}{"error": "only pending_devops_approval requests can be approved", "status": "error"})
			return
		}
		var approveBody struct {
			RunbookAcknowledged       bool     `json:"runbook_acknowledged"`
			HighRiskMergeAcknowledged bool     `json:"high_risk_merge_acknowledged"`
			AckReasons                []string `json:"ack_reasons"`
		}
		_ = json.NewDecoder(r.Body).Decode(&approveBody)
		runbookGate := evaluateProdRunbookGate(req)
		if runbookGate.Required && !approveBody.RunbookAcknowledged {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusPreconditionRequired)
			encodeDevopsJSON(w, map[string]interface{}{
				"status":           "error",
				"error":            runbookGate.Message,
				"runbook_required": true,
				"runbooks":         runbookGate.Runbooks,
			})
			return
		}
		highRiskGate := evaluateHighRiskMergeAck(req)
		if highRiskGate.Required && !approveBody.HighRiskMergeAcknowledged {
			writeHighRiskMergeAckRequired(w, highRiskGate)
			return
		}
		if highRiskGate.Event != nil && (approveBody.HighRiskMergeAcknowledged || highRiskGate.Required) {
			persistAckForGate(req, highRiskGate, managerID, approveBody.AckReasons)
		}
		prURL, err := createPullRequestForRequest(req)
		if err != nil {
			log.Printf("DevOps approve: create PR failed: %v", err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			encodeDevopsJSON(w, map[string]interface{}{"error": fmt.Sprintf("failed to create PR: %v", err), "status": "error"})
			return
		}
		if err := UpdatePRRequestWithPR(id, prURL); err != nil {
			log.Printf("DevOps approve: update request failed: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = AssignRequestByPriority(id)
		updated, _ := GetPRRequestByID(id)
		if updated != nil {
			NotifyPRCreated(updated, prURL)
			p := RequestPayloadForWebhook(updated)
			p["pr_url"] = prURL
			FireOutboundWebhooks("pr_created", p)
			if updated.AssignedTo != nil && *updated.AssignedTo > 0 {
				NotifyTicketAssigned(updated, *updated.AssignedTo)
				FireOutboundWebhooks("assigned", RequestPayloadForWebhook(updated))
			}
		}
		AppendAuditLog(adminIDPtr, "request_approve", "pr_request", strconv.Itoa(id), "devops_manager:"+prURL)
		LogCredentialAuditFromConfig(id, req.Team, req.Env, req.Cloud, req.Config, req.CreatedBy, adminIDPtr)
		w.Header().Set("Content-Type", "application/json")
		encodeDevopsJSON(w, map[string]interface{}{"status": "ok", "pr_url": prURL, "message": "PR created and request set to in_progress"})
		return
	case "reject":
		if r.Method != "POST" {
			writeMethodNotAllowed(w, r)
			return
		}
		if req.Status != "pending_devops_approval" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			encodeDevopsJSON(w, map[string]interface{}{"error": "only pending_devops_approval requests can be rejected", "status": "error"})
			return
		}
		reason := ""
		var bodyReject struct {
			Reason string `json:"reason"`
		}
		if json.NewDecoder(r.Body).Decode(&bodyReject) == nil && bodyReject.Reason != "" {
			reason = strings.TrimSpace(bodyReject.Reason)
		}
		if err := UpdatePRRequestReject(id, reason); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		NotifyRequestRejected(req, reason)
		p := RequestPayloadForWebhook(req)
		p["reject_reason"] = reason
		FireOutboundWebhooks("rejected", p)
		AppendAuditLog(adminIDPtr, "request_reject", "pr_request", strconv.Itoa(id), "devops_manager:"+reason)
		w.Header().Set("Content-Type", "application/json")
		encodeDevopsJSON(w, map[string]interface{}{"status": "ok", "message": "Request rejected"})
		return
	default:
		http.NotFound(w, r)
	}
}

// devopsCredentialAuditHandler GET /api/devops/credential-audit - list credential audit log (AWS access keys, GCP SA keys, etc.)
func devopsCredentialAuditHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == "OPTIONS" {
		handleOptions(w, r)
		return
	}
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	if _, ok := requireDevopsUser(w, r); !ok {
		return
	}
	if DB == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		encodeDevopsJSON(w, map[string]interface{}{"error": "database not available", "status": "error"})
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	cloudFilter := strings.TrimSpace(q.Get("cloud"))
	fromDate := strings.TrimSpace(q.Get("from"))
	toDate := strings.TrimSpace(q.Get("to"))
	projectIDFilter, _ := strconv.Atoi(strings.TrimSpace(q.Get("project_id")))
	if q.Get("format") == "csv" {
		allEntries, _ := GetCredentialAuditLogs(10000, 0, cloudFilter, fromDate, toDate, projectIDFilter)
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", "attachment; filename=credential-audit.csv")
		if _, err := w.Write([]byte("id,request_id,project_name,project_code,cloud,credential_type,team,env,created_by,approved_by,created_at\n")); err != nil {
			return
		}
		for _, e := range allEntries {
			reqID := ""
			if e.RequestID != nil {
				reqID = strconv.Itoa(*e.RequestID)
			}
			line := fmt.Sprintf("%d,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s\n",
				e.ID, reqID, e.ProjectName, e.ProjectCode, e.Cloud, e.CredentialType, e.Team, e.Env,
				e.CreatedByUsername, e.ApprovedByUsername, e.CreatedAt.Format("2006-01-02 15:04:05"))
			if _, err := w.Write([]byte(line)); err != nil {
				return
			}
		}
		return
	}
	entries, err := GetCredentialAuditLogs(limit, offset, cloudFilter, fromDate, toDate, projectIDFilter)
	if err != nil {
		log.Printf("credential audit: %v", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": "failed to fetch credential audit", "status": "error"})
		return
	}
	expiryTracker, err := buildExpiryTracker(entries, cloudFilter, projectIDFilter, fromDate, toDate)
	if err != nil {
		log.Printf("credential audit expiry tracker: %v", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": "failed to build expiry tracker", "status": "error"})
		return
	}
	actions, err := listExpiryTrackerActions(expiryTrackerItemKeys(expiryTracker.Items))
	if err != nil {
		log.Printf("credential audit expiry tracker actions: %v", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		encodeDevopsJSON(w, map[string]interface{}{"error": "failed to load expiry tracker workflow", "status": "error"})
		return
	}
	applyExpiryTrackerActions(expiryTracker, actions)
	if err := notifyExpiryTrackerWatchers(expiryTracker.Items); err != nil {
		log.Printf("credential audit expiry notifications failed: %v", err)
	}
	w.Header().Set("Content-Type", "application/json")
	encodeDevopsJSON(w, map[string]interface{}{"entries": entries, "expiry_tracker": expiryTracker, "status": "ok"})
}
