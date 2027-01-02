# Aether CBT

**Platform Computer-Based Testing (CBT) Lintas Sistem Operasi & Multi-Tenant untuk Sekolah**

Aether CBT adalah platform ujian berbasis komputer mandiri yang dirancang untuk jaringan lokal sekolah (100% offline/intranet) maupun deployment cloud/VPS. Seluruh sistem dikompilasi menjadi aplikasi ringan berbasis **Go + Fiber v2 + pure-Go SQLite 3 (WAL mode)**, antarmuka web modern **SvelteKit 3 + Svelte 5 + TypeScript 6 + Tailwind CSS v4**, serta **Panel Proktor Desktop Wails v2** untuk **Windows 10/11** dan **Linux**.

---

## Atlas: alur ujian dari persiapan sampai hasil

- **Admin** menyiapkan data sekolah, paket soal dan jadwal, kemudian menangani hasil, koreksi esai, dan ekspor. Filter peserta dan sesi tetap terbawa ke rincian terkait.
- **Guru** mengakses kelas, analisis hasil dan jadwal mengawas dengan satu akun pribadi. Saat bertugas, guru dapat menayangkan token, memantau ruang dan mengirim dokumen bertanda tangan.
- **Peserta** memasukkan kata sandi sendiri, termasuk ketika kode QR sudah mengisi nomor peserta atau token. Layar ujian membedakan status tersimpan, pengiriman yang belum dikonfirmasi, dan koneksi terputus.
- **Proktor desktop** memantau kesiapan pelaksanaan, perangkat, cadangan, dan log tanpa perlu berpindah ke portal admin untuk mengelola server.

Lihat [panduan verifikasi Atlas](docs/atlas-review.md) untuk cara menjalankan tes dan menyiapkan uji coba sebelum ujian sekolah.

## Empat Peran Utama

| Peran | Antarmuka | Tanggung Jawab |
| :--- | :--- | :--- |
| **Proktor Desktop** | Aplikasi Desktop `aether-cbt-proctor` (Windows 10/11 & Linux) | Menyalakan/menghentikan server lokal, memeriksa kesiapan komputer, mengatur IP statis & firewall LAN, membuat/mereset akun admin, memantau perangkat LAN, serta mencadangkan dan memulihkan database dan paket soal (arsip Desktop, tanpa antrean berkas). |
| **Admin Sekolah** | Portal Web `/admin` | Menyiapkan master data (`Mata pelajaran` → `Kelas dan kurikulum` → `Ruang ujian` → `Peserta ujian`), mengunggah `Paket soal` iSpring HTML5, menyusun `Daftar ujian` dan `Jadwal dan gelombang`, mencetak kartu QR/daftar hadir/berita acara, serta mengelola hasil & ekspor di `/admin/results`. |
| **Guru** | Portal Guru `/teacher/login` | Menyiapkan soal untuk kelas yang ditugaskan, mengoreksi esai dan menganalisis hasil. Di **Mengawas**, guru membuka ruang sesuai jadwal terbit untuk memantau peserta dan mengelola dokumen ujian. |
| **Peserta** | Portal Peserta `/` atau `/student/login` | Memindai QR kartu peserta (mengisi nomor peserta otomatis) atau mengetik nomor peserta, memasukkan kata sandi & **Token ujian** dari pengawas, lalu mengerjakan ujian iSpring dengan perlindungan anti-cheat dan antrean pengiriman tahan putus koneksi. |

---

## Fitur Utama

- **Panel Proktor Desktop (Wails v2, Windows 10/11 & Linux)**:
  - Menjalankan mesin server Go secara *in-process* (tanpa sidecar) dengan pengunci *single-instance*.
  - Lima menu: **Beranda** (nyala/mati, alamat dan QR, kartu **Kesiapan**), **Siswa terhubung** (siapa tersambung dan siapa terputus), **Data dan akun** (akun admin, cadangan, pemeriksaan sistem), **Pengaturan** (siapa yang bisa membuka ujian, port, folder, menyala sendiri), dan **Bantuan teknis** (uji router, izin firewall, alamat tetap, catatan server).
  - Menjaga ujian tetap jalan: memberi tahu saat alamat komputer berubah, mencadangkan otomatis setelah data berubah (bisa ikut disalin ke flashdisk), menyimpan catatan harian 30 hari, dan mencegah komputer tidur selama server menyala.
- **Token Ujian Per Gelombang & Saklar Portal**:
  - Setiap **Jadwal dan gelombang** memiliki **Token ujian** sendiri sepanjang **6–7 karakter** (mode `Campuran`, `Huruf saja`, atau `Angka saja`) yang bebas karakter ambigu (`O`, `0`, `I`, `1`).
  - Pengaturan umum (`/admin/settings`) menyediakan saklar **`Izinkan login peserta baru`** untuk membuka atau menahan login peserta baru tanpa mengganggu peserta yang sedang mengerjakan.
- **Dasbor Admin Terpandu & Master Data Lengkap**:
  - Dasbor menampilkan **7 langkah persiapan berurutan** dan beralih ke **Kartu Serah Terima (Siap Ujian)** setelah minimal satu gelombang aktif/terjadwal memiliki paket soal dan kelas tertaut.
  - CRUD penuh untuk mata pelajaran, kelas & kurikulum, ruang & pengawas, serta peserta ujian — lengkap dengan **impor CSV berbasis nama** (kolom `kelas` dan `ruang` menerima nama langsung, mendukung pemisah `,`/`;`, template unduhan, dan laporan error per baris secara atomik).
  - Cetak **Kartu Peserta** (QR mengisi nomor peserta otomatis; token diambil dari pengawas), **Daftar Hadir**, dan **Berita Acara** (pengisian otomatis gelombang & jadwal ruang) dengan mode cetak kontras tinggi.
- **[Jadwal pengawas dan akun guru](docs/JADWAL_PENGAWAS.md)**: admin menugaskan dua guru per ruang dan gelombang. Guru membuka jadwal dan ruang dari akun pribadi; jadwal resmi dapat dicetak dengan pengesahan sekolah.
- **[Dokumen ujian](docs/DOKUMEN_PENGAWAS.md)**: pengawas mengisi dan menandatangani daftar hadir dan berita acara di perangkatnya. Admin dapat memeriksa penerimaan per ruang dan gelombang, lalu mengunduh PDF.
- **Kokpit Pengawas**:
  - Pemantauan ruang real-time (refresh 4 detik di pengawas, sinkronisasi 15 detik di peserta) dengan **Mode proyektor**, **Buka kunci**, **Pindah perangkat**, **Mulai ulang ujian**, dan pengumpulan jawaban, baik dari perangkat yang masih terbuka maupun dari jawaban yang tersimpan di server.
  - Jawaban tersimpan di perangkat siswa dan disalin ke server sekitar 10 detik setelah berubah. Siswa yang pindah perangkat melanjutkan dari salinan itu, dan salinan lama tidak pernah menimpa jawaban yang lebih baru. Kalau perangkat mati sampai waktu habis, salinan itu dikumpulkan dan dinilai sendiri.
- **Integrasi iSpring QuizMaker & Penilaian Server**:
  - Unggah arsip ZIP HTML5 iSpring di `/admin/soal-packages`; server membaca soal, gambar, dan kunci jawabannya. Siswa mengerjakan di layar ujian Aether, bukan di pemutar iSpring, dan kunci jawaban tidak pernah dikirim ke perangkat siswa. Jawaban dikirim ke `POST /api/exam/submit` dengan validasi `attempt_token` dan jendela toleransi (+5 menit), lalu [dinilai server](docs/penilaian-soal.md).
  - Kiriman baru yang diterima tersimpan di SQLite sebelum diproses. Penerimaan server dan nilai akhir adalah dua status berbeda. Antrean berkas `data/queue/` tetap didukung untuk kompatibilitas dengan data lama dan tetap perlu dicadangkan.
- **Halaman Hasil Terpadu (`/admin/results`)**:
  - Filter berdasarkan gelombang, kelas, ruang, atau pencarian peserta; ekspor **Rekap nilai** dan **Lembar jawaban esai** dalam format **Excel (XLSX)**, **PDF**, dan **CSV**; panel pengiriman gagal; serta subhalaman **Koreksi esai** (`/admin/results/essays`) dan **Analisis butir soal** (`/admin/results/analysis`).
- **Multi-Tenant & Keamanan Produksi**:
  - Isolasi `tenant_id` di seluruh query, manajemen tenant & pembuatan admin tenant melalui UI superadmin **`/admin/tenants`**.
  - `JWT_SECRET` wajib (≥ 32 karakter acak di produksi), revokasi sesi instan (`token_version`), `bcrypt` ketat, rate limit login 2 lapis (per akun + per IP), `CORS_ALLOWED_ORIGINS` wajib di produksi, batas ukuran body per rute, dan dukungan opsional Safe Exam Browser (`SEB_REQUIRED_CONFIG_KEY_HASH`).

---

## Tech Stack

- **Backend & Ops**: Go `1.26` (`CGO_ENABLED=0`), Fiber `v2`, pure-Go SQLite 3 (`modernc.org/sqlite`, WAL mode + `PRAGMA foreign_keys = ON`)
- **Web Frontend (`web/`)**: SvelteKit `3`, Svelte `5` (Runes & Snippets), TypeScript `6` (`strict: true`), Tailwind CSS `v4`, Vite `8`
- **Desktop Proctor Panel (`desktop/`)**: Wails `v2` (Go + Svelte 5 + TypeScript + Tailwind CSS v4), target Windows 10/11 (WebView2) dan Linux (WebKitGTK 4.1)
- **Ekspor & Cetak**: `excelize/v2` (XLSX), `gofpdf` (PDF), `skip2/go-qrcode` (QR PNG)

---

## Struktur Proyek

```text
aether-cbt/
├── cmd/
│   ├── server/                # Biner utama `aether-cbt` (serve, backup, restore, create-admin, migrate-passwords, doctor)
│   ├── createadmin/           # Utilitas CLI mandiri pembuat/reset akun admin
│   ├── migratepasswords/      # Utilitas CLI migrasi hash bcrypt password peserta
│   ├── password-generator/    # Generator kata sandi acak offline
│   └── seed/                  # Seeder data contoh (khusus non-produksi)
├── desktop/                   # Panel Proktor Desktop Wails v2 (Go + Svelte 5)
│   ├── app.go                 # Binding Wails ke internal/server.Engine & sysops
│   ├── internal/              # loghub, settings, dan sysops (Windows & Linux)
│   └── frontend/              # UI Svelte 5 + Tailwind v4 Panel Proktor
├── internal/
│   ├── api/                   # Handlers HTTP (77 rute) & middleware (auth, tenant, rate limit, SEB, headers)
│   ├── config/                # Loader & validator environment variables
│   ├── db/                    # Koneksi SQLite WAL, pragma verifier, dan migrasi embedded
│   ├── ispring/               # Parser XML quizReport & ekstraktor kunci jawaban iSpring
│   ├── migratepasswords/      # Logika idempoten rehash bcrypt
│   ├── models/                # Struct domain database/sql
│   ├── ops/                   # Backup atomik (VACUUM INTO), restore, arsip .tar.gz, doctor, kesiapan ujian
│   ├── repository/            # Query repository (exam, session, grade, soal package)
│   ├── server/                # Engine HTTP in-process, router, client tracker, body limit guard
│   ├── service/               # Scheduling service & legacy migrator
│   ├── soalpkg/               # Ekstraksi & validasi paket ZIP iSpring (anti zip-slip/zip-bomb)
│   ├── submission/            # Antrean filesystem data/queue/ & batch processor
│   ├── utils/                 # JWT, bcrypt, exam token generator, QR, response helper
│   └── webui/                 # Embed static build web (`-tags embedweb`)
├── web/                       # Aplikasi SvelteKit 3 + Svelte 5 (Portal Peserta, Guru, Admin)
├── scripts/                   # Builder rilis (`release.go`, `build-desktop.go`), capture XML iSpring, reset uji beban
├── tests/                     # Pengujian beban
└── docs/                      # Dokumentasi teknis, operasional, runbook, dan arsip (`docs/archive/`)
```

---

## Memulai (Getting Started)

### A. Untuk Sekolah & Proktor (Tanpa Instalasi Go / Node.js)

1. **Panel Proktor Desktop (Direkomendasikan untuk Lab/LAN Sekolah)**:
   - Pasang dengan satu perintah, atau unduh instaler Windows (`.exe`) dan paket Linux (`.deb`) dari [halaman rilis](https://github.com/saroel01/Aether-CBT/releases):
     ```powershell
     # Windows 10/11, di PowerShell
     irm https://raw.githubusercontent.com/saroel01/Aether-CBT/main/pasang.ps1 | iex
     ```
     ```bash
     # Ubuntu 22.04+ atau Debian 12+, di terminal
     curl -fsSL https://raw.githubusercontent.com/saroel01/Aether-CBT/main/pasang.sh | bash
     ```
   - Jalankan aplikasi **Aether CBT Proctor**.
   - Buka **Data dan akun** untuk membuat akun Admin pertama jika belum ada.
   - Tekan **Nyalakan server** di **Beranda**, ikuti kartu **Kesiapan**, lalu bagikan alamat atau kode QR ke perangkat Pengawas dan Peserta.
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
   - `create-admin` tanpa opsi peran membuat admin sekolah. Gunakan `--role superadmin` hanya untuk pengelolaan beberapa sekolah/tenant. Untuk data lama, lakukan [cadangan dan uji pemulihan pra-migrasi](DEPLOYMENT_LINUX_VPS.md#pembaruan-pertama-dari-instalasi-lama) sebelum menjalankan biner baru.

### B. Untuk Pengembang (Developer Mode)

Lihat langkah lengkap di **[QUICKSTART.md](QUICKSTART.md)**. Ringkasnya:

```bash
cp .env.example .env           # Isi JWT_SECRET & SETUP_ADMIN_PASSWORD
npm install && (cd web && npm install)
npm run dev                    # Backend :3000 + Frontend :5173
```

### Cadangan

- **Panel Proktor Desktop**: arsip `.tar.gz` berisi database dan paket soal, tanpa antrean berkas.
- **CLI `backup` / `restore`**: SQLite saja. Tidak menyertakan paket soal atau folder antrean.
- **CLI `backup-instance` / `restore-instance`**: database, paket soal, dan antrean berkas dalam format tersendiri. Hentikan semua proses penulis sebelum mencadangkan; pulihkan ke direktori baru. Berlaku untuk tata letak data yang didukung. Rinciannya ada di [panduan cadangan](docs/backup-restore.md).

---

## Dokumentasi Lengkap

### Panduan Pengguna & Operasional
- **[QUICKSTART.md](QUICKSTART.md)** — Langkah cepat menjalankan proyek di lingkungan pengembangan.
- **[USAGE_GUIDE.md](USAGE_GUIDE.md)** — Panduan lengkap 4 peran (Proktor Desktop, Admin, Guru, Peserta), impor CSV, integrasi iSpring, dan hasil/ekspor.
- **[PANDUAN_SETUP_SERVER_DAN_JARINGAN.md](PANDUAN_SETUP_SERVER_DAN_JARINGAN.md)** — Topologi LAN sekolah, Panel Proktor Desktop Windows/Linux, firewall, IP statis, dan SOP hari-H.
- **[docs/backup-restore.md](docs/backup-restore.md)** — Prosedur backup & restore (Panel Proktor Desktop & CLI `aether-cbt`).
- **[docs/credential-rotation.md](docs/credential-rotation.md)** & **[docs/PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt](docs/PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt)** — Panduan pengelolaan & rotasi kata sandi serta token gelombang.

### Deployment & Pengujian
- **[DEPLOYMENT_LINUX_VPS.md](DEPLOYMENT_LINUX_VPS.md)** — Deployment satu VPS Linux dengan Docker Compose/Nginx atau systemd, cadangan offline, dan pemulihan.
- **[DEPLOYMENT_COOLIFY.md](DEPLOYMENT_COOLIFY.md)** — Deployment kontainer Docker / Coolify.
- **[docs/production-readiness.md](docs/production-readiness.md)** — Checklist kesiapan produksi & keamanan.
- **[docs/LAB_TEST_GUIDE.md](docs/LAB_TEST_GUIDE.md)** & **[docs/LAB_TEST_CHECKLIST.md](docs/LAB_TEST_CHECKLIST.md)** — Panduan dan daftar periksa uji coba lab sekolah.
- **[docs/runbooks/queue-and-litestream.md](docs/runbooks/queue-and-litestream.md)** — Runbook antrean filesystem `data/queue/` & replikasi Litestream.

### Arsitektur & Referensi Teknis
- **[AGENTS.md](AGENTS.md)** — Pedoman rekayasa, invariant kode, dan gerbang verifikasi.
- **[PROJECT.md](PROJECT.md)** — Ringkasan arsitektur sistem dan sistem desain.
- **[docs/Technical_Architecture.md](docs/Technical_Architecture.md)** — Arsitektur backend, 77 rute API, keamanan, dan Wails v2.
- **[docs/Database_Schema.md](docs/Database_Schema.md)** — Skema lengkap SQLite 3 dan seluruh migrasi `001`–`055`.
- **[docs/UI_Component_Library.md](docs/UI_Component_Library.md)** — Inventaris token desain dan komponen Svelte 5 (Web & Desktop).
- **[docs/ISPRING_RESULT_INTEGRATION.md](docs/ISPRING_RESULT_INTEGRATION.md)** — Jalur lama untuk laporan XML iSpring.
- **[docs/penilaian-soal.md](docs/penilaian-soal.md)** — Aturan nilai tiap jenis soal.
- **[docs/PRD.md](docs/PRD.md)** — Product Requirements Document.

## Lisensi

Hak cipta (C) 2026-2027 Syahrul Hamdi.

Aether CBT adalah perangkat lunak bebas dengan lisensi [GNU Affero General Public License
versi 3](LICENSE) (AGPL-3.0-only). Anda boleh memakai, mempelajari, mengubah, dan membagikannya. Versi
yang Anda ubah harus dibagikan dengan lisensi yang sama, dan kalau versi itu dijalankan sebagai
layanan untuk orang lain, kode sumbernya harus bisa mereka peroleh.

Rilis sampai v2.0.0-rc.2 dibagikan dengan lisensi MIT. Salinan rilis itu tetap berlisensi MIT.

Lisensi ini tidak melisensikan ulang dependensi dan aset pihak ketiga yang tercantum di
[PIHAK_KETIGA.txt](PIHAK_KETIGA.txt), paket ekspor iSpring di `contoh_soal/` dan `docs/bahan-uji/`,
atau materi pihak ketiga lain dalam bahan pengujian. Semuanya tetap tunduk pada ketentuan pemegang
haknya masing-masing. Lisensi ini tidak memberikan hak atas merek pihak ketiga.
