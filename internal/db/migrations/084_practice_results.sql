-- Results of a quiz that is practice stay out of the scores until the teacher asks for them.
ALTER TABLE exam ADD COLUMN masuk_nilai INTEGER NOT NULL DEFAULT 0;

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_counted
BEFORE UPDATE OF masuk_nilai ON exam
WHEN NEW.masuk_nilai<>OLD.masuk_nilai
AND EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.exam_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- Only the page of Quiz Crafter can show practice that is given question by question.
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS exam_practice_insert AFTER INSERT ON exam
WHEN NEW.layar<>'crafter' AND EXISTS(SELECT 1 FROM soal_package p WHERE p.id=NEW.soal_package_id AND json_extract(NULLIF(p.grading_summary_json,''),'$.steps'))
BEGIN
 UPDATE exam SET layar='crafter' WHERE id=NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS exam_practice_update AFTER UPDATE OF soal_package_id,layar ON exam
WHEN NEW.layar<>'crafter' AND EXISTS(SELECT 1 FROM soal_package p WHERE p.id=NEW.soal_package_id AND json_extract(NULLIF(p.grading_summary_json,''),'$.steps'))
BEGIN
 UPDATE exam SET layar='crafter' WHERE id=NEW.id;
END;
-- +goose StatementEnd
