package main

import "log"

// archiveObviousTestFixtures removes junk demo/test records that should not
// appear on a production Overview (INC "Testing", glued-env CHGs, service "test").
// Idempotent: only touches open/active rows matching the junk patterns.
func archiveObviousTestFixtures() {
	if DB == nil {
		return
	}

	incRes, err := DB.Exec(`
		UPDATE request_incidents
		SET status = 'closed',
		    notes = CASE
		      WHEN COALESCE(notes,'') = '' THEN '[archived] Test/demo incident closed during fixture cleanup.'
		      WHEN notes LIKE '%[archived] Test/demo incident%' THEN notes
		      ELSE notes || E'\n[archived] Test/demo incident closed during fixture cleanup.'
		    END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE LOWER(status) NOT IN ('closed', 'resolved', 'cancelled')
		  AND (
		    LOWER(TRIM(summary)) IN ('testing', 'test', 'demo', 'sample')
		    OR LOWER(TRIM(summary)) LIKE 'test %'
		    OR LOWER(TRIM(summary)) LIKE 'testing %'
		  )
	`)
	if err != nil {
		log.Printf("test fixture cleanup (incidents): %v", err)
	} else if n, _ := incRes.RowsAffected(); n > 0 {
		log.Printf("Archived %d test/demo incident(s)", n)
	}

	chgRes, err := DB.Exec(`
		UPDATE change_requests
		SET status = 'cancelled',
		    summary = CASE
		      WHEN COALESCE(summary,'') = '' THEN '[archived] Test/demo change cancelled during fixture cleanup.'
		      WHEN summary LIKE '%[archived] Test/demo change%' THEN summary
		      ELSE summary || E'\n[archived] Test/demo change cancelled during fixture cleanup.'
		    END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE LOWER(status) NOT IN ('closed', 'cancelled', 'resolved')
		  AND (
		    LOWER(TRIM(environment)) IN ('devprod', 'devuat', 'uatprod', 'devproduction', 'developmentproduction')
		    OR (
		      LOWER(title) LIKE 'onboard %'
		      AND (
		        title ~* 'for [A-Za-z0-9]{10} in '
		        OR LOWER(environment) ~ '^(dev|uat|qa|test|stage|staging)?prod(uction)?$'
		        OR LOWER(environment) LIKE '%dev%prod%'
		      )
		    )
		    OR LOWER(TRIM(title)) IN ('testing', 'test', 'demo')
		  )
	`)
	if err != nil {
		log.Printf("test fixture cleanup (changes): %v", err)
	} else if n, _ := chgRes.RowsAffected(); n > 0 {
		log.Printf("Cancelled %d test/demo change(s)", n)
	}

	// Incomplete placeholder services (e.g. name "test") should not drive setup CTAs.
	svcRes, err := DB.Exec(`
		DELETE FROM service_map
		WHERE LOWER(TRIM(service)) IN ('test', 'testing', 'demo', 'sample')
		  AND (
		    COALESCE(repo,'') = ''
		    OR COALESCE(team,'') = ''
		    OR LOWER(TRIM(team)) IN ('unknown', 'test', 'demo')
		    OR COALESCE(environment,'') = ''
		    OR LOWER(TRIM(environment)) IN ('unspecified', 'unknown', 'devprod')
		  )
	`)
	if err != nil {
		log.Printf("test fixture cleanup (services): %v", err)
	} else if n, _ := svcRes.RowsAffected(); n > 0 {
		log.Printf("Removed %d placeholder test service(s)", n)
	}

	// Repair project catalog environments stored as a glued blob (e.g. "devprod").
	projRows, err := DB.Query(`
		SELECT project_id, environment
		FROM project_environments
		WHERE LOWER(TRIM(environment)) IN ('devprod', 'devuat', 'uatprod', 'devproduction', 'developmentproduction')
		   OR LOWER(TRIM(environment)) ~ '^(dev|uat|qa|test|stage|staging)(prod|production|uat|qa)$'
	`)
	if err != nil {
		return
	}
	defer func() { _ = projRows.Close() }()
	type gluedEnv struct {
		projectID int
		raw       string
	}
	var glued []gluedEnv
	for projRows.Next() {
		var item gluedEnv
		if scanErr := projRows.Scan(&item.projectID, &item.raw); scanErr != nil {
			continue
		}
		glued = append(glued, item)
	}
	for _, item := range glued {
		parts := splitGluedEnvironmentName(item.raw)
		if len(parts) < 2 {
			continue
		}
		if _, delErr := DB.Exec(`DELETE FROM project_environments WHERE project_id = $1 AND environment = $2`, item.projectID, item.raw); delErr != nil {
			log.Printf("test fixture cleanup (project %d env delete): %v", item.projectID, delErr)
			continue
		}
		for _, part := range parts {
			if _, insErr := DB.Exec(`
				INSERT INTO project_environments (project_id, environment)
				SELECT $1, $2
				WHERE NOT EXISTS (
					SELECT 1 FROM project_environments WHERE project_id = $1 AND LOWER(environment) = LOWER($2)
				)
			`, item.projectID, part); insErr != nil {
				log.Printf("test fixture cleanup (project %d env insert %s): %v", item.projectID, part, insErr)
			}
		}
		log.Printf("Split glued environment on project %d: %q → %v", item.projectID, item.raw, parts)
	}
}
