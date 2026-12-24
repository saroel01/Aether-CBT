-- A tryout can be held like the UTBK: its parts follow each other on one clock, each closes
-- the moment its time is up, and the next opens after a short pause.
ALTER TABLE tryout ADD COLUMN berurutan INTEGER NOT NULL DEFAULT 0 CHECK(berurutan IN (0,1));
ALTER TABLE tryout ADD COLUMN jeda_menit INTEGER NOT NULL DEFAULT 1 CHECK(jeda_menit BETWEEN 0 AND 60);
