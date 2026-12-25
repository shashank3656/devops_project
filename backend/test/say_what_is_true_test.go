package main

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClusterActionsSayNothingWasSent(t *testing.T) {
	for action, want := range map[string]string{
		"restart": "kubectl rollout restart deployment/api -n shop",
		"scale":   "kubectl scale deployment/api -n shop --replicas=3",
		"resume":  "kubectl rollout resume deployment/api -n shop",
	} {
		if got := k8sWorkloadCommand(action, "shop", "api", 3); got != want {
			t.Errorf("%s gives %q", action, got)
		}
		if words := humanizeK8sAction("k8s_workload_"+action+"_asked", "api", nil); !strings.Contains(words, "Nothing was sent") {
			t.Errorf("the audit line for %s says %q", action, words)
		}
	}
}

func useAccessRemoval(t *testing.T, id string, roles ...string) *[]string {
	t.Helper()
	start, read, tell := iamStartRemoval, iamReadRemovalSource, iamTellOwners
	cloudAccess.mu.Lock()
	grants := cloudAccess.grants
	cloudAccess.byID[id] = &iamRequest{ID: id, RequesterID: 9, Status: "ACTIVE", AccessNumber: "AR-2026-301", Evaluation: iamEvaluation{Input: iamEvaluateInput{
		PrincipalID: "user-9", Provider: "gcp", ProjectID: "shop", Environment: "dev", CloudAccountID: "shop-dev", CloudMember: "group:shop",
		StartsAt: "2026-01-01T00:00:00Z", EndsAt: "2026-01-02T00:00:00Z", Permissions: roles,
	}}}
	cloudAccess.grants = []iamGrant{{ID: "grant-" + id, RequestID: id, RequesterID: 9, Status: "active", AccessNumber: "AR-2026-301",
		ExpiresAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), ProviderRevocation: "unknown"}}
	cloudAccess.mu.Unlock()
	told := []string{}
	iamTellOwners = func(message string) bool { told = append(told, message); return true }
	t.Cleanup(func() {
		iamStartRemoval, iamReadRemovalSource, iamTellOwners = start, read, tell
		cloudAccess.mu.Lock()
		cloudAccess.grants = grants
		delete(cloudAccess.byID, id)
		cloudAccess.mu.Unlock()
	})
	return &told
}

func removalState(t *testing.T) iamGrant {
	t.Helper()
	cloudAccess.mu.Lock()
	defer cloudAccess.mu.Unlock()
	return cloudAccess.grants[0]
}

func TestAccessRemovalIsFollowedUntilConfirmed(t *testing.T) {
	told := useAccessRemoval(t, "req-gone", "roles/viewer")
	started := 0
	iamStartRemoval = func([]iamAccessDispatch) error { started++; return nil }
	end := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	runIAMExpiryCycle(end)
	runIAMExpiryCycle(end.Add(10 * time.Minute))
	if started != 1 || removalState(t).ProviderRevocation != "requested" || len(*told) != 0 {
		t.Fatalf("started %d, %+v, told %v", started, removalState(t), *told)
	}
	// The workflow fails after it started: ask again, and tell the owners once after 30 minutes.
	if err := iamReportRemoval("AR-2026-301", false); err != nil || removalState(t).ProviderRevocation != "failed" {
		t.Fatalf("%v %+v", err, removalState(t))
	}
	runIAMExpiryCycle(end.Add(31 * time.Minute))
	runIAMExpiryCycle(end.Add(36 * time.Minute))
	if started != 2 || len(*told) != 1 || !strings.Contains((*told)[0], "AR-2026-301") {
		t.Fatalf("started %d, told %v", started, *told)
	}
	if err := iamReportRemoval("AR-2026-301", true); err != nil || removalState(t).ProviderRevocation != "confirmed" {
		t.Fatalf("%v %+v", err, removalState(t))
	}
	runIAMExpiryCycle(end.Add(48 * time.Hour))
	if started != 2 || len(*told) != 1 {
		t.Fatal("a confirmed removal must stay finished")
	}
	if err := iamReportRemoval("AR-2026-999", true); !errors.Is(err, errIAMRequestNotFound) {
		t.Fatalf("an unknown number gave %v", err)
	}
}

func TestAccessRemovalAfterAFailedRead(t *testing.T) {
	useAccessRemoval(t, "req-read", "roles/viewer")
	started := 0
	iamStartRemoval = func([]iamAccessDispatch) error { started++; return nil }
	read := iamReadRemovalSource
	iamReadRemovalSource = func(string) (*iamRequest, error) { return nil, errors.New("down") }
	end := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	runIAMExpiryCycle(end)
	if removalState(t).ProviderRevocation != "pending" {
		t.Fatalf("%+v", removalState(t))
	}
	iamReadRemovalSource = read
	runIAMExpiryCycle(end.Add(5 * time.Minute))
	if started != 1 || removalState(t).ProviderRevocation != "requested" {
		t.Fatalf("started %d, %+v", started, removalState(t))
	}
}

func TestEveryRoleMustBeRemoved(t *testing.T) {
	useAccessRemoval(t, "req-two", "roles/viewer", "roles/logging.viewer")
	iamStartRemoval = func([]iamAccessDispatch) error { return nil }
	runIAMExpiryCycle(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	for i, number := range []string{"AR-2026-301", "AR-2026-301", "AR-2026-30101"} {
		if err := iamReportRemoval(number, true); err != nil {
			t.Fatal(err)
		}
		if confirmed := removalState(t).ProviderRevocation == "confirmed"; confirmed != (i == 2) {
			t.Fatalf("after report %d: %+v", i, removalState(t))
		}
	}
	useAccessRemoval(t, "req-hand", "roles/viewer")
	runIAMExpiryCycle(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if _, status := iamConfirmRemovalByHand("grant-req-hand", 9); status != http.StatusForbidden {
		t.Fatalf("a person confirmed their own removal: %d", status)
	}
	if problem, _ := iamConfirmRemovalByHand("grant-req-hand", 4); problem != "" || removalState(t).ProviderRevocation != "confirmed" {
		t.Fatal(problem)
	}
}

type pagingStub struct {
	pages  []incidentPage
	people map[string][]int
	email  map[int]string
	sent   []string
	read   error
	notice string
}

func (s *pagingStub) install(t *testing.T) {
	before := paging
	t.Cleanup(func() { paging = before })
	s.notice = channelDelivered
	paging = pagingCalls{
		Pages: func(int) ([]incidentPage, error) { return slices.Clone(s.pages), s.read },
		Save: func(page incidentPage) (int, error) {
			if page.ID == 0 {
				page.ID = len(s.pages) + 1
				s.pages = append(s.pages, page)
			}
			for i := range s.pages {
				if s.pages[i].ID == page.ID {
					s.pages[i] = page
				}
			}
			return page.ID, nil
		},
		ClearEmpty: func(_ int, level string) error {
			s.pages = slices.DeleteFunc(s.pages, func(p incidentPage) bool { return p.UserID == 0 && p.Level == level })
			return nil
		},
		People: func(_ *requestIncident, level string) []int { return s.people[level] },
		Notice: func(int, int, string, string) string { return s.notice },
		Email: func(id int, _, _, _ string) string {
			s.sent = append(s.sent, fmt.Sprint(id))
			return firstNonEmpty(s.email[id], channelDelivered)
		},
	}
}

func (s *pagingStub) run(t *testing.T, item *requestIncident, at time.Time, want string) {
	t.Helper()
	s.sent = nil
	if err := pageIncidentLevels(item, at, 15); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.sent, " "); got != want {
		t.Fatalf("emails to %q, want %q", got, want)
	}
}

func TestPagesKeepWhatReallyHappened(t *testing.T) {
	start := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	item := &requestIncident{ID: 5, IncidentNumber: "INC0000005", Severity: "critical", CreatedAt: start}
	everyone := map[string][]int{"primary": {1}, "secondary": {2}, "manager": {3}}

	t.Run("a delivered page waits for its turn", func(t *testing.T) {
		s := &pagingStub{people: everyone}
		s.install(t)
		s.run(t, item, start, "1")
		s.run(t, item, start.Add(time.Minute), "")
		s.run(t, item, start.Add(15*time.Minute), "2")
		s.run(t, item, start.Add(30*time.Minute), "3")
		if got := incidentPagingSummary(5).State; got != "reached" {
			t.Fatal(got)
		}
	})
	t.Run("no mail server", func(t *testing.T) {
		t.Setenv("SMTP_HOST", "")
		s := &pagingStub{people: everyone, email: map[int]string{1: channelNotSetUp, 2: channelNotSetUp, 3: channelNotSetUp}}
		s.install(t)
		s.run(t, item, start, "1 2 3")
		s.run(t, item, start.Add(time.Minute), "")
		if got := incidentPagingSummary(5); got.State != "not_reached" || !strings.Contains(got.Detail, "not set up") {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("a failed email is sent again and the next level is paged at once", func(t *testing.T) {
		s := &pagingStub{people: everyone, email: map[int]string{1: channelFailed}}
		s.install(t)
		s.run(t, item, start, "1 2")
		s.email = nil
		s.run(t, item, start.Add(time.Minute), "1")
		s.run(t, item, start.Add(2*time.Minute), "")
	})
	t.Run("an empty level is filled later", func(t *testing.T) {
		s := &pagingStub{people: map[string][]int{}}
		s.install(t)
		s.run(t, item, start, "")
		if got := incidentPagingSummary(5); got.State != "not_reached" || len(s.pages) != 3 {
			t.Fatalf("%+v %v", got, s.pages)
		}
		s.run(t, item, start.Add(time.Minute), "")
		s.people = map[string][]int{"primary": {1}}
		s.run(t, item, start.Add(2*time.Minute), "1")
		if got := incidentPagingSummary(5).State; got != "reached" {
			t.Fatal(got)
		}
	})
	t.Run("a failed read pages nobody", func(t *testing.T) {
		s := &pagingStub{people: everyone, read: errors.New("down")}
		s.install(t)
		if err := pageIncidentLevels(item, start, 15); err == nil || len(s.sent) != 0 {
			t.Fatalf("%v %v", err, s.sent)
		}
		if got := incidentPagingSummary(5).State; got != "unknown" {
			t.Fatal(got)
		}
	})
	t.Run("a page cut off by a restart is sent again", func(t *testing.T) {
		s := &pagingStub{people: everyone, pages: []incidentPage{{ID: 1, UserID: 1, Level: "primary", App: channelDelivered, Email: channelSending, Tries: 1, TriedAt: start}}}
		s.install(t)
		s.run(t, item, start.Add(3*time.Minute), "1")
	})
}

func TestPagesAndRemovalsAgainstPostgres(t *testing.T) {
	useFullSchema(t, "say_what_is_true")
	person := addPerson(t, "owner-one", "long-enough-password", "admin")
	now := time.Now().UTC()
	id, err := saveIncidentPage(incidentPage{IncidentID: 5, UserID: person, Level: "primary", Email: channelSending, Tries: 1, PagedAt: now, TriedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saveIncidentPage(incidentPage{ID: id, App: channelDelivered, Email: channelFailed, Tries: 2, TriedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := saveIncidentPage(incidentPage{IncidentID: 5, Level: "secondary", PagedAt: now, TriedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := clearEmptyIncidentLevel(5, "secondary"); err != nil {
		t.Fatal(err)
	}
	pages, err := loadIncidentPages(5)
	if err != nil || len(pages) != 1 || pages[0].Email != channelFailed || pages[0].Tries != 2 || pages[0].TriedAt.IsZero() {
		t.Fatalf("%v %+v", err, pages)
	}
	if owners := accessOwnerIDs(); !slices.Contains(owners, person) {
		t.Fatalf("owners %v", owners)
	}
	if _, err := DB.Exec(`INSERT INTO iam_grants (id, request_id, status, expires_at, provider_revocation) VALUES ('g1', 'missing', 'active', NOW() - INTERVAL '1 hour', 'unknown')`); err != nil {
		t.Fatal(err)
	}
	runIAMExpiryCycle(now)
	waiting, err := iamUnconfirmedRemovals()
	if err != nil || len(waiting) != 1 || waiting[0].ProviderRevocation != "failed" || waiting[0].removalTries != 1 || waiting[0].removalNoticeAt.IsZero() {
		t.Fatalf("%v %+v", err, waiting)
	}
	items, err := workspaceAccessRemovalQueue("devops", person)
	if err != nil || len(items) != 1 {
		t.Fatalf("%v %v", err, items)
	}
	if _, err := DB.Exec(`INSERT INTO pr_requests (team, env, cloud, service, pr_url, branch, file_path, status, config, created_by, due_date) VALUES ('t','dev','aws','s3','','','','pending_approval','{}',$1, NOW() - INTERVAL '1 day')`, person); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{1, 0} {
		if n, err := notifyLateRequests(); err != nil || n != want {
			t.Fatalf("run %d told %d people: %v", i, n, err)
		}
	}
}
