package main

import (
	"errors"
	"strings"
	"testing"
)

const practiceDeploy = `# The shop
apiVersion: apps/v1
kind: Deployment
metadata:
  name: checkout   # the name
  labels: {app: checkout}
spec:
  template:
    spec:
      containers:
      - name: proxy
        image: envoy:1
        resources:
          limits:
            memory: 256Mi
      - name: app
        image: "shop/checkout:4"  # keep
        resources:
          requests:
            memory: 128Mi
          limits:
            memory: 256Mi   # small
            cpu: "1"
---
apiVersion: v1
kind: Service
metadata:
  name: checkout
spec:
  ports: []
`

func to(value string) func(string) (string, error) {
	return func(string) (string, error) { return value, nil }
}

func TestOnlyOneValueOfAContainerChanges(t *testing.T) {
	got, err := changeContainerValue(practiceDeploy, "checkout", "app", []string{"resources", "limits", "memory"}, to("384Mi"))
	if err != nil {
		t.Fatal(err)
	}
	lines := changedLines("d.yaml", practiceDeploy, got)
	if len(lines) != 1 || lines[0].Before != "            memory: 256Mi   # small" || lines[0].After != "            memory: 384Mi   # small" {
		t.Errorf("%+v", lines)
	}
	got, err = changeContainerValue(practiceDeploy, "checkout", "app", []string{"image"}, to("shop/checkout:3"))
	if err != nil || !strings.Contains(got, `image: "shop/checkout:3"  # keep`) || !strings.Contains(got, "envoy:1") {
		t.Errorf("%v\n%s", err, got)
	}
}

func TestUnsafeYAMLIsLeftAlone(t *testing.T) {
	memory := []string{"resources", "limits", "memory"}
	for name, one := range map[string]struct {
		text string
		here bool
	}{
		"another workload":   {strings.ReplaceAll(practiceDeploy, "checkout", "cart"), false},
		"a template":         {strings.Replace(practiceDeploy, "256Mi   #", "{{ .Values.memory }} #", 1), true},
		"an anchor":          {strings.Replace(practiceDeploy, "256Mi   #", "&m 256Mi #", 1), true},
		"no limit":           {strings.Replace(practiceDeploy, "limits:\n            memory: 256Mi   # small", "limits:", 1), true},
		"the same key twice": {strings.Replace(practiceDeploy, "256Mi   # small", "256Mi\n            memory: 1Gi", 1), true},
		"two of the same":    {practiceDeploy + "---\n" + practiceDeploy, true},
	} {
		got, err := changeContainerValue(one.text, "checkout", "app", memory, to("384Mi"))
		if err == nil || got != "" || errors.Is(err, errNotHere) == one.here {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := changeContainerValue(practiceDeploy, "checkout", "app", memory, to("1\nprivileged: true")); err == nil {
		t.Error("a value may not bring new lines")
	}
}

const practiceTerraform = `# resource "aws_instance" "web" {
resource "aws_instance" "web" {
  ami           = "ami-1"
  instance_type = "t3.small" # enough
  user_data = <<-EOT
    instance_type = "no"
  EOT
  root_block_device {
    instance_type = "inner"
  }
}

resource "aws_ebs_volume" "data" {
  size = 100
  type = "gp2"
}

resource "aws_instance" "many" {
  count         = 3
  instance_type = "t3.small"
}

resource "aws_instance" "set" {
  instance_type = var.size
}
`

func TestTerraformValues(t *testing.T) {
	got, err := changeTerraformValues(practiceTerraform, "aws_instance.web", []valueChange{{"instance_type", "t3.small", "t3.large"}})
	if err != nil {
		t.Fatal(err)
	}
	if lines := changedLines("a.tf", practiceTerraform, got); len(lines) != 1 || lines[0].Line != 4 || lines[0].After != `  instance_type = "t3.large" # enough` {
		t.Errorf("%+v", lines)
	}
	got, err = changeTerraformValues(practiceTerraform, "aws_ebs_volume.data", []valueChange{{"type", "gp2", "gp3"}, {"size", "100", "200"}})
	if err != nil || !strings.Contains(got, "size = 200\n  type = \"gp3\"") {
		t.Errorf("%v\n%s", err, got)
	}
	for address, words := range map[string]string{"aws_instance.many": "several copies", "aws_instance.set": "variable", "aws_instance.other": "not in this file", "module.a.aws_instance.web": "module", "aws_instance.web[0]": "module"} {
		if _, err := changeTerraformValues(practiceTerraform+"# other", address, []valueChange{{"instance_type", "t3.small", "t3.large"}}); err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: %v", address, err)
		}
	}
	if _, err := changeTerraformValues(practiceTerraform, "aws_instance.web", []valueChange{{"instance_type", "t3.micro", "t3.large"}}); err == nil || !strings.Contains(err.Error(), "Compare again") {
		t.Errorf("the code changed since: %v", err)
	}
}

func TestBuildFilesAreNeverChanged(t *testing.T) {
	for file, want := range map[string]bool{"k8s/app.yaml": true, ".github/workflows/deploy.yaml": false, "a/.hidden/x.yml": false, "../x.yaml": false, "/x.yaml": false, "main.tf": false} {
		if codeFileAllowed(helperCrash, file) != want {
			t.Error(file)
		}
	}
	if !codeFileAllowed(helperTerraform, "infra/main.tf") || !codeFileAllowed(helperPackage, "web/package.json") || codeFileAllowed("other", "a.yaml") || codeFileAllowed(helperPackage, "web/index.js") {
		t.Error("each kind has its own files")
	}
}
