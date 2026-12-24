# Skema Database Aether CBT (SQLite 3)

**Versi Skema:** Migrasi `001` – `055` (53 berkas SQL embedded; nomor `003` dan `030` historis kosong)

**Engine:** Pure-Go SQLite 3 (`modernc.org/sqlite`, `CGO_ENABLED=0`)

---

## 1. Konfigurasi Koneksi, PRAGMA, & Runner Migrasi

Setiap koneksi database dibuka melalui `internal/db/sqlite.go` menggunakan DSN ber-pragma dan diverifikasi langsung saat startup oleh `VerifyPragmas`:

| PRAGMA | Nilai Wajib | Fungsi |
| :--- | :--- | :--- |
| `journal_mode` | `WAL` | Memungkinkan banyak pembaca paralel + satu penulis tanpa saling memblokir. |
| `foreign_keys` | `ON` | Menegakkan integritas relasional di tingkat SQLite pada setiap transaksi. |
| `busy_timeout` | `5000` (5 detik) | Menunggu lock sementara tanpa langsung gagal `SQLITE_BUSY`. |

- **Pool default**: `DB_MAX_OPEN_CONNS=25`, `DB_MAX_IDLE_CONNS=10`, `DB_CONN_MAX_LIFETIME_MIN=30`.
- **Migrasi embedded**: Semua berkas di `internal/db/migrations/*.sql` di-embed ke biner Go (`//go:embed migrations/*.sql`). `MIGRATIONS_DIR` hanya diisi bila operator ingin memuat migrasi dari disk.
- **Pelacakan versi**: Runner (`internal/db/migrate.go`) mencatat setiap berkas yang sudah dieksekusi ke tabel `schema_migrations(version TEXT PRIMARY KEY, applied_at DATETIME DEFAULT CURRENT_TIMESTAMP)` dan menjalankan tiap berkas dalam satu transaksi.

---

## 2. Daftar Lengkap Migrasi (`001` – `055`)

| No | Berkas | Ringkasan Perubahan |
| :--- | :--- | :--- |
| `001` | `001_create_tenants.sql` | Tabel `tenants` + seed tenant default (`id=1, slug='default'`). |
| `002` | `002_create_users.sql` | Tabel `users` (admin/superadmin) + indeks unik `(tenant_id, username)`. |
| `004` | `004_create_admin_user.sql` | Seed historis admin awal (kemudian dibersihkan oleh migrasi `033`). |
| `005` | `005_create_settings.sql` | Tabel `settings` per tenant (`exam_title`, `proctor_name`, `footer_text`, `token`, `is_exam_active`). |
| `006` | `006_create_ruang.sql` | Tabel `ruang` (struktur awal; diperbarui oleh migrasi 055). |
| `007` | `007_create_kelas.sql` | Tabel `kelas` per tenant. |
| `008` | `008_create_mapel.sql` | Tabel `mapel` per tenant. |
| `009` | `009_create_peserta.sql` | Tabel `peserta` per tenant + FK ke `kelas` dan `ruang`. |
| `010` | `010_create_hasil_tes.sql` | Tabel `hasil_tes` (skor, status, XML mentah `detail_xml`, `validasi`). |
| `011` | `011_create_cek_login.sql` | Tabel `cek_login` (pelacakan sesi aktif peserta). |
| `012` | `012_alter_cek_login_anticheat.sql` | Menambahkan kolom `mapel_id` dan `tab_switch_count` pada `cek_login`. |
| `013` | `013_create_kelas_mapel.sql` | Tabel relasi kurikulum `kelas_mapel`. |
| `014` | `014_create_hasil_tes_detail.sql` | Tabel `hasil_tes_detail` (jawaban & skor per butir soal, termasuk esai). |
| `015` | `015_alter_cek_login_progress.sql` | Kolom `answered_count` dan `total_questions` pada `cek_login`. |
| `016` | `016_alter_mapel_durasi.sql` | Kolom `durasi_menit` pada `mapel`. |
| `017` | `017_create_exam_upsert_indexes.sql` | Indeks unik upsert `(tenant_id, validasi)` pada `hasil_tes`. |
| `018` | `018_alter_cek_login_attempt_token.sql` | Kolom `attempt_token` pada `cek_login`. |
| `019` | `019_create_submission_queue.sql` | Tabel antrean SQLite historis `submission_queue` & `failed_submissions` (tetap ada untuk migrasi otomatis `MigrateLegacyTable`). |
| `020` | `020_alter_kelas_tingkat.sql` | Kolom `tingkat` (`X`/`XI`/`XII`/dll.) pada `kelas`. |
| `021` | `021_create_soal_package.sql` | Tabel `soal_package` (metadata paket HTML5 iSpring per tenant). |
| `022` | `022_create_exam.sql` | Tabel `exam` (definisi ujian: mapel, paket soal, durasi, KKM, acak). |
| `023` | `023_create_exam_session.sql` | Tabel `exam_session` (jadwal & gelombang ujian beserta `token` unik per gelombang). |
| `024` | `024_create_session_kelas_ruang.sql` | Tabel penautan `exam_session_kelas` dan `exam_session_ruang`. |
| `025` | `025_alter_cek_login_session.sql` | Menambahkan `session_id`, `locked`, `content_token`, & indeks unik `idx_cek_login_unique_session` pada `cek_login`. |
| `026` | `026_cek_login_content_token_unique.sql` | Indeks unik pada `cek_login.content_token` untuk akses iframe konten soal. |
| `027` | `027_password_hash_migration.sql` | Marker no-op (`SELECT 1;`) yang menandai kontrak wajib bcrypt pada `peserta.password`. |
| `028` | `028_partial_unique_active_session.sql` | Indeks parsial unik `idx_cek_login_one_active_session (tenant_id, peserta_id) WHERE session_id IS NOT NULL` (maksimal 1 sesi aktif per peserta). |
| `029` | `029_kelas_mapel_tenant.sql` | Menambahkan kolom `tenant_id` pada `kelas_mapel`, backfill dari `kelas`, dan indeks `idx_kelas_mapel_tenant`. |
| `031` | `031_hasil_tes_exam_session_fk.sql` | Menambahkan `hasil_tes.exam_session_id` (FK ke `exam_session(id)`) + indeks parsial `idx_hasil_tes_session`. |
| `032` | `032_peserta_null_fk_repair.sql` | Perbaikan FK nullable pada `peserta.kelas_id` & `peserta.ruang_id` (mengubah nilai sentinel `0` menjadi `NULL` agar `PRAGMA foreign_keys = ON` selalu valid). |
| `033` | `033_remove_default_admin.sql` | Menghapus akun `admin` bawaan jika masih menggunakan hash default `004` (`admin123`) atau hash legacy `$2a$10$wTqS%`. |
| `034` | `034_answer_key_score_source.sql` | Menambahkan `soal_package.answer_key`, `soal_package.answer_key_status`, dan `hasil_tes.score_source` (`server` / `mixed` / `client` / `unmatched`). |
| `035` | `035_create_submission_failure.sql` | Tabel `submission_failure` untuk mencatat kiriman hasil yang ditolak/gagal permanen agar tampil di UI Pengawas & Admin. |
| `036` | `036_token_version.sql` | Menambahkan `token_version INTEGER NOT NULL DEFAULT 0` pada `users`, `ruang`, dan `peserta` untuk revokasi JWT instan. |
| `037` | `037_cek_login_force_submit.sql` | Menambahkan `cek_login.force_submit INTEGER NOT NULL DEFAULT 0` untuk sinyal kirim paksa mode `trigger` ke perangkat peserta. |
| `038` | `038_submission_durable_intake.sql` | Penerimaan kiriman ujian yang tersimpan sebelum penilaian. |
| `039` | `039_attempt_lifecycle_device_transfer.sql` | Riwayat percobaan dan pemindahan perangkat. |
| `040` | `040_package_assurance_policy.sql` | Kebijakan pemeriksaan paket soal. |
| `041` | `041_submission_session_lookup.sql` | Indeks pencarian kiriman per gelombang. |
| `042` | `042_signed_exam_documents.sql` | Daftar hadir dan berita acara bertanda tangan. |
| `043` | `043_teacher_staffing.sql` | Akun pribadi guru dan penugasan pengawas. |
| `044` | `044_school_profiles.sql` | Profil dan aset sekolah. |
| `045` | `045_exam_document_submitter.sql` | Pencatatan pengirim dokumen ujian. |
| `046` | `046_schedule_piket.sql` | Penugasan piket, kode pengawas dan zona waktu. |
| `047` | `047_response_evidence.sql` | Bukti jawaban untuk analisis butir soal. |
| `048` | `048_question_blueprint.sql` | Kisi-kisi soal opsional. |
| `049` | `049_teaching_assignments.sql` | Tugas mengajar guru. |
| `050` | `050_exam_handoff.sql` | Serah terima gelombang antarserver. |
| `051` | `051_exam_handoff_snapshot_guards.sql` | Perlindungan data saat serah terima. |
| `052` | `052_exam_handoff_return_archive.sql` | Arsip hasil yang dikembalikan. |
| `053` | `053_essay_grade_audit.sql` | Riwayat koreksi esai. |
| `054` | `054_exam_handoff_documents.sql` | Pertukaran dokumen ujian bertanda tangan. |
| `055` | `055_retire_room_login.sql` | Menghapus kolom login dari ruang dan menonaktifkan akses lama tanpa mengubahnya menjadi akun guru. |

---

## 3. Tabel Inti & Kontrak Kolom Penting

### A. Multi-Tenant, Akun, & Pengaturan
- **`schema_migrations`**: `version TEXT PRIMARY KEY`, `applied_at DATETIME`.
- **`tenants`**: `id`, `slug` (UNIQUE), `name`, `logo`, `is_active`, `created_at`, `updated_at`, `deleted_at`.
- **`teacher_account`**: akun guru, kode pengawas dan status aktif. **`invigilation`** menautkan pasangan guru dengan ruang dan gelombang; akses pengawasan mengikuti penugasan terbit.
- **`users`**: `id`, `tenant_id` (FK `tenants`), `username`, `password_hash` (bcrypt cost 10, wajib), `role` (`admin` | `superadmin` untuk akun aktif), `ruang_id`, `full_name`, `is_active`, `token_version` (dibump saat ganti sandi/nonaktif), `last_login`, `created_at`, `updated_at`, `deleted_at`.
- **`settings`**: `id`, `tenant_id` (UNIQUE FK `tenants`), `exam_title`, `proctor_name`, `footer_text`, `token` *(kolom NOT NULL internal legacy — **tidak dipakai untuk login peserta**; sumber kebenaran tunggal token ujian adalah `exam_session.token`)*, `token_expiry`, `is_exam_active` *(saklar portal: mengizinkan/menutup login peserta baru)*, `data_soal_path`, `created_at`, `updated_at`.

### B. Master Data Sekolah
- **`mapel`**: `id`, `tenant_id`, `nama_mapel`, `kode_mapel`, `durasi_menit`, `created_at`, `updated_at`, `deleted_at`.
- **`kelas`**: `id`, `tenant_id`, `nama_kelas`, `tingkat`, `created_at`, `updated_at`, `deleted_at`.
- **`kelas_mapel`**: `id`, `tenant_id` (FK `tenants`), `kelas_id` (FK `kelas`), `mapel_id` (FK `mapel`), `is_active`, `created_at`.
- **`ruang`**: `id`, `tenant_id`, `nama_ruang`, `created_at`, `updated_at`, `deleted_at`.
- **`peserta`**: `id`, `tenant_id`, `no_id`, `password` (bcrypt ketat, tanpa fallback plaintext), `nama_peserta`, `kelas_id` (nullable FK `kelas`), `jenis_kelamin` (`L` | `P`), `ruang_id` (nullable FK `ruang`), `foto`, `token_version`, `created_at`, `updated_at`, `deleted_at`.

### C. Paket Soal, Definisi Ujian, & Gelombang
- **`soal_package`**: `id`, `tenant_id`, `nama`, `package_uuid` (nama folder di `data/soal/{slug}/{uuid}`, UNIQUE per tenant), `entry_path` (default `'index.html'`), `ispring_version`, `total_size`, `checksum` (SHA-256 arsip ZIP), `answer_key` (JSON kunci jawaban terekstrak), `answer_key_status` (`full` | `partial` | `none`), `uploaded_by`, `created_at`, `updated_at`, `deleted_at`.
- **`exam`**: `id`, `tenant_id`, `mapel_id` (FK `mapel`), `tingkat`, `soal_package_id` (nullable FK `soal_package`), `durasi_menit`, `kkm`, `shuffle_questions`, `shuffle_answers`, `nama`, `created_at`, `updated_at`, `deleted_at`.
- **`exam_session`**: `id`, `tenant_id`, `exam_id` (FK `exam`), `nama`, `waktu_mulai`, `waktu_selesai`, `token` (**sumber kebenaran tunggal token ujian**, 6–7 karakter tanpa `O/0/I/1`), `status` (`draft` | `terjadwal` | `aktif` | `selesai` | `dibatalkan`), `created_at`, `updated_at`, `deleted_at`.
- **`exam_session_kelas`**: `id`, `session_id` (FK `exam_session`), `kelas_id` (FK `kelas`).
- **`exam_session_ruang`**: `id`, `session_id` (FK `exam_session`), `ruang_id` (FK `ruang`) — opsional; bila kosong berarti seluruh ruang dari kelas tertaut berhak ikut.

### D. Pelaksanaan Live, Hasil, & Kegagalan Pengiriman
- **`cek_login`**: `id`, `tenant_id`, `peserta_id` (FK `peserta`), `ruang_id`, `mapel_id`, `session_id` (FK `exam_session`), `attempt_token`, `content_token` (UNIQUE parsial via `idx_cek_login_content_token_unique` untuk cookie `aether_exam`), `login_time`, `last_activity`, `ip_address`, `user_agent`, `tab_switch_count` (kembali ke 0 saat kunci dibuka), `exit_total` (`068`, jumlah keluar layar yang tidak pernah berkurang), `locked`, `answered_count`, `total_questions`, `force_submit` (`0` = normal, `1` = sinyal kirim paksa mode `trigger` dari pengawas).
  - Indeks penting: `idx_cek_login_unique_exam_session (tenant_id, peserta_id, mapel_id)` *(legacy, dipertahankan untuk kompatibilitas migrasi)*, `idx_cek_login_unique_session (tenant_id, peserta_id, session_id)`, `idx_cek_login_one_active_session (tenant_id, peserta_id) WHERE session_id IS NOT NULL`, dan `idx_cek_login_content_token_unique (content_token) WHERE content_token IS NOT NULL`.
- **`exam_answer_copy`** (`079`): satu baris per percobaan ujian yang berjalan. `attempt_id` (PK), `tenant_id`, `peserta_id` (FK `peserta`, ikut terhapus), `epoch` (nomor perangkat dari `cek_login.lease_epoch`), `rev` (nomor perubahan di perangkat itu), `answers` dan `unsure` (JSON), `position`, `answered`, `saved_at`. Baris hanya diganti bila `(epoch, rev)` lebih baru, dan dihapus setelah jawaban dinilai, kecuali setelah pengumpulan otomatis: baris itu dipakai bila waktu ditambah. Migrasi yang sama menambah `submission_intake.collected`, bernilai `auto` untuk jawaban yang dikumpulkan server saat waktu habis.
- **`hasil_tes`**: `id`, `tenant_id`, `peserta_id`, `mapel_id`, `exam_session_id` (FK `exam_session`), `skor`, `skor_maks`, `kkm`, `durasi_kerja`, `waktu_mulai`, `waktu_selesai`, `status` (`in_progress` | `submitted` | `invalid`), `validasi` (`<tenant_id>_<no_id>_<session_id>`, unik bersama `tenant_id`), `score_source` (`server` | `mixed` | `client` | `unmatched`), `detail_xml`, `created_at`, `updated_at`.
- **`hasil_tes_detail`**: `id`, `hasil_tes_id` (FK `hasil_tes`), `question_id`, `question_text`, `question_type`, `status`, `awarded_points`, `max_points`, `user_answer`, `correct_answer`, `attempts_used`, `created_at`.
- **`submission_failure`**: `id`, `tenant_id`, `no_id`, `validasi`, `attempt_token`, `error_message`, `submitted_at`, `created_at`.

### E. Tabel Historis (Upgrade Continuity)
- **`submission_queue`** & **`failed_submissions`** (`019`): Tidak lagi ditulis oleh runtime (digantikan antrean filesystem `data/queue/` dan tabel `submission_failure`). Tetap dibaca sekali saat startup oleh `FilesystemQueue.MigrateLegacyTable` agar database versi lama bermigrasi tanpa kehilangan data.

---

## 4. Backup & Integritas Database

Jangan pernah menyalin `data/cbt_aether.db` mentah saat server menyala (file `-wal` dan `-shm` bisa membuat salinan korup). Gunakan:
- **CLI**: `aether-cbt backup --db data/cbt_aether.db` (menjalankan `VACUUM INTO` atomik diikuti verifikasi `PRAGMA integrity_check` dan `PRAGMA foreign_key_check`).
- **Panel Proktor Desktop**: Tab **Pemeliharaan** → **Backup arsip (.tar.gz)** (mencakup database terverifikasi + folder paket soal).
- **Restore**: `aether-cbt restore --from <file>.db --yes` atau **Restore arsip** di Panel Proktor Desktop. Lihat [backup-restore.md](./backup-restore.md).
