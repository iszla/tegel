-- tegel modules/session: sessions of the SQL store (session.NewSQLStore).
-- BYTEA is Postgres' binary type; SQLite stores the bytes unchanged.
CREATE TABLE IF NOT EXISTS tegel_sessions (
	key        TEXT PRIMARY KEY,
	data       BYTEA NOT NULL,
	created_ms BIGINT NOT NULL,
	expires_ms BIGINT NOT NULL,
	owner      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS tegel_sessions_expires ON tegel_sessions (expires_ms);
CREATE INDEX IF NOT EXISTS tegel_sessions_owner ON tegel_sessions (owner);
