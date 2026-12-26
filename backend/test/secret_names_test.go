package main

import "testing"

// These lines come from a check of our own site. They hold names of settings, not keys.
func TestNamesOfSettingsAreNotKeys(t *testing.T) {
	for _, text := range []string{
		`"private"===$?"PRIVATE_SAMPLE_SECRET":"datadog"===$?"DATADOG_API_KEY":"prometheus"===$?"PROMETHEUS_TOKEN":"GRAFANA_TOKEN"`,
		`const token = "GRAFANA_ACCESS_TOKEN"`,
	} {
		if found := findSecrets(text); len(found) != 0 {
			t.Errorf("%s: %+v", text, found)
		}
	}
	for _, text := range []string{
		`{"password":"correct-horse-battery"}`,
		`ok?"api_key":"k9f3Qz81LmXw27"`,
		`DB_PASSWORD: "Winter_Sun_2031"`,
	} {
		if len(findSecrets(text)) != 1 {
			t.Errorf("a real key was missed: %s", text)
		}
	}
}
