-- Tracker kit (ADR-0013). Every table is per tenant; SQL runs on SQLite and Postgres.

-- One row per tenant: its tracker lock (every write that touches the tree,
-- counters or history updates this row first) and its history sequence.
CREATE TABLE tracker_tenants (
    tenant_id   TEXT PRIMARY KEY,
    history_seq BIGINT NOT NULL DEFAULT 0,
    created_ms  BIGINT NOT NULL
);

CREATE TABLE tracker_types (
    tenant_id TEXT NOT NULL,
    id        TEXT NOT NULL,
    name      TEXT NOT NULL,
    icon      TEXT NOT NULL DEFAULT '',
    color     TEXT NOT NULL DEFAULT '',
    level     INTEGER NOT NULL,
    planning  INTEGER NOT NULL DEFAULT 0,
    position  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE tracker_statuses (
    tenant_id TEXT NOT NULL,
    id        TEXT NOT NULL,
    name      TEXT NOT NULL,
    category  TEXT NOT NULL, -- todo, in_progress, blocked, done
    position  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE tracker_projects (
    tenant_id       TEXT NOT NULL,
    id              TEXT NOT NULL,
    key             TEXT NOT NULL,
    name            TEXT NOT NULL,
    private         INTEGER NOT NULL DEFAULT 0,
    estimate_scheme TEXT NOT NULL DEFAULT 'none', -- none, points, sizes
    worklogs        INTEGER NOT NULL DEFAULT 0,
    next_number     BIGINT NOT NULL DEFAULT 1,
    archived_ms     BIGINT NOT NULL DEFAULT 0,
    created_ms      BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE UNIQUE INDEX tracker_projects_key ON tracker_projects (tenant_id, key);

-- Every key a project has had: reserved forever, and resolves old task keys.
CREATE TABLE tracker_project_keys (
    tenant_id  TEXT NOT NULL,
    key        TEXT NOT NULL,
    project_id TEXT NOT NULL,
    PRIMARY KEY (tenant_id, key)
);
