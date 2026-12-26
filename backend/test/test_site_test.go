package main

import (
	"net/http"
	"testing"
)

func TestOnlyATestSiteMayBeReset(t *testing.T) {
	for _, env := range []string{"production", "prod", "local", "staging", ""} {
		t.Setenv("APP_ENV", env)
		if mayBeTestSite("a long enough password") == nil {
			t.Errorf("APP_ENV=%q may be reset", env)
		}
	}
	t.Setenv("APP_ENV", "test")
	if mayBeTestSite("short") == nil {
		t.Error("a short password was accepted")
	}
	if err := mayBeTestSite("a long enough password"); err != nil {
		t.Error(err)
	}
}

func TestTestSiteAgainstPostgres(t *testing.T) {
	useFullSchema(t, "test_site")
	mustExec(t, `INSERT INTO projects (name, code) VALUES ('Real project', 'REAL')`)
	if resetTestSite("a long enough password") == nil || readOne[int](t, `SELECT COUNT(*) FROM projects`) != 1 {
		t.Fatal("a database without the mark was emptied")
	}
	useTestSchema(t, "test_site_two")
	for range 2 {
		if err := resetTestSite("a long enough password"); err != nil {
			t.Fatal(err)
		}
		mustExec(t, `INSERT INTO projects (name, code) VALUES ('Left over', 'LEFT')`)
	}
	if n := readOne[int](t, `SELECT COUNT(*) FROM projects`); n != 3 {
		t.Errorf("%d projects", n)
	}
	manager, engineer := readOne[int](t, `SELECT id FROM users WHERE username = 'test.manager'`), readOne[int](t, `SELECT id FROM users WHERE username = 'test.engineer'`)
	if len(visibleProjectIDsForUser(engineer)) != 1 || len(visibleProjectIDsForUser(manager)) != 2 {
		t.Error("the engineer must not see the private project")
	}
	user, err := GetUserByID(engineer)
	if err != nil {
		t.Fatal(err)
	}
	if !sectionGrantsForUser(user).opensDevopsAPI() {
		t.Error("the engineer can't open the portal pages")
	}
	if status, body := postJSON(loginHandler, http.MethodPost, "/api/login", "", "192.0.2.44", map[string]string{"username": "test.engineer", "password": "a long enough password"}); status != http.StatusOK {
		t.Errorf("%d %v", status, body)
	}
}
