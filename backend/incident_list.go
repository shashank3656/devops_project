package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// listIncidentsForRequest reads the incidents a list page asked for. With closed=<number> it returns every open
// incident and only that many of the newest closed ones, with the number of closed incidents there are in all.
func listIncidentsForRequest(r *http.Request) ([]requestIncident, int, error) {
	args := []any{}
	where := []string{"TRUE"}
	add := func(condition string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}
	if status := strings.TrimSpace(r.URL.Query().Get("status")); status != "" {
		add("i.status = $%d", status)
	}
	if projectID := parsePositiveQueryID(r, "project_id"); projectID > 0 {
		add("i.project_id = $%d", projectID)
	}
	condition := strings.Join(where, " AND ")
	closed, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("closed")))
	if err != nil || closed < 0 || DB == nil {
		items, err := findIncidents(condition, args...)
		return items, 0, err
	}
	total := 0
	if err := queryRowContext(`SELECT COUNT(*) FROM request_incidents i WHERE `+condition+` AND `+incidentIsClosedSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, min(closed, 5000))
	items, err := findIncidents(condition+fmt.Sprintf(` AND (NOT (%s) OR i.id IN (
		SELECT i.id FROM request_incidents i WHERE %s AND %s ORDER BY i.updated_at DESC, i.id DESC LIMIT $%d))`,
		incidentIsClosedSQL, condition, incidentIsClosedSQL, len(args)), args...)
	return items, total, err
}
