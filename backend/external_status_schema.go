package main

func migrateExternalStatusSchema() {
	if DB == nil {
		return
	}
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_providers (
			id SERIAL PRIMARY KEY,
			space_key VARCHAR(120) NOT NULL DEFAULT 'default',
			provider_kind VARCHAR(32) NOT NULL,
			display_name VARCHAR(160) NOT NULL,
			integration_type VARCHAR(48) NOT NULL,
			status_url TEXT NOT NULL DEFAULT '',
			account_ref TEXT NOT NULL DEFAULT '',
			credential_name TEXT NOT NULL DEFAULT '',
			include_global BOOLEAN NOT NULL DEFAULT TRUE,
			collection_state VARCHAR(32) NOT NULL DEFAULT 'not_connected',
			last_attempt_at TIMESTAMP,
			last_success_at TIMESTAMP,
			last_error TEXT NOT NULL DEFAULT '',
			coverage_note TEXT NOT NULL DEFAULT '',
			created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_providers_space ON external_status_providers(space_key)`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_subscriptions (
			id SERIAL PRIMARY KEY,
			provider_id INTEGER NOT NULL REFERENCES external_status_providers(id) ON DELETE CASCADE,
			space_key VARCHAR(120) NOT NULL DEFAULT 'default',
			project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE,
			environment VARCHAR(64) NOT NULL DEFAULT '',
			regions JSONB NOT NULL DEFAULT '[]'::jsonb,
			components JSONB NOT NULL DEFAULT '[]'::jsonb,
			all_services_in_regions BOOLEAN NOT NULL DEFAULT FALSE,
			include_global BOOLEAN NOT NULL DEFAULT TRUE,
			severity_threshold VARCHAR(32) NOT NULL DEFAULT 'degraded',
			notify_enabled BOOLEAN NOT NULL DEFAULT TRUE,
			created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_subscriptions_provider ON external_status_subscriptions(provider_id)`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_subscriptions_project ON external_status_subscriptions(project_id)`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_dependencies (
			id SERIAL PRIMARY KEY,
			subscription_id INTEGER NOT NULL REFERENCES external_status_subscriptions(id) ON DELETE CASCADE,
			service_id INTEGER,
			service_name VARCHAR(160) NOT NULL DEFAULT '',
			team_name VARCHAR(160) NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_dependencies_sub ON external_status_dependencies(subscription_id)`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_incidents (
			id SERIAL PRIMARY KEY,
			provider_id INTEGER NOT NULL REFERENCES external_status_providers(id) ON DELETE CASCADE,
			external_id VARCHAR(200) NOT NULL,
			title TEXT NOT NULL,
			status VARCHAR(64) NOT NULL DEFAULT 'investigating',
			impact VARCHAR(64) NOT NULL DEFAULT 'unknown',
			kind VARCHAR(32) NOT NULL DEFAULT 'incident',
			source_url TEXT NOT NULL DEFAULT '',
			affected_regions JSONB NOT NULL DEFAULT '[]'::jsonb,
			affected_components JSONB NOT NULL DEFAULT '[]'::jsonb,
			scope_confidence VARCHAR(32) NOT NULL DEFAULT 'known',
			started_at TIMESTAMP,
			updated_at_source TIMESTAMP,
			resolved_at TIMESTAMP,
			raw_fingerprint VARCHAR(128) NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(provider_id, external_id)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_incidents_provider ON external_status_incidents(provider_id)`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_incidents_status ON external_status_incidents(status)`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_incident_updates (
			id SERIAL PRIMARY KEY,
			incident_id INTEGER NOT NULL REFERENCES external_status_incidents(id) ON DELETE CASCADE,
			external_update_id VARCHAR(200) NOT NULL DEFAULT '',
			status VARCHAR(64) NOT NULL DEFAULT '',
			body TEXT NOT NULL DEFAULT '',
			observed_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(incident_id, external_update_id)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_incident_updates_incident ON external_status_incident_updates(incident_id)`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_matches (
			id SERIAL PRIMARY KEY,
			incident_id INTEGER NOT NULL REFERENCES external_status_incidents(id) ON DELETE CASCADE,
			subscription_id INTEGER NOT NULL REFERENCES external_status_subscriptions(id) ON DELETE CASCADE,
			relevance VARCHAR(48) NOT NULL,
			match_reason TEXT NOT NULL DEFAULT '',
			mapped_service_count INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(incident_id, subscription_id)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_matches_sub ON external_status_matches(subscription_id)`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_notifications (
			id SERIAL PRIMARY KEY,
			space_key VARCHAR(120) NOT NULL DEFAULT 'default',
			subscription_id INTEGER REFERENCES external_status_subscriptions(id) ON DELETE SET NULL,
			incident_id INTEGER NOT NULL REFERENCES external_status_incidents(id) ON DELETE CASCADE,
			dedupe_key VARCHAR(240) NOT NULL,
			transition VARCHAR(64) NOT NULL,
			channel VARCHAR(32) NOT NULL DEFAULT 'in_app',
			delivery_state VARCHAR(32) NOT NULL DEFAULT 'queued',
			attempts INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delivered_at TIMESTAMP,
			UNIQUE(dedupe_key)
		)
	`)
	_, _ = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_external_status_notifications_incident ON external_status_notifications(incident_id)`)
	_, _ = DB.Exec(`
		CREATE TABLE IF NOT EXISTS external_status_collection_jobs (
			id SERIAL PRIMARY KEY,
			provider_id INTEGER REFERENCES external_status_providers(id) ON DELETE CASCADE,
			state VARCHAR(32) NOT NULL DEFAULT 'queued',
			requested_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
			detail TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at TIMESTAMP
		)
	`)
	migrateExternalStatusPhase23Schema()
}
