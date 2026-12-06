-- tegel modules/auth/totp: when the pending secret was created, so an
-- abandoned enrolment expires (enrolment_timeout).
ALTER TABLE tegel_totp ADD COLUMN pending_ms BIGINT NOT NULL DEFAULT 0;
