-- Custom fields: defined per project, grouped for access, one row per
-- value (multi-selects have several).
CREATE TABLE tracker_field_groups (
    tenant_id  TEXT NOT NULL,
    id         TEXT NOT NULL,
    name       TEXT NOT NULL,
    restricted INTEGER NOT NULL DEFAULT 0, -- 1: needs tracker.field.view on fieldgroup:<id>
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE tracker_fields (
    tenant_id   TEXT NOT NULL,
    id          TEXT NOT NULL,
    project_id  TEXT NOT NULL,
    group_id    TEXT NOT NULL DEFAULT '', -- '': seen by everyone who sees the task
    name        TEXT NOT NULL,
    kind        TEXT NOT NULL,
    options     TEXT NOT NULL DEFAULT '[]', -- JSON, for selects
    type_ids    TEXT NOT NULL DEFAULT '[]', -- JSON; empty: every type
    position    INTEGER NOT NULL,
    archived_ms BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX tracker_fields_project ON tracker_fields (tenant_id, project_id);

CREATE TABLE tracker_field_values (
    tenant_id TEXT NOT NULL,
    task_id   TEXT NOT NULL,
    field_id  TEXT NOT NULL,
    value     TEXT NOT NULL,
    PRIMARY KEY (tenant_id, task_id, field_id, value)
);
CREATE INDEX tracker_field_values_field ON tracker_field_values (tenant_id, field_id, value);

-- What each user shows in each view (fields on cards, list columns): an
-- opaque JSON document the app owns.
CREATE TABLE tracker_view_prefs (
    tenant_id  TEXT NOT NULL,
    user_id    TEXT NOT NULL,
    view       TEXT NOT NULL,
    prefs      TEXT NOT NULL,
    updated_ms BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, user_id, view)
);
