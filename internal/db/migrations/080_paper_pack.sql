-- A quiz can come in several packages. The package each attempt received is kept here, so that
-- the next student of the same session gets the one that was used least.
ALTER TABLE exam_paper ADD COLUMN session_id INTEGER;
ALTER TABLE exam_paper ADD COLUMN pack INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_exam_paper_pack ON exam_paper(session_id, package_id) WHERE pack > 0;
