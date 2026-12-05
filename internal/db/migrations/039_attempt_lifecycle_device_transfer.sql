-- P0-C: Single active attempt lease, explicit device transfer, and immutable attempt history.
ALTER TABLE cek_login ADD COLUMN attempt_id TEXT NOT NULL DEFAULT '';
ALTER TABLE cek_login ADD COLUMN device_id TEXT NOT NULL DEFAULT '';
ALTER TABLE cek_login ADD COLUMN lease_epoch INTEGER NOT NULL DEFAULT 1;
ALTER TABLE cek_login ADD COLUMN attempt_status TEXT NOT NULL DEFAULT 'active';
ALTER TABLE cek_login ADD COLUMN transfer_pending INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS cek_login_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    attempt_id TEXT NOT NULL DEFAULT '',
    tenant_id INTEGER NOT NULL,
    peserta_id INTEGER NOT NULL,
    ruang_id INTEGER,
    mapel_id INTEGER,
    session_id INTEGER,
    attempt_token TEXT NOT NULL DEFAULT '',
    device_id TEXT NOT NULL DEFAULT '',
    lease_epoch INTEGER NOT NULL DEFAULT 1,
    attempt_status TEXT NOT NULL,
    tab_switch_count INTEGER NOT NULL DEFAULT 0,
    answered_count INTEGER NOT NULL DEFAULT 0,
    total_questions INTEGER NOT NULL DEFAULT 0,
    login_time DATETIME,
    closed_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    closed_by INTEGER NOT NULL DEFAULT 0,
    close_reason TEXT NOT NULL DEFAULT '',
    archived_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_cek_login_history_token
    ON cek_login_history(tenant_id, attempt_token);

CREATE INDEX IF NOT EXISTS idx_cek_login_history_peserta_session
    ON cek_login_history(tenant_id, peserta_id, session_id);
