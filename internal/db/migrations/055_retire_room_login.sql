-- A room is a venue, never an account. Rebuild because username was UNIQUE.
-- The runner pins the connection and disables FK actions during this transaction.
CREATE TABLE ruang_055 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    nama_ruang TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME,
    UNIQUE(tenant_id, nama_ruang)
);
INSERT INTO ruang_055(id,tenant_id,nama_ruang,created_at,updated_at,deleted_at)
 SELECT id,tenant_id,nama_ruang,coalesce(created_at,CURRENT_TIMESTAMP),
        coalesce(updated_at,CURRENT_TIMESTAMP),deleted_at FROM ruang;
-- Deleted room IDs may be referenced by old snapshots. Never reuse them.
UPDATE sqlite_sequence SET seq=max(seq, coalesce((SELECT seq FROM sqlite_sequence WHERE name='ruang'),0))
 WHERE name='ruang_055';
DROP TABLE ruang;
ALTER TABLE ruang_055 RENAME TO ruang;
CREATE INDEX idx_ruang_tenant ON ruang(tenant_id);

-- DROP TABLE also dropped the two handoff guards. Keep the snapshot frozen.
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_ruang_update
BEFORE UPDATE OF nama_ruang,deleted_at,tenant_id ON ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h JOIN exam_session_ruang x ON x.session_id=h.session_id WHERE x.ruang_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_ruang_delete
BEFORE DELETE ON ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h JOIN exam_session_ruang x ON x.session_id=h.session_id WHERE x.ruang_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- Keep historical IDs and names for audit, but no credentials, room links,
-- automatic conversions to teacher accounts, or reactivation.
CREATE TABLE users_055 (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 tenant_id INTEGER NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 username TEXT NOT NULL,
 password_hash TEXT NOT NULL,
 role TEXT NOT NULL,
 full_name TEXT,
 is_active BOOLEAN DEFAULT TRUE,
 last_login DATETIME,
 created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
 updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
 deleted_at DATETIME,
 token_version INTEGER NOT NULL DEFAULT 0,
 UNIQUE(tenant_id,username),
 CHECK(role IN ('admin','superadmin') OR
      (role='supervisor' AND is_active IS 0 AND deleted_at IS NOT NULL AND password_hash=''))
);
INSERT INTO users_055(id,tenant_id,username,password_hash,role,full_name,is_active,last_login,created_at,updated_at,deleted_at,token_version)
 SELECT id,tenant_id,username,
 CASE WHEN role='supervisor' THEN '' ELSE password_hash END,role,full_name,
 CASE WHEN role='supervisor' THEN 0 ELSE is_active END,last_login,created_at,updated_at,
 CASE WHEN role='supervisor' THEN coalesce(deleted_at,CURRENT_TIMESTAMP) ELSE deleted_at END,token_version
 FROM users;
UPDATE sqlite_sequence SET seq=max(seq,coalesce((SELECT seq FROM sqlite_sequence WHERE name='users'),0))
 WHERE name='users_055';
DROP TABLE users;
ALTER TABLE users_055 RENAME TO users;
CREATE INDEX idx_users_tenant ON users(tenant_id);
