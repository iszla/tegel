-- tegel modules/authz: membership, groups, roles and grants, all keyed by tenant.
CREATE TABLE IF NOT EXISTS tegel_authz_members (
	tenant_id  TEXT NOT NULL,
	user_id    TEXT NOT NULL,
	created_ms BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, user_id)
);
CREATE TABLE IF NOT EXISTS tegel_authz_groups (
	tenant_id TEXT NOT NULL,
	id        TEXT NOT NULL,
	name      TEXT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE TABLE IF NOT EXISTS tegel_authz_group_members (
	tenant_id TEXT NOT NULL,
	group_id  TEXT NOT NULL,
	user_id   TEXT NOT NULL,
	PRIMARY KEY (tenant_id, group_id, user_id)
);
CREATE INDEX IF NOT EXISTS tegel_authz_group_members_user ON tegel_authz_group_members (tenant_id, user_id);
CREATE TABLE IF NOT EXISTS tegel_authz_roles (
	tenant_id TEXT NOT NULL,
	id        TEXT NOT NULL,
	name      TEXT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE TABLE IF NOT EXISTS tegel_authz_role_perms (
	tenant_id TEXT NOT NULL,
	role_id   TEXT NOT NULL,
	perm      TEXT NOT NULL,
	PRIMARY KEY (tenant_id, role_id, perm)
);
CREATE TABLE IF NOT EXISTS tegel_authz_grants (
	tenant_id TEXT NOT NULL,
	subject   TEXT NOT NULL,
	role_id   TEXT NOT NULL,
	scope     TEXT NOT NULL,
	PRIMARY KEY (tenant_id, subject, role_id, scope)
);
CREATE INDEX IF NOT EXISTS tegel_authz_grants_role ON tegel_authz_grants (tenant_id, role_id, scope);
CREATE TABLE IF NOT EXISTS tegel_authz_bootstrap (
	tenant_id  TEXT PRIMARY KEY,
	user_id    TEXT NOT NULL,
	created_ms BIGINT NOT NULL
);
