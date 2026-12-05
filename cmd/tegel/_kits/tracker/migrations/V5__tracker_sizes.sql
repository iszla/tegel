-- T-shirt sizes: one map per tenant, so estimates in projects that use
-- sizes still add up with points elsewhere. A sized task keeps its size
-- and the size's value as its estimate.
CREATE TABLE tracker_sizes (
    tenant_id TEXT NOT NULL,
    id        TEXT NOT NULL,
    value     DOUBLE PRECISION NOT NULL,
    position  INTEGER NOT NULL,
    PRIMARY KEY (tenant_id, id)
);

ALTER TABLE tracker_tasks ADD COLUMN size TEXT NOT NULL DEFAULT '';
