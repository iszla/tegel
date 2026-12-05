-- Planning periods: named, back to back, tenant-wide. start_date and
-- end_date are inclusive YYYY-MM-DD. started_ms is when the period-start
-- record was taken (0: not yet).
CREATE TABLE tracker_periods (
    tenant_id  TEXT NOT NULL,
    id         TEXT NOT NULL,
    name       TEXT NOT NULL,
    start_date TEXT NOT NULL,
    end_date   TEXT NOT NULL,
    started_ms BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id)
);
CREATE UNIQUE INDEX tracker_periods_start ON tracker_periods (tenant_id, start_date);

-- A task's target period and planned dates ('' when unset).
ALTER TABLE tracker_tasks ADD COLUMN period_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tracker_tasks ADD COLUMN start_date TEXT NOT NULL DEFAULT '';
ALTER TABLE tracker_tasks ADD COLUMN due_date TEXT NOT NULL DEFAULT '';
CREATE INDEX tracker_tasks_period ON tracker_tasks (tenant_id, period_id);

-- History rows and intervals also carry the task's period at the time.
ALTER TABLE tracker_history ADD COLUMN period_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tracker_intervals ADD COLUMN period_id TEXT NOT NULL DEFAULT '';

-- Which tasks were in a period when it started, for planned vs. delivered.
CREATE TABLE tracker_period_starts (
    tenant_id  TEXT NOT NULL,
    period_id  TEXT NOT NULL,
    task_id    TEXT NOT NULL,
    project_id TEXT NOT NULL,
    estimate   DOUBLE PRECISION NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, period_id, task_id)
);
