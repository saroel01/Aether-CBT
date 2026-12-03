# Aether CBT — Quick Start (Developer)

Panduan cepat untuk menjalankan server web, frontend SvelteKit, CLI operasional, dan Panel Proktor Desktop secara lokal.

---

## Prasyarat

- **Go 1.26+** (lihat `go.mod`, CI memakai `1.26.8`)
- **Node.js 22.17+** & npm (dibutuhkan oleh Vite 8 / SvelteKit 3)
- **Git**
- *(Opsional untuk Panel Proktor Desktop)* **Wails CLI v2** (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`); di Linux modern (Ubuntu 24.04+ / Debian 13+) pastikan `libwebkit2gtk-4.1-dev` dan `libgtk-3-dev` terpasang.

---

## 1. Konfigurasi Awal

Salin `.env.example` ke `.env`, lalu isi minimal variabel berikut:

```bash
ENV=development
JWT_SECRET=<hasil: openssl rand -hex 32>
SETUP_ADMIN_PASSWORD=<sandi-admin-pertama-minimal-8-karakter>
```

> Tidak ada akun admin bawaan (`033_remove_default_admin.sql` menghapus hash default lama). Jika `SETUP_ADMIN_PASSWORD` dikosongkan, buat admin pertama lewat CLI:
> ```bash
> go run ./cmd/server create-admin --username admin --password '<sandi-minimal-8>' --role superadmin
> ```

---

## 2. Jalankan Mode Pengembangan (Web + Backend)

Dari root repositori:

```bash
npm install
cd web && npm install && cd ..
npm run dev
```

Perintah `npm run dev` menjalankan backend Go (`air`, port `3000`) dan frontend SvelteKit (`vite`, port `5173`) secara paralel.

Saat pertama kali berjalan, server otomatis:
1. Membuat `data/cbt_aether.db` (SQLite WAL + `PRAGMA foreign_keys = ON` + `busy_timeout = 5000`).
2. Menjalankan seluruh **35 berkas migrasi embedded** (`001`–`037`, terbaru `037_cek_login_force_submit.sql`) dan mencatatnya di `schema_migrations`.
3. Membuat akun `admin` dari `SETUP_ADMIN_PASSWORD` jika belum ada akun admin/superadmin aktif.

---

## 3. Isi Data Contoh (Opsional, Non-Produksi)

Di terminal terpisah:

```bash
npm run seed
# atau:
go run ./cmd/seed
```

Seeder menambahkan 3 kelas (`XII IPA 1`, `XII IPA 2`, `XII IPS 1` lengkap dengan `tingkat = XII`), 4 mata pelajaran, 2 ruang (`Ruang A`: `ruang_a` / `ruang123`, `Ruang B`: `ruang_b` / `ruang123`), dan 8 peserta (`2024001`–`2024008`, sandi `siswa123`).

> **Catatan**: Token ujian **tidak lagi diatur** di Pengaturan global. Untuk mulai menguji login peserta, buat minimal 1 paket soal → definisi ujian → **Jadwal dan gelombang** (`/admin/exam-sessions`) lalu aktifkan gelombang tersebut dan gunakan **Token ujian** gelombang.

---

## 4. Alur Login Lokal

- **Admin Sekolah**: `http://localhost:5173/admin` → login dengan `admin` dan sandi yang dikonfigurasi. Ikuti 7 langkah persiapan di Dasbor hingga beralih ke Kartu Serah Terima (tahap ke-8).
- **Pengawas Ruang**: `http://localhost:5173/supervisor/login` → login dengan akun ruang (misal `ruang_a` / `ruang123`) → diarahkan ke kokpit `/supervisor`. Pengawas bisa mengganti kata sandi sendiri melalui tombol **Ganti sandi**.
- **Peserta**: `http://localhost:5173/` atau `http://localhost:5173/student/login` → masukkan No. peserta, kata sandi, dan **Token ujian** dari gelombang yang aktif.

---

## 5. Menjalankan Panel Proktor Desktop (Wails v2)

```bash
cd desktop/frontend && npm install && cd ..
# Linux (Ubuntu 24.04+ / Debian 13+ / WebKitGTK 4.1):
wails dev -tags webkit2_41
# Windows:
wails dev
```

Untuk membangun biner distribusi Desktop (Windows & Linux):

```bash
npm run build:desktop
```

---

## 6. Perintah CLI `aether-cbt` & Utilitas

Biner server (`cmd/server`) sudah memuat seluruh utilitas operasional:

| Perintah | Fungsi |
| :--- | :--- |
| `aether-cbt serve --host 0.0.0.0 --port 3000 --data-dir data` | Menjalankan server HTTP (default jika tanpa subperintah) |
| `aether-cbt backup --db data/cbt_aether.db` | Membuat salinan backup SQLite atomik (`VACUUM INTO`) + cek integritas & FK |
| `aether-cbt restore --from data/backups/<file>.db --yes` | Memulihkan database (otomatis membuat backup keamanan pra-restore) |
| `aether-cbt create-admin --username admin --password '...' --role admin\|superadmin --force` | Membuat atau mereset akun admin/superadmin (otomatis menaikkan `token_version`) |
| `aether-cbt migrate-passwords` | Migrasi idempoten hash bcrypt untuk password peserta lama |
| `aether-cbt doctor` | Memeriksa kesehatan database, PRAGMA, izin folder, ruang disk, dan IP LAN |
| `aether-cbt version` | Menampilkan versi biner dan target OS/arsitektur |

### Skrip Root & Makefile

| Perintah | Fungsi |
| :--- | :--- |
| `npm run dev` | Menjalankan backend (`air`) + frontend SvelteKit bersamaan |
| `npm run seed` | Mengisi data simulasi (hanya non-produksi) |
| `npm run build` | Membangun static frontend di `web/build/` |
| `npm run release` | Membangun biner tunggal lintas-OS (`-tags embedweb`) beserta checksum SHA256 ke `release/` |
| `npm run build:desktop` | Membangun Panel Proktor Desktop Wails v2 |
| `npm run clean` | Menghapus artefak build (`web/.svelte-kit`, `web/build`, `bin`, `release`, `internal/webui/dist`, `desktop/frontend/dist`, `desktop/build/bin`) |
| `make clean` | Menghapus folder `bin/` dan `release/` (tidak menghapus database di `data/`) |
| `make test` | Menjalankan `go vet` dan `go test` untuk `cmd/` dan `internal/` |

---

## 7. Variabel Lingkungan Utama

| Variabel | Status | Keterangan |
| :--- | :--- | :--- |
| `JWT_SECRET` | **Wajib** | Minimal 32 karakter acak di produksi (`openssl rand -hex 32`); nilai lemah ditolak saat start. |
| `CORS_ALLOWED_ORIGINS` | **Wajib di produksi** | Daftar origin dipisah koma. |
| `SETUP_ADMIN_PASSWORD` | Start pertama | Membuat akun `admin` awal bila belum ada admin aktif. |
| `DEFAULT_TENANT_ID` | Server 1 sekolah | Tenant default saat akses melalui IP LAN / localhost tanpa subdomain. |
| `HOST`, `PORT` | Opsional | Default: semua antarmuka (`""`), port `3000`. |
| `DATA_DIR`, `DATABASE_URL`, `SOAL_DIR`, `QUEUE_DIR` | Opsional | Default: `data`, `data/cbt_aether.db`, `data/soal`, `data/queue`. |
| `TRUSTED_PROXIES` | Di balik proxy | IP/CIDR reverse proxy tepercaya untuk pembacaan IP klien asli. |
| `SEB_REQUIRED_CONFIG_KEY_HASH` | Opsional | SHA-256 hex digest config key Safe Exam Browser (kosong = browser standar diizinkan). |
| `MIGRATIONS_DIR` | Opsional | Kosong = gunakan 35 migrasi embedded di biner. |

---

## Catatan Penting Pengujian

- **Impor CSV Peserta (`/admin/students`)**: Gunakan template unduhan (`GET /api/admin/students/import-template`) berformat `no_id,nama_peserta,kelas,ruang,jenis_kelamin,password`. Kolom `kelas` dan `ruang` menerima **nama kelas/ruang** secara langsung (case-insensitive) atau ID numerik; mendukung koma (`,`) maupun titik koma (`;`). Password wajib minimal 6 karakter untuk peserta baru.
- **Konfigurasi Frontend (`web/.env`)**: `VITE_API_BASE` (default `/api` saat produksi, `http://localhost:3000/api` saat dev) dan `VITE_TENANT_ID=1`.
- **Uji API manual**: Sertakan `X-Tenant-ID: 1` sebelum login; setelah login, tenant dibaca otomatis dari klaim JWT `Authorization: Bearer <token>`.
