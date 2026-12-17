-- No backfill: a student's current enrolment is not evidence of an old attempt.
-- Keep existing result class IDs, and capture new placements exactly once at
-- start, not on resume, device transfer, receipt retry, or manual grading.
ALTER TABLE cek_login ADD COLUMN analysis_class_id INTEGER;
ALTER TABLE cek_login_history ADD COLUMN analysis_class_id INTEGER;
ALTER TABLE hasil_tes ADD COLUMN analysis_room_id INTEGER;

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS capture_attempt_placement
AFTER INSERT ON cek_login
BEGIN
  UPDATE cek_login SET (analysis_class_id, ruang_id) = (
    SELECT k.id, r.id
    FROM peserta p
    LEFT JOIN exam_session s ON s.id=NEW.session_id AND s.tenant_id=p.tenant_id
    LEFT JOIN kelas k ON k.id=p.kelas_id AND k.tenant_id=p.tenant_id AND k.deleted_at IS NULL
    LEFT JOIN ruang r ON r.id=COALESCE(NEW.ruang_id,p.ruang_id)
      AND r.tenant_id=p.tenant_id
      AND (NOT EXISTS (SELECT 1 FROM exam_session_ruang WHERE session_id=s.id)
           OR EXISTS (SELECT 1 FROM exam_session_ruang WHERE session_id=s.id AND ruang_id=r.id))
    WHERE p.id=NEW.peserta_id AND p.tenant_id=NEW.tenant_id AND p.deleted_at IS NULL
      AND (s.id IS NOT NULL OR (NEW.session_id IS NULL AND NEW.mapel_id IS NOT NULL))
  ) WHERE id=NEW.id;
END;
-- +goose StatementEnd

-- Both archive paths copy ruang_id and insert before clearing the active row.
-- Preserve the original class too, including for late submissions under review.
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS archive_attempt_class
AFTER INSERT ON cek_login_history
BEGIN
  UPDATE cek_login_history SET analysis_class_id=(
    SELECT a.analysis_class_id FROM cek_login a
    WHERE a.tenant_id=NEW.tenant_id AND a.peserta_id=NEW.peserta_id
      AND a.session_id IS NEW.session_id AND a.mapel_id IS NEW.mapel_id
      AND a.attempt_token=NEW.attempt_token
      AND a.attempt_id=NEW.attempt_id
  ) WHERE id=NEW.id;
END;
-- +goose StatementEnd
