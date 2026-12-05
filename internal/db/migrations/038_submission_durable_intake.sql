-- P0-B: Durable single-source-of-truth final submission intake, quarantine, and review audit.
CREATE TABLE IF NOT EXISTS submission_intake (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    receipt_id TEXT NOT NULL UNIQUE,
    tenant_id INTEGER NOT NULL,
    peserta_id INTEGER NOT NULL,
    no_id TEXT NOT NULL,
    session_id INTEGER,
    mapel_id INTEGER,
    attempt_id TEXT NOT NULL DEFAULT '',
    attempt_token TEXT NOT NULL,
    validasi TEXT NOT NULL,
    payload_sha256 TEXT NOT NULL,
    score_raw TEXT NOT NULL DEFAULT '',
    max_score_raw TEXT NOT NULL DEFAULT '',
    detail_xml TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN (
        'accepted',
        'grading',
        'graded',
        'pending_review',
        'approved',
        'rejected',
        'failed'
    )),
    quarantine_reason TEXT NOT NULL DEFAULT '',
    submitted_at DATETIME NOT NULL,
    graded_at DATETIME,
    retry_count INTEGER NOT NULL DEFAULT 0,
    next_retry_at DATETIME,
    last_error TEXT NOT NULL DEFAULT '',
    reviewed_by INTEGER,
    reviewed_by_role TEXT NOT NULL DEFAULT '',
    review_reason TEXT NOT NULL DEFAULT '',
    reviewed_at DATETIME,
    retention_until DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- At most one canonical accepted/grading/graded/approved final submission per (tenant_id, validasi).
CREATE UNIQUE INDEX IF NOT EXISTS idx_submission_intake_final_unique
    ON submission_intake(tenant_id, validasi)
    WHERE status IN ('accepted', 'grading', 'graded', 'approved');

-- Deduplicate identical late/closed payloads within quarantine while keeping distinct attempts.
CREATE UNIQUE INDEX IF NOT EXISTS idx_submission_intake_quarantine_dedup
    ON submission_intake(tenant_id, validasi, payload_sha256)
    WHERE status = 'pending_review';

CREATE INDEX IF NOT EXISTS idx_submission_intake_worker
    ON submission_intake(status, next_retry_at, id);

CREATE INDEX IF NOT EXISTS idx_submission_intake_tenant_status
    ON submission_intake(tenant_id, status, created_at);

CREATE INDEX IF NOT EXISTS idx_submission_intake_attempt_token
    ON submission_intake(tenant_id, attempt_token);

ALTER TABLE hasil_tes ADD COLUMN receipt_id TEXT;
ALTER TABLE hasil_tes ADD COLUMN payload_sha256 TEXT;

CREATE TABLE IF NOT EXISTS submission_review_audit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    peserta_id INTEGER NOT NULL DEFAULT 0,
    session_id INTEGER,
    actor_id INTEGER NOT NULL DEFAULT 0,
    actor_role TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_submission_review_audit_tenant
    ON submission_review_audit(tenant_id, created_at);
