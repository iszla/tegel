-- tegel modules/inbox: notifications per user, and which kinds each user wants.
CREATE TABLE IF NOT EXISTS tegel_inbox (
	tenant_id  TEXT NOT NULL,
	id         TEXT NOT NULL,
	user_id    TEXT NOT NULL,
	kind       TEXT NOT NULL,
	ref        TEXT NOT NULL,
	scope      TEXT NOT NULL,
	group_key  TEXT NOT NULL,
	actor_id   TEXT NOT NULL,
	count      INTEGER NOT NULL,
	created_ms BIGINT NOT NULL,
	updated_ms BIGINT NOT NULL,
	read_ms    BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS tegel_inbox_user ON tegel_inbox (tenant_id, user_id, updated_ms);
CREATE INDEX IF NOT EXISTS tegel_inbox_updated ON tegel_inbox (updated_ms);
CREATE UNIQUE INDEX IF NOT EXISTS tegel_inbox_group ON tegel_inbox (tenant_id, user_id, group_key) WHERE read_ms = 0 AND group_key <> '';
CREATE TABLE IF NOT EXISTS tegel_inbox_prefs (
	tenant_id TEXT NOT NULL,
	user_id   TEXT NOT NULL,
	kind      TEXT NOT NULL,
	enabled   INTEGER NOT NULL,
	PRIMARY KEY (tenant_id, user_id, kind)
);
