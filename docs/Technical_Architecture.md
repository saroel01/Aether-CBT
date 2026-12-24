# Arsitektur Teknis Aether CBT (v2)

Dokumen ini memaparkan arsitektur aktual backend Go, frontend web SvelteKit/Svelte 5, Panel Proktor Desktop Wails v2, antrean pengiriman, keamanan, serta ringkasan rute utama yang terdaftar di `internal/server/engine.go`.

---

## 1. Gambaran Sistem

```text
┌─────────────────────────────────────────────────────────────────────────┐
│             Panel Proktor Desktop (Wails v2, Win 10/11 & Linux)         │
│  desktop/app.go  ──(in-process)──►  internal/server.Engine              │
│  desktop/internal/sysops (Firewall, IP Statis, Autostart, UAC/pkexec)   │
└───────────────────────────────────────┬─────────────────────────────────┘
                                        │ HTTP/1.1 (LAN / Reverse Proxy)
        ┌───────────────────────────────┼───────────────────────────────┐
        ▼                               ▼                               ▼
┌───────────────┐               ┌───────────────┐               ┌───────────────┐
│ Portal Peserta│               │Kokpit Pengawas│               │ Portal Admin  │
│ / & /student/*│               │ /supervisor   │               │ /admin/*      │
│(Poll 15 detik)│               │(Poll 4 detik) │               │(7+1 Dashboard)│
└───────┬───────┘               └───────┬───────┘               └───────┬───────┘
        └───────────────────────────────┼───────────────────────────────┘
                                        ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                    Go Fiber v2 HTTP Server (77 rute)                    │
│  Recover → Logger/ClientTracker → Compress → BodyLimitGuard → CORS →    │
│  SecurityHeaders → TenantMiddleware → Auth/RoleMiddleware (+ SEB Guard) │
└──────────────┬───────────────────────────────────────┬──────────────────┘
               │                                       │
               ▼                                       ▼
┌────────────────────────────────┐     ┌──────────────────────────────────┐
│  Filesystem Queue (data/queue/)│     │  Pure-Go SQLite 3 (WAL + FK ON)  │
│  tmp/ → pending/ → processing/ │────►│  data/cbt_aether.db (001..055)   │
│  → done/ | failed/             │batch│  + data/soal/ (HTML5 packages)   │
└────────────────────────────────┘     └──────────────────────────────────┘
```

---

## 2. Struktur Paket Kode Aktual

- **`cmd/`**:
  - `cmd/server` (`aether-cbt`): Biner utama dengan dispatcher CLI (`serve`, `backup`, `restore`, `create-admin`, `migrate-passwords`, `doctor`, `version`, `help`) dan dukungan `-tags embedweb`.
  - `cmd/createadmin`, `cmd/migratepasswords`, `cmd/password-generator`, `cmd/seed`: Utilitas CLI pendamping.
- **`internal/`**:
  - `server/`: `Engine` in-process (dipakai bersama oleh `cmd/server` dan `desktop/`), pendaftaran 77 rute, `BodyLimitGuard`, `ClientTracker` (perangkat LAN aktif 10 menit terakhir), `StaticCacheControl`, `ProxyConfig`.
  - `api/handlers/` & `api/middleware/`: Controller HTTP, JWT + `token_version` auth, resolusi multi-tenant, rate limiter 2 lapis, `SecurityHeaders`, dan guard opsional Safe Exam Browser (`SEB_REQUIRED_CONFIG_KEY_HASH`).
  - `config/`: Pemuat dan validator env vars (`JWT_SECRET`, `CORS_ALLOWED_ORIGINS`, `HOST`, `PORT`, `DATA_DIR`, `SOAL_DIR`, `QUEUE_DIR`, pool DB, rate limit, SEB).
  - `db/`: SQLite WAL + `VerifyPragmas`, `NullableFK`, perbaikan FK `peserta`, dan migrasi tertanam (`001`–`055`).
  - `soal/`: bentuk soal Aether, pengacakan per siswa, dan pembacaan jawaban.
  - `ispring/` & `soalpkg/`: Ekstraksi ZIP aman (anti zip-slip & zip-bomb), pengubah paket iSpring ke bentuk soal Aether, penilaian, ekstraksi kunci jawaban, dan parser XML `quizReport` (13 tipe soal).
  - `submission/`: `FilesystemQueue` atomik (`tmp/` → `pending/` → `processing/` → `done/`|`failed/`) dengan backoff `-due<unix_nano>`, startup recovery, `MigrateLegacyTable`, dan batch `Worker`/`Processor`.
  - `service/` & `repository/`: Validasi jadwal/bentrok gelombang (`SchedulingService`), `LegacyMigrator`, dan query repository.
  - `ops/`: `BackupDatabase` (`VACUUM INTO` + integrity/FK check), `RestoreDatabase` (backup keamanan pra-restore), arsip `.tar.gz` DB+soal, `RunDoctor`, `GetExamReadiness`, manajemen akun admin.
  - `webui/`: Embed `internal/webui/dist` saat build `-tags embedweb`.
- **`web/`**: SvelteKit 3 SPA (`ssr = false`, `prerender = false`, `adapter-static`), Svelte 5 Runes, TypeScript 6 strict, Tailwind CSS v4, ilustrasi SVG luring.
- **`desktop/`**: Aplikasi Wails v2 (`desktop/main.go`, `desktop/app.go`, `desktop/internal/{loghub,settings,sysops}`, `desktop/frontend/`).

---

## 3. Arsitektur Panel Proktor Desktop (`desktop/`)

- **In-Process Engine**: `desktop/app.go` menjalankan `internal/server.Engine` di dalam proses yang sama (`DesktopMode: true` mengaktifkan CORS localhost + LAN otomatis) dengan `SingleInstanceLock` sehingga tidak terjadi duplikasi instance atau port bentrok.
- **Konfigurasi Persisten (`desktop/internal/settings`)**: Disimpan atomik (`0600`) di `<exe-dir>/aether-desktop.json` (mode portabel) atau `<UserConfigDir>/AetherCBT/desktop-config.json`. `JWTSecret` 32-byte hex dibuat otomatis pada startup pertama dan tidak pernah dikirim ke frontend.
- **Log & Status Real-Time (`desktop/internal/loghub`)**: Ring-buffer maksimal 500 entri; mendorong event Wails `server:log` per baris dan heartbeat `server:status` tiap 2 detik saat server berjalan. Setiap baris juga ditulis ke `<DataDir>/logs/catatan-YYYY-MM-DD.log` (30 hari, paling besar 20 MB per hari). Kunjungan yang berhasil tidak dicatat.
- **Penjaga hari ujian (`desktop/safety.go`, `desktop/backup.go`)**: event `network:changed` saat alamat IPv4 berubah, status baterai, jam, dan perangkat lain yang sudah pernah masuk. Cadangan otomatis dibuat bila isi database berubah dan tidak ada perangkat lain, dengan kunci sendiri (`backupMu`) sehingga tidak menahan nyala/mati server, lalu disalin ke folder kedua lewat nama sementara.
- **Mematikan server (`internal/server/connections.go`)**: sambungan tanpa permintaan yang berjalan langsung ditutup, sisanya setelah 3 detik, supaya HP yang diam tidak menahan nyala ulang.
- **Isolasi OS (`desktop/internal/sysops/`, `//go:build windows` & `//go:build linux`)**:
  - *Windows 10/11*: hak administrator diminta per tindakan: proses kecil dari program yang sama dijalankan lewat `ShellExecuteEx("runas")` dan argumennya diperiksa ulang (`admin_task*.go`), aturan firewall dibaca dari registry supaya akun biasa dan aturan blokir ikut terbaca, `netsh advfirewall` & `netsh interface ipv4` dengan `SysProcAttr{HideWindow: true}`, ping/TCP probe router, autostart Registry `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`.
  - *Linux*: `os.Geteuid() == 0` + eskalasi per aksi via `pkexec` (dengan perintah manual fallback), `ufw`/`firewall-cmd`, `/proc/net/route` + `nmcli` IP statis/DHCP, autostart XDG `~/.config/autostart/aether-cbt-proctor.desktop`.
  - Seluruh argumen perintah OS melewati validasi ketat (`validation.go`) tanpa interpolasi shell.

---

## 4. Keamanan & Alur Autentikasi

1. **Multi-Tenant Resolution (`middleware/tenant.go`)**:
   - Setelah login: klaim `tenant_id` di JWT selalu digunakan.
   - Sebelum login: `X-Tenant-ID` → `X-Tenant-Slug` → subdomain pertama host (kecuali `www`/`api`) → `DEFAULT_TENANT_ID`. Tanpa salah satunya di produksi, request ditolak HTTP `400`.
2. **JWT & Revokasi Instan**:
   - HS256 dengan validasi metode tanda tangan eksplisit dan `JWT_SECRET` wajib (≥ 32 karakter di produksi, menolak nilai lemah yang dikenal).
   - Klaim `tv` dicocokkan terhadap `token_version` di DB (`users`, `teacher_account`, `peserta`) pada setiap request terproteksi.
3. **Password & Rate Limiting**:
   - Semua password memakai `bcrypt` cost 10 (`CheckPasswordHash` menolak plaintext sepenuhnya).
   - Minimum panjang sandi: Admin/Superadmin & Guru ≥ 8 karakter; Peserta ≥ 6 karakter.
   - Rate limit login 2 lapis: per akun+IP+tenant (`AUTH_RATE_LIMIT_PER_MIN`, default `10`) dan per IP+tenant (`AUTH_IP_RATE_LIMIT_PER_MIN`, default `100`), mendukung `TRUSTED_PROXIES`.
4. **Batas Ukuran Body (`BodyLimitGuard`)**:
   - Umum: `2 MB`; Webhook iSpring: `1 MB`; Unggah paket soal (`POST /api/admin/soal-packages/upload`): di-stream hingga `SOAL_UPLOAD_MAX_BYTES` (default `100 MB`).
5. **Penyajian Konten Soal & Anti-Cheat**:
   - `POST /api/student/start` memvalidasi `exam_session.token`, jendela jadwal, eligiabilitas kelas/ruang, dan kunci anti-cheat, lalu menerbitkan `attempt_token` + cookie `HttpOnly` `aether_exam` (`content_token`) untuk `GET /api/exam/content/*`.
   - Jika `SEB_REQUIRED_CONFIG_KEY_HASH` disetel, middleware SEB memverifikasi header `X-SafeExamBrowser-ConfigKeyHash` pada rute login & pelaksanaan ujian peserta.
6. **Sinkronisasi Real-Time & Ketahanan Klien**:
   - Kokpit Pengawas: polling `GET /api/supervisor/cockpit` tiap **4 detik** (berhenti sementara saat tab tersembunyi).
   - Runner Peserta: polling `GET /api/student/remaining-time` tiap **15 detik** (membaca sisa waktu server, status `locked`, dan sinyal `force_submit`).
   - Antrean retry offline di sisi klien disimpan pada `localStorage`.

---

## 5. Ringkasan API

Prefix seluruh endpoint API: `/api`. Route non-`/api` dilayani oleh SPA fallback SvelteKit (`index.html`).

### A. Publik, Kesehatan, & Konten Ujian (6)
- `GET /api/health` — Pemeriksaan liveness HTTP server (`{"status": "ok"}`).
- `GET /api/qrcode?text=<str>` — Generator PNG QR Code (maks. 256 karakter).
- `POST /api/ispring/webhook` — Jalur lama untuk laporan pemutar iSpring (rate-limited, validasi `attempt_token` & grace period +5 menit, tulis ke `data/queue/`).
- `GET /api/exam/content/questions` — Soal untuk satu siswa, tanpa kunci (cookie `aether_exam`, opsional SEB).
- `GET /api/exam/content/files/:file` — Gambar, suara, dan video soal itu.
- `POST /api/exam/submit` — Penerima jawaban siswa.
- `POST /api/exam/answers` — Salinan jawaban ujian yang berjalan, sekitar 10 detik setelah berubah. Pemegangnya ditentukan header `X-Aether-Attempt`; `409` berarti perangkat lain sudah mengambil alih, `403` berarti waktunya habis. Setiap 20 detik server mengumpulkan dan menilai salinan yang waktunya lewat 5 menit tanpa kiriman dari perangkat (`RunCopyCollector`), dan membukanya lagi bila waktu ditambah.

### B. Autentikasi & Profil (5)
- `POST /api/auth/login` — Login `admin` / `superadmin`.
- `POST /api/auth/student-login` — Login peserta (`no_id`, `password`, `token` dari `exam_session.token`; memeriksa saklar `settings.is_exam_active`; opsional SEB).
- `POST /api/auth/teacher-login` — Login guru (`username`, `password`).
- `GET /api/me` — Info akun terautentikasi.
- `PUT /api/me` — Ubah profil/sandi sendiri (`admin`, `superadmin`, `teacher`; menaikkan `token_version`).

### C. Portal Peserta (7)
- `GET /api/student/active-info` — Info judul ujian & status portal aktif.
- `GET /api/student/mapels` — Daftar mapel peserta *(kontrak golden-pinned)*.
- `GET /api/student/my-sessions` — Daftar gelombang yang berhak diikuti peserta.
- `POST /api/student/start` — Memulai percobaan gelombang (wajib membawa `token` gelombang).
- `POST /api/student/infraction` — Melaporkan pelanggaran pindah tab/aplikasi (mengunci otomatis di ambang `ANTICHEAT_LOCK_THRESHOLD`).
- `POST /api/student/progress` — Pembaruan progres soal terjawab.
- `GET /api/student/remaining-time` — Sisa waktu server, status kunci, dan flag `force_submit`.

### D. Kokpit & Kontrol Pengawas

Guru memilih penugasan dari `GET /api/teacher/schedule`. Header `X-Staffing-ID` menentukan penugasan yang harus diverifikasi server untuk akses ruang dan dokumen ujian.

- `GET /api/supervisor/cockpit` — Data terpadu kokpit ruang (gelombang aktif, token, daftar peserta & status live).
- `GET /api/supervisor/room-status` — Status ruang peserta *(kontrak test-pinned)*.
- `GET /api/supervisor/settings` — Pengaturan terbatas untuk admin.
- `POST /api/supervisor/unlock` — Membuka kunci peserta yang **Terkunci**.
- `POST /api/supervisor/transfer-device` — Memindahkan ujian ke perangkat lain; jawaban di server ikut.
- `POST /api/supervisor/reset` — Mengulang ujian peserta dari awal tanpa jawabannya.
- `POST /api/supervisor/force-submit` — Mengumpulkan atau menutup ujian peserta (`mode: "trigger"` | `"saved"` | `"close"`).
- `GET /api/supervisor/submission-failures` — Daftar pengiriman gagal permanen (`submission_failure`).

### E. Hasil, Koreksi Esai, Ekspor, & Analisis (8)
- `GET /api/admin/results` — Daftar hasil ujian dengan filter `session_id`, `kelas_id`, `ruang_id`, `q`.
- `GET /api/admin/results/export/:format` — Ekspor rekap nilai (`csv` | `xlsx` | `pdf`).
- `GET /api/admin/results/export-csv` — Ekspor CSV rekap nilai *(kontrak golden-pinned)*.
- `GET /api/admin/results/export-essay/:format` — Ekspor lembar jawaban esai (`csv` | `xlsx` | `pdf`).
- `GET /api/admin/results/essays` — Daftar jawaban esai untuk koreksi.
- `POST /api/admin/results/essays/grade` — Simpan nilai koreksi esai & hitung ulang skor total (`admin`/`superadmin`).
- `GET /api/admin/results/analysis` — Analisis hasil pendidikan.
- `GET /api/admin/results/item-analysis` — Analisis tingkat kesukaran butir soal.

### F. Pengaturan, Kurikulum, CSV, & Diagnostik Antrean (8)
- `GET /api/admin/settings` & `POST /api/admin/settings` — Konfigurasi umum ujian & saklar `is_exam_active`.
- `POST /api/admin/curriculum/link`, `POST /api/admin/curriculum/unlink`, `GET /api/admin/curriculum/class/:kelas_id`.
- `GET /api/admin/students/import-template` — Unduh template CSV peserta ber-UTF-8 BOM.
- `POST /api/admin/students/import-csv` — Impor peserta CSV berbasis nama kelas/ruang (atomik, error per baris).
- `GET /api/debug/queue` — Status antrean filesystem (`pending`, `processing`, `failed`, `done`).

### G. Paket Soal, Definisi Ujian, & Jadwal Gelombang (16)
- `GET /api/admin/soal-packages`, `POST /api/admin/soal-packages/upload`, `DELETE /api/admin/soal-packages/:id`.
- `GET /api/admin/exams`, `POST /api/admin/exams`, `PUT /api/admin/exams/:id`, `DELETE /api/admin/exams/:id`.
- `GET /api/admin/exam-sessions`, `POST /api/admin/exam-sessions`, `PUT /api/admin/exam-sessions/:id`, `DELETE /api/admin/exam-sessions/:id`.
- `POST /api/admin/exam-sessions/:id/classes`, `PUT /api/admin/exam-sessions/:id/classes`.
- `POST /api/admin/exam-sessions/:id/rooms`, `PUT /api/admin/exam-sessions/:id/rooms`.
- `POST /api/admin/exam-sessions/:id/rotate-token` — Rotasi token ujian 6–7 karakter (`mixed`/`letters`/`digits`).

### H. Master Data & Akun (19)
- `GET/POST /api/students`, `PUT/DELETE /api/students/:id`.
- `GET/POST /api/classes`, `PUT/DELETE /api/classes/:id`, `PUT /api/classes/:id/tingkat`.
- `GET/POST /api/mapel`, `PUT/DELETE /api/mapel/:id`.
- `GET/POST /api/rooms`, `PUT/DELETE /api/rooms/:id`. Isian POST/PUT hanya `nama_ruang`; akun guru dan penugasan dikelola terpisah.
- `GET/POST /api/users`.

### I. Manajemen Tenant — Khusus `superadmin` (3)
- `GET /api/tenants`, `POST /api/tenants`, `POST /api/tenants/:id/admin`.
