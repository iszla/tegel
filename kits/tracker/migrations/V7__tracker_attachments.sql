-- Files attached to tasks; the bytes live in the attachments storage
-- directory under <tenant>/<id>.
CREATE TABLE tracker_attachments (
    tenant_id    TEXT NOT NULL,
    id           TEXT NOT NULL,
    task_id      TEXT NOT NULL,
    name         TEXT NOT NULL,
    content_type TEXT NOT NULL,
    size         BIGINT NOT NULL,
    author       TEXT NOT NULL,
    created_ms   BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX tracker_attachments_task ON tracker_attachments (tenant_id, task_id, created_ms);
