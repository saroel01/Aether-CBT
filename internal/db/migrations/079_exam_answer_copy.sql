-- The newest answers of a running attempt, sent by the student's device every few seconds.
-- Another device continues from here. epoch is the device lease the copy came from and rev
-- counts the changes on that device, so an old copy never replaces a newer one.
CREATE TABLE IF NOT EXISTS exam_answer_copy (
    attempt_id TEXT PRIMARY KEY,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    peserta_id INTEGER NOT NULL REFERENCES peserta(id) ON DELETE CASCADE,
    epoch INTEGER NOT NULL,
    rev INTEGER NOT NULL,
    answers TEXT NOT NULL CHECK(json_valid(answers)),
    unsure TEXT NOT NULL CHECK(json_valid(unsure)),
    position INTEGER NOT NULL DEFAULT 0,
    answered INTEGER NOT NULL DEFAULT 0,
    saved_at DATETIME NOT NULL
);
-- 'auto' marks a submission that the server made from this table when the time was over.
ALTER TABLE submission_intake ADD COLUMN collected TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_submission_intake_collected ON submission_intake(session_id) WHERE collected = 'auto';
CREATE INDEX IF NOT EXISTS idx_exam_answer_copy_peserta ON exam_answer_copy(peserta_id);
CREATE INDEX IF NOT EXISTS idx_cek_login_attempt_token ON cek_login(attempt_token);
CREATE INDEX IF NOT EXISTS idx_submission_intake_attempt ON submission_intake(attempt_id);
