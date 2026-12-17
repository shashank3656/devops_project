package main

import "testing"

func TestSplitGluedEnvironmentName(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"dev", []string{"dev"}},
		{"prod", []string{"prod"}},
		{"production", []string{"prod"}},
		{"devprod", []string{"dev", "prod"}},
		{"devuat", []string{"dev", "uat"}},
		{"uatprod", []string{"uat", "prod"}},
		{"developmentproduction", []string{"dev", "prod"}},
		{"stagingprod", []string{"uat", "prod"}},
		{"custom-env", nil},
		{"", nil},
	}
	for _, tc := range cases {
		got := splitGluedEnvironmentName(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("%q: got %#v want %#v", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%q: got %#v want %#v", tc.in, got, tc.want)
			}
		}
	}
}

func TestValidateSingleEnvironmentRejectsGlued(t *testing.T) {
	if _, err := validateSingleEnvironment("devprod"); err == nil {
		t.Fatal("expected glued env to be rejected")
	}
	got, err := validateSingleEnvironment("dev")
	if err != nil || got != "dev" {
		t.Fatalf("got %q err=%v", got, err)
	}
}

func TestExpandProjectEnvironments(t *testing.T) {
	got := expandProjectEnvironments([]string{"devprod", "uat", "DEV"})
	want := []string{"dev", "prod", "uat"}
	if len(got) != len(want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %#v want %#v", got, want)
		}
	}
}
