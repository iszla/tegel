-- tegel modules/auth/local: users with passwords. tegel_users_setup stays
-- empty; Setup uses it to let only one first user through.
CREATE TABLE IF NOT EXISTS tegel_users (
	id            TEXT PRIMARY KEY,
	username      TEXT NOT NULL UNIQUE,
	name          TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	roles         TEXT NOT NULL,
	disabled      BOOLEAN NOT NULL DEFAULT FALSE,
	created_ms    BIGINT NOT NULL
);
CREATE TABLE IF NOT EXISTS tegel_users_setup (id INTEGER PRIMARY KEY);
