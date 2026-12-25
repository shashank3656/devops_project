package main

import (
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// requireHistoryReader returns the signed-in person. An API key also needs history:read.
func requireHistoryReader(w http.ResponseWriter, r *http.Request) (int, *User, bool) {
	id, user, ok := requireSignedIn(w, r)
	if !ok {
		return 0, nil, false
	}
	if _, scopes, err := validateTokenOrAPIKey(bearerToken(r)); err != nil || !hasScope(scopes, "history:read") {
		writeAPIError(w, r, http.StatusForbidden, "api key does not have history:read scope", nil)
		return 0, nil, false
	}
	return id, user, true
}

// historyOwners says whose requests to list. Admin and the DevOps team see everyone's.
// A team manager sees teammates. Everyone else sees their own. asked is the person named
// in the address, or 0. A userID of 0 with no list means everyone.
func historyOwners(viewerID int, seesAll bool, memberIDs []int, asked int) (userID int, createdByIn []int, ok bool) {
	if viewerID <= 0 {
		return 0, nil, false
	}
	if seesAll {
		return asked, nil, true
	}
	if asked == 0 {
		if len(memberIDs) > 1 {
			return viewerID, memberIDs, true
		}
		return viewerID, nil, true
	}
	if asked == viewerID || slices.Contains(memberIDs, asked) {
		return asked, nil, true
	}
	return 0, nil, false
}

func historyHandler(w http.ResponseWriter, r *http.Request) {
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
	viewerID, viewer, ok := requireHistoryReader(w, r)
	if !ok {
		return
	}

	// Get query parameters
	team := r.URL.Query().Get("team")
	env := requestQueryEnv(r)
	cloud := r.URL.Query().Get("cloud")
	projectID := 0
	if rawProjectID := strings.TrimSpace(r.URL.Query().Get("project_id")); rawProjectID != "" {
		if parsed, err := strconv.Atoi(rawProjectID); err == nil && parsed > 0 {
			projectID = parsed
		}
	}
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	prIDStr := r.URL.Query().Get("id") // PR number filter
	userID := r.URL.Query().Get("user_id")
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	fromDate := strings.TrimSpace(r.URL.Query().Get("from"))
	toDate := strings.TrimSpace(r.URL.Query().Get("to"))
	applicationID := strings.TrimSpace(r.URL.Query().Get("application_id"))

	// Parse PR ID
	prID := 0
	if prIDStr != "" {
		if parsed, err := strconv.Atoi(prIDStr); err == nil && parsed > 0 {
			prID = parsed
		}
	}

	// Get limit and offset
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}

	offset := 0
	if o := r.URL.Query().Get("offset"); o != "" {
		if parsed, err := strconv.Atoi(o); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	asked := 0
	if userID != "" {
		id, err := strconv.Atoi(userID)
		if err != nil || id <= 0 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid user_id", nil)
			return
		}
		asked = id
	}
	seesAll := viewer.Role == "admin" || viewer.UserType == "devops_user"
	var memberIDs []int
	if !seesAll {
		memberIDs, _ = GetTeamMemberUserIDsForManager(viewerID)
	}
	userIDInt, createdByIn, allowed := historyOwners(viewerID, seesAll, memberIDs, asked)
	if !allowed {
		writeAPIError(w, r, http.StatusForbidden, "you cannot see this person's requests", nil)
		return
	}
	// Fetch PR requests (status, date range, application_id for user history)
	requests, err := GetPRRequestsForHistory(team, env, cloud, projectID, statusFilter, search, prID, applicationID, fromDate, toDate, userIDInt, createdByIn, limit, offset)
	if err != nil {
		log.Printf("Error fetching PR requests: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "failed to fetch history", err)
		return
	}

	// Attach creator usernames for "who raised" (especially for group/manager view)
	var creatorIDs []int
	for i := range requests {
		if requests[i].CreatedBy != nil {
			creatorIDs = append(creatorIDs, *requests[i].CreatedBy)
		}
	}
	if len(creatorIDs) > 0 {
		usernames, _ := GetUsernamesByUserIDs(creatorIDs)
		for i := range requests {
			if requests[i].CreatedBy != nil && usernames != nil {
				if name := usernames[*requests[i].CreatedBy]; name != "" {
					requests[i].CreatedByUsername = name
				}
			}
		}
	}

	// Get total count for pagination
	totalCount, _ := GetTotalCountForHistory(team, env, cloud, projectID, statusFilter, search, prID, applicationID, fromDate, toDate, userIDInt, createdByIn)

	if r.URL.Query().Get("format") == "csv" {
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", "attachment; filename=history.csv")
		all, _ := GetPRRequestsForHistory(team, env, cloud, projectID, statusFilter, search, prID, applicationID, fromDate, toDate, userIDInt, createdByIn, 10000, 0)
		csvLine := func(ss ...string) string {
			for i, s := range ss {
				if strings.Contains(s, ",") || strings.Contains(s, "\"") || strings.Contains(s, "\n") {
					ss[i] = "\"" + strings.ReplaceAll(strings.ReplaceAll(s, "\"", "\"\""), "\n", " ") + "\""
				}
			}
			return strings.Join(ss, ",")
		}
		if _, err := w.Write([]byte(csvLine("id", "project", "team", "env", "cloud", "service", "status", "created_at", "updated_at") + "\n")); err != nil {
			log.Printf("history csv header write failed: %v", err)
			return
		}
		for _, rq := range all {
			if _, err := w.Write([]byte(csvLine(
				strconv.Itoa(rq.ID), rq.ProjectName, rq.Team, rq.Env, rq.Cloud, rq.Service, rq.Status,
				rq.CreatedAt.Format(time.RFC3339), rq.UpdatedAt.Format(time.RFC3339),
			) + "\n")); err != nil {
				log.Printf("history csv row write failed: %v", err)
				return
			}
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if requests == nil {
		requests = []PRRequest{}
	}
	response := map[string]interface{}{
		"status":      "success",
		"requests":    requests,
		"count":       len(requests),
		"total_count": totalCount,
		"limit":       limit,
		"offset":      offset,
	}

	if err := json.NewEncoder(w).Encode(response); err != nil {
		log.Printf("history response encode failed: %v", err)
	}
}
