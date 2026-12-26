package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// "backend test-site reset" empties the database of a test site and fills it with sample records. It works only when
// the site says it is a test site, and only on an empty database or one that this command marked before. The live
// database has no such mark, so the command can never empty it.

const testSiteArg = "test-site"

func testSiteMain(args []string) int {
	if len(args) != 1 || args[0] != "reset" {
		fmt.Fprintln(os.Stderr, "Use: backend test-site reset")
		return 2
	}
	loadBackendEnvFiles()
	reloadConfigFromEnv()
	password := os.Getenv("TEST_SITE_PASSWORD")
	if err := mayBeTestSite(password); err != nil {
		fmt.Fprintln(os.Stderr, "Not reset:", err)
		return 1
	}
	if err := openTestSite(); err != nil {
		fmt.Fprintln(os.Stderr, "Not reset:", err)
		return 1
	}
	if err := resetTestSite(password); err != nil {
		fmt.Fprintln(os.Stderr, "The reset did not finish:", err)
		return 1
	}
	log.Print("The test site is ready. Sign in as test.manager or test.engineer.")
	return 0
}

// openTestSite only connects. InitDB would create tables before the database was looked at.
func openTestSite() error {
	dsn, shown, err := buildDatabaseDSN()
	if err != nil {
		return err
	}
	if DB, err = sql.Open("postgres", dsn); err != nil {
		return err
	}
	log.Printf("Database: %s", shown)
	return DB.Ping()
}

func mayBeTestSite(password string) error {
	if declaredAppEnv() != "test" || isProductionRuntime() {
		return errors.New("set APP_ENV=test on the test site. This command never runs on another site")
	}
	if len(password) < 14 {
		return errors.New("set TEST_SITE_PASSWORD with at least 14 characters")
	}
	return nil
}

// checkTestDatabase refuses every database that holds something this command did not put there.
func checkTestDatabase() error {
	tables, marked := 0, false
	if err := DB.QueryRow(`SELECT COUNT(*), COALESCE(BOOL_OR(table_name = 'test_site_mark'), FALSE) FROM information_schema.tables WHERE table_schema = current_schema()`).Scan(&tables, &marked); err != nil {
		return err
	}
	if tables > 0 && !marked {
		return fmt.Errorf("this database has %d tables and no test mark. It may hold real records", tables)
	}
	return nil
}

func resetTestSite(password string) error {
	if err := checkTestDatabase(); err != nil {
		return err
	}
	schema := ""
	if err := DB.QueryRow(`SELECT quote_ident(current_schema())`).Scan(&schema); err != nil {
		return err
	}
	if _, err := DB.Exec(`DROP SCHEMA ` + schema + ` CASCADE; CREATE SCHEMA ` + schema + `; CREATE TABLE ` + schema + `.test_site_mark (made_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`); err != nil {
		return err
	}
	if err := createTables(); err != nil {
		return err
	}
	if err := withSchemaLock(prepareSchema); err != nil {
		return err
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(strings.ReplaceAll(testSiteRecords, "$PASSWORD$", "'"+string(hashed)+"'")) // A bcrypt text has no quote in it.
	if err != nil {
		return err
	}
	return tx.Commit()
}

// testSiteRecords are two people, two projects, and one record of each kind that the main pages show.
const testSiteRecords = `
	INSERT INTO users (username, email, password, verified, role, user_type) VALUES
		('test.manager', 'test.manager@example.test', $PASSWORD$, TRUE, 'devops', 'devops_user'), ('test.engineer', 'test.engineer@example.test', $PASSWORD$, TRUE, 'devops', 'devops_user');
	INSERT INTO devops_profiles (user_id, is_manager) SELECT id, username = 'test.manager' FROM users ON CONFLICT (user_id) DO UPDATE SET is_manager = EXCLUDED.is_manager;
	INSERT INTO projects (name, code) VALUES ('Practice shop', 'PRACTICE'), ('Private project', 'PRIVATE');
	INSERT INTO teams (name, slug, team_type) VALUES ('Practice team', 'practice-team', 'portal'), ('Private team', 'private-team', 'portal'), ('Platform team', 'platform-team', 'devops');
	INSERT INTO team_members (team_id, user_id) SELECT t.id, u.id FROM teams t, users u WHERE t.slug IN ('practice-team', 'platform-team') OR u.username = 'test.manager';
	INSERT INTO project_team_access (project_id, team_id) SELECT p.id, t.id FROM projects p JOIN teams t ON (p.code, t.slug) IN (('PRACTICE', 'practice-team'), ('PRIVATE', 'private-team'));
	INSERT INTO service_map (project_id, service, repo, environment, team, depends_on) SELECT id, s.name, 'practice/shop', 'test', s.team, s.needs FROM projects, (VALUES ('shop', 'Practice team', ARRAY['payments']), ('payments', '', ARRAY[]::text[])) s(name, team, needs) WHERE code = 'PRACTICE';
	INSERT INTO change_requests (change_number, project_id, service, environment, repo, sha, previous_sha, title, status) SELECT 'CHG0000001', id, 'shop', 'test', 'practice/shop', 'bbbbbbb', 'aaaaaaa', 'Show new prices', 'failed' FROM projects WHERE code = 'PRACTICE';
	INSERT INTO request_incidents (project_id, severity, status, summary, service, environment, incident_number) SELECT id, 'high', 'open', 'The shop is slow', 'shop', 'test', 'INC0000001' FROM projects WHERE code = 'PRACTICE';
	INSERT INTO project_runbooks (project_id, service, title, content) SELECT id, 'shop', 'Restart the shop', E'1. Look at the error page\n2. Restart the shop\n3. Look at the error page again' FROM projects WHERE code = 'PRACTICE'`
