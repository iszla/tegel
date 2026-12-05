-- Boards: a saved filter plus columns of statuses, owned by a project.
CREATE TABLE tracker_boards (
    tenant_id  TEXT NOT NULL,
    id         TEXT NOT NULL,
    project_id TEXT NOT NULL,
    name       TEXT NOT NULL,
    filter     TEXT NOT NULL, -- JSON filter tree
    columns    TEXT NOT NULL, -- JSON [{name, statuses}]
    group_by   TEXT NOT NULL DEFAULT '',
    done_days  INTEGER NOT NULL DEFAULT 14,
    created_ms BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX tracker_boards_project ON tracker_boards (tenant_id, project_id);
