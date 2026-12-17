-- Capture provenance when a result is graded, not when its report is opened.
-- No backfill: changing a class or exam now cannot establish its history.
ALTER TABLE hasil_tes ADD COLUMN analysis_package_id INTEGER;
ALTER TABLE hasil_tes ADD COLUMN analysis_class_id INTEGER;
ALTER TABLE hasil_tes ADD COLUMN analysis_key_hash TEXT;
ALTER TABLE hasil_tes_detail ADD COLUMN answer_state TEXT NOT NULL DEFAULT 'unknown'
    CHECK (answer_state IN ('answered','empty','unknown'));
ALTER TABLE hasil_tes_detail ADD COLUMN response_json TEXT;
CREATE INDEX IF NOT EXISTS idx_result_analysis_package
    ON hasil_tes(tenant_id, status, analysis_package_id, exam_session_id, analysis_class_id);
