-- CRM kit. Every table is per tenant; SQL runs on SQLite and Postgres.

-- A row means the tenant has been given its first stages and templates.
CREATE TABLE crm_tenants (
    tenant_id  TEXT NOT NULL PRIMARY KEY,
    created_ms BIGINT NOT NULL
);

CREATE TABLE crm_stages (
    tenant_id   TEXT NOT NULL,
    id          TEXT NOT NULL,
    name        TEXT NOT NULL,
    probability BIGINT NOT NULL, -- percent
    position    BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE crm_deals (
    tenant_id   TEXT NOT NULL,
    id          TEXT NOT NULL,
    customer_id TEXT NOT NULL,
    name        TEXT NOT NULL,
    search      TEXT NOT NULL,            -- the name in lowercase
    value       BIGINT NOT NULL,          -- in the currency's smallest unit (öre)
    currency    TEXT NOT NULL,            -- SEK
    status      TEXT NOT NULL,            -- open, won or lost
    stage_id    TEXT NOT NULL,            -- the last one while open
    reason      TEXT NOT NULL DEFAULT '', -- why it was lost
    closes      TEXT NOT NULL DEFAULT '', -- expected date, 2026-12-31
    owner_id    TEXT NOT NULL DEFAULT '',
    version     BIGINT NOT NULL,
    created_ms  BIGINT NOT NULL,
    updated_ms  BIGINT NOT NULL,
    closed_ms   BIGINT NOT NULL DEFAULT 0, -- when it was won or lost
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX crm_deals_by_status ON crm_deals (tenant_id, status, closes);
CREATE INDEX crm_deals_by_customer ON crm_deals (tenant_id, customer_id);
CREATE INDEX crm_deals_by_closed ON crm_deals (tenant_id, closed_ms);

-- The timeline: what was written, and what happened.
CREATE TABLE crm_entries (
    tenant_id   TEXT NOT NULL,
    id          TEXT NOT NULL,
    customer_id TEXT NOT NULL,
    deal_id     TEXT NOT NULL DEFAULT '',
    contact_id  TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL,             -- note, call, meeting, file, email or change
    body        TEXT NOT NULL DEFAULT '',
    data        TEXT NOT NULL DEFAULT '{}', -- JSON: an email's address and subject, what a change was
    author_id   TEXT NOT NULL,
    at_ms       BIGINT NOT NULL,           -- when it happened
    created_ms  BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX crm_entries_by_customer ON crm_entries (tenant_id, customer_id, at_ms);
CREATE INDEX crm_entries_by_deal ON crm_entries (tenant_id, deal_id, at_ms);
CREATE INDEX crm_entries_by_time ON crm_entries (tenant_id, at_ms);

-- Files of entries; their contents are in storage under <tenant>/<id>.
CREATE TABLE crm_files (
    tenant_id TEXT NOT NULL,
    id        TEXT NOT NULL,
    entry_id  TEXT NOT NULL,
    name      TEXT NOT NULL,
    size      BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX crm_files_by_entry ON crm_files (tenant_id, entry_id);

CREATE TABLE crm_followups (
    tenant_id   TEXT NOT NULL,
    id          TEXT NOT NULL,
    customer_id TEXT NOT NULL,
    deal_id     TEXT NOT NULL DEFAULT '',
    what        TEXT NOT NULL,
    due         TEXT NOT NULL,             -- 2026-12-31
    person_id   TEXT NOT NULL,             -- who does it
    reminded    TEXT NOT NULL DEFAULT '',  -- the due date they were reminded of
    created_by  TEXT NOT NULL,
    created_ms  BIGINT NOT NULL,
    done_ms     BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX crm_followups_by_due ON crm_followups (tenant_id, done_ms, due);
CREATE INDEX crm_followups_by_customer ON crm_followups (tenant_id, customer_id);
CREATE INDEX crm_followups_by_deal ON crm_followups (tenant_id, deal_id);

CREATE TABLE crm_templates (
    tenant_id TEXT NOT NULL,
    id        TEXT NOT NULL,
    name      TEXT NOT NULL,
    texts     TEXT NOT NULL, -- JSON: language to subject and text
    position  BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
