package main

// cloudCostTables is schema step 13.
const cloudCostTables = `
	CREATE TABLE IF NOT EXISTS cloud_read_settings (
		cloud_account_id INTEGER PRIMARY KEY REFERENCES cloud_accounts(id) ON DELETE CASCADE,
		daily BOOLEAN NOT NULL DEFAULT TRUE,
		weekly_message BOOLEAN NOT NULL DEFAULT TRUE,
		last_message_at TIMESTAMPTZ,
		updated_by INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS cloud_reads (
		id SERIAL PRIMARY KEY,
		cloud_account_id INTEGER NOT NULL REFERENCES cloud_accounts(id) ON DELETE CASCADE,
		state TEXT NOT NULL DEFAULT 'queued',
		error TEXT NOT NULL DEFAULT '',
		regions INTEGER NOT NULL DEFAULT 0,
		resources INTEGER NOT NULL DEFAULT 0,
		problems_json TEXT NOT NULL DEFAULT '[]',
		created_by INTEGER NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		started_at TIMESTAMPTZ,
		finished_at TIMESTAMPTZ,
		heartbeat_at TIMESTAMPTZ,
		stops INTEGER NOT NULL DEFAULT 0
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_cloud_reads_open ON cloud_reads (cloud_account_id) WHERE state IN ('queued', 'running');
	CREATE TABLE IF NOT EXISTS cloud_bill_days (
		cloud_account_id INTEGER NOT NULL REFERENCES cloud_accounts(id) ON DELETE CASCADE,
		day DATE NOT NULL,
		service TEXT NOT NULL,
		usage_type TEXT NOT NULL,
		amount DOUBLE PRECISION NOT NULL,
		quantity DOUBLE PRECISION NOT NULL,
		currency TEXT NOT NULL,
		PRIMARY KEY (cloud_account_id, day, service, usage_type)
	);
	ALTER TABLE cloud_resources ADD COLUMN IF NOT EXISTS cloud_account_ref INTEGER REFERENCES cloud_accounts(id) ON DELETE CASCADE;
	ALTER TABLE cloud_resources ADD COLUMN IF NOT EXISTS service_name TEXT NOT NULL DEFAULT '';
	ALTER TABLE cloud_resources ADD COLUMN IF NOT EXISTS service_confirmed BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE cloud_resources ADD COLUMN IF NOT EXISTS tags_json TEXT NOT NULL DEFAULT '{}';
	ALTER TABLE cloud_resources ADD COLUMN IF NOT EXISTS facts_json TEXT NOT NULL DEFAULT '{}';
	ALTER TABLE cloud_resources ADD COLUMN IF NOT EXISTS seen_at TIMESTAMPTZ;
	ALTER TABLE cloud_resources ADD COLUMN IF NOT EXISTS gone_at TIMESTAMPTZ;
	CREATE UNIQUE INDEX IF NOT EXISTS idx_cloud_resources_read ON cloud_resources (cloud_account_ref, resource_id) WHERE cloud_account_ref IS NOT NULL;
	CREATE TABLE IF NOT EXISTS cloud_savings (
		id SERIAL PRIMARY KEY,
		cloud_account_id INTEGER NOT NULL REFERENCES cloud_accounts(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		resource_id TEXT NOT NULL,
		resource_name TEXT NOT NULL DEFAULT '',
		region TEXT NOT NULL DEFAULT '',
		environment TEXT NOT NULL DEFAULT '',
		owner TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL,
		why TEXT NOT NULL,
		steps TEXT NOT NULL,
		undo TEXT NOT NULL,
		risk TEXT NOT NULL,
		code TEXT NOT NULL DEFAULT '',
		monthly DOUBLE PRECISION,
		currency TEXT NOT NULL,
		counted_how TEXT NOT NULL,
		usage_type TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL DEFAULT 'found',
		note TEXT NOT NULL DEFAULT '',
		planned_by INTEGER,
		approved_by INTEGER,
		changed_at TIMESTAMPTZ,
		proven_monthly DOUBLE PRECISION,
		proof TEXT NOT NULL DEFAULT '',
		found_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		still_there BOOLEAN NOT NULL DEFAULT TRUE,
		UNIQUE (cloud_account_id, kind, resource_id)
	)`

// ticketTables is schema step 15.
const ticketTables = `
	CREATE TABLE IF NOT EXISTS flow_tickets (
		id SERIAL PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		source TEXT NOT NULL,
		system TEXT NOT NULL,
		title TEXT NOT NULL,
		ticket_key TEXT NOT NULL DEFAULT '',
		url TEXT NOT NULL DEFAULT '',
		outside_id TEXT NOT NULL DEFAULT '',
		created_by INTEGER NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		UNIQUE (project_id, source)
	);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS last_seen_at TIMESTAMPTZ`

// flowTables is schema step 14.
const flowTables = `
	CREATE TABLE IF NOT EXISTS platform_events (
		id BIGSERIAL PRIMARY KEY,
		event_key TEXT NOT NULL UNIQUE,
		kind TEXT NOT NULL,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		service TEXT NOT NULL DEFAULT '',
		environment TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL,
		link TEXT NOT NULL DEFAULT '',
		record_id INTEGER NOT NULL DEFAULT 0,
		at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		matched_at TIMESTAMPTZ
	);
	CREATE INDEX IF NOT EXISTS idx_platform_events_project ON platform_events (project_id, at DESC);
	CREATE INDEX IF NOT EXISTS idx_platform_events_new ON platform_events (id) WHERE matched_at IS NULL;
	CREATE TABLE IF NOT EXISTS flows (
		id SERIAL PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		kind TEXT NOT NULL,
		service TEXT NOT NULL DEFAULT '',
		environment TEXT NOT NULL DEFAULT '',
		actions_json TEXT NOT NULL,
		mode TEXT NOT NULL DEFAULT 'off',
		mode_note TEXT NOT NULL DEFAULT '',
		count_from TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_by INTEGER NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS flow_runs (
		id SERIAL PRIMARY KEY,
		flow_id INTEGER REFERENCES flows(id) ON DELETE SET NULL,
		event_id BIGINT REFERENCES platform_events(id) ON DELETE CASCADE,
		runbook_id INTEGER,
		incident_id INTEGER,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		title TEXT NOT NULL,
		state TEXT NOT NULL DEFAULT 'waiting',
		automatic BOOLEAN NOT NULL DEFAULT FALSE,
		asked_by INTEGER,
		decided_by INTEGER,
		decided_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		finished_at TIMESTAMPTZ,
		UNIQUE (flow_id, event_id)
	);
	CREATE INDEX IF NOT EXISTS idx_flow_runs_project ON flow_runs (project_id, id DESC);
	CREATE TABLE IF NOT EXISTS flow_run_steps (
		id SERIAL PRIMARY KEY,
		run_id INTEGER NOT NULL REFERENCES flow_runs(id) ON DELETE CASCADE,
		position INTEGER NOT NULL,
		action TEXT NOT NULL,
		preview TEXT NOT NULL,
		state TEXT NOT NULL DEFAULT 'waiting',
		result TEXT NOT NULL DEFAULT '',
		undo_id INTEGER NOT NULL DEFAULT 0,
		done_by INTEGER,
		done_at TIMESTAMPTZ,
		UNIQUE (run_id, position)
	);
	CREATE OR REPLACE FUNCTION keep_activity_record() RETURNS trigger AS $keep$
	BEGIN
		-- Taking the person out when an account is deleted is the only change that is allowed.
		IF TG_OP = 'UPDATE' AND NEW.admin_user_id IS NULL AND (to_jsonb(NEW) - 'admin_user_id') = (to_jsonb(OLD) - 'admin_user_id') THEN
			RETURN NEW;
		END IF;
		RAISE EXCEPTION 'the activity record can only grow';
	END
	$keep$ LANGUAGE plpgsql;
	DROP TRIGGER IF EXISTS keep_activity_record ON admin_audit_log;
	CREATE TRIGGER keep_activity_record BEFORE UPDATE OR DELETE ON admin_audit_log FOR EACH ROW EXECUTE FUNCTION keep_activity_record()`
