-- tegel modules/automations: rules, and the log of their runs.
CREATE TABLE IF NOT EXISTS tegel_automation_rules (
	tenant_id  TEXT NOT NULL,
	id         TEXT NOT NULL,
	name       TEXT NOT NULL,
	event      TEXT NOT NULL,
	conditions TEXT NOT NULL, -- JSON
	wait_ms    BIGINT NOT NULL,
	actions    TEXT NOT NULL, -- JSON
	owner_id   TEXT NOT NULL, -- the user whose rights it runs with
	enabled    INTEGER NOT NULL,
	paused     TEXT NOT NULL, -- why it isn't enabled: manual or limit
	version    BIGINT NOT NULL,
	created_ms BIGINT NOT NULL,
	updated_ms BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS tegel_automation_rules_event ON tegel_automation_rules (tenant_id, event);

CREATE TABLE IF NOT EXISTS tegel_automation_runs (
	tenant_id   TEXT NOT NULL,
	id          TEXT NOT NULL,
	rule_id     TEXT NOT NULL,
	rule_name   TEXT NOT NULL, -- as it was then
	event       TEXT NOT NULL,
	record_id   TEXT NOT NULL,
	scope       TEXT NOT NULL,
	chain       TEXT NOT NULL, -- JSON: the rules that led to this one
	status      TEXT NOT NULL,
	reason      TEXT NOT NULL,
	message     TEXT NOT NULL,
	step        INTEGER NOT NULL, -- actions done
	did         TEXT NOT NULL, -- JSON: their types, since the rule can change
	action      TEXT NOT NULL, -- the type that failed
	created_ms  BIGINT NOT NULL,
	run_at_ms   BIGINT NOT NULL,
	started_ms  BIGINT NOT NULL,
	finished_ms BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS tegel_automation_runs_created ON tegel_automation_runs (tenant_id, created_ms);
CREATE INDEX IF NOT EXISTS tegel_automation_runs_rule ON tegel_automation_runs (tenant_id, rule_id, created_ms);
CREATE INDEX IF NOT EXISTS tegel_automation_runs_waiting ON tegel_automation_runs (tenant_id, rule_id, record_id, status);
CREATE INDEX IF NOT EXISTS tegel_automation_runs_prune ON tegel_automation_runs (created_ms);
