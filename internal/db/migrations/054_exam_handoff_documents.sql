-- The document track does not share the score-return seal. The pairing plan
-- is bound to the original transfer, and stores local IDs separately.
CREATE TABLE IF NOT EXISTS exam_handoff_document_plan (
 handoff_id TEXT PRIMARY KEY REFERENCES exam_handoff(id) DEFERRABLE INITIALLY DEFERRED,
 digest TEXT NOT NULL CHECK(length(digest)=64),
 plan TEXT NOT NULL CHECK(json_valid(plan))
);
CREATE TABLE IF NOT EXISTS exam_handoff_document_room (
 handoff_id TEXT NOT NULL REFERENCES exam_handoff_document_plan(handoff_id),
 room_key TEXT NOT NULL,
 room_id INTEGER NOT NULL REFERENCES ruang(id),
 staffing_id INTEGER NOT NULL REFERENCES invigilation(id),
 teacher1_id INTEGER NOT NULL REFERENCES teacher_account(id),
 teacher2_id INTEGER NOT NULL REFERENCES teacher_account(id),
 PRIMARY KEY(handoff_id,room_key),
 UNIQUE(handoff_id,room_id),
 CHECK(teacher1_id<>teacher2_id)
);
CREATE TABLE IF NOT EXISTS exam_handoff_document_archive (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 handoff_id TEXT NOT NULL,
 room_key TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('attendance','report')),
 version INTEGER NOT NULL CHECK(version>=1),
 attendance_version INTEGER NOT NULL CHECK(attendance_version>=1),
 attendance_digest TEXT NOT NULL CHECK(length(attendance_digest)=64),
 request_id TEXT NOT NULL,
 request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
 origin_digest TEXT NOT NULL CHECK(length(origin_digest)=64),
 pdf_sha256 TEXT NOT NULL CHECK(length(pdf_sha256)=64),
 signer TEXT NOT NULL,
 submitter_username TEXT NOT NULL,
 submitter_name TEXT NOT NULL,
 signed_at TEXT NOT NULL,
 original_wave TEXT NOT NULL CHECK(json_valid(original_wave)),
 original_snapshot TEXT NOT NULL CHECK(json_valid(original_snapshot)),
 pdf BLOB NOT NULL CHECK(length(pdf)>0),
 imported_by INTEGER NOT NULL,
 imported_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 UNIQUE(handoff_id,room_key,kind,version),
 UNIQUE(handoff_id,request_id),
 FOREIGN KEY(handoff_id,room_key) REFERENCES exam_handoff_document_room(handoff_id,room_key)
);

DROP TRIGGER IF EXISTS handoff_freeze_documents_insert;
DROP TRIGGER IF EXISTS handoff_scope_signed_exam_documents_insert;
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_documents_authority_insert
BEFORE INSERT ON signed_exam_documents
WHEN EXISTS(
 SELECT 1 FROM exam_handoff h
 WHERE h.tenant_id=NEW.tenant_id AND h.session_id=NEW.session_id
 AND h.state IN ('assigned','returned','imported','active','sealed')
 AND NOT (h.direction='destination' AND h.state IN ('active','sealed') AND EXISTS(
  SELECT 1 FROM exam_handoff_document_room r
  WHERE r.handoff_id=h.id AND r.room_id=NEW.room_id AND r.staffing_id=NEW.staffing_id
  AND NEW.submitter_teacher_id IN (r.teacher1_id,r.teacher2_id)
 ))
)
BEGIN
 SELECT RAISE(ABORT,'only the paired LAN proctors may sign this wave');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_documents_native_update
BEFORE UPDATE ON signed_exam_documents
WHEN EXISTS(SELECT 1 FROM exam_handoff h JOIN exam_handoff_document_plan p ON p.handoff_id=h.id
 WHERE (h.tenant_id=OLD.tenant_id AND h.session_id=OLD.session_id)
 OR (h.tenant_id=NEW.tenant_id AND h.session_id=NEW.session_id))
BEGIN
 SELECT RAISE(ABORT,'signed originals are immutable');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_documents_native_delete
BEFORE DELETE ON signed_exam_documents
WHEN EXISTS(SELECT 1 FROM exam_handoff h JOIN exam_handoff_document_plan p ON p.handoff_id=h.id
 WHERE h.tenant_id=OLD.tenant_id AND h.session_id=OLD.session_id)
BEGIN
 SELECT RAISE(ABORT,'signed originals are immutable');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_document_archive_immutable_update
BEFORE UPDATE ON exam_handoff_document_archive
BEGIN
 SELECT RAISE(ABORT,'signed originals are immutable');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_document_archive_immutable_delete
BEFORE DELETE ON exam_handoff_document_archive
BEGIN
 SELECT RAISE(ABORT,'signed originals are immutable');
END;
-- +goose StatementEnd
