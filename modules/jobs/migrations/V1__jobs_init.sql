-- tegel modules/jobs: schedule leases (jobs.NewSQLStore) and queue items
-- (jobs.NewQueue).
CREATE TABLE IF NOT EXISTS tegel_job_leases (
	key      TEXT PRIMARY KEY,
	holder   TEXT NOT NULL,
	until_ms BIGINT NOT NULL
);
CREATE TABLE IF NOT EXISTS tegel_job_items (
	id              TEXT PRIMARY KEY,
	queue           TEXT NOT NULL,
	tenant_id       TEXT NOT NULL,
	dedup_key       TEXT NOT NULL,
	args            TEXT NOT NULL,
	state           TEXT NOT NULL,
	attempts        INTEGER NOT NULL,
	run_at_ms       BIGINT NOT NULL,
	created_ms      BIGINT NOT NULL,
	updated_ms      BIGINT NOT NULL,
	locked_until_ms BIGINT NOT NULL,
	locked_by       TEXT NOT NULL,
	last_error      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS tegel_job_items_due ON tegel_job_items (queue, state, run_at_ms);
CREATE INDEX IF NOT EXISTS tegel_job_items_finished ON tegel_job_items (queue, state, updated_ms);
-- Keys dedup against waiting items only: a running one (locked_by set) has
-- already read its inputs. Databases from before this replace the old index.
DROP INDEX IF EXISTS tegel_job_items_key;
CREATE UNIQUE INDEX IF NOT EXISTS tegel_job_items_waiting_key ON tegel_job_items (queue, tenant_id, dedup_key)
	WHERE state = 'pending' AND dedup_key <> '' AND locked_by = '';
