-- Time per person, epic and day. task_id is '' for "no epic" time, which
-- belongs to project_id; an epic's rows follow it when it moves project.
CREATE TABLE tracker_worklogs (
    tenant_id  TEXT NOT NULL,
    user_id    TEXT NOT NULL,
    day        TEXT NOT NULL,
    project_id TEXT NOT NULL,
    task_id    TEXT NOT NULL DEFAULT '',
    minutes    INTEGER NOT NULL,
    updated_ms BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, user_id, day, project_id, task_id)
);
CREATE INDEX tracker_worklogs_project ON tracker_worklogs (tenant_id, project_id, day);
CREATE INDEX tracker_worklogs_task ON tracker_worklogs (tenant_id, task_id);
