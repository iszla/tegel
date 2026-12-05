-- Comments (one reply level), watchers and labels.
CREATE TABLE tracker_comments (
    tenant_id  TEXT NOT NULL,
    id         TEXT NOT NULL,
    task_id    TEXT NOT NULL,
    parent_id  TEXT NOT NULL DEFAULT '',
    author     TEXT NOT NULL,
    body       TEXT NOT NULL,
    created_ms BIGINT NOT NULL,
    edited_ms  BIGINT NOT NULL DEFAULT 0,
    deleted_ms BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX tracker_comments_task ON tracker_comments (tenant_id, task_id, created_ms);

CREATE TABLE tracker_watchers (
    tenant_id TEXT NOT NULL,
    task_id   TEXT NOT NULL,
    user_id   TEXT NOT NULL,
    PRIMARY KEY (tenant_id, task_id, user_id)
);
CREATE INDEX tracker_watchers_user ON tracker_watchers (tenant_id, user_id);

CREATE TABLE tracker_labels (
    tenant_id TEXT NOT NULL,
    task_id   TEXT NOT NULL,
    label     TEXT NOT NULL,
    PRIMARY KEY (tenant_id, task_id, label)
);
CREATE INDEX tracker_labels_label ON tracker_labels (tenant_id, label);
