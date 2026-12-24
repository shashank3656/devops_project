package main

import "testing"

func TestCitationLinksOpenTheCitedRecord(t *testing.T) {
	cases := []struct {
		kind, number, want string
	}{
		{"change", "CHG0000012", "/changes/12"},
		{"incident", "INC0000012", "/incidents/12"},
		{"runbook", "", "/runbooks/12/edit"},
		{"cost_calculation", "CALC-COST-AB12", "/cost/optimization?calc=CALC-COST-AB12"},
	}
	for _, tc := range cases {
		if got := citationHRef(tc.kind, 12, tc.number); got != tc.want {
			t.Errorf("%s link = %s, want %s", tc.kind, got, tc.want)
		}
	}
}
