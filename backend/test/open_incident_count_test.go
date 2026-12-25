package main

import "testing"

func TestCountOpenIncidents(t *testing.T) {
	items := []requestIncident{}
	for _, status := range []string{"new", "in_progress", "on_hold", "open", "draft", "resolved", "closed", "cancelled"} {
		items = append(items, requestIncident{Status: status})
	}
	if got := countOpenIncidents(items); got != 4 {
		t.Errorf("%d open, want 4", got)
	}
}
