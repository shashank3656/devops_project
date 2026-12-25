package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

const requestOpeningPR = "opening_pull_request"

var errRequestMoved = errors.New("this request changed in the meantime. Reload it and try again")

var waitingStatuses = []string{"pending_approval", "pending_devops_approval", "pending_user_manager_approval"}

func requestIsWaiting(status string) bool { return slices.Contains(waitingStatuses, status) }

// requestMove is one status change. It states which status it expects, so two people cannot both win.
type requestMove struct {
	ID      int
	From    []string
	To      string
	Reason  string
	PRURL   string
	ActorID *int
	Action  string
	Details string
}

// moveRequest changes the status and writes its audit entry together: both are saved, or neither is.
var moveRequest = func(move requestMove) error {
	if DB == nil {
		return fmt.Errorf("database not available")
	}
	var owner, repo any
	var number any
	if o, r, n, ok := parseGitHubPRURL(move.PRURL); ok {
		owner, repo, number = strings.ToLower(o), strings.ToLower(r), n
	}
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.Exec(`
		UPDATE pr_requests
		   SET approval_from_status = CASE WHEN $2 = '`+requestOpeningPR+`' THEN status ELSE NULL END,
		       status = $2,
		       reject_reason = COALESCE(NULLIF(TRIM($4), ''), reject_reason),
		       pr_url = COALESCE(NULLIF($5, ''), pr_url),
		       pr_repo_owner = COALESCE($6, pr_repo_owner),
		       pr_repo_name = COALESCE($7, pr_repo_name),
		       pr_number = COALESCE($8, pr_number),
		       updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND status = ANY($3)
	`, move.ID, move.To, pq.Array(move.From), move.Reason, move.PRURL, owner, repo, number)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errRequestMoved
	}
	if move.Action != "" {
		if _, err := tx.Exec(
			`INSERT INTO admin_audit_log (admin_user_id, action, resource_type, resource_id, details) VALUES ($1, $2, 'pr_request', $3, $4)`,
			move.ActorID, move.Action, strconv.Itoa(move.ID), move.Details,
		); err != nil {
			return fmt.Errorf("the audit entry was not saved, so nothing changed: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if move.Action != "" {
		mirrorAdminAuditToOperatorLog(move.ActorID, move.Action, "pr_request", strconv.Itoa(move.ID), move.Details)
	}
	invalidateCacheNamespaces(cacheNamespaceAdmin, cacheNamespaceTeam, cacheNamespaceOnboard)
	refreshRequestSummaryViewAsync()
	return nil
}

// adminStatusMoveProblem says why an admin cannot set this status by hand. Approving is never done here.
func adminStatusMoveProblem(req *PRRequest, to string) string {
	switch to {
	case "completed":
		if req.Status == "in_progress" {
			return ""
		}
	case "in_progress":
		if (req.Status == "completed" || req.Status == "rejected") && strings.TrimSpace(req.PRURL) != "" {
			return ""
		}
	case "rejected":
		if requestIsWaiting(req.Status) || req.Status == "in_progress" {
			return ""
		}
	default:
		return "status must be in_progress, completed, or rejected"
	}
	if req.Status == to {
		return "this request is already " + strings.ReplaceAll(to, "_", " ")
	}
	return fmt.Sprintf("a request that is %s cannot be set to %s here", strings.ReplaceAll(req.Status, "_", " "), strings.ReplaceAll(to, "_", " "))
}

// restoreStuckApprovals puts back requests whose approval stopped half way, for example at a restart.
// Approving again finds the pull request that was already opened.
func restoreStuckApprovals() {
	if DB == nil {
		return
	}
	result, err := DB.Exec(`
		UPDATE pr_requests
		   SET status = COALESCE(approval_from_status, 'pending_devops_approval'), approval_from_status = NULL, updated_at = CURRENT_TIMESTAMP
		 WHERE status = $1 AND updated_at < CURRENT_TIMESTAMP - INTERVAL '10 minutes'
	`, requestOpeningPR)
	if err != nil {
		log.Printf("approvals: stuck approvals could not be put back: %v", err)
		return
	}
	if n, _ := result.RowsAffected(); n > 0 {
		log.Printf("approvals: %d request(s) put back for approval", n)
	}
}

func startApprovalRecovery() {
	go func() {
		for {
			restoreStuckApprovals()
			time.Sleep(5 * time.Minute)
		}
	}()
}

func writeRequestMoveError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errRequestMoved) {
		writeAPIError(w, r, http.StatusConflict, err.Error(), nil)
		return
	}
	writeAPIError(w, r, http.StatusInternalServerError, "the change was not saved. Try again", err)
}
