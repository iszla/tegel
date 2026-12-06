-- tegel modules/auth: API tokens (auth.NewTokens). Only a hash of each token is stored.
CREATE TABLE IF NOT EXISTS tegel_api_tokens (
	id           TEXT PRIMARY KEY,
	hash         TEXT NOT NULL UNIQUE,
	subject      TEXT NOT NULL,
	label        TEXT NOT NULL,
	principal    TEXT NOT NULL,
	created_ms   BIGINT NOT NULL,
	expires_ms   BIGINT NOT NULL,
	last_used_ms BIGINT NOT NULL,
	tenant_id    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS tegel_api_tokens_subject ON tegel_api_tokens (subject);
