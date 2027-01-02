-- The screen students see during an exam: the one of this application, or the student page of
-- Aether Quiz Crafter for questions made there, with or without the animations of its slides.
ALTER TABLE exam ADD COLUMN layar TEXT NOT NULL DEFAULT 'cbt' CHECK(layar IN ('cbt','crafter'));
ALTER TABLE exam ADD COLUMN layar_animasi INTEGER NOT NULL DEFAULT 0;

-- Other questions have no such page, also when they replace the ones of a planned exam.
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS exam_screen_insert AFTER INSERT ON exam
WHEN NEW.layar='crafter' AND NOT EXISTS(SELECT 1 FROM soal_package p WHERE p.id=NEW.soal_package_id AND p.entry_path='quiz.json')
BEGIN
 UPDATE exam SET layar='cbt',layar_animasi=0 WHERE id=NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS exam_screen_update AFTER UPDATE OF soal_package_id,layar ON exam
WHEN NEW.layar='crafter' AND NOT EXISTS(SELECT 1 FROM soal_package p WHERE p.id=NEW.soal_package_id AND p.entry_path='quiz.json')
BEGIN
 UPDATE exam SET layar='cbt',layar_animasi=0 WHERE id=NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_screen
BEFORE UPDATE OF layar,layar_animasi ON exam
WHEN (NEW.layar<>OLD.layar OR NEW.layar_animasi<>OLD.layar_animasi)
AND EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.exam_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd
