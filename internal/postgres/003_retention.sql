CREATE INDEX IF NOT EXISTS onrune_sessions_retention_scan
 ON onrune_sessions (tenant, updated_at, actor, id);
