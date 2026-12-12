-- Workspace kit (ADR-0024). Every table is per tenant; SQL runs on SQLite and Postgres.

-- A tenant's company. No row means nothing has been set yet.
CREATE TABLE workspace_companies (
    tenant_id  TEXT NOT NULL PRIMARY KEY,
    name       TEXT NOT NULL DEFAULT '',
    language   TEXT NOT NULL DEFAULT '', -- '': the service's default
    updated_ms BIGINT NOT NULL
);

-- What a person has chosen for themselves in a company.
CREATE TABLE workspace_people (
    tenant_id  TEXT NOT NULL,
    user_id    TEXT NOT NULL,
    language   TEXT NOT NULL DEFAULT '', -- '': the company's
    theme      TEXT NOT NULL DEFAULT '', -- '': the system's, or light, dark
    email      TEXT NOT NULL DEFAULT '', -- where they get reminders, and answers to what they send
    updated_ms BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, user_id)
);

-- Permissions each role has been given once. A kit added later gives its
-- own, and a permission the company took away stays away.
CREATE TABLE workspace_role_permissions (
    tenant_id  TEXT NOT NULL,
    role_id    TEXT NOT NULL,
    permission TEXT NOT NULL,
    PRIMARY KEY (tenant_id, role_id, permission)
);
