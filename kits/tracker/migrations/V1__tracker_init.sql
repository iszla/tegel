-- Tracker kit (ADR-0013). Every table is per tenant; SQL runs on SQLite and Postgres.

-- One row per tenant: its tracker lock (every write that touches the tree,
-- counters or history updates this row first) and its history sequence.
CREATE TABLE tracker_tenants (
    tenant_id   TEXT NOT NULL PRIMARY KEY,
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

CREATE TABLE tracker_tasks (
    tenant_id        TEXT NOT NULL,
    id               TEXT NOT NULL,
    project_id       TEXT NOT NULL,
    number           BIGINT NOT NULL,
    type_id          TEXT NOT NULL,
    parent_id        TEXT NOT NULL DEFAULT '',
    title            TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '', -- markdown
    search_text      TEXT NOT NULL DEFAULT '', -- lowercased title and plain text of the description
    status_id        TEXT NOT NULL,
    assignee_id      TEXT NOT NULL DEFAULT '',
    reporter_id      TEXT NOT NULL DEFAULT '',
    estimate         DOUBLE PRECISION NOT NULL DEFAULT 0,
    archived_ms      BIGINT NOT NULL DEFAULT 0,
    created_ms       BIGINT NOT NULL,
    updated_ms       BIGINT NOT NULL,
    version          BIGINT NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant_id, id)
);
CREATE UNIQUE INDEX tracker_tasks_number ON tracker_tasks (tenant_id, project_id, number);
CREATE INDEX tracker_tasks_parent ON tracker_tasks (tenant_id, parent_id);

-- Where a task was before it moved project: old keys keep resolving.
CREATE TABLE tracker_task_moves (
    tenant_id  TEXT NOT NULL,
    project_id TEXT NOT NULL,
    number     BIGINT NOT NULL,
    task_id    TEXT NOT NULL,
    PRIMARY KEY (tenant_id, project_id, number)
);

-- Closure table: every (ancestor, descendant) pair, including each task
-- with itself at depth 0.
CREATE TABLE tracker_closure (
    tenant_id     TEXT NOT NULL,
    ancestor_id   TEXT NOT NULL,
    descendant_id TEXT NOT NULL,
    depth         INTEGER NOT NULL,
    PRIMARY KEY (tenant_id, ancestor_id, descendant_id)
);
CREATE INDEX tracker_closure_descendant ON tracker_closure (tenant_id, descendant_id);

-- Subtree counters: the strict descendants of a task that aren't archived,
-- per project and category. A viewer sums the projects they can see.
CREATE TABLE tracker_rollups (
    tenant_id   TEXT NOT NULL,
    ancestor_id TEXT NOT NULL,
    project_id  TEXT NOT NULL,
    category    TEXT NOT NULL,
    count       BIGINT NOT NULL DEFAULT 0,
    points      DOUBLE PRECISION NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, ancestor_id, project_id, category)
);

-- Append-only change history, with the task's category and project at the
-- time of the change.
CREATE TABLE tracker_history (
    tenant_id  TEXT NOT NULL,
    seq        BIGINT NOT NULL,
    task_id    TEXT NOT NULL,
    field      TEXT NOT NULL,
    old_value  TEXT NOT NULL DEFAULT '',
    new_value  TEXT NOT NULL DEFAULT '',
    actor      TEXT NOT NULL DEFAULT '',
    time_ms    BIGINT NOT NULL,
    category   TEXT NOT NULL,
    project_id TEXT NOT NULL,
    PRIMARY KEY (tenant_id, seq)
);
CREATE INDEX tracker_history_task ON tracker_history (tenant_id, task_id, seq);

-- State intervals for reports: a new row whenever category, project or
-- estimate changes. to_ms = 0 while current.
CREATE TABLE tracker_intervals (
    tenant_id  TEXT NOT NULL,
    task_id    TEXT NOT NULL,
    from_seq   BIGINT NOT NULL,
    from_ms    BIGINT NOT NULL,
    to_ms      BIGINT NOT NULL DEFAULT 0,
    category   TEXT NOT NULL,
    project_id TEXT NOT NULL,
    estimate   DOUBLE PRECISION NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, task_id, from_seq)
);
CREATE INDEX tracker_intervals_time ON tracker_intervals (tenant_id, from_ms);
