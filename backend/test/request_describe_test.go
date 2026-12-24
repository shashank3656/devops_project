package main

import (
	"strings"
	"testing"
	"time"
)

var describeNow = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

func describeProjects() []ProjectCatalog {
	return []ProjectCatalog{
		{ID: 1, Name: "Orders", Code: "ORD", Environments: []string{"dev", "prod"}, Clouds: []string{"aws"}},
		{ID: 2, Name: "Search", Code: "SRCH", Environments: []string{"dev"}, Clouds: []string{"aws", "gcp"}, Services: []ProjectServiceOption{{Cloud: "aws", Service: "sqs"}}},
	}
}

func asked(out describedRequest) string {
	ids := []string{}
	for _, question := range out.Questions {
		ids = append(ids, question.ID)
	}
	return strings.Join(ids, " ")
}

func TestDescribeRequest(t *testing.T) {
	for _, test := range []struct {
		text  string
		scope int
		want  map[string]string
		asks  string
	}{
		{"We need a Postgres database for customer invoices in production for Orders, by 12 January", 0,
			map[string]string{"template": "database", "project": "1", "env": "prod", "cloud": "aws", "service": "rds", "engine": "postgres", "purpose": "customer invoices", "priority": "medium", "due": "2027-01-12"}, ""},
		{"somewhere to store product photos, urgent", 1, map[string]string{"template": "storage-bucket", "service": "s3", "purpose": "product photos", "priority": "high"}, "env region"},
		{"A database, but not in production", 1, map[string]string{"template": "database"}, "env engine purpose"},
		{"A redis cache for search on aws in dev", 0, map[string]string{"template": "", "project": "2", "env": "dev", "cloud": "aws"}, "service"},
		{"A database in staging for Orders", 0, map[string]string{"env": ""}, "env engine purpose"},
		{"A MySQL or Postgres database in dev for Orders", 0, map[string]string{"engine": ""}, "engine purpose"},
		{"Onboard our service github.com/acme/shop on Node 22 to dev, ORD", 0, map[string]string{"template": "application-onboarding", "repository": "github.com/acme/shop", "runtime": "Node 22", "project": "1"}, "service"},
		{"A database by Friday in dev", 1, map[string]string{"due": ""}, "engine purpose due"},
	} {
		out, _ := describeRequest(test.text, describeProjects(), test.scope, describeNow)
		for id, want := range test.want {
			if got := out.value(id); got != want {
				t.Errorf("%q: %s = %q, want %q", test.text, id, got, want)
			}
		}
		if got := asked(out); got != test.asks {
			t.Errorf("%q asked about %q, want %q", test.text, got, test.asks)
		}
		for _, field := range out.Fields {
			if field.From != fromText && field.From != fromTemplate && field.From != fromPolicy || field.Why == "" {
				t.Errorf("%q: no source for %+v", test.text, field)
			}
		}
	}
}

func TestDescribeWithoutAMatchOrWithTwo(t *testing.T) {
	if out, intent := describeRequest("Please make everything faster", describeProjects(), 1, describeNow); intent != nil || out.Matched || len(out.Fields) != 0 {
		t.Errorf("guessed %+v", out)
	}
	if out, intent := describeRequest("a redis cache and a database", describeProjects(), 1, describeNow); intent != nil || out.Matched || asked(out) != "template" {
		t.Errorf("two needs became %+v", out)
	}
}

func TestDescribeBlocksSecrets(t *testing.T) {
	for text, want := range map[string]bool{
		"the password is hunter2":                   true,
		"use api_key=abc123":                        true,
		"postgres://admin:letmein@db.internal/shop": true,
		"-----BEGIN RSA PRIVATE KEY-----":           true,
		"token: ghp_abcdefghijklmnopqrstuvwxyz0123": true,
		"a database to store password hashes":       false,
		"a bucket for access logs":                  false,
	} {
		if holdsSecret(text) != want {
			t.Errorf("%q: want blocked = %v", text, want)
		}
	}
}

func TestDescribeModelCannotInventValues(t *testing.T) {
	text := "A database where we save the parcel labels, for the live shop"
	projects := describeProjects()
	projects[0].Environments = []string{"dev", "blue"}
	out, intent := describeRequest(text, projects, 1, describeNow)
	if intent == nil || !strings.Contains(asked(out), "env") {
		t.Fatalf("%+v", out)
	}
	reply := func(raw string) assistantModel {
		return func(_, content string) (string, string) {
			if strings.Contains(content, "Orders") {
				t.Error("more than the text and the open fields was sent")
			}
			return raw, assistantOutcomeAnswered
		}
	}
	outcome := describeWithModel(&out, text, *intent, &projects[0], reply(`{"values":{"env":"prod","engine":"Oracle","purpose":"parcel labels","template":"iam","service":"root"}}`))
	if outcome != assistantOutcomeAnswered || out.value("purpose") == "" || out.value("env") != "" || out.value("engine") != "" || out.value("template") != "database" {
		t.Errorf("%s: %+v", outcome, out.Fields)
	}
	if outcome := describeWithModel(&out, text, *intent, &projects[0], reply(`not json`)); outcome != assistantOutcomeUncited {
		t.Errorf("a broken reply gave %s", outcome)
	}
}

func TestDescribeKeepsANamedEnvironmentWhenTheProjectIsUnknown(t *testing.T) {
	out, _ := describeRequest("a postgres database for invoices in dev", describeProjects(), 0, describeNow)
	if !strings.Contains(out.Questions[0].Text, "environment or cloud you named") {
		t.Fatalf("the named environment is dropped silently: %+v", out.Questions)
	}
	out, _ = describeRequest("a postgres database for invoices", describeProjects(), 0, describeNow)
	if out.Questions[0].Text != "Which project is this for?" {
		t.Fatalf("asked %+v", out.Questions)
	}
}
