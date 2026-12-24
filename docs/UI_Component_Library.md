# Pustaka Komponen & Sistem Desain Aether CBT (v2)

Dokumen ini merupakan inventaris akurat dari sistem desain, token CSS, dan seluruh komponen **Svelte 5** yang ada di aplikasi Web (`web/`) dan Panel Proktor Desktop (`desktop/frontend/`).

---

## 1. Token Desain & Tema (`web/src/app.css` & `desktop/frontend/src/app.css`)

Sistem desain menggunakan pendekatan **Architectural Stone, Carbon Ink & Aegean Petrol** berbasis Tailwind CSS v4 dengan dukungan **Light Mode**, **Dark Mode**, **System**, dan **Forced Light Mode** untuk cetak (`@media print` pada web).

### Jarak antarelemen (web)

Di `web/src/app.css`, skala Tailwind memakai `--spacing: 0.25rem` (4 px pada ukuran huruf dasar 16 px). Pilih token menurut hubungan elemen, bukan menurut halaman atau tema.

| Token | Langkah | Contoh penggunaan |
| :--- | ---: | :--- |
| `--spacing-label` | 1 | Label dengan kolom yang dijelaskannya |
| `--spacing-related` | 2 | Petunjuk, peringatan, tombol pasangan |
| `--spacing-compact` | 3 | Filter berdekatan, isi sel tabel |
| `--spacing-field` | 4 | Antarkolom formulir, tepi panel sempit |
| `--spacing-group` | 6 | Kelompok data dengan aksi utama |
| `--spacing-section` | 8 | Bagian halaman yang berdiri sendiri |

**Satu batas, satu pemilik.** Pakai `gap` pada wadah untuk elemen setara. Jika jarak berbeda menurut fungsi, pakai margin awal pada elemen berikutnya tanpa menambah `gap` di wadah yang sama. Komponen bersarang mengatur jarak internalnya saja. Contoh: pada portal peserta, label berjarak 4 px dari kolom token, petunjuk 8 px dari kolom, tombol masuk 24 px dari petunjuk. Komponen formulir bersama dapat menerima `--field-label-gap` dari wadah; halaman lama tetap memakai jarak awal sampai dimigrasikan. Uji juga saat pesan panjang membungkus dan saat papan ketik digunakan.

### Palet Warna Semantik

| Token | Light Mode (`:root`) | Dark Mode (`[data-theme='dark']`) | Penggunaan |
| :--- | :--- | :--- | :--- |
| `--bg-canvas` | `#F4F5F7` | `#0D1014` | Latar belakang utama halaman |
| `--bg-surface` | `#FFFFFF` | `#15191E` | Kartu, panel, dialog, tabel |
| `--bg-subtle` | `#EBECEF` | `#1E232B` | Permukaan sekunder, hover lembut |
| `--border-default` | `#D8DBE2` | `#29303A` | Garis pemisah standar |
| `--border-strong` | `#B8BCC6` | `#3E4754` | Batas kontrol fokus/aktif |
| `--text-primary` | `#141619` | `#F1F3F5` | Judul & teks utama |
| `--text-secondary` | `#3A3F47` | `#C6CBD3` | Paragraf & isi tabel |
| `--text-muted` | `#585E69` | `#929AA6` | Metadata & teks bantuan |
| `--accent` / `--accent-hover` | `#0B5D6B` / `#084853` | `#43BDD2` / `#62CCE0` | Aksi utama & indikator fokus |
| `--accent-fg` / `--accent-soft` | `#FFFFFF` / `#E4F2F5` | `#07171B` / `#122C33` | Kontras tombol & latar aksen lembut |
| `--status-success` | `#146C43` (`#E6F4EC`) | `#3ECF8E` (`#102B22`) | Status aktif / selesai / sehat |
| `--status-warning` | `#945605` (`#FCF2DF`) | `#F2B649` (`#2E2311`) | Status terjadwal / perhatian |
| `--status-danger` | `#B42334` (`#FCEBEE`) | `#F46B7A` (`#33141B`) | Status terkunci / gagal / destruktif |

*(Khusus web: `--bg-exam-stage`, `.prose-measure`, dan `@media print` / `.no-print` untuk panggung ujian & halaman cetak.)*

### Disiplin Tipografi & Aturan Tailwind CSS v4
- **Font Lokal (Offline-Ready)**: `Plus Jakarta Sans` (display/heading) + `Inter` (body & angka dengan `.tabular` / `font-variant-numeric: tabular-nums`). **Dilarang memakai `font-mono`**.
- **Skala 3+1 Kelas Utilitas** (wajib pakai kelas ini — jangan campur `text-[var(--text-body)]` dengan utilitas warna `text-[var(--...)]` karena Tailwind v4 menafsirkan `text-[var(...)]` sebagai warna):
  - `.t-section` (`1.625rem` / 26px, `Plus Jakarta Sans`, bold)
  - `.t-body` (`0.9375rem` / 15px, `Inter`)
  - `.t-sm` (`0.8125rem` / 13px, label & metadata)
  - `.t-dense` (`0.75rem` / 12px, khusus sel tabel padat)
- **Transisi**: Gunakan `.ui-transition` (hanya menganimasikan `color`, `background-color`, `border-color`, `opacity`, `transform`, durasi `160ms`, `--ease-out`, serta menghormati `prefers-reduced-motion`).

---

## 2. Inventaris Komponen Web (`web/src/lib/components/`)

Seluruh komponen menggunakan **Svelte 5 Runes** (`$state`, `$derived`, `$effect`, `$props`, `$bindable`) dan **Snippets** (`{@render}`), dengan `export type` ditempatkan di `<script module lang="ts">`.

### A. UI Primitives (`web/src/lib/components/ui/` — 17 Komponen)

| Komponen | Peran & API Utama |
| :--- | :--- |
| `BrandMark.svelte` | Logo & wordmark Aether CBT (`size?: 'sm' \| 'md'`). |
| `Button.svelte` | Tombol standar (`variant`: `primary` \| `secondary` \| `ghost` \| `danger` \| `warning`, `size`: `sm` \| `md` \| `lg`, `loading`, `fullWidth`, `children`). |
| `LinkButton.svelte` | Tautan bergaya tombol (`href`, `variant`, `size`, `fullWidth`, `children`). |
| `ConfirmDialog.svelte` | Dialog konfirmasi aksi kritis/destruktif (`open` bindable, `title`, `message`, `confirmLabel`, `variant`, `loading`, `onconfirm`, `oncancel`). |
| `Modal.svelte` | Dialog modal aksesibel dengan backdrop & slot `footer` (`open` bindable, `title`, `size`: `sm` \| `md` \| `lg` \| `xl`, `onclose`). |
| `Input.svelte` | Input teks standar dengan `label`, `value` bindable, `error`, `hint`. |
| `PasswordField.svelte` | Input kata sandi dengan toggle tampil/sembunyi dan tombol generator sandi aman bawaan (`allowGenerate`). |
| `TokenField.svelte` | Input & generator **Token ujian** (auto-strip `O`/`0`/`I`/`1`, panjang `6` atau `7`, mode `Campuran`/`Huruf`/`Angka`, tombol salin). |
| `Select.svelte` | Dropdown portal-rendered generik (`SelectOption<V>`, pencarian/keyboard navigation, selalu menggantikan `<select>` native). |
| `SegmentedControl.svelte` | Kontrol pilihan tersegmentasi generik (`SegmentOption<V>`, `compact`, `iconOnly`). |
| `Switch.svelte` | Saklar on/off aksesibel (`checked` bindable, `label`, `description`, `onchange`). |
| `StatusBadge.svelte` | Lencana status semantik (`tone`: `neutral` \| `accent` \| `success` \| `warning` \| `danger`). |
| `EmptyState.svelte` | Penanda keadaan kosong dengan ikon, judul, deskripsi, dan `action` snippet opsional. |
| `Icon.svelte` | Pustaka ikon SVG inline (`IconName`, 39 ikon aktif). |
| `Spinner.svelte` | Indikator pemuatan ringan (`label`). |
| `ThemeToggle.svelte` | Pengalih tema Light / Dark / System berbasis `SegmentedControl`. |
| `ToastContainer.svelte` | Tumpukan notifikasi global yang membaca `toastState` (`#lib/stores/toast.svelte.ts`). |

### B. Domain Components (`web/src/lib/components/domain/` — 3 Komponen)

| Komponen | Peran |
| :--- | :--- |
| `AetherStageCanvas.svelte` | Ilustrasi SVG statis pada halaman masuk, tersedia tanpa koneksi internet. |
| `LoginPortal.svelte` | Portal login terpadu 3 tab peran (`Peserta`, `Guru`, `Admin`) dengan prefill URL (`?no_id=` / `?token=`) dan pesan error Bahasa Indonesia terstandar. |
| `SubmissionFailuresBanner.svelte` | Panel antrean kiriman gagal permanen (`/api/supervisor/submission-failures`) di Dasbor Admin, Kokpit Pengawas, dan permanen (`alwaysShow`) di `/admin/results`. |

---

## 3. Peta Rute Web (`web/src/routes/`)

- **Publik / Login**: `/`, `/student/login`, `/teacher/login`, `/admin` (menampilkan login bila belum terautentikasi), `+error.svelte`.
- **Peserta**: `/student/select-subject`, `/student/exam`.
- **Guru**: `/teacher` (Mengawas, Mengajar dan Analisis). Ruang `/supervisor` dan dokumen `/supervisor/documents` dibuka dari jadwal mengawas.
- **Admin Sekolah**: `/admin`, `/admin/mapel`, `/admin/classes`, `/admin/rooms`, `/admin/staffing`, `/admin/documents`, `/admin/teaching`, `/admin/students`, `/admin/soal-packages`, `/admin/exams`, `/admin/exam-sessions`, `/admin/results`, `/admin/results/essays`, `/admin/results/analysis`, `/admin/settings`, `/admin/tenants` (`superadmin`).
- **Cetak Mandiri (Forced Light Mode)**: `/admin/students/print-cards`, `/admin/rooms/print-attendance`, `/admin/rooms/print-report`.

---

## 4. Inventaris UI Panel Proktor Desktop (`desktop/frontend/src/`)

- **Komponen (`src/lib/components/`)**: `BrandMark`, `Button`, `ConfirmDialog`, `DataTable` (halaman, urutan, pencarian, dan filter; aturannya di `utils/listing.ts`), `Icon`, `Input`, `SegmentedControl`, `Select`, `Switch`, `ThemeToggle`, `ToastContainer`.
- **6 View Utama (`src/views/`)**:
  1. `DashboardView.svelte` — Nyala/mati server, alamat & QR, pemberitahuan alamat berubah atau port terpakai, tiga angka, dan kartu **Kesiapan** (`readinessSteps` di `utils/readiness.ts`, dites dengan `npm test`).
  2. `ClientsView.svelte` — **Siswa terhubung**: siswa tersambung/terputus dan perangkat, 20 baris per halaman, bisa diurutkan dan difilter. Pembaruan data tidak memindahkan baris yang sedang dilihat (`keepOrder`).
  3. `NetworkView.svelte` — **Bantuan teknis → Jaringan** (uji router, izin perangkat lain, alamat tetap).
  4. `SettingsView.svelte` — Siapa yang bisa membuka ujian, port + **Periksa**, folder data/soal, dan satu sakelar supaya aplikasi dan server menyala sendiri.
  5. `MaintenanceView.svelte` — Akun admin, cadangan dan pemulihan `.tar.gz`, folder salinan kedua, dan pemeriksaan sistem.
  6. `LogsView.svelte` — Catatan server (500 baris terakhir) dengan filter, pencarian, gulir otomatis, salin, dan letak berkas harian.
