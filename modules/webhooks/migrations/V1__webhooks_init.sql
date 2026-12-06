-- tegel modules/webhooks: subscriptions, stored deliveries and the attempt log.
CREATE TABLE IF NOT EXISTS tegel_webhook_subscriptions (
	tenant_id        TEXT NOT NULL,
	id               TEXT NOT NULL,
	url              TEXT NOT NULL,
	events           TEXT NOT NULL,
	owner            TEXT NOT NULL,
	secret           TEXT NOT NULL,
	enabled          INTEGER NOT NULL,
	disabled_reason  TEXT NOT NULL,
	failing_since_ms BIGINT NOT NULL,
	last_success_ms  BIGINT NOT NULL,
	created_ms       BIGINT NOT NULL,
	updated_ms       BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE TABLE IF NOT EXISTS tegel_webhook_deliveries (
	tenant_id       TEXT NOT NULL,
	id              TEXT NOT NULL,
	subscription_id TEXT NOT NULL,
	event           TEXT NOT NULL,
	scope           TEXT NOT NULL,
	sequence        BIGINT NOT NULL,
	payload         TEXT NOT NULL,
	created_ms      BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS tegel_webhook_deliveries_created ON tegel_webhook_deliveries (created_ms);
CREATE TABLE IF NOT EXISTS tegel_webhook_attempts (
	tenant_id       TEXT NOT NULL,
	id              TEXT NOT NULL,
	delivery_id     TEXT NOT NULL,
	subscription_id TEXT NOT NULL,
	event           TEXT NOT NULL,
	attempt         INTEGER NOT NULL,
	status          TEXT NOT NULL,
	response_code   INTEGER NOT NULL,
	latency_ms      BIGINT NOT NULL,
	response        TEXT NOT NULL,
	error           TEXT NOT NULL,
	created_ms      BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS tegel_webhook_attempts_delivery ON tegel_webhook_attempts (tenant_id, delivery_id);
CREATE INDEX IF NOT EXISTS tegel_webhook_attempts_subscription ON tegel_webhook_attempts (tenant_id, subscription_id, created_ms);
CREATE INDEX IF NOT EXISTS tegel_webhook_attempts_created ON tegel_webhook_attempts (created_ms);
