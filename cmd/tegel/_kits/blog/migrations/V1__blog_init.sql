-- Blog kit. Every table is per tenant; times are UTC text
-- (2006-01-02T15:04:05.000000Z), which sorts correctly on SQLite and Postgres.

CREATE TABLE blog_posts (
    id         TEXT PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    slug       TEXT NOT NULL,
    title      TEXT NOT NULL,
    summary    TEXT NOT NULL DEFAULT '',
    body_json  TEXT NOT NULL,
    body_html  TEXT NOT NULL DEFAULT '',
    body_text  TEXT NOT NULL DEFAULT '',
    author_id  TEXT NOT NULL,
    -- draft, published or unpublished; published with publish_at in the
    -- future is scheduled.
    status     TEXT NOT NULL,
    publish_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX blog_posts_slug ON blog_posts (tenant_id, slug);
CREATE INDEX blog_posts_feed ON blog_posts (tenant_id, status, publish_at);

CREATE TABLE blog_tags (
    tenant_id TEXT NOT NULL,
    post_id   TEXT NOT NULL REFERENCES blog_posts (id) ON DELETE CASCADE,
    tag       TEXT NOT NULL,
    PRIMARY KEY (tenant_id, post_id, tag)
);
CREATE INDEX blog_tags_tag ON blog_tags (tenant_id, tag);

-- Old slugs of published posts answer with a 301 to the current one.
CREATE TABLE blog_redirects (
    tenant_id  TEXT NOT NULL,
    old_slug   TEXT NOT NULL,
    post_id    TEXT NOT NULL REFERENCES blog_posts (id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    PRIMARY KEY (tenant_id, old_slug)
);

CREATE TABLE blog_images (
    id           TEXT PRIMARY KEY,
    tenant_id    TEXT NOT NULL,
    content_type TEXT NOT NULL,
    width        INTEGER NOT NULL,
    height       INTEGER NOT NULL,
    -- comma-separated widths of the variants made so far
    variants     TEXT NOT NULL DEFAULT '',
    uploaded_by  TEXT NOT NULL,
    created_at   TEXT NOT NULL
);
CREATE INDEX blog_images_tenant ON blog_images (tenant_id, created_at);
