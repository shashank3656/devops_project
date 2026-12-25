package main

import "testing"

func TestNormalizeAPIKeyScopes(t *testing.T) {
	for given, want := range map[string]string{
		"request:create,history:read":   "request:create,history:read",
		" history:read , history:read,": "history:read",
		"Request:Create":                "request:create",
	} {
		if got, err := normalizeAPIKeyScopes(given); err != nil || got != want {
			t.Errorf("%q became %q, %v", given, got, err)
		}
	}
	for _, given := range []string{"history:raed", "request:create,admin", " , "} {
		if got, err := normalizeAPIKeyScopes(given); err == nil {
			t.Errorf("%q was accepted as %q", given, got)
		}
	}
}
