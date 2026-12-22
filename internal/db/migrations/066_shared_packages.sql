-- A package may cover classes of several teachers, and may be replaced by a corrected
-- export until its first exam starts. The old package is kept; every exam that used it
-- moves to the new one in the same transaction.
CREATE TABLE IF NOT EXISTS teaching_replacement (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    old_package_id INTEGER NOT NULL REFERENCES teaching_package(package_id),
    new_package_id INTEGER REFERENCES soal_package(id),
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','done','cancelled')),
    package_uuid TEXT NOT NULL,
    metadata TEXT NOT NULL,
    report TEXT NOT NULL CHECK(json_valid(report)),
    -- Labels of changed questions, offered for review in the new package's blueprint.
    suggestions TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(suggestions)),
    actor_role TEXT NOT NULL,
    actor_id INTEGER NOT NULL,
    actor_name TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at DATETIME,
    CHECK((status='done')=(new_package_id IS NOT NULL)),
    CHECK((status='pending')=(finished_at IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_teaching_replacement_open ON teaching_replacement(old_package_id) WHERE status='pending';
CREATE UNIQUE INDEX IF NOT EXISTS idx_teaching_replacement_old ON teaching_replacement(old_package_id) WHERE status='done';
CREATE UNIQUE INDEX IF NOT EXISTS idx_teaching_replacement_new ON teaching_replacement(new_package_id) WHERE new_package_id IS NOT NULL;

-- Scheduled exams stay frozen except for a recorded replacement. Running and finished
-- exams never change their questions.
DROP TRIGGER IF EXISTS teaching_package_exam_frozen;
-- +goose StatementBegin
CREATE TRIGGER teaching_package_exam_frozen BEFORE UPDATE OF mapel_id,soal_package_id ON exam
WHEN (NEW.soal_package_id IS NOT OLD.soal_package_id OR NEW.mapel_id<>OLD.mapel_id)
 AND EXISTS(SELECT 1 FROM teaching_package tp WHERE tp.tenant_id=NEW.tenant_id
   AND tp.package_id IN (NEW.soal_package_id,OLD.soal_package_id))
 AND EXISTS(SELECT 1 FROM exam_session s WHERE s.tenant_id=NEW.tenant_id AND s.exam_id=NEW.id AND s.deleted_at IS NULL
   AND (s.status IN ('aktif','selesai') OR (s.status='terjadwal' AND NOT (NEW.mapel_id=OLD.mapel_id AND EXISTS(
     SELECT 1 FROM teaching_replacement r WHERE r.tenant_id=NEW.tenant_id AND r.status='done'
     AND r.old_package_id=OLD.soal_package_id AND r.new_package_id=NEW.soal_package_id)))))
BEGIN
 SELECT RAISE(ABORT, 'teaching revision frozen');
END;
-- +goose StatementEnd

-- A question found to be wrong after the exam is corrected in the scores, for every
-- student who received it. The latest version per question applies; 'none' withdraws it.
CREATE TABLE IF NOT EXISTS item_correction (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    package_id INTEGER NOT NULL REFERENCES soal_package(id),
    question_id TEXT NOT NULL,
    version INTEGER NOT NULL CHECK(version>0),
    mode TEXT NOT NULL CHECK(mode IN ('key','all','none')),
    correct TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(correct) AND json_type(correct)='array'),
    reason TEXT NOT NULL CHECK(length(trim(reason)) BETWEEN 1 AND 500),
    actor_role TEXT NOT NULL,
    actor_id INTEGER NOT NULL,
    actor_name TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(package_id,question_id,version)
);
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS item_correction_no_update BEFORE UPDATE ON item_correction
BEGIN SELECT RAISE(ABORT,'item correction is append-only'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS item_correction_no_delete BEFORE DELETE ON item_correction
BEGIN SELECT RAISE(ABORT,'item correction is append-only'); END;
-- +goose StatementEnd

-- The score and answer row as first graded, so a correction can always be undone.
CREATE TABLE IF NOT EXISTS item_correction_result (
    result_id INTEGER PRIMARY KEY,
    base_score REAL NOT NULL
);
CREATE TABLE IF NOT EXISTS item_correction_detail (
    detail_id INTEGER PRIMARY KEY,
    result_id INTEGER NOT NULL REFERENCES item_correction_result(result_id),
    points REAL NOT NULL,
    status TEXT NOT NULL,
    correct_answer TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_item_correction_detail_result ON item_correction_detail(result_id);
