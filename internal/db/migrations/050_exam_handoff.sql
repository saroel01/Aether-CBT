-- Per-session authority is independent of the session's scheduling status.
-- A server may seal one transfer to one destination; the opaque ID survives local ID remapping.
CREATE TABLE IF NOT EXISTS exam_handoff_identity (
  tenant_id INTEGER PRIMARY KEY REFERENCES tenants(id),
  secret BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS exam_handoff_peer (
  tenant_id INTEGER NOT NULL REFERENCES tenants(id),
  id TEXT NOT NULL CHECK(length(id)=64),
  name TEXT NOT NULL,
  public_key TEXT NOT NULL,
  paired_by INTEGER NOT NULL,
  paired_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY(tenant_id,id),
  UNIQUE(tenant_id,public_key)
);

CREATE TABLE IF NOT EXISTS exam_handoff (
  id TEXT PRIMARY KEY,
  tenant_id INTEGER NOT NULL REFERENCES tenants(id),
  session_id INTEGER NOT NULL REFERENCES exam_session(id),
  peer_id TEXT NOT NULL CHECK(length(peer_id)=64),
  direction TEXT NOT NULL CHECK(direction IN ('source','destination')),
  state TEXT NOT NULL CHECK(state IN ('prepared','assigned','imported','active','sealed','returned','abandoned')),
  snapshot_digest TEXT NOT NULL CHECK(length(snapshot_digest)=64),
  return_digest TEXT CHECK(return_digest IS NULL OR length(return_digest)=64),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CHECK((direction='source' AND state IN ('prepared','assigned','returned','abandoned'))
    OR (direction='destination' AND state IN ('imported','active','sealed'))),
  CHECK((state IN ('sealed','returned')) = (return_digest IS NOT NULL)),
  FOREIGN KEY(tenant_id,peer_id) REFERENCES exam_handoff_peer(tenant_id,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_handoff_session_authority
  ON exam_handoff(tenant_id,session_id) WHERE state <> 'abandoned';

-- The transfer ID namespaces portable entity identities; their numeric IDs are
-- never compared across installations. The same portable identity cannot map to
-- multiple local entities, or vice versa, within the same transfer.
CREATE TABLE IF NOT EXISTS exam_handoff_entity (
  handoff_id TEXT NOT NULL REFERENCES exam_handoff(id),
  kind TEXT NOT NULL CHECK(kind IN ('exam','session','class','room','student','teacher','package','subject')),
  portable_id TEXT NOT NULL,
  local_id INTEGER NOT NULL CHECK(local_id>0),
  PRIMARY KEY(handoff_id,kind,portable_id),
  UNIQUE(handoff_id,kind,local_id)
);


-- The SQLite guards protect old routes and background writers, not only the
-- new transport. No rows enter this view in the ordinary single-server flow.
CREATE VIEW IF NOT EXISTS exam_handoff_run_lock AS
SELECT tenant_id,session_id FROM exam_handoff
 WHERE (direction='source' AND state IN ('assigned','returned'))
    OR (direction='destination' AND state IN ('imported','sealed'));

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_session_update
BEFORE UPDATE ON exam_session
WHEN (EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=OLD.id)
 OR EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=NEW.id))
AND NOT (NEW.status='selesai' AND OLD.status<>'selesai'
 AND NEW.id=OLD.id AND NEW.tenant_id=OLD.tenant_id AND NEW.exam_id=OLD.exam_id
 AND NEW.nama IS OLD.nama AND NEW.waktu_mulai=OLD.waktu_mulai AND NEW.waktu_selesai=OLD.waktu_selesai
 AND NEW.token=OLD.token AND NEW.deleted_at IS OLD.deleted_at
 AND NEW.key_exposure_policy=OLD.key_exposure_policy AND NEW.created_at IS OLD.created_at
 AND EXISTS(SELECT 1 FROM exam_handoff h WHERE h.session_id=OLD.id AND h.state='returned'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local session');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_session_delete
BEFORE DELETE ON exam_session
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=OLD.id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local session');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_attempt_insert
BEFORE INSERT ON cek_login
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local attempt');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_attempt_update
BEFORE UPDATE ON cek_login
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=OLD.session_id) OR EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local attempt');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_attempt_delete
BEFORE DELETE ON cek_login
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=OLD.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local attempt');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_class_insert
BEFORE INSERT ON exam_session_kelas
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local class');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_class_update
BEFORE UPDATE ON exam_session_kelas
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=OLD.session_id) OR EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local class');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_class_delete
BEFORE DELETE ON exam_session_kelas
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=OLD.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local class');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_room_insert
BEFORE INSERT ON exam_session_ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local room');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_room_update
BEFORE UPDATE ON exam_session_ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=OLD.session_id) OR EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local room');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_room_delete
BEFORE DELETE ON exam_session_ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=OLD.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to a local room');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_intake_insert
BEFORE INSERT ON submission_intake
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=NEW.tenant_id AND h.session_id=NEW.session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local intake evidence');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_intake_update
BEFORE UPDATE ON submission_intake
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=OLD.tenant_id AND h.session_id=OLD.session_id AND h.state IN ('assigned','imported','sealed')) OR EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=NEW.tenant_id AND h.session_id=NEW.session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local intake evidence');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_intake_delete
BEFORE DELETE ON submission_intake
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=OLD.tenant_id AND h.session_id=OLD.session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local intake evidence');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_documents_insert
BEFORE INSERT ON signed_exam_documents
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=NEW.tenant_id AND h.session_id=NEW.session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local documents evidence');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_documents_update
BEFORE UPDATE ON signed_exam_documents
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=OLD.tenant_id AND h.session_id=OLD.session_id AND h.state IN ('assigned','imported','sealed')) OR EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=NEW.tenant_id AND h.session_id=NEW.session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local documents evidence');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_documents_delete
BEFORE DELETE ON signed_exam_documents
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=OLD.tenant_id AND h.session_id=OLD.session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local documents evidence');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_result_insert
BEFORE INSERT ON hasil_tes
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=NEW.tenant_id AND h.session_id=NEW.exam_session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local result evidence');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_result_update
BEFORE UPDATE ON hasil_tes
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=OLD.tenant_id AND h.session_id=OLD.exam_session_id AND h.state IN ('assigned','imported','sealed')) OR EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=NEW.tenant_id AND h.session_id=NEW.exam_session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local result evidence');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_freeze_result_delete
BEFORE DELETE ON hasil_tes
WHEN EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=OLD.tenant_id AND h.session_id=OLD.exam_session_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff forbids changes to local result evidence');
END;
-- +goose StatementEnd
