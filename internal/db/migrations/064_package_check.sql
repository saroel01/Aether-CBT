-- Finding counts of the latest package check. NULL: not checked yet (older uploads).
ALTER TABLE soal_package ADD COLUMN check_errors INTEGER;
ALTER TABLE soal_package ADD COLUMN check_warnings INTEGER;
