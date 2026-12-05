-- Apps installed per tenant (ADR-0013): a manifest, the role granted to
-- the app's subject "app:<id>", and its webhook subscription, if any.
CREATE TABLE tracker_apps (
    tenant_id       TEXT    NOT NULL,
    id              TEXT    NOT NULL,
    name            TEXT    NOT NULL,
    description     TEXT    NOT NULL DEFAULT '',
    homepage        TEXT    NOT NULL DEFAULT '',
    role_id         TEXT    NOT NULL,
    projects        TEXT    NOT NULL DEFAULT '', -- project ids, space separated; '' is the whole tenant
    webhook_url     TEXT    NOT NULL DEFAULT '',
    events          TEXT    NOT NULL DEFAULT '', -- space separated
    subscription_id TEXT    NOT NULL DEFAULT '',
    installed_by    TEXT    NOT NULL,
    installed_ms    BIGINT  NOT NULL,
    PRIMARY KEY (tenant_id, id)
);

-- Remote links: things outside the tracker (a pull request, a build)
-- shown on a task, one per (task, owner, url). The owner is the authz
-- subject that wrote it, usually an app.
CREATE TABLE tracker_remote_links (
    tenant_id  TEXT   NOT NULL,
    id         TEXT   NOT NULL,
    task_id    TEXT   NOT NULL,
    owner      TEXT   NOT NULL,
    url        TEXT   NOT NULL,
    title      TEXT   NOT NULL,
    status     TEXT   NOT NULL DEFAULT '',
    tone       TEXT   NOT NULL DEFAULT '',
    updated_ms BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE UNIQUE INDEX tracker_remote_links_key ON tracker_remote_links (tenant_id, task_id, owner, url);
