-- The questions one attempt received, in the order shown on the student's screen. Kept with
-- the result, because the answers in a submission refer to these positions. The attempt ID
-- survives a device transfer, so a new device shows the same paper.
CREATE TABLE IF NOT EXISTS exam_paper (
    attempt_id TEXT PRIMARY KEY,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    peserta_id INTEGER NOT NULL REFERENCES peserta(id) ON DELETE CASCADE,
    package_id INTEGER NOT NULL REFERENCES soal_package(id) ON DELETE CASCADE,
    paper TEXT NOT NULL CHECK(json_valid(paper)),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_exam_paper_peserta ON exam_paper(peserta_id);
