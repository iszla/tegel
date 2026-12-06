-- When a period was added (0: before this column). The period-start job
-- skips a period added after its start date; an admin takes its
-- start record instead.
ALTER TABLE tracker_periods ADD COLUMN created_ms BIGINT NOT NULL DEFAULT 0;
