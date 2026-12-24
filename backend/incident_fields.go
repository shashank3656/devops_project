package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Editing one incident field at a time (SHA-76). Each change says what the person saw and
// what they want, so an edit made by someone else in between is reported, never overwritten.

type incidentFieldChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type incidentFieldConflict struct {
	Field   string `json:"field"`
	Label   string `json:"label"`
	Current string `json:"current"`
}

type incidentFieldSpec struct {
	label    string
	column   string
	itsm     bool // stored in incident_itsm
	private  bool // free text: the history says it changed, not what it says
	optional bool
	kind     string // text | id | flag
	maxLen   int
}

var incidentFieldSpecs = map[string]incidentFieldSpec{
	"summary":            {label: "Summary", column: "summary", private: true, kind: "text", maxLen: 500},
	"notes":              {label: "Description", column: "notes", private: true, optional: true, kind: "text", maxLen: 20000},
	"severity":           {label: "Priority", column: "severity", kind: "text"},
	"status":             {label: "State", column: "status", kind: "text"},
	"escalation_level":   {label: "Escalation", column: "escalation_level", kind: "text"},
	"team_id":            {label: "Assignment group", column: "team_id", optional: true, kind: "id"},
	"owner_user_id":      {label: "Owner", column: "owner_user_id", optional: true, kind: "id"},
	"major":              {label: "Major incident", column: "major", kind: "flag"},
	"status_note":        {label: "Status update", column: "status_note", private: true, optional: true, kind: "text", maxLen: 4000},
	"caller_user_id":     {label: "Caller", column: "caller_user_id", itsm: true, optional: true, kind: "id"},
	"category":           {label: "Category", column: "category", itsm: true, optional: true, kind: "text", maxLen: 80},
	"subcategory":        {label: "Subcategory", column: "subcategory", itsm: true, optional: true, kind: "text", maxLen: 80},
	"parent_incident_id": {label: "Parent incident", column: "parent_incident_id", itsm: true, optional: true, kind: "id"},
	"conference_url":     {label: "Bridge link", column: "conference_url", itsm: true, private: true, optional: true, kind: "text", maxLen: 2000},
	"conference_notes":   {label: "Bridge notes", column: "conference_notes", itsm: true, private: true, optional: true, kind: "text", maxLen: 4000},
}

var incidentEditableStatuses = map[string]bool{"open": true, "acknowledged": true, "investigating": true, "on_hold": true, "mitigating": true}

// cleanIncidentField puts a value in the form it is stored in, so "p2" and "high" compare as equal.
func cleanIncidentField(field, raw string) string {
	value := strings.TrimSpace(raw)
	switch field {
	case "severity":
		return itsmPriorityToSeverity(value)
	case "status":
		return normalizeIncidentStatus(value)
	case "escalation_level":
		return firstNonEmpty(strings.ToLower(value), "monitoring")
	}
	switch incidentFieldSpecs[field].kind {
	case "id":
		if id, err := strconv.Atoi(value); err == nil && id > 0 {
			return strconv.Itoa(id)
		}
		return ""
	case "flag":
		return strconv.FormatBool(strings.EqualFold(value, "true"))
	}
	return value
}

// checkIncidentField returns a plain-language reason when a new value cannot be saved.
func checkIncidentField(field, raw string) string {
	spec, known := incidentFieldSpecs[field]
	if !known {
		return "That field cannot be edited here"
	}
	trimmed := strings.TrimSpace(raw)
	value := cleanIncidentField(field, raw)
	if spec.maxLen > 0 && len([]rune(value)) > spec.maxLen {
		return fmt.Sprintf("%s is too long. Keep it under %d characters", spec.label, spec.maxLen)
	}
	if !spec.optional && trimmed == "" {
		return spec.label + " cannot be empty"
	}
	if spec.kind == "id" && value == "" && trimmed != "" && trimmed != "0" {
		return spec.label + " is not valid"
	}
	switch field {
	case "severity":
		switch strings.ToLower(trimmed) {
		case "p1", "p2", "p3", "p4", "critical", "high", "medium", "low":
		default:
			return "Choose a priority from P1 to P4"
		}
	case "status":
		switch value {
		case "resolved", "closed", "cancelled":
			return "Use Resolve, Close or Cancel, which record what happened"
		}
		if !incidentEditableStatuses[value] {
			return "Choose a state from the list"
		}
	case "escalation_level":
		switch value {
		case "monitoring", "team_lead", "manager", "executive":
		default:
			return "Choose an escalation level from the list"
		}
	case "conference_url":
		if value == "" {
			return ""
		}
		link, err := url.Parse(value)
		if err != nil || link.Host == "" || (link.Scheme != "https" && link.Scheme != "http") {
			return "The bridge link must start with https://"
		}
	}
	return ""
}

// planIncidentFields compares each change with what is stored now. A change that is already
// in place is dropped; one based on an old value is a conflict.
func planIncidentFields(current map[string]string, changes map[string]incidentFieldChange) (map[string]string, []incidentFieldConflict) {
	next := map[string]string{}
	conflicts := []incidentFieldConflict{}
	fields := make([]string, 0, len(changes))
	for field := range changes {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	for _, field := range fields {
		now := cleanIncidentField(field, current[field])
		want := cleanIncidentField(field, changes[field].To)
		if want == now {
			continue
		}
		if cleanIncidentField(field, changes[field].From) != now {
			conflicts = append(conflicts, incidentFieldConflict{Field: field, Label: incidentFieldSpecs[field].label, Current: now})
			continue
		}
		next[field] = want
	}
	return next, conflicts
}

func incidentStatusLabel(status string) string {
	switch normalizeIncidentStatus(status) {
	case "open":
		return "New"
	case "on_hold":
		return "On hold"
	case "investigating":
		return "In progress"
	}
	value := strings.ReplaceAll(normalizeIncidentStatus(status), "_", " ")
	if value == "" {
		return "Unknown"
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

// describeIncidentFields writes the history line. Free text is named but never copied.
func describeIncidentFields(before, after map[string]string, names map[string]string) string {
	fields := make([]string, 0, len(after))
	for field := range after {
		fields = append(fields, field)
	}
	sort.Slice(fields, func(i, j int) bool { return incidentFieldSpecs[fields[i]].label < incidentFieldSpecs[fields[j]].label })
	show := func(field, value string) string {
		switch {
		case field == "severity":
			return strings.ToUpper(severityToITSMPriority(value))
		case field == "status":
			return incidentStatusLabel(value)
		case incidentFieldSpecs[field].kind == "flag":
			if value == "true" {
				return "yes"
			}
			return "no"
		case value == "":
			return "none"
		case incidentFieldSpecs[field].kind == "id":
			return firstNonEmpty(names[field+":"+value], "name unavailable")
		}
		return strings.ReplaceAll(value, "_", " ")
	}
	parts := []string{}
	for _, field := range fields {
		spec := incidentFieldSpecs[field]
		if spec.private {
			parts = append(parts, spec.label+" changed")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %s → %s", spec.label, show(field, before[field]), show(field, after[field])))
	}
	return strings.Join(parts, "; ")
}

// incidentPersonName never shows an address, because a username can be one.
func incidentPersonName(username string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(username), "@")
	return name
}

// readIncidentFieldsForUpdate locks the incident, so two saves are handled one after the other.
func readIncidentFieldsForUpdate(ctx context.Context, tx *sql.Tx, id int) (map[string]string, error) {
	var summary, notes, severity, status, escalation, statusNote string
	var category, subcategory, conferenceURL, conferenceNotes string
	var major bool
	var team, owner, caller, parent sql.NullInt64
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(r.summary, ''), COALESCE(r.notes, ''), r.severity, r.status, r.escalation_level,
		       r.team_id, r.owner_user_id, COALESCE(r.major, FALSE), COALESCE(r.status_note, ''),
		       i.caller_user_id, COALESCE(i.category, ''), COALESCE(i.subcategory, ''), i.parent_incident_id,
		       COALESCE(i.conference_url, ''), COALESCE(i.conference_notes, '')
		FROM request_incidents r
		LEFT JOIN incident_itsm i ON i.incident_id = r.id
		WHERE r.id = $1
		FOR UPDATE OF r
	`, id).Scan(&summary, &notes, &severity, &status, &escalation, &team, &owner, &major, &statusNote,
		&caller, &category, &subcategory, &parent, &conferenceURL, &conferenceNotes)
	if err != nil {
		return nil, err
	}
	idText := func(value sql.NullInt64) string {
		if !value.Valid || value.Int64 <= 0 {
			return ""
		}
		return strconv.FormatInt(value.Int64, 10)
	}
	return map[string]string{
		"summary": summary, "notes": notes, "severity": severity, "status": status, "escalation_level": escalation,
		"team_id": idText(team), "owner_user_id": idText(owner), "major": strconv.FormatBool(major), "status_note": statusNote,
		"caller_user_id": idText(caller), "category": category, "subcategory": subcategory, "parent_incident_id": idText(parent),
		"conference_url": conferenceURL, "conference_notes": conferenceNotes,
	}, nil
}

func incidentFieldArg(field, value string) any {
	switch incidentFieldSpecs[field].kind {
	case "id":
		if value == "" {
			return nil
		}
		id, _ := strconv.Atoi(value)
		return id
	case "flag":
		return value == "true"
	}
	return value
}

// writeIncidentFields saves the planned values. Column names come only from incidentFieldSpecs.
func writeIncidentFields(ctx context.Context, tx *sql.Tx, id int, next map[string]string) error {
	for _, target := range []struct {
		table, key string
		itsm       bool
	}{{"request_incidents", "id", false}, {"incident_itsm", "incident_id", true}} {
		sets := []string{"updated_at = CURRENT_TIMESTAMP"}
		args := []any{id}
		for field, value := range next {
			spec := incidentFieldSpecs[field]
			if spec.itsm != target.itsm {
				continue
			}
			args = append(args, incidentFieldArg(field, value))
			sets = append(sets, fmt.Sprintf("%s = $%d", spec.column, len(args)))
		}
		if target.itsm {
			if len(args) == 1 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO incident_itsm (incident_id) VALUES ($1) ON CONFLICT (incident_id) DO NOTHING`, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE "+target.table+" SET "+strings.Join(sets, ", ")+" WHERE "+target.key+" = $1", args...); err != nil {
			return err
		}
	}
	return nil
}

var errIncidentFieldsConflict = errors.New("someone else changed this incident")

// incidentAssignment holds the people rules read before the incident is locked.
type incidentAssignment struct {
	members map[string]map[string]bool // team id -> member ids
	reason  string
}

func loadIncidentAssignment(item requestIncident, changes map[string]incidentFieldChange) incidentAssignment {
	out := incidentAssignment{members: map[string]map[string]bool{}}
	teams := []string{}
	if item.TeamID != nil && *item.TeamID > 0 {
		teams = append(teams, strconv.Itoa(*item.TeamID))
	}
	if change, ok := changes["team_id"]; ok {
		if want := cleanIncidentField("team_id", change.To); want != "" {
			id, _ := strconv.Atoi(want)
			team, err := GetTeamByID(id)
			if err != nil || team == nil || (item.RequestID > 0 && strings.EqualFold(strings.TrimSpace(team.TeamType), "devops")) {
				out.reason = "Choose an assignment group from the list"
				return out
			}
			teams = append(teams, want)
		}
	}
	for _, key := range teams {
		id, _ := strconv.Atoi(key)
		members, err := GetTeamMembers(id)
		if err != nil {
			out.reason = "The people in that group could not be checked. Try again"
			return out
		}
		out.members[key] = map[string]bool{}
		for _, member := range members {
			out.members[key][strconv.Itoa(member.UserID)] = true
		}
	}
	return out
}

// applyIncidentAssignment keeps the owner inside the assignment group, as the edit page did.
func applyIncidentAssignment(current, next map[string]string, members map[string]map[string]bool) string {
	team := current["team_id"]
	teamValue, teamChanged := next["team_id"]
	if teamChanged {
		team = teamValue
	}
	if owner, changed := next["owner_user_id"]; changed && owner != "" {
		if team == "" {
			return "Choose an assignment group before an owner"
		}
		if !members[team][owner] {
			return "Choose an owner from the assignment group"
		}
	} else if teamChanged && !changed && current["owner_user_id"] != "" && !members[team][current["owner_user_id"]] {
		next["owner_user_id"] = ""
	}
	if _, changed := next["status"]; changed {
		summary, edited := next["summary"]
		if !edited {
			summary = current["summary"]
		}
		if strings.TrimSpace(summary) == "" {
			return "Add a summary before submitting this incident"
		}
	}
	if _, changed := next["category"]; changed {
		if _, set := next["subcategory"]; !set && current["subcategory"] != "" {
			next["subcategory"] = ""
		}
	}
	return ""
}

func saveIncidentFields(id int, changes map[string]incidentFieldChange, assignment incidentAssignment) (before, after map[string]string, conflicts []incidentFieldConflict, reason string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, nil, "", err
	}
	defer func() { _ = tx.Rollback() }()
	before, err = readIncidentFieldsForUpdate(ctx, tx, id)
	if err != nil {
		return nil, nil, nil, "", err
	}
	after, conflicts = planIncidentFields(before, changes)
	if len(conflicts) > 0 {
		return before, nil, conflicts, "", errIncidentFieldsConflict
	}
	if reason = applyIncidentAssignment(before, after, assignment.members); reason != "" {
		return before, nil, nil, reason, nil
	}
	if len(after) == 0 {
		return before, after, nil, "", nil
	}
	if err = writeIncidentFields(ctx, tx, id, after); err != nil {
		return before, nil, nil, "", err
	}
	return before, after, nil, "", tx.Commit()
}

func incidentFieldNames(before, after map[string]string) map[string]string {
	names := map[string]string{}
	people := []int{}
	for field := range after {
		for _, value := range []string{before[field], after[field]} {
			id, err := strconv.Atoi(value)
			if err != nil || id <= 0 {
				continue
			}
			switch field {
			case "owner_user_id", "caller_user_id":
				people = append(people, id)
			case "team_id":
				if team, err := GetTeamByID(id); err == nil && team != nil {
					names[field+":"+value] = team.Name
				}
			case "parent_incident_id":
				names[field+":"+value] = formatIncidentNumber(id)
			}
		}
	}
	for id, username := range oncallUserNames(people) {
		names["owner_user_id:"+strconv.Itoa(id)] = incidentPersonName(username)
		names["caller_user_id:"+strconv.Itoa(id)] = incidentPersonName(username)
	}
	return names
}

func handleIncidentFields(w http.ResponseWriter, r *http.Request, subject authzSubject, previous requestIncident) {
	if r.Method != http.MethodPatch {
		writeMethodNotAllowed(w, r, http.MethodPatch, http.MethodOptions)
		return
	}
	var body struct {
		Changes map[string]incidentFieldChange `json:"changes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil || len(body.Changes) == 0 {
		writeAPIError(w, r, http.StatusBadRequest, "Nothing to save", err)
		return
	}
	for field, change := range body.Changes {
		if reason := checkIncidentField(field, change.To); reason != "" {
			writeAPIError(w, r, http.StatusBadRequest, reason, nil)
			return
		}
	}
	if change, ok := body.Changes["parent_incident_id"]; ok {
		if want := cleanIncidentField("parent_incident_id", change.To); want != "" {
			parentID, _ := strconv.Atoi(want)
			parent, err := getRequestIncidentByID(parentID)
			if parentID == previous.ID || err != nil || parent == nil || !incidentInScope(subject, *parent, authzRead) {
				writeAPIError(w, r, http.StatusBadRequest, "Choose a parent incident from the list", nil)
				return
			}
		}
	}
	assignment := loadIncidentAssignment(previous, body.Changes)
	if assignment.reason != "" {
		writeAPIError(w, r, http.StatusBadRequest, assignment.reason, nil)
		return
	}
	before, after, conflicts, reason, err := saveIncidentFields(previous.ID, body.Changes, assignment)
	if errors.Is(err, errIncidentFieldsConflict) {
		item, _ := getRequestIncidentByID(previous.ID)
		_ = writeJSONResponse(w, http.StatusConflict, map[string]any{
			"status": "error", "error": "Someone else changed this while you were editing", "conflicts": conflicts, "incident": hydrateOneIncidentITSM(item),
		})
		return
	}
	if reason != "" {
		writeAPIError(w, r, http.StatusBadRequest, reason, nil)
		return
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The change could not be saved. Try again", err)
		return
	}
	item, err := getRequestIncidentByID(previous.ID)
	if err != nil || item == nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The change was saved, but the incident could not be reloaded", err)
		return
	}
	if len(after) > 0 {
		action := "request_incident_fields"
		if _, changed := after["status"]; changed {
			action = "request_incident_state"
		}
		AppendAuditLog(&subject.UserID, action, "request_incident", strconv.Itoa(previous.ID), describeIncidentFields(before, after, incidentFieldNames(before, after)))
		if after["major"] == "true" {
			// The flag is already saved, so only the person who turned it on sends the page.
			announce := *item
			announce.Major = false
			hydrated := hydrateOneIncidentITSM(item)
			if updated, majorErr := applyMajorIncidentMode(&announce, true, item.StatusNote, hydrated.ConferenceURL); majorErr == nil && updated != nil {
				item = updated
			}
		}
		_ = upsertIncidentITSM(item.ID, 0, 0, "", "", "", "", severityToITSMPriority(item.Severity), item.CreatedAt, item.Status)
		applyIncidentSLATransition(item.ID, item.Status)
		pageIncidentOwnersIfNewlyOpen(&previous, *item)
		go pushIncidentToExternalIRM(*item)
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "incident": hydrateOneIncidentITSM(item)})
}

// handleIncidentSilence mutes repeat alerts for a while.
func handleIncidentSilence(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r, http.MethodPost, http.MethodOptions)
		return
	}
	var body struct {
		Minutes int `json:"minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Minutes <= 0 || body.Minutes > 24*60 {
		writeAPIError(w, r, http.StatusBadRequest, "Silence for between 1 minute and 24 hours", err)
		return
	}
	if _, err := execContext(`UPDATE request_incidents SET silenced_until = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, id, time.Now().Add(time.Duration(body.Minutes)*time.Minute)); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The alert could not be silenced", err)
		return
	}
	AppendAuditLog(&userID, "request_incident_silence", "request_incident", strconv.Itoa(id), fmt.Sprintf("For %d minutes", body.Minutes))
	item, err := getRequestIncidentByID(id)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The alert was silenced, but the incident could not be reloaded", err)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "incident": hydrateOneIncidentITSM(item)})
}
