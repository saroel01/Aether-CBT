# Aether CBT

**Platform Computer-Based Testing (CBT) Lintas Sistem Operasi & Multi-Tenant untuk Sekolah**

Aether CBT adalah platform ujian berbasis komputer mandiri yang dirancang untuk jaringan lokal sekolah (100% offline/intranet) maupun deployment cloud/VPS. Seluruh sistem dikompilasi menjadi aplikasi ringan berbasis **Go + Fiber v2 + pure-Go SQLite 3 (WAL mode)**, antarmuka web modern **SvelteKit 3 + Svelte 5 + TypeScript 6 + Tailwind CSS v4**, serta **Panel Proktor Desktop Wails v2** untuk **Windows 10/11** dan **Linux**.

---

## Empat Peran Utama

| Peran | Antarmuka | Tanggung Jawab |
| :--- | :--- | :--- |
| **Proktor Desktop** | Aplikasi Desktop `aether-cbt-proctor` (Windows 10/11 & Linux) | Menyalakan/menghentikan server lokal, memeriksa kesiapan 5 tahap, mengatur IP statis & firewall LAN, membuat/mereset akun admin, memantau perangkat LAN, serta backup/restore arsip `.tar.gz`. |
| **Admin Sekolah** | Portal Web `/admin` | Menyiapkan master data (`Mata pelajaran` → `Kelas dan kurikulum` → `Ruang dan pengawas` → `Peserta ujian`), mengunggah `Paket soal` iSpring HTML5, menyusun `Definisi ujian` dan `Jadwal dan gelombang` (token ujian per gelombang), mencetak kartu QR/daftar hadir/berita acara, serta mengelola hasil & ekspor di `/admin/results`. |
| **Pengawas Ruang** | Kokpit Pengawas `/supervisor` | Memproyeksikan **Token ujian** dan QR login di layar ruang, memantau progres & pelanggaran pindah tab peserta secara real-time, membuka kunci peserta **Terkunci**, melakukan **Reset**, dan **Kirim paksa** 2 mode (`trigger` / `close`). |
| **Peserta** | Portal Peserta `/` atau `/student/login` | Memindai QR kartu peserta (mengisi `no_id` otomatis) atau mengetik nomor peserta, memasukkan kata sandi & **Token ujian** dari pengawas, lalu mengerjakan ujian iSpring dengan perlindungan anti-cheat dan antrean pengiriman tahan putus koneksi. |

---

## Fitur Utama

- **Panel Proktor Desktop (Wails v2, Windows 10/11 & Linux)**:
  - Menjalankan mesin server Go secara *in-process* (tanpa sidecar) dengan pengunci *single-instance*.
  - 5 tab terstruktur: **Ringkasan** (status server, QR LAN, token gelombang aktif, checklist kesiapan 5 tahap), **Jaringan & Klien** (uji router, buka/tutup port firewall 1-klik, konfigurator IP statis/DHCP aman, monitor peserta & perangkat LAN), **Pengaturan** (host, port + cek konflik, folder data/soal, autostart OS, tema Light/Dark/System), **Pemeliharaan** (`Doctor`, manajemen akun admin, backup/restore `.tar.gz`), dan **Log Server** real-time.
- **Sumber Kebenaran Tunggal untuk Token Ujian**:
  - Setiap **Jadwal dan gelombang** (`exam_session.token`) memiliki token ujian sendiri sepanjang **6–7 karakter** (mode `Campuran`, `Huruf saja`, atau `Angka saja`) yang bebas karakter ambigu (`O`, `0`, `I`, `1`).
  - Pengaturan umum (`/admin/settings`) menyediakan saklar portal **`Izinkan login peserta baru`** (`is_exam_active`) tanpa token global.
- **Dasbor Admin Terpandu & Master Data Lengkap**:
  - Dasbor menampilkan **7 langkah persiapan berurutan** dan otomatis beralih ke **tahap ke-8 (Kartu Serah Terima / Siap Ujian)** begitu minimal satu gelombang aktif/terjadwal memiliki paket soal dan kelas tertaut.
  - CRUD penuh untuk mata pelajaran, kelas & kurikulum, ruang & pengawas, serta peserta ujian — lengkap dengan **impor CSV berbasis nama** (kolom `kelas` dan `ruang` menerima nama langsung, mendukung pemisah `,`/`;`, UTF-8 BOM, template unduhan, dan laporan error per baris secara atomik).
  - Cetak **Kartu Peserta** (QR hanya menyematkan `no_id`, tanpa token ujian), **Daftar Hadir**, dan **Berita Acara** (pengisian otomatis gelombang & jadwal ruang) dengan mode cetak Light Mode kontras tinggi.
- **Kokpit Pengawas & Kirim Paksa 2 Mode**:
  - Pemantauan ruang real-time (polling 4 detik di pengawas, 15 detik di peserta) dengan tombol **Mode proyektor**, **Buka kunci**, **Reset**, dan **Kirim paksa** 2 mode:
    1. *Kirim dari perangkat peserta yang masih terbuka* (`trigger`, via kolom `cek_login.force_submit`).
    2. *Tutup sesi (perangkat mati atau hang)* (`close`).
- **Integrasi iSpring QuizMaker & Penilaian Server**:
  - Unggah arsip ZIP HTML5 iSpring di `/admin/soal-packages`; server mengekstrak kunci jawaban otomatis untuk penilaian di sisi server (`score_source`: `server`, `mixed`, `client`, `unmatched`) serta menyuntikkan shim pengiriman yang mengarahkan hasil ke `POST /api/ispring/webhook` dengan validasi `attempt_token` dan jendela waktu (+5 menit *grace period*).
  - Antrean pengiriman berbasis filesystem (`data/queue/`) dengan batch worker SQLite WAL dan pencatatan kegagalan permanen di `submission_failure`.
- **Halaman Hasil Terpadu (`/admin/results`)**:
  - Filter berdasarkan gelombang, kelas, ruang, atau pencarian peserta; ekspor **Rekap nilai** dan **Lembar jawaban esai** dalam format **Excel (XLSX)**, **PDF**, dan **CSV**; antrean pengiriman gagal permanen; serta subhalaman **Koreksi esai** (`/admin/results/essays`) dan **Analisis butir soal** (`/admin/results/analysis`).
- **Multi-Tenant & Keamanan Produksi**:
  - Isolasi `tenant_id` di seluruh query, manajemen tenant & pembuatan admin tenant melalui UI superadmin **`/admin/tenants`**.
  - `JWT_SECRET` wajib (≥ 32 karakter acak di produksi), revokasi sesi instan via `token_version`, `bcrypt` ketat tanpa fallback plaintext, rate limit login 2 lapis (per akun + per IP), `CORS_ALLOWED_ORIGINS` wajib di produksi, batas ukuran body per rute, dan dukungan opsional Safe Exam Browser (`SEB_REQUIRED_CONFIG_KEY_HASH`).

---

## Tech Stack

- **Backend & Ops**: Go `1.26` (`CGO_ENABLED=0`), Fiber `v2`, pure-Go SQLite 3 (`modernc.org/sqlite`, WAL mode + `PRAGMA foreign_keys = ON`)
- **Web Frontend (`web/`)**: SvelteKit `3`, Svelte `5` (Runes & Snippets), TypeScript `6` (`strict: true`), Tailwind CSS `v4`, Vite `8`, Three.js (kanvas login)
- **Desktop Proctor Panel (`desktop/`)**: Wails `v2` (Go + Svelte 5 + TypeScript + Tailwind CSS v4), target Windows 10/11 (WebView2) dan Linux (WebKitGTK 4.1)
- **Ekspor & Cetak**: `excelize/v2` (XLSX), `gofpdf` (PDF), `skip2/go-qrcode` (QR PNG)

---

## Struktur Proyek

```text
aether-cbt/
├── cmd/
│   ├── server/                # Biner utama `aether-cbt` (serve, backup, restore, create-admin, migrate-passwords, doctor)
│   ├── createadmin/           # Utilitas CLI mandiri pembuat/reset akun admin
│   ├── migratepasswords/      # Utilitas CLI migrasi hash bcrypt password peserta lama
│   ├── password-generator/    # Generator kata sandi acak offline
│   └── seed/                  # Seeder data contoh (khusus non-produksi)
├── desktop/                   # Panel Proktor Desktop Wails v2 (Go + Svelte 5)
│   ├── app.go                 # Binding Wails ke internal/server.Engine & sysops
│   ├── internal/              # loghub, settings, dan sysops (Windows & Linux)
│   └── frontend/              # UI Svelte 5 + Tailwind v4 Panel Proktor
├── internal/
│   ├── api/                   # Handlers HTTP (77 rute) & middleware (auth, tenant, rate limit, SEB, headers)
│   ├── config/                # Loader & validator environment variables
│   ├── db/                    # Koneksi SQLite WAL, pragma verifier, dan 35 migrasi embedded (001–037)
│   ├── ispring/               # Parser XML quizReport & ekstraktor kunci jawaban iSpring
│   ├── migratepasswords/      # Logika idempoten rehash bcrypt
│   ├── models/                # Struct domain database/sql
│   ├── ops/                   # Backup atomik (VACUUM INTO), restore, arsip .tar.gz, doctor, kesiapan ujian
│   ├── repository/            # Query repository (exam, session, grade, soal package)
│   ├── server/                # Engine HTTP in-process, router, client tracker, body limit guard
│   ├── service/               # Scheduling service & legacy migrator
│   ├── soalpkg/               # Ekstraksi & validasi paket ZIP iSpring (anti zip-slip/zip-bomb)
│   ├── submission/            # Antrean filesystem data/queue/ & batch processor
│   ├── utils/                 # JWT, bcrypt, exam token generator (tanpa O/0/I/1), QR, response helper
│   └── webui/                 # Embed static build web (`-tags embedweb`)
├── web/                       # Aplikasi SvelteKit 3 + Svelte 5 (Portal Peserta, Pengawas, Admin)
├── scripts/                   # Builder rilis (`release.go`, `build-desktop.go`), capture XML iSpring, reset uji beban
├── tests/                     # Fixture iSpring & harness load test
└── docs/                      # Dokumentasi teknis, operasional, runbook, dan arsip historis (`docs/archive/`)
```

---

## Memulai (Getting Started)

### A. Untuk Sekolah & Proktor (Tanpa Instalasi Go / Node.js)

1. **Panel Proktor Desktop (Direkomendasikan untuk Lab/LAN Sekolah)**:
   - Jalankan aplikasi `aether-cbt-proctor` (Windows 10/11 atau Linux).
   - Buka tab **Pemeliharaan** untuk membuat akun Admin pertama jika belum ada.
   - Klik **Mulai server ujian** di tab **Ringkasan**, buka port firewall lewat tab **Jaringan & Klien**, lalu bagikan alamat LAN / QR ke perangkat Pengawas dan Peserta.
2. **Biner Tunggal CLI (`aether-cbt`)**:
   - Ekstrak paket rilis (`npm run release`) yang sudah menyematkan frontend web.
   - Buat akun admin pertama:
     ```bash
     ./aether-cbt create-admin --username admin --password '<sandi-kuat-min-8>'
     ```
   - Jalankan server:
     ```bash
     ./aether-cbt serve --port 3000
     ```
   - Subperintah bawaan lain: `backup`, `restore`, `migrate-passwords`, `doctor`, `version`, `help`.

### B. Untuk Pengembang (Developer Mode)

1. **Prasyarat**: **Go 1.26+** dan **Node.js 22.17+**.
2. Salin `.env.example` menjadi `.env`, isi `JWT_SECRET` (`openssl rand -hex 32`) dan `SETUP_ADMIN_PASSWORD`.
3. Jalankan backend + frontend (hot-reload):
   ```bash
   npm run dev
   ```
4. (Opsional) Isi data contoh pengembangan (hanya non-produksi):
   ```bash
   npm run seed
   ```
5. Build rilis produksi:
   ```bash
   npm run release        # Biner server tunggal lintas-OS (embedded frontend)
   npm run build:desktop  # Panel Proktor Desktop Wails v2
   ```

---

## Dokumentasi Lengkap

### Panduan Pengguna & Operasional
- **[QUICKSTART.md](QUICKSTART.md)** — Setup cepat developer, CLI `aether-cbt`, dan Panel Desktop.
- **[USAGE_GUIDE.md](USAGE_GUIDE.md)** — Panduan lengkap 4 peran (Proktor Desktop, Admin, Pengawas, Peserta), impor CSV berbasis nama, integrasi iSpring, dan hasil/ekspor.
- **[PANDUAN_SETUP_SERVER_DAN_JARINGAN.md](PANDUAN_SETUP_SERVER_DAN_JARINGAN.md)** — Topologi LAN sekolah, Panel Proktor Desktop Windows/Linux, firewall, IP statis, dan SOP hari-H.
- **[docs/backup-restore.md](docs/backup-restore.md)** — Prosedur backup/restore atomik (`aether-cbt` CLI & Panel Proktor Desktop).
- **[docs/credential-rotation.md](docs/credential-rotation.md)** & **[docs/PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt](docs/PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt)** — Rotasi kata sandi admin/pengawas/peserta & token gelombang.

### Deployment & Pengujian
- **[DEPLOYMENT_LINUX_VPS.md](DEPLOYMENT_LINUX_VPS.md)** — Deployment mandiri di VPS Linux + systemd + reverse proxy.
- **[DEPLOYMENT_COOLIFY.md](DEPLOYMENT_COOLIFY.md)** — Deployment kontainer Docker / Coolify.
- **[docs/production-readiness.md](docs/production-readiness.md)** — Checklist kesiapan produksi & keamanan.
- **[docs/LAB_TEST_GUIDE.md](docs/LAB_TEST_GUIDE.md)** & **[docs/LAB_TEST_CHECKLIST.md](docs/LAB_TEST_CHECKLIST.md)** — Panduan dan daftar periksa uji coba lab sekolah.
- **[docs/runbooks/queue-and-litestream.md](docs/runbooks/queue-and-litestream.md)** — Runbook antrean filesystem `data/queue/` & replikasi Litestream.

### Arsitektur & Referensi Teknis
- **[AGENTS.md](AGENTS.md)** — Pedoman rekayasa, invariant kode, dan gerbang verifikasi.
- **[PROJECT.md](PROJECT.md)** — Ringkasan arsitektur sistem dan sistem desain v2.
- **[docs/Technical_Architecture.md](docs/Technical_Architecture.md)** — Arsitektur backend, 77 rute API, keamanan, dan Wails v2.
- **[docs/Database_Schema.md](docs/Database_Schema.md)** — Skema lengkap SQLite 3 dan seluruh migrasi `001`–`037`.
- **[docs/UI_Component_Library.md](docs/UI_Component_Library.md)** — Inventaris token desain dan komponen Svelte 5 (Web & Desktop).
- **[docs/ISPRING_RESULT_INTEGRATION.md](docs/ISPRING_RESULT_INTEGRATION.md)** & **[docs/how-to-get-real-ispring-xml.md](docs/how-to-get-real-ispring-xml.md)** — Kontrak webhook XML iSpring dan penangkapan fixture asli.
- **[docs/PRD.md](docs/PRD.md)** — Product Requirements Document Aether CBT v2.
