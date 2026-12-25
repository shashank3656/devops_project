package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// requestRollbackHandler POST /api/request/:id/rollback - restore config from history (creator or admin)
// Body: { "history_id": 123 }. A draft goes back to that saved version; an approved request gets a new rollback request.
func requestRollbackHandler(w http.ResponseWriter, r *http.Request, id int, req *PRRequest, userID int) {
	if r.Method != "POST" {
		writeMethodNotAllowed(w, r)
		return
	}
	canRollback := req.CreatedBy != nil && *req.CreatedBy == userID
	if !canRollback {
		_, isAdmin := requireAdmin(w, r)
		canRollback = isAdmin
	}
	if !canRollback {
		writeAPIError(w, r, http.StatusForbidden, "only creator or admin can rollback", nil)
		return
	}
	var body struct {
		HistoryID int    `json:"history_id"`
		Config    string `json:"config"`
		Reason    string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid json", nil)
		return
	}
	if strings.TrimSpace(body.Config) != "" || body.HistoryID <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "choose one of the saved versions to roll back to", nil)
		return
	}
	if req.Status != "draft" {
		// An approved request keeps what was approved. Going back is a request of its own.
		if req.Status != "in_progress" && req.Status != "completed" {
			writeAPIError(w, r, http.StatusConflict, "a request that is "+strings.ReplaceAll(req.Status, "_", " ")+" cannot be rolled back", nil)
			return
		}
		reason := firstNonEmpty(strings.TrimSpace(body.Reason), "Roll back request #"+strconv.Itoa(id))
		_, created, err := createRollbackConsoleRequest(userID, id, body.HistoryID, reason, "")
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "the rollback request was not created", err)
			return
		}
		status := determineApprovalStatusForRequest(created.ProjectID, userID, created.Team, created.Env)
		if err := moveRequest(requestMove{ID: created.ID, From: []string{"draft"}, To: status}); err != nil {
			writeRequestMoveError(w, r, err)
			return
		}
		created.Status = status
		NotifyRequestRaised(created)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		encodeJSON(w, map[string]interface{}{"status": "ok", "id": created.ID, "message": "A rollback request was created and is waiting for approval"})
		return
	}
	history, err := GetRequestConfigHistory(id, 50)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "the saved versions could not be read", err)
		return
	}
	saved := ""
	for _, item := range history {
		if item.ID == body.HistoryID {
			saved = item.Config
			break
		}
	}
	if saved == "" {
		writeAPIError(w, r, http.StatusNotFound, "history snapshot not found", nil)
		return
	}
	if err := restoreDraftConfig(id, saved); err != nil {
		writeRequestMoveError(w, r, err)
		return
	}
	_ = SaveRequestConfigHistory(id, saved, "rollback")
	AppendAuditLog(&userID, "request_rollback", "pr_request", strconv.Itoa(id), "draft: version "+strconv.Itoa(body.HistoryID))
	w.Header().Set("Content-Type", "application/json")
	encodeJSON(w, map[string]interface{}{"status": "ok", "message": "Config rolled back"})
}

// restoreDraftConfig writes a saved version only while the request is still a draft.
func restoreDraftConfig(id int, config string) error {
	result, err := execContext(`UPDATE pr_requests SET config = $1, updated_at = CURRENT_TIMESTAMP WHERE id = $2 AND status = 'draft'`, config, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errRequestMoved
	}
	return nil
}

// handleRequestConfigHistory GET /api/request/:id/config-history - list config snapshots for rollback
func handleRequestConfigHistory(w http.ResponseWriter, r *http.Request, id int, req *PRRequest, userID int) {
	if r.Method != "GET" {
		writeMethodNotAllowed(w, r)
		return
	}
	canView := req.CreatedBy != nil && *req.CreatedBy == userID
	if !canView {
		_, canView = requireAdmin(w, r)
	}
	if !canView {
		writeAPIError(w, r, http.StatusForbidden, "access denied", nil)
		return
	}
	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 && n <= 50 {
			limit = n
		}
	}
	history, err := GetRequestConfigHistory(id, limit)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	out := make([]map[string]interface{}, 0, len(history))
	for _, h := range history {
		out = append(out, map[string]interface{}{
			"id":         h.ID,
			"config":     h.Config,
			"created_at": h.CreatedAt,
			"note":       h.Note,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	encodeJSON(w, map[string]interface{}{"history": out, "status": "ok"})
}
