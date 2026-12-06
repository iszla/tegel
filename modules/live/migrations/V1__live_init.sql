-- tegel modules/live: the per-tenant event sequence and recent events.
CREATE TABLE IF NOT EXISTS tegel_live_seq (
	tenant_id TEXT NOT NULL PRIMARY KEY,
	seq       BIGINT NOT NULL
);
CREATE TABLE IF NOT EXISTS tegel_live_events (
	tenant_id TEXT NOT NULL,
	seq       BIGINT NOT NULL,
	topic     TEXT NOT NULL,
	scope     TEXT NOT NULL,
	payload   TEXT NOT NULL,
	time_ms   BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, seq)
);
CREATE INDEX IF NOT EXISTS tegel_live_events_time ON tegel_live_events (time_ms);
