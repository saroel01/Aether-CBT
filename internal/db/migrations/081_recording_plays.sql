-- How often a student played each recording with a limit, so that another device or a cleared
-- browser does not give the plays back.
ALTER TABLE exam_answer_copy ADD COLUMN plays TEXT NOT NULL DEFAULT '{}';
