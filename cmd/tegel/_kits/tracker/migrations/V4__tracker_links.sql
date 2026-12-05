-- Links between tasks. "blocks" and "duplicates" have a direction (from
-- blocks to); "relates" is stored once and read both ways.
CREATE TABLE tracker_links (
    tenant_id  TEXT NOT NULL,
    from_id    TEXT NOT NULL,
    to_id      TEXT NOT NULL,
    kind       TEXT NOT NULL,
    created_ms BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, from_id, to_id, kind)
);
CREATE INDEX tracker_links_to ON tracker_links (tenant_id, to_id, kind);
