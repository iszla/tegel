-- tegel modules/audit: the audit log.
CREATE TABLE IF NOT EXISTS tegel_audit (
	id         TEXT PRIMARY KEY,
	time_ms    BIGINT NOT NULL,
	action     TEXT NOT NULL,
	actor      TEXT NOT NULL,
	target     TEXT NOT NULL,
	ip         TEXT NOT NULL,
	user_agent TEXT NOT NULL,
	request_id TEXT NOT NULL,
	data       TEXT NOT NULL,
	tenant_id  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS tegel_audit_time ON tegel_audit (time_ms);
CREATE INDEX IF NOT EXISTS tegel_audit_actor ON tegel_audit (actor, id);
CREATE INDEX IF NOT EXISTS tegel_audit_target ON tegel_audit (target, id);
CREATE INDEX IF NOT EXISTS tegel_audit_tenant ON tegel_audit (tenant_id, id);
