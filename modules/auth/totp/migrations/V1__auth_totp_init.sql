-- tegel modules/auth/totp: second-factor secrets (sealed with the keyring)
-- and hashed recovery codes.
CREATE TABLE IF NOT EXISTS tegel_totp (
	user_id        TEXT PRIMARY KEY,
	secret         TEXT,
	pending_secret TEXT,
	last_step      BIGINT NOT NULL DEFAULT 0,
	confirmed_ms   BIGINT
);
CREATE TABLE IF NOT EXISTS tegel_totp_recovery (
	user_id   TEXT NOT NULL,
	code_hash TEXT NOT NULL,
	PRIMARY KEY (user_id, code_hash)
);
