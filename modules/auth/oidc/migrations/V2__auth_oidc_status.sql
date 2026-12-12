-- tegel modules/auth/oidc: whether the provider has disabled or deleted the
-- user, and when it issued the latest message or ID token about them.
ALTER TABLE tegel_oidc_users ADD COLUMN status TEXT NOT NULL DEFAULT 'active';
ALTER TABLE tegel_oidc_users ADD COLUMN status_ms BIGINT NOT NULL DEFAULT 0;
