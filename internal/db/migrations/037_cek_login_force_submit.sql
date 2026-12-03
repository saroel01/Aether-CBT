-- Tandai sesi aktif agar perangkat peserta segera memicu pengiriman jawaban iSpring.
-- Idempoten: error "duplicate column name" ditelan RunMigrations pada rerun.
ALTER TABLE cek_login ADD COLUMN force_submit INTEGER NOT NULL DEFAULT 0;
