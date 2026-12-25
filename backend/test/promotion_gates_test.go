package main

import "testing"

func TestProjectListsEnvironmentMatchesTheGates(t *testing.T) {
	project := ProjectCatalog{Environments: []string{"dev", " UAT ", ""}}
	engine := buildDeploymentGatePolicyEngine(ProjectCatalog{Environments: []string{"dev", " UAT ", ""}}, nil, nil, nil, nil)
	for _, environment := range []string{"dev", "uat", "UAT", "stage", "prod", ""} {
		hasGate := findDeploymentGateEnvironment(engine, environment) != nil
		if got := projectListsEnvironment(project, environment); got != hasGate {
			t.Errorf("%q: lists it = %v, has a gate = %v", environment, got, hasGate)
		}
	}
}
