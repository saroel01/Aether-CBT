-- What students see after a tryout. Nothing is visible to them before shown_at is set.
ALTER TABLE tryout ADD COLUMN shown_at DATETIME;
ALTER TABLE tryout ADD COLUMN show_review INTEGER NOT NULL DEFAULT 1 CHECK(show_review IN (0,1));

-- The practice IRT score is worked out from everybody's answers together, once the tryout is
-- over. basis describes the answers it was made from, so that a later change is noticed.
CREATE TABLE IF NOT EXISTS tryout_calculation (
    session_id INTEGER PRIMARY KEY REFERENCES exam_session(id) ON DELETE CASCADE,
    tryout_id INTEGER NOT NULL REFERENCES tryout(id) ON DELETE CASCADE,
    basis TEXT NOT NULL,
    participants INTEGER NOT NULL,
    questions INTEGER NOT NULL,
    calculated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_tryout_calculation_tryout ON tryout_calculation(tryout_id);

-- No rows for a part with too few participants or questions.
CREATE TABLE IF NOT EXISTS tryout_irt_score (
    session_id INTEGER NOT NULL REFERENCES tryout_calculation(session_id) ON DELETE CASCADE,
    peserta_id INTEGER NOT NULL REFERENCES peserta(id) ON DELETE CASCADE,
    score INTEGER NOT NULL CHECK(score BETWEEN 200 AND 800),
    PRIMARY KEY (session_id, peserta_id)
) WITHOUT ROWID;

-- How many participants received a question and how many were fully right.
CREATE TABLE IF NOT EXISTS tryout_question (
    session_id INTEGER NOT NULL REFERENCES tryout_calculation(session_id) ON DELETE CASCADE,
    question_id TEXT NOT NULL,
    received INTEGER NOT NULL,
    correct INTEGER NOT NULL,
    PRIMARY KEY (session_id, question_id)
) WITHOUT ROWID;
