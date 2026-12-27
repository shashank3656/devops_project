package main

import "strconv"

// An attack route joins problems that are harmless alone but not together. It is a possibility from fixed rules,
// never proof. Fixing any one step breaks the route.

type routeStep struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Place string `json:"place"`
	Why   string `json:"why"`
}

type attackRoute struct {
	App   string      `json:"app"`
	Steps []routeStep `json:"steps"`
	Words string      `json:"words"`
}

const mostRoutes = 5

// findRoutes expects ranked problems, so each step is the worst one of its kind.
func findRoutes(items []problemView) []attackRoute {
	type app struct {
		name              string
		door, inside, key *problemView
	}
	apps, order := map[string]*app{}, []string{}
	for i := range items {
		p := &items[i]
		if p.Status == vulnLifeFixed || p.Status == vulnLifeFalsePos || p.Status == vulnLifeAccepted || p.State == "likely_false" || p.DevOnly || severityOrder[p.Severity] < 3 || p.ProjectID <= 0 {
			continue
		}
		key := strconv.Itoa(p.ProjectID) + "|" + p.Service
		if p.Service == "" {
			key += "|" // Without a service only the project is known.
		}
		a := apps[key]
		if a == nil {
			a = &app{name: firstNonEmpty(p.Service, p.Place)}
			apps[key], order = a, append(order, key)
		}
		slot := &a.inside
		switch {
		case p.Part == "secret":
			slot = &a.key
		case p.Internet == "yes":
			slot = &a.door
		}
		if *slot == nil {
			*slot = p
		}
	}
	out := []attackRoute{}
	for _, key := range order {
		a := apps[key]
		if a.door == nil || (a.inside == nil && a.key == nil) || len(out) >= mostRoutes {
			continue
		}
		step := func(p *problemView, why string) routeStep {
			return routeStep{p.ID, p.Title, p.Place, why}
		}
		route := attackRoute{App: a.name, Steps: []routeStep{step(a.door, "It can be reached from the internet.")}, Words: "Someone could come in through the first problem"}
		if a.inside != nil {
			route.Steps = append(route.Steps, step(a.inside, "It is behind the first problem."))
			route.Words += ", use the second one to get further"
		}
		if a.key != nil {
			route.Steps = append(route.Steps, step(a.key, "A saved key opens other systems."))
			route.Words += ", and take a saved key to other systems"
		}
		route.Words += ". This is possible, not proven. Fixing one step breaks the route."
		out = append(out, route)
	}
	return out
}
