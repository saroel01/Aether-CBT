-- An exam is a semester exam, a teacher's own quiz or a tryout. Existing exams are semester exams.
ALTER TABLE exam ADD COLUMN jenis TEXT NOT NULL DEFAULT 'semester' CHECK(jenis IN ('semester','ulangan','tryout'));
