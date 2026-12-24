package main

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

// What surrounds one incident: who is on call, runbooks, gate approvals and rollbacks (SHA-76).
// These load after the record, so a slow lookup never holds back the incident itself.

type incidentGateSummary struct {
	ID                int       `json:"id"`
	SourceEnvironment string    `json:"source_environment"`
	TargetEnvironment string    `json:"target_environment"`
	Summary           string    `json:"summary"`
	State             string    `json:"state"`
	ApprovedBy        string    `json:"approved_by"`
	ApprovedAt        time.Time `json:"approved_at"`
}

type incidentRollbackSummary struct {
	ID                int       `json:"id"`
	RollbackRequestID int       `json:"rollback_request_id"`
	Reason            string    `json:"reason"`
	Notes             string    `json:"notes"`
	CreatedAt         time.Time `json:"created_at"`
}

type incidentRunbookSummary struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Service string `json:"service"`
	LinkURL string `json:"link_url"`
}

// rankIncidentRunbooks puts runbooks for this service first.
func rankIncidentRunbooks(runbooks []projectRunbook, service string) []incidentRunbookSummary {
	out := make([]incidentRunbookSummary, 0, len(runbooks))
	for _, book := range runbooks {
		out = append(out, incidentRunbookSummary{ID: book.ID, Title: book.Title, Service: book.Service, LinkURL: book.LinkURL})
	}
	matches := func(item incidentRunbookSummary) bool {
		return service != "" && strings.EqualFold(strings.TrimSpace(item.Service), strings.TrimSpace(service))
	}
	sort.SliceStable(out, func(i, j int) bool { return matches(out[i]) && !matches(out[j]) })
	return out
}

func handleIncidentContext(w http.ResponseWriter, r *http.Request, subject authzSubject, item requestIncident) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r, http.MethodGet, http.MethodOptions)
		return
	}
	onCall := []string{}
	gates := []incidentGateSummary{}
	rollbacks := []incidentRollbackSummary{}
	owners := []DevopsUserListItem{}
	runbooks := []incidentRunbookSummary{}
	var review *incidentPostmortemRecord
	missing := make([]string, 6)
	canWrite := incidentInScope(subject, item, authzWrite)
	runParallel(4,
		func() {
			ids := oncallUsersToPage(&item)
			names := oncallUserNames(ids)
			for _, id := range ids {
				if name := incidentPersonName(names[id]); name != "" {
					onCall = append(onCall, name)
				}
			}
		},
		func() {
			if item.ProjectID == nil || *item.ProjectID <= 0 {
				return
			}
			found, err := listProjectRunbooks(*item.ProjectID)
			if err != nil {
				missing[1] = "runbooks"
				return
			}
			runbooks = rankIncidentRunbooks(found, firstNonEmpty(item.Service, item.RequestService))
		},
		func() {
			if item.RequestID <= 0 {
				return
			}
			found, err := listDeploymentGateApprovalsForRequest(item.RequestID)
			if err != nil {
				missing[2] = "approvals"
				return
			}
			for _, gate := range found {
				gates = append(gates, incidentGateSummary{ID: gate.ID, SourceEnvironment: gate.SourceEnvironment, TargetEnvironment: gate.TargetEnvironment,
					Summary: gate.Summary, State: gate.State, ApprovedBy: incidentPersonName(gate.ApprovedByUsername), ApprovedAt: gate.ApprovedAt})
			}
		},
		func() {
			if item.RequestID <= 0 {
				return
			}
			found, err := listRollbackOperationRecords(0, item.RequestID, 25)
			if err != nil {
				missing[3] = "rollbacks"
				return
			}
			for _, operation := range found {
				rollbacks = append(rollbacks, incidentRollbackSummary{ID: operation.ID, RollbackRequestID: operation.RollbackRequestID,
					Reason: operation.Reason, Notes: operation.Notes, CreatedAt: operation.CreatedAt})
			}
		},
		func() {
			if !canWrite {
				return
			}
			found, err := GetDevopsUsers()
			if err != nil {
				missing[4] = "owners"
				return
			}
			for _, person := range found {
				person.Username = incidentPersonName(person.Username)
				owners = append(owners, person)
			}
		},
		// Exactly what was saved. The incident response fills blanks from the timeline, which an editor must not save by accident.
		func() {
			found, err := getIncidentPostmortem(item.ID)
			if err != nil {
				missing[5] = "review"
				return
			}
			if found != nil {
				found.UpdatedByUsername = incidentPersonName(found.UpdatedByUsername)
				found.FollowUpOwnerUsername = incidentPersonName(found.FollowUpOwnerUsername)
			}
			review = found
		},
	)
	unavailable := []string{}
	for _, name := range missing {
		if name != "" {
			unavailable = append(unavailable, name)
		}
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{
		"status": "ok", "on_call": onCall, "runbooks": runbooks, "gate_approvals": gates, "rollbacks": rollbacks,
		"owners": owners, "review": review, "can_review": canReviewIncidents(subject.UserID), "unavailable": unavailable,
	})
}

// canReviewIncidents mirrors requireDevopsManager, which guards saving a review.
func canReviewIncidents(userID int) bool {
	if user, err := GetUserByID(userID); err == nil && user != nil && strings.EqualFold(user.Role, "admin") {
		return true
	}
	profile, err := GetDevopsProfile(userID)
	return err == nil && profile != nil && profile.IsManager
}

// incidentPageTimeline adds the releases, gate approvals and rollbacks around the incident.
func incidentPageTimeline(item requestIncident, request *PRRequest) []incidentTimelineEntry {
	out := buildIncidentTimeline(item, request)
	if item.RequestID > 0 {
		gates, _ := listDeploymentGateApprovalsForRequest(item.RequestID)
		rollbacks, _ := listRollbackOperationRecords(0, item.RequestID, 25)
		for _, event := range buildIncidentWorkspaceTimeline(item, nil, gates, rollbacks) {
			if event.Kind == "gate" || event.Kind == "rollback" {
				out = append(out, incidentTimelineEntry{At: event.Timestamp.UTC(), Kind: event.Kind, Title: event.Title, Detail: event.Detail, Actor: event.Actor})
			}
		}
	}
	if candidates, err := listChangeRequests(0, "", "", ""); err == nil {
		out = append(out, incidentReleaseEntries(item, candidates)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// incidentReleaseEntries lists releases on the same service from a day before the start until
// the incident was last touched. The suspected change already has its own entry.
func incidentReleaseEntries(item requestIncident, candidates []changeRequestRecord) []incidentTimelineEntry {
	from := incidentStartTime(item).Add(-incidentRecentChangesLookback)
	until := time.Now()
	if !incidentIsActive(item.Status) {
		until = item.UpdatedAt
	}
	out := []incidentTimelineEntry{}
	for _, change := range candidates {
		if item.SuspectedChangeID != nil && *item.SuspectedChangeID == change.ID {
			continue
		}
		if !changeMatchesIncidentScope(change, incidentServiceKey(item), incidentEnvironmentKey(item)) {
			continue
		}
		at := changeDeployedAt(change)
		if at.Before(from) || at.After(until) {
			continue
		}
		title := "Change opened"
		if change.WatchStartedAt != nil && !change.WatchStartedAt.IsZero() {
			title = "Released"
		}
		out = append(out, incidentTimelineEntry{At: at.UTC(), Kind: "release", Title: title + " " + firstNonEmpty(change.ChangeNumber, formatChangeNumber(change.ID)),
			Detail: firstNonEmpty(change.Title, change.Summary), Actor: change.Author})
	}
	return out
}
