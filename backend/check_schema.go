package main

// secretAndAITables is schema step 11.
const secretAndAITables = `
	CREATE TABLE IF NOT EXISTS saved_secrets (
		id SERIAL PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		purpose TEXT NOT NULL,
		owner_id INTEGER NOT NULL,
		sealed TEXT NOT NULL,
		ends_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		replaced_at TIMESTAMPTZ,
		last_used_at TIMESTAMPTZ,
		UNIQUE (project_id, name)
	);
	CREATE TABLE IF NOT EXISTS saved_secret_uses (
		id BIGSERIAL PRIMARY KEY,
		secret_id INTEGER NOT NULL REFERENCES saved_secrets(id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL,
		used_for TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_saved_secret_uses_secret ON saved_secret_uses (secret_id, id DESC);
	CREATE TABLE IF NOT EXISTS secret_moves (
		id BIGSERIAL PRIMARY KEY,
		place TEXT NOT NULL,
		record_key TEXT NOT NULL,
		before_value TEXT NOT NULL,
		after_value TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS ai_areas (
		area TEXT PRIMARY KEY,
		enabled BOOLEAN NOT NULL DEFAULT FALSE,
		allow_source_code BOOLEAN NOT NULL DEFAULT FALSE,
		monthly_limit INTEGER NOT NULL,
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS ai_usage (
		id BIGSERIAL PRIMARY KEY,
		area TEXT NOT NULL,
		user_id INTEGER NOT NULL,
		purpose TEXT NOT NULL,
		model TEXT NOT NULL,
		outcome TEXT NOT NULL,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0,
		cost_usd DOUBLE PRECISION,
		duration_ms BIGINT NOT NULL DEFAULT 0,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_ai_usage_area ON ai_usage (area, created_at)`

// checkTables is schema step 12.
const checkTables = `
	CREATE TABLE IF NOT EXISTS github_installations (
		id SERIAL PRIMARY KEY,
		installation_id BIGINT NOT NULL,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		account TEXT NOT NULL,
		state TEXT NOT NULL DEFAULT 'connected',
		detail TEXT NOT NULL DEFAULT '',
		can_comment BOOLEAN NOT NULL DEFAULT FALSE,
		created_by INTEGER NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		UNIQUE (installation_id, project_id)
	);
	CREATE TABLE IF NOT EXISTS github_app_starts (
		state_hash TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL,
		project_id INTEGER NOT NULL,
		expires_at TIMESTAMPTZ NOT NULL
	);
	ALTER TABLE vuln_repositories ADD COLUMN IF NOT EXISTS installation_ref INTEGER REFERENCES github_installations(id) ON DELETE SET NULL;
	ALTER TABLE vuln_repositories ADD COLUMN IF NOT EXISTS facts_json TEXT NOT NULL DEFAULT '';
	CREATE TABLE IF NOT EXISTS check_targets (
		id SERIAL PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		service_id INTEGER REFERENCES service_map(id) ON DELETE SET NULL,
		environment TEXT NOT NULL DEFAULT '',
		address TEXT NOT NULL,
		host TEXT NOT NULL,
		owner_team TEXT NOT NULL DEFAULT '',
		token TEXT NOT NULL,
		proof TEXT NOT NULL DEFAULT '',
		proof_repo_id INTEGER REFERENCES vuln_repositories(id) ON DELETE SET NULL,
		proof_at TIMESTAMPTZ,
		proof_until TIMESTAMPTZ,
		hosts TEXT NOT NULL DEFAULT '',
		paths TEXT NOT NULL DEFAULT '',
		blocked_paths TEXT NOT NULL DEFAULT '',
		speed INTEGER NOT NULL DEFAULT 2,
		window_from INTEGER NOT NULL DEFAULT 0,
		window_to INTEGER NOT NULL DEFAULT 0,
		created_by INTEGER NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		removed_at TIMESTAMPTZ,
		UNIQUE (project_id, address)
	);
	CREATE TABLE IF NOT EXISTS check_approvals (
		id SERIAL PRIMARY KEY,
		target_id INTEGER NOT NULL REFERENCES check_targets(id) ON DELETE CASCADE,
		requested_by INTEGER NOT NULL,
		reason TEXT NOT NULL,
		state TEXT NOT NULL DEFAULT 'open',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		expires_at TIMESTAMPTZ NOT NULL
	);
	CREATE TABLE IF NOT EXISTS check_approval_votes (
		approval_id INTEGER NOT NULL REFERENCES check_approvals(id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL,
		approved BOOLEAN NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (approval_id, user_id)
	);
	CREATE TABLE IF NOT EXISTS check_rule_events (
		id BIGSERIAL PRIMARY KEY,
		target_id INTEGER,
		project_id INTEGER,
		user_id INTEGER NOT NULL,
		action TEXT NOT NULL,
		outcome TEXT NOT NULL,
		reason TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_check_rule_events_target ON check_rule_events (target_id, id DESC);
	CREATE TABLE IF NOT EXISTS check_api_files (
		target_id INTEGER PRIMARY KEY REFERENCES check_targets(id) ON DELETE CASCADE,
		description TEXT NOT NULL,
		base TEXT NOT NULL,
		first_secret_id INTEGER REFERENCES saved_secrets(id),
		second_secret_id INTEGER REFERENCES saved_secrets(id),
		samples_json TEXT NOT NULL DEFAULT '{}',
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS app_checks (
		id SERIAL PRIMARY KEY,
		project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE,
		target_id INTEGER REFERENCES check_targets(id) ON DELETE CASCADE,
		repo_id INTEGER NOT NULL REFERENCES vuln_repositories(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		level TEXT NOT NULL DEFAULT 'read',
		state TEXT NOT NULL DEFAULT 'queued',
		percent INTEGER NOT NULL DEFAULT 0,
		step TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		checked_json TEXT NOT NULL DEFAULT '[]',
		skipped_json TEXT NOT NULL DEFAULT '[]',
		commit_sha TEXT NOT NULL DEFAULT '',
		package_scan_id INTEGER,
		pr_number INTEGER NOT NULL DEFAULT 0,
		stop_asked BOOLEAN NOT NULL DEFAULT FALSE,
		trigger TEXT NOT NULL DEFAULT 'manual',
		created_by INTEGER NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		started_at TIMESTAMPTZ,
		finished_at TIMESTAMPTZ,
		heartbeat_at TIMESTAMPTZ,
		stops INTEGER NOT NULL DEFAULT 0
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_app_checks_one_open ON app_checks (repo_id, kind, pr_number) WHERE state IN ('queued', 'running');
	CREATE INDEX IF NOT EXISTS idx_app_checks_project ON app_checks (project_id, id DESC);
	CREATE TABLE IF NOT EXISTS check_finding_details (
		finding_id INTEGER PRIMARY KEY REFERENCES vuln_findings(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		part TEXT NOT NULL,
		rule TEXT NOT NULL,
		title TEXT NOT NULL,
		severity TEXT NOT NULL,
		state TEXT NOT NULL,
		file TEXT NOT NULL,
		line INTEGER NOT NULL DEFAULT 0,
		proof TEXT NOT NULL DEFAULT '',
		why TEXT NOT NULL DEFAULT '',
		fix TEXT NOT NULL DEFAULT '',
		cwe TEXT NOT NULL DEFAULT '',
		tool TEXT NOT NULL DEFAULT '',
		first_check_id INTEGER NOT NULL,
		last_check_id INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS check_finding_ai (
		finding_id INTEGER PRIMARY KEY REFERENCES vuln_findings(id) ON DELETE CASCADE,
		answer_json TEXT NOT NULL,
		false_alarm BOOLEAN NOT NULL DEFAULT FALSE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS check_finding_feedback (
		finding_id INTEGER NOT NULL REFERENCES vuln_findings(id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL,
		helpful BOOLEAN NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (finding_id, user_id)
	);
	CREATE TABLE IF NOT EXISTS check_schedules (
		id SERIAL PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES vuln_repositories(id) ON DELETE CASCADE,
		target_id INTEGER REFERENCES check_targets(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		level TEXT NOT NULL,
		every_days INTEGER NOT NULL,
		next_at TIMESTAMPTZ NOT NULL,
		last_problem TEXT NOT NULL DEFAULT '',
		created_by INTEGER NOT NULL,
		UNIQUE (repo_id, kind)
	);
	CREATE TABLE IF NOT EXISTS check_pr_settings (
		repo_id INTEGER PRIMARY KEY REFERENCES vuln_repositories(id) ON DELETE CASCADE,
		enabled BOOLEAN NOT NULL DEFAULT FALSE,
		block BOOLEAN NOT NULL DEFAULT FALSE,
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS check_pr_results (
		repo_id INTEGER NOT NULL REFERENCES vuln_repositories(id) ON DELETE CASCADE,
		pr_number INTEGER NOT NULL,
		head_sha TEXT NOT NULL,
		state TEXT NOT NULL,
		comment_id BIGINT NOT NULL DEFAULT 0,
		problems_json TEXT NOT NULL DEFAULT '[]',
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (repo_id, pr_number)
	)`
