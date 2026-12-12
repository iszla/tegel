-- tegel modules/authz: who has joined a tenant through auto_join_tenants.
-- Rows stay when a member is removed, so they don't join again.
CREATE TABLE IF NOT EXISTS tegel_authz_joined (
	tenant_id  TEXT NOT NULL,
	user_id    TEXT NOT NULL,
	created_ms BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, user_id)
);
