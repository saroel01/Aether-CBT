-- Explicit per-school teacher supervisor codes, snapshotted on published assignments,
-- plus optional standalone piket assignments per exam session.
ALTER TABLE teacher_account ADD COLUMN code TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_teacher_code_unique
 ON teacher_account(tenant_id, code COLLATE NOCASE)
 WHERE code <> '' AND deleted_at IS NULL;

ALTER TABLE invigilation ADD COLUMN teacher1_code TEXT NOT NULL DEFAULT '';
ALTER TABLE invigilation ADD COLUMN teacher2_code TEXT NOT NULL DEFAULT '';

ALTER TABLE school_profiles ADD COLUMN timezone TEXT NOT NULL DEFAULT 'Asia/Jakarta';

CREATE TABLE IF NOT EXISTS invigilation_piket (
 tenant_id INTEGER NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 session_id INTEGER NOT NULL REFERENCES exam_session(id) ON DELETE CASCADE,
 teacher1_id INTEGER REFERENCES teacher_account(id),
 teacher2_id INTEGER REFERENCES teacher_account(id),
 teacher1_name TEXT NOT NULL DEFAULT '',
 teacher2_name TEXT NOT NULL DEFAULT '',
 teacher1_code TEXT NOT NULL DEFAULT '',
 teacher2_code TEXT NOT NULL DEFAULT '',
 updated_by INTEGER NOT NULL,
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY (tenant_id, session_id),
 CHECK (teacher1_id IS NULL OR teacher2_id IS NULL OR teacher1_id <> teacher2_id)
);
