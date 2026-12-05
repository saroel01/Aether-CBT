-- P1-A: Separate server-side grading authority from client-side key exposure, and add explicit
-- session-level key exposure policy defaulting to 'unspecified' (never mutating active sessions).
ALTER TABLE soal_package ADD COLUMN client_key_exposure TEXT NOT NULL DEFAULT 'embedded_in_package';
ALTER TABLE soal_package ADD COLUMN grading_summary_json TEXT;
ALTER TABLE exam_session ADD COLUMN key_exposure_policy TEXT NOT NULL DEFAULT 'unspecified';
