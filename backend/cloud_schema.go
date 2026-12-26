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
