-- tegel modules/auth/oidc: everyone who has signed in, as the provider
-- described them the last time. search is the lowercased name and username.
CREATE TABLE IF NOT EXISTS tegel_oidc_users (
	id            TEXT PRIMARY KEY,
	username      TEXT NOT NULL,
	name          TEXT NOT NULL,
	email         TEXT NOT NULL,
	roles         TEXT NOT NULL,
	search        TEXT NOT NULL,
	created_ms    BIGINT NOT NULL,
	last_login_ms BIGINT NOT NULL
);
