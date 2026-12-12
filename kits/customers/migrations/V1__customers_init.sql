-- Customers kit (ADR-0024). Every table is per tenant; SQL runs on SQLite and Postgres.

-- A company or a person the business deals with.
CREATE TABLE customers (
    tenant_id   TEXT NOT NULL,
    id          TEXT NOT NULL,
    kind        TEXT NOT NULL,            -- company or person
    name        TEXT NOT NULL,
    number      TEXT NOT NULL DEFAULT '', -- company number, 556016-0680 for Swedish ones
    vat_number  TEXT NOT NULL DEFAULT '',
    email       TEXT NOT NULL DEFAULT '',
    phone       TEXT NOT NULL DEFAULT '',
    website     TEXT NOT NULL DEFAULT '',
    address     TEXT NOT NULL DEFAULT '', -- may have several lines
    postcode    TEXT NOT NULL DEFAULT '',
    city        TEXT NOT NULL DEFAULT '',
    country     TEXT NOT NULL DEFAULT '', -- SE
    language    TEXT NOT NULL DEFAULT '', -- of what they are sent; '': the company's
    owner_id    TEXT NOT NULL DEFAULT '', -- the member who looks after them
    sort_key    TEXT NOT NULL,            -- the name, for sorting and finding duplicates
    search      TEXT NOT NULL,            -- what a search looks in, lowercase
    version     BIGINT NOT NULL,
    archived_ms BIGINT NOT NULL DEFAULT 0,
    created_ms  BIGINT NOT NULL,
    updated_ms  BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX customers_by_name ON customers (tenant_id, sort_key);
CREATE INDEX customers_by_number ON customers (tenant_id, number);
CREATE INDEX customers_by_email ON customers (tenant_id, email);

-- People to talk to at a customer.
CREATE TABLE customers_contacts (
    tenant_id   TEXT NOT NULL,
    id          TEXT NOT NULL,
    customer_id TEXT NOT NULL,
    name        TEXT NOT NULL,
    title       TEXT NOT NULL DEFAULT '',
    email       TEXT NOT NULL DEFAULT '',
    phone       TEXT NOT NULL DEFAULT '',
    created_ms  BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX customers_contacts_by_customer ON customers_contacts (tenant_id, customer_id);

CREATE TABLE customers_tags (
    tenant_id   TEXT NOT NULL,
    customer_id TEXT NOT NULL,
    tag         TEXT NOT NULL,
    PRIMARY KEY (tenant_id, customer_id, tag)
);
CREATE INDEX customers_tags_by_tag ON customers_tags (tenant_id, tag);

-- The company's own fields.
CREATE TABLE customers_fields (
    tenant_id TEXT NOT NULL,
    id        TEXT NOT NULL,
    name      TEXT NOT NULL,
    kind      TEXT NOT NULL,              -- text, number, date or choice
    choices   TEXT NOT NULL DEFAULT '[]', -- JSON, for choice
    position  BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE customers_values (
    tenant_id   TEXT NOT NULL,
    customer_id TEXT NOT NULL,
    field_id    TEXT NOT NULL,
    value       TEXT NOT NULL,
    PRIMARY KEY (tenant_id, customer_id, field_id)
);
