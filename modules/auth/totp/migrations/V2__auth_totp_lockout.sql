-- tegel modules/auth/totp: failed codes in a row, and the lockout they
-- earned, so restarts and replicas don't reset them.
ALTER TABLE tegel_totp ADD COLUMN failures INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tegel_totp ADD COLUMN locked_until_ms BIGINT NOT NULL DEFAULT 0;
