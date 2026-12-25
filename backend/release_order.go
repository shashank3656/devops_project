package main

import (
	"log"
	"sort"
	"strings"
)

// Environments go in one order everywhere. Two names for the same place share one entry.
var releaseOrderNames = [][]string{
	{"dev", "development"},
	{"test", "testing", "qa", "sit"},
	{"uat"},
	{"stage", "staging"},
	{"preprod", "pre-prod", "pre-production"},
	{"prod", "production"},
}

// defaultReleaseOrder is used when a project has no environments saved.
var defaultReleaseOrder = []string{"dev", "uat", "stage", "prod"}

func releaseRank(env string) int {
	name := strings.ToLower(strings.TrimSpace(env))
	for rank, names := range releaseOrderNames {
		for _, item := range names {
			if item == name {
				return rank
			}
		}
	}
	return -1
}

// environmentNames lists every name of one environment: production is prod.
func environmentNames(env string) []string {
	if rank := releaseRank(env); rank >= 0 {
		return releaseOrderNames[rank]
	}
	return []string{strings.ToLower(strings.TrimSpace(env))}
}

func sameEnvironment(a, b string) bool {
	return environmentNames(a)[0] == environmentNames(b)[0]
}

func isProductionEnvironment(env string) bool {
	return sameEnvironment(env, "prod")
}

// nextInOrder gives the environment after current, or "" when there is none.
// An environment with a name of its own is treated like dev: it is never a target.
func nextInOrder(environments []string, current string) string {
	if strings.TrimSpace(current) == "" {
		return ""
	}
	path := make([]string, 0, len(environments))
	for _, env := range environments {
		if releaseRank(env) >= 0 {
			path = append(path, strings.TrimSpace(env))
		}
	}
	if len(path) == 0 {
		path = defaultReleaseOrder
	}
	path = append([]string(nil), path...)
	sort.SliceStable(path, func(i, j int) bool { return releaseRank(path[i]) < releaseRank(path[j]) })
	from := releaseRank(current)
	for _, env := range path {
		if releaseRank(env) > max(from, 0) {
			return env
		}
	}
	return ""
}

var loadProjectEnvironments = func(projectID int) ([]string, error) {
	if DB == nil {
		return nil, nil
	}
	rows, err := DB.Query(`SELECT environment FROM project_environments WHERE project_id = $1`, projectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var env string
		if err := rows.Scan(&env); err != nil {
			return nil, err
		}
		out = append(out, env)
	}
	return out, rows.Err()
}

// releaseStep is the one rule for where a release goes next. Anything that acts on the answer uses it.
func releaseStep(projectID *int, current string) (string, error) {
	if projectID == nil || *projectID <= 0 {
		return nextInOrder(nil, current), nil
	}
	environments, err := loadProjectEnvironments(*projectID)
	if err != nil {
		return "", err
	}
	return nextInOrder(environments, current), nil
}

// nextReleaseEnvironment is releaseStep for pages that only show the answer.
func nextReleaseEnvironment(projectID *int, current string) string {
	next, err := releaseStep(projectID, current)
	if err != nil {
		log.Printf("release order: project environments could not be read: %v", err)
		return nextInOrder(nil, current)
	}
	return next
}

// setNextEnvironments fills in a list, reading each project once.
func setNextEnvironments(items []promotionCenterItem) {
	orders := map[int][]string{}
	for index := range items {
		var environments []string
		if id := items[index].ProjectID; id != nil && *id > 0 {
			known, seen := orders[*id]
			if !seen {
				var err error
				if known, err = loadProjectEnvironments(*id); err != nil {
					log.Printf("release order: project environments could not be read: %v", err)
				}
				orders[*id] = known
			}
			environments = known
		}
		items[index].NextEnvironment = nextInOrder(environments, items[index].Environment)
	}
}
