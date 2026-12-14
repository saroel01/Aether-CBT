-- Match the participant and wave before issuing or changing a device lease.
-- Deliberately non-unique: keep legacy receipts and the quarantine history.
CREATE INDEX IF NOT EXISTS idx_submission_intake_participant_session
    ON submission_intake(tenant_id, peserta_id, session_id, status);
CREATE INDEX IF NOT EXISTS idx_hasil_tes_participant_session
    ON hasil_tes(tenant_id, peserta_id, exam_session_id, status);
