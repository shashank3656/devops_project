package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type checkSchedule struct {
	ID          int       `json:"id"`
	RepoID      int       `json:"repo_id"`
	TargetID    int       `json:"target_id"`
	Place       string    `json:"place"`
	Kind        string    `json:"kind"`
	Level       string    `json:"level"`
	EveryDays   int       `json:"every_days"`
	NextAt      time.Time `json:"next_at"`
	LastProblem string    `json:"last_problem"`
	CreatedBy   int       `json:"-"`
}

func listCheckSchedules(where string, args ...any) ([]checkSchedule, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT s.id, s.repo_id, COALESCE(s.target_id,0), CASE WHEN r.provider = 'web' THEN r.name ELSE r.owner || '/' || r.name END, s.kind, s.level, s.every_days, s.next_at, s.last_problem, s.created_by FROM check_schedules s JOIN vuln_repositories r ON r.id = s.repo_id WHERE TRUE `+where+` ORDER BY s.next_at LIMIT 300`, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []checkSchedule{}
	for rows.Next() {
		var s checkSchedule
		if err := rows.Scan(&s.ID, &s.RepoID, &s.TargetID, &s.Place, &s.Kind, &s.Level, &s.EveryDays, &s.NextAt, &s.LastProblem, &s.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// checkSchedulesHandler: GET and POST /schedules, DELETE /schedules/{id}. A schedule repeats a check that already ran.
func checkSchedulesHandler(w http.ResponseWriter, r *http.Request, userID int, item string) {
	seeAll, ids, err := visibleServiceProjectIDs(userID)
	if err != nil {
		writeCheckProblem(w, r, err)
		return
	}
	where, args := vulnProjectFilter(seeAll, ids, "r.project_id", nil)
	if r.Method != http.MethodGet {
		if _, ok := requireDevopsManager(w, r); !ok {
			return
		}
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var body struct {
			CheckID   int `json:"check_id"`
			EveryDays int `json:"every_days"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || !slices.Contains([]int{1, 7, 30}, body.EveryDays) {
			writeAPIError(w, r, http.StatusBadRequest, "Choose every day, every week or every month.", nil)
			return
		}
		check, err := loadAppCheck(userID, body.CheckID)
		if err != nil {
			writeAPIError(w, r, http.StatusNotFound, "This check was not found.", nil)
			return
		}
		if check.Level == checkProduction {
			writeAPIError(w, r, http.StatusConflict, "A production test needs approvals each time, so it can't repeat by itself.", nil)
			return
		}
		if _, err := execContext(`INSERT INTO check_schedules (repo_id, target_id, kind, level, every_days, next_at, created_by) VALUES ($1,$2,$3,$4,$5,CURRENT_TIMESTAMP + $5 * INTERVAL '1 day',$6)
			ON CONFLICT (repo_id, kind) DO UPDATE SET level=$4, every_days=$5, next_at=EXCLUDED.next_at, created_by=$6, last_problem=''`, check.RepoID, nullIfZero(check.TargetID), check.Kind, check.Level, body.EveryDays, userID); err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		AppendAuditLog(&userID, "check_schedule_saved", "app_check", strconv.Itoa(check.ID), fmt.Sprintf("every_days=%d", body.EveryDays))
	case http.MethodDelete:
		id, _ := strconv.Atoi(item)
		found, err := listCheckSchedules(where+fmt.Sprintf(" AND s.id = $%d", len(args)+1), append(slices.Clone(args), id)...)
		if err != nil || len(found) != 1 {
			writeAPIError(w, r, http.StatusNotFound, "This schedule was not found.", nil)
			return
		}
		if _, err := execContext(`DELETE FROM check_schedules WHERE id = $1`, id); err != nil {
			writeCheckProblem(w, r, err)
			return
		}
	default:
		writeMethodNotAllowed(w, r)
		return
	}
	items, err := listCheckSchedules(where, args...)
	if err != nil {
		writeCheckProblem(w, r, err)
		return
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "schedules": items})
}

// startDueChecks starts repeated checks in the name of the person who set them up, with the same rules.
func startDueChecks() {
	due, err := listCheckSchedules(" AND s.next_at <= CURRENT_TIMESTAMP")
	if err != nil {
		log.Printf("[Checks] repeated checks could not be read: %v", err)
		return
	}
	for _, s := range due {
		result, err := execContext(`UPDATE check_schedules SET next_at = CURRENT_TIMESTAMP + every_days * INTERVAL '1 day' WHERE id = $1 AND next_at <= CURRENT_TIMESTAMP`, s.ID)
		if err != nil {
			continue
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			continue // another copy of the API took it
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		_, err = startAppCheck(ctx, s.CreatedBy, checkRequest{Kind: s.Kind, RepoID: s.RepoID, TargetID: s.TargetID, Active: s.Level != checkRead, Confirmed: true}, "schedule")
		cancel()
		problem := ""
		if err != nil {
			problem = "The last repeated check did not start. " + err.Error()
		}
		saveOrLog("The result of a repeated check", `UPDATE check_schedules SET last_problem = $2 WHERE id = $1`, s.ID, problem)
	}
}

// ---- API file ----

type apiFileView struct {
	TargetID int               `json:"target_id"`
	Base     string            `json:"base"`
	First    int               `json:"first_secret_id"`
	Second   int               `json:"second_secret_id"`
	Samples  map[string]string `json:"samples"`
	Calls    []apiCallView     `json:"operations"`
}

type apiCallView struct {
	Method string   `json:"method"`
	Path   string   `json:"path"`
	Needs  []string `json:"needs"` // names without a sample value
}

// apiFileHandler: GET and PUT /api/devops/check-targets/{id}/api-file.
func apiFileHandler(w http.ResponseWriter, r *http.Request, userID int, t checkTarget) {
	if r.Method == http.MethodPut {
		var body struct {
			Description string            `json:"description"`
			Base        string            `json:"base"`
			First       int               `json:"first_secret_id"`
			Second      int               `json:"second_secret_id"`
			Samples     map[string]string `json:"samples"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
			return
		}
		if body.Description == "" { // The file stays, and the other fields change.
			if err := queryRowContext(`SELECT description FROM check_api_files WHERE target_id = $1`, t.ID).Scan(&body.Description); err != nil {
				writeAPIError(w, r, http.StatusBadRequest, "Choose an API file.", nil)
				return
			}
		}
		if _, _, err := readAPIDescription(body.Description); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
			return
		}
		base, host, err := cleanTargetAddress(firstNonEmpty(body.Base, t.Address))
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
			return
		}
		if host != t.Host && !slices.Contains(t.Hosts, host) {
			writeAPIError(w, r, http.StatusBadRequest, "The API must be on "+t.Host+" or on a host in the limits of this site.", nil)
			return
		}
		for _, secret := range []int{body.First, body.Second} {
			n := 0
			if secret > 0 && (queryRowContext(`SELECT COUNT(*) FROM saved_secrets WHERE id = $1 AND project_id = $2`, secret, t.ProjectID).Scan(&n) != nil || n == 0) {
				writeAPIError(w, r, http.StatusBadRequest, "Choose saved keys of the same project.", nil)
				return
			}
		}
		if body.Samples == nil {
			body.Samples = map[string]string{}
		}
		samples, err := json.Marshal(body.Samples)
		if err == nil {
			_, err = execContext(`INSERT INTO check_api_files (target_id, description, base, first_secret_id, second_secret_id, samples_json, updated_by) VALUES ($1,$2,$3,$4,$5,$6,$7)
				ON CONFLICT (target_id) DO UPDATE SET description=$2, base=$3, first_secret_id=$4, second_secret_id=$5, samples_json=$6, updated_by=$7, updated_at=CURRENT_TIMESTAMP`, t.ID, body.Description, base, nullIfZero(body.First), nullIfZero(body.Second), string(samples), userID)
		}
		if err != nil {
			writeCheckProblem(w, r, err)
			return
		}
		noteCheckRule(t.ID, t.ProjectID, userID, "change API file", "allowed", "")
	} else if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	view, description, samples := apiFileView{TargetID: t.ID, Samples: map[string]string{}, Calls: []apiCallView{}}, "", ""
	if err := queryRowContext(`SELECT description, base, COALESCE(first_secret_id,0), COALESCE(second_secret_id,0), samples_json FROM check_api_files WHERE target_id = $1`, t.ID).Scan(&description, &view.Base, &view.First, &view.Second, &samples); err != nil {
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "file": nil})
		return
	}
	operations, _, err := readAPIDescription(description)
	if err = errors.Join(err, json.Unmarshal([]byte(samples), &view.Samples)); err != nil {
		writeCheckProblem(w, r, err)
		return
	}
	for _, o := range operations {
		call := apiCallView{o.Method, o.Path, []string{}}
		names := []string{}
		for _, m := range pathNamePattern.FindAllStringSubmatch(o.Path, -1) {
			names = append(names, m[1])
		}
		for _, p := range o.Parameters {
			if p.In == "query" && p.Required {
				names = append(names, p.Name)
			}
		}
		for _, name := range names {
			if o.Method == http.MethodGet && view.Samples[name] == "" && !slices.ContainsFunc(o.Parameters, func(p apiParameter) bool { return p.Name == name && p.Example != "" }) {
				call.Needs = append(call.Needs, name)
			}
		}
		view.Calls = append(view.Calls, call)
	}
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "file": view})
}

// loadAPICheck opens the two test sign-ins for one run. Each use is recorded.
func loadAPICheck(t checkTarget, userID int, active bool) (*apiCheck, error) {
	out := &apiCheck{Active: active, Samples: map[string]string{}}
	first, second, samples := 0, 0, ""
	if err := queryRowContext(`SELECT description, base, COALESCE(first_secret_id,0), COALESCE(second_secret_id,0), samples_json FROM check_api_files WHERE target_id = $1`, t.ID).Scan(&out.Description, &out.Base, &first, &second, &samples); err != nil {
		return nil, errors.New("The API file was not found.")
	}
	if err := json.Unmarshal([]byte(samples), &out.Samples); err != nil {
		return nil, errors.New("The sample values are damaged. Save them again.")
	}
	if !active {
		return out, nil
	}
	for _, item := range []struct {
		id  int
		out *string
	}{{first, &out.First}, {second, &out.Second}} {
		if item.id == 0 {
			continue
		}
		value, err := useSecret(item.id, t.ProjectID, userID, "API check of "+t.Host)
		if err != nil {
			return nil, fmt.Errorf("A saved test sign-in can't be used: %w", err)
		}
		if !strings.Contains(value, " ") {
			value = "Bearer " + value
		}
		*item.out = value
	}
	return out, nil
}
