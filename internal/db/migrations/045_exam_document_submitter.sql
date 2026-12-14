-- An archived submission records the logged-in teacher, separately from
-- the handwritten marks and names frozen in the snapshot. Legacy room
-- submissions had no personal authentication: do not infer one.
ALTER TABLE signed_exam_documents ADD COLUMN submitter_teacher_id INTEGER;
ALTER TABLE signed_exam_documents ADD COLUMN staffing_id INTEGER;
