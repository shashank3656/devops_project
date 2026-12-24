package main

import (
	"strings"
	"testing"
)

func assistantScopeCatalog() groundedCatalog {
	mine, other := 10, 11
	owner, linked := 7, 21
	return groundedCatalog{
		Changes: []changeRequestRecord{
			{ID: 20, ProjectID: &mine, Title: "checkout mine", Environment: "dev"},
			{ID: 21, ProjectID: &other, Title: "checkout other", Environment: "dev", PreviousSHA: "secretsha"},
			{ID: 22, Title: "checkout without a project"},
			{ID: 23, ProjectID: &mine, Title: "checkout prod", Environment: "prod"},
		},
		Incidents: []requestIncident{
			{ID: 30, ProjectID: &mine, Summary: "checkout mine", Environment: "dev", SuspectedChangeID: &linked},
			{ID: 31, ProjectID: &other, Summary: "checkout other", Notes: "private notes", Environment: "dev"},
			{ID: 32, Summary: "checkout owned", OwnerUserID: &owner},
			{ID: 33, Summary: "checkout without a project"},
		},
		Runbooks: []projectRunbook{
			{ID: 40, ProjectID: mine, Title: "checkout mine"},
			{ID: 41, ProjectID: other, Title: "checkout other"},
		},
		linkedChange: func(id int) *changeRequestRecord {
			return &changeRequestRecord{ID: id, ProjectID: &other, Environment: "dev", PreviousSHA: "secretsha"}
		},
	}
}

func assistantScopeIDs(sources []groundedSource) map[int]bool {
	out := map[int]bool{}
	for _, source := range sources {
		out[source.ID] = true
	}
	return out
}

func assistantOneProjectSubject() authzSubject {
	return authzSubject{UserID: 7, OrganizationID: pilotOrganizationID, Grants: []projectGrant{{
		OrganizationID: pilotOrganizationID, ProjectID: 10, Role: "viewer", Environments: []string{"dev"},
	}}}
}

func TestAssistantOneProjectSeesOnlyItsRecords(t *testing.T) {
	sources := rankGroundedSources("checkout", assistantScopeCatalog(), assistantOneProjectSubject())
	got := assistantScopeIDs(sources)
	for _, id := range []int{20, 30, 32, 40} {
		if !got[id] {
			t.Errorf("record %d should be visible", id)
		}
	}
	if len(got) != 4 {
		t.Fatalf("visible records = %v", got)
	}
	answer := buildGroundedAnswer("checkout", sources)
	if strings.Contains(answer.Reply, "private notes") || strings.Contains(answer.Reply, "secretsha") || answer.Rollback != nil {
		t.Fatalf("answer used a record outside the project: %+v", answer)
	}
}

func TestAssistantNamingAHiddenRecordFindsNothing(t *testing.T) {
	sources := rankGroundedSources("CHG0000021 INC0000031", assistantScopeCatalog(), assistantOneProjectSubject())
	if len(sources) != 0 {
		t.Fatalf("hidden records returned: %+v", sources)
	}
}

func TestAssistantNoProjectsSeesNoProjectRecords(t *testing.T) {
	subject := authzSubject{UserID: 8, OrganizationID: pilotOrganizationID}
	if got := rankGroundedSources("checkout", assistantScopeCatalog(), subject); len(got) != 0 {
		t.Fatalf("no grants must return nothing: %+v", got)
	}
}

func TestAssistantRevokedGrantHidesRunbook(t *testing.T) {
	subject := assistantOneProjectSubject()
	subject.Grants[0].Revoked = true
	if runbookInScope(subject, projectRunbook{ID: 40, ProjectID: 10}) {
		t.Fatal("a revoked grant must not read runbooks")
	}
}

func TestAssistantAdminSeesEveryProject(t *testing.T) {
	catalog := assistantScopeCatalog()
	catalog.Runbooks = nil
	catalog.Changes = catalog.Changes[:3]
	catalog.Incidents = catalog.Incidents[:3]
	if got := assistantScopeIDs(rankGroundedSources("checkout", catalog, portalAdminSubject(1))); len(got) != 6 {
		t.Fatalf("admin records = %v", got)
	}
}

func TestAssistantUnknownCallerGetsNoRecords(t *testing.T) {
	sources := evalSources(authzSubject{})
	evidence := gatherAssistantEvidence(assistantQuestion{Question: "checkout", Record: &assistantRef{Kind: "incident", ID: 30}}, sources)
	if len(evidence.Facts) != 0 || !evidence.Hidden {
		t.Fatalf("a caller with no grants got %+v", evidence.Facts)
	}
}
