-- The marks of each invigilator, kept so that a colleague can sign the same report later
-- without the first one signing again. The account and time are for the record; they are
-- not printed.
CREATE TABLE IF NOT EXISTS signed_document_ink (
    document_id INTEGER NOT NULL REFERENCES signed_exam_documents(id) ON DELETE CASCADE,
    teacher_id INTEGER NOT NULL,
    account_id INTEGER NOT NULL,
    method TEXT NOT NULL CHECK(method IN ('drawn','typed')),
    mark TEXT NOT NULL CHECK(json_valid(mark)),
    signed_at TEXT NOT NULL,
    PRIMARY KEY(document_id, teacher_id)
);
CREATE INDEX IF NOT EXISTS idx_cek_login_history_session ON cek_login_history(session_id);

-- A report now takes attendance from the exam itself, so it may refer to no signed roll call (0).
-- Copied back rather than renamed: RENAME checks every view, also ones an old schema lacks.
CREATE TABLE handoff_document_archive_copy AS SELECT * FROM exam_handoff_document_archive;
DROP TABLE exam_handoff_document_archive;
CREATE TABLE exam_handoff_document_archive (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 handoff_id TEXT NOT NULL,
 room_key TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('attendance','report')),
 version INTEGER NOT NULL CHECK(version>=1),
 attendance_version INTEGER NOT NULL CHECK(attendance_version>=1 OR (kind='report' AND attendance_version=0)),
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
INSERT INTO exam_handoff_document_archive(id,handoff_id,room_key,kind,version,attendance_version,attendance_digest,
 request_id,request_hash,origin_digest,pdf_sha256,signer,submitter_username,submitter_name,signed_at,original_wave,original_snapshot,pdf,imported_by,imported_at)
 SELECT id,handoff_id,room_key,kind,version,attendance_version,attendance_digest,
 request_id,request_hash,origin_digest,pdf_sha256,signer,submitter_username,submitter_name,signed_at,original_wave,original_snapshot,pdf,imported_by,imported_at
 FROM handoff_document_archive_copy;
DROP TABLE handoff_document_archive_copy;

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
