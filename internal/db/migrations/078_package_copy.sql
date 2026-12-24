-- Questions copied from other questions remember where they came from.
ALTER TABLE soal_package ADD COLUMN salinan_dari INTEGER REFERENCES soal_package(id) ON DELETE SET NULL;
