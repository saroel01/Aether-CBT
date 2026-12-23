-- How long each student may work can be chosen per schedule. NULL keeps the exam's own
-- duration, which is what every schedule made before this column used.
ALTER TABLE exam_session ADD COLUMN durasi_menit INTEGER CHECK(durasi_menit IS NULL OR durasi_menit BETWEEN 1 AND 1440);
