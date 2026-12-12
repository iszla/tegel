-- tegel modules/mail: the send log. content holds a message until it is sent.
CREATE TABLE IF NOT EXISTS tegel_mail_messages (
	tenant_id  TEXT NOT NULL,
	id         TEXT NOT NULL,
	ref        TEXT NOT NULL,
	recipients TEXT NOT NULL,
	subject    TEXT NOT NULL,
	content    TEXT NOT NULL,
	status     TEXT NOT NULL,
	attempts   INTEGER NOT NULL,
	last_error TEXT NOT NULL,
	created_ms BIGINT NOT NULL,
	queued_ms  BIGINT NOT NULL,
	sent_ms    BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS tegel_mail_messages_created ON tegel_mail_messages (tenant_id, created_ms);
CREATE INDEX IF NOT EXISTS tegel_mail_messages_ref ON tegel_mail_messages (tenant_id, ref, created_ms);
CREATE INDEX IF NOT EXISTS tegel_mail_messages_prune ON tegel_mail_messages (created_ms);
