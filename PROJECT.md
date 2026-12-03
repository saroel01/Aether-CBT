# Aether CBT — Gambaran Proyek & Sistem Desain (v2)

Dokumen ini merangkum arsitektur produk, prinsip desain antarmuka, dan struktur teknis **Aether CBT v2** yang sedang aktif di repositori. *(Catatan: laporan status historis dan kajian UX pra-perombakan diarsipkan di `docs/archive/`.)*

---

## 1. Tujuan & Cakupan Sistem

Aether CBT adalah platform ujian sekolah berbasis komputer (CBT) lintas sistem operasi dan multi-tenant yang berjalan 100% mandiri di jaringan LAN sekolah maupun di VPS/cloud:

- **Backend & CLI (`cmd/server`, `internal/`)**: Go `1.26` + Fiber `v2` + pure-Go SQLite 3 (`modernc.org/sqlite`, WAL mode, `PRAGMA foreign_keys = ON`, `CGO_ENABLED=0`). Menyediakan 77 endpoint HTTP, 35 migrasi embedded (`001`–`037`), antrean pengiriman filesystem `data/queue/`, serta CLI operasional (`serve`, `backup`, `restore`, `create-admin`, `migrate-passwords`, `doctor`, `version`).
- **Portal Web (`web/`)**: SvelteKit `3` (SPA `adapter-static`), Svelte `5` (Runes & Snippets), TypeScript `6` (`strict: true`, `noUncheckedIndexedAccess: true`), Tailwind CSS `v4`, Vite `8`, dan Three.js (kanvas ambient login).
- **Panel Proktor Desktop (`desktop/`)**: Wails `v2` membungkus `internal/server.Engine` secara *in-process* (tanpa proses sidecar), dilengkapi integrasi OS native untuk **Windows 10/11** (`netsh`, UAC, Registry autostart, `HideWindow: true`) dan **Linux** (`pkexec`, `ufw`/`firewalld`, `nmcli`, XDG autostart).

---

## 2. Model Empat Peran & Alur Tugas

1. **Proktor Desktop (`desktop/`)**: 5 tab (`Ringkasan` dengan checklist kesiapan 5 tahap, `Jaringan & Klien`, `Pengaturan`, `Pemeliharaan`, `Log Server`).
2. **Admin Sekolah (`/admin`)**: Dasbor **7 langkah persiapan berurutan + tahap ke-8 (Kartu Serah Terima / Siap Ujian)** serta 5 grup menu sidebar (`Ringkasan`, `Master data`, `Operasional ujian`, `Hasil dan penilaian`, `Sistem`).
3. **Pengawas Ruang (`/supervisor`)**: Kokpit real-time (polling 4 detik), mode proyektor token & QR, **Buka kunci**, **Reset**, dan **Kirim paksa 2 mode** (`trigger` vs `close`).
4. **Peserta (`/`, `/student/login`, `/student/select-subject`, `/student/exam`)**: Login dengan No. peserta + kata sandi + **Token ujian** gelombang (`exam_session.token`), runner iSpring HTML5 responsif, polling server 15 detik, proteksi pindah tab, dan antrean retry `localStorage`.

---

## 3. Sistem Desain v2 (Architectural Stone, Carbon Ink & Aegean Petrol)

Seluruh permukaan UI (Web dan Desktop) berbagi fondasi desain yang seragam di `web/src/app.css` dan `desktop/frontend/src/app.css`:

- **Tema**: Mendukung **Light Mode**, **Dark Mode**, dan **System** (`:root` + `:root[data-theme='dark']`), serta **Forced Light Mode** hitam-putih pada `@media print` untuk Kartu Peserta, Daftar Hadir, dan Berita Acara.
- **Palet Semantik**:
  - *Light Mode*: kanvas `#F4F5F7`, permukaan `#FFFFFF`, aksen `#0B5D6B` (*Aegean Petrol*), teks utama `#141619`.
  - *Dark Mode*: kanvas `#0D1014`, permukaan `#15191E`, aksen `#43BDD2` (*Luminous Aegean*), teks utama `#F1F3F5`.
  - *Status*: `--status-success`, `--status-warning`, `--status-danger` beserta varian `*-soft`.
- **Disiplin Tipografi (Maksimal 2 Keluarga Font, Tanpa `font-mono`)**:
  - `Plus Jakarta Sans` (display/heading) + `Inter` dengan `.tabular` (`font-variant-numeric: tabular-nums`) untuk angka, timer, dan token. Font disajikan lokal (`.woff2`) agar 100% siap jaringan LAN tanpa internet.
  - Skala ukuran terkunci melalui kelas utilitas di `app.css`: `.t-section` (`1.625rem`), `.t-body` (`0.9375rem`), `.t-sm` (`0.8125rem`), dan `.t-dense` (`0.75rem`, khusus tabel padat).
- **Aturan Komponen**:
  - Semua dropdown wajib memakai komponen portal `Select.svelte` (0 `<select>` native).
  - 100% Svelte 5 Runes (`$state`, `$derived`, `$effect`, `$props`, `$bindable`) & Snippets (`{@render}`); `export type`/`interface` selalu di `<script module lang="ts">`.
  - Daftar lengkap 20 komponen Web dan 10 komponen Desktop terdokumentasi di [docs/UI_Component_Library.md](docs/UI_Component_Library.md).

---

## 4. Kontrak Domain Kritis

- **Token Ujian Tunggal**: `exam_session.token` (6–7 karakter, `mixed`/`letters`/`digits`, tanpa `O`, `0`, `I`, `1`). Tidak ada fallback ke `settings.token`.
- **Saklar Portal**: `settings.is_exam_active` menentukan apakah login peserta baru diizinkan tanpa mengganggu peserta yang sudah masuk.
- **Kartu Peserta**: QR hanya memuat `/?no_id=<no_id>` (tanpa token ujian).
- **Penilaian Server**: Skor laporan iSpring dinilai ulang di server berdasarkan kunci jawaban yang diekstrak saat unggah paket soal (`score_source`: `server`, `mixed`, `client`, `unmatched`).
- **Kontrak Pengujian**: Seluruh `TestGolden*`, `GET /api/supervisor/room-status`, `GET /api/supervisor/settings`, `GET /api/student/mapels`, dan `GET /api/admin/results/export-csv` dipertahankan agar kompatibilitas API dan integrasi uji tetap terjaga.
