-- The due date a task's automations have been told about: each is told
-- once. Those that have passed already count as told.
ALTER TABLE tracker_tasks ADD COLUMN due_told TEXT NOT NULL DEFAULT '';
UPDATE tracker_tasks SET due_told = due_date WHERE due_date <> '' AND due_date <= CAST(CURRENT_DATE AS TEXT);
CREATE INDEX tracker_tasks_due ON tracker_tasks (tenant_id, due_date);

-- The automation that did it, in its owner's name, as it was called then.
ALTER TABLE tracker_history ADD COLUMN automation TEXT NOT NULL DEFAULT '';
ALTER TABLE tracker_comments ADD COLUMN automation TEXT NOT NULL DEFAULT '';
