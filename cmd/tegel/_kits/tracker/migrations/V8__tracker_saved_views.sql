-- Saved list views: the list's query string under a name, for the owner
-- alone, a project's viewers or the whole tenant.
CREATE TABLE tracker_saved_views (
    tenant_id  TEXT NOT NULL,
    id         TEXT NOT NULL,
    name       TEXT NOT NULL,
    scope      TEXT NOT NULL,
    owner      TEXT NOT NULL,
    project_id TEXT NOT NULL DEFAULT '',
    query      TEXT NOT NULL,
    created_ms BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX tracker_saved_views_owner ON tracker_saved_views (tenant_id, owner);
