# Panduan Uji Coba Lab Sekolah — Aether CBT v2

Panduan langkah demi langkah untuk menguji seluruh alur **4 peran** (Proktor Desktop, Admin Sekolah, Pengawas Ruang, dan Peserta) di jaringan lab sekolah sebelum pelaksanaan ujian resmi.

---

## 1. Prasyarat Pengujian

### Opsi A — Menggunakan Paket Rilis / Panel Proktor Desktop (Disarankan untuk Lab)
- Komputer server Windows 10/11 atau Linux (terhubung kabel LAN ke switch/router lab).
- Biner **Panel Proktor Desktop** (`aether-cbt-proctor`) atau biner server tunggal `aether-cbt`.
- Minimal 1 laptop/tablet untuk Pengawas Ruang dan 2–5 perangkat peserta (HP/tablet/PC lab).
- 1 arsip `.zip` paket soal HTML5 asli hasil ekspor iSpring QuizMaker sekolah (dengan opsi **Send quiz result to server** aktif).

### Opsi B — Dari Source Code (Mode Developer)
- **Go 1.26+** dan **Node.js 22.17+**.
- File `.env` sudah diisi `ENV=development`, `JWT_SECRET` (≥ 32 karakter), dan `SETUP_ADMIN_PASSWORD` (≥ 8 karakter).
- Jalankan `npm run dev` (atau `npm run release` / `npm run build:desktop` untuk menguji biner produksi).

---

## 2. Skenario Uji Terstruktur

### Skenario 1 — Panel Proktor Desktop & Kesiapan Jaringan
1. Jalankan `aether-cbt-proctor` (pastikan membuka dua kali tidak menggandakan jendela — *SingleInstanceLock*).
2. Di tab **Pemeliharaan**:
   - Klik **Periksa ulang** pada **Diagnostik sistem** (`Doctor`) dan pastikan semua item berstatus **Baik**.
   - Buat akun admin pertama (misal `admin`, sandi ≥ 8 karakter).
3. Di tab **Pengaturan**: uji tombol **Periksa port** pada port `3000`.
4. Di tab **Jaringan & Klien**:
   - Verifikasi IP LAN server terbaca dan klik **Uji router**.
   - Klik **Buka port** pada bagian Firewall (Windows: uji UAC bila perlu; Linux: uji `pkexec` / perintah manual).
5. Di tab **Ringkasan**: klik **Mulai server ujian**, salin URL LAN, dan verifikasi perangkat lain di Wi-Fi lab dapat membuka alamat tersebut.

### Skenario 2 — Persiapan Admin Sekolah (7 Langkah + Tahap 8 Handover)
Login di `http://<IP-SERVER>:3000/admin` dan ikuti kartu langkah di Dasbor:
1. **Mata pelajaran (`/admin/mapel`)**: tambah minimal 1 mapel (uji juga edit & hapus).
2. **Kelas dan kurikulum (`/admin/classes`)**: tambah kelas beserta **Tingkat** (misal `XII IPA 1`, tingkat `XII`) dan centang mapelnya.
3. **Ruang dan pengawas (`/admin/rooms`)**: tambah ruang (misal `Ruang A`, user `ruang_a`, sandi ≥ 8 karakter).
4. **Peserta ujian (`/admin/students`)**:
   - Klik **Unduh template CSV**, isi 3–5 peserta uji memakai **nama kelas & nama ruang** langsung (`XII IPA 1`, `Ruang A`), sandi ≥ 6 karakter.
   - Uji kasus gagal (1 baris dengan kelas tidak dikenal atau sandi < 6 karakter) → pastikan impor dibatalkan atomik dan pesan error per baris tampil jelas.
   - Perbaiki CSV lalu impor ulang → pastikan seluruh peserta masuk.
5. **Paket soal (`/admin/soal-packages`)**: unggah ZIP HTML5 iSpring dan pastikan status ekstraksi kunci jawaban tampil.
6. **Definisi ujian (`/admin/exams`)**: tautkan mapel + paket soal + durasi (misal 15 menit) + KKM.
7. **Jadwal dan gelombang (`/admin/exam-sessions`)**:
   - Uji bahwa gelombang **tidak dapat diaktifkan** sebelum kelas ditautkan.
   - Tautkan kelas `XII IPA 1`, atur **Token ujian** lewat `TokenField` (cek panjang 6/7 & bebas karakter `O/0/I/1`), lalu aktifkan gelombang.
   - Uji tombol **Acak token ujian** (rotasi token) dan pastikan token baru ikut tampil di Dasbor Admin (Kartu Serah Terima tahap ke-8) dan Panel Proktor Desktop.
8. **Dokumen Cetak**:
   - Buka **Kartu Peserta** (`/admin/students/print-cards`) → pastikan QR **hanya berisi `no_id`** (tanpa token ujian) dan tampilan cetak hitam-putih bersih meski Dark Mode aktif.
   - Buka **Daftar Hadir** & **Berita Acara** dari `/admin/rooms` → pastikan Berita Acara mengisi otomatis gelombang & jadwal ruang.

### Skenario 3 — Saklar Portal & Autentikasi Peserta
1. Di `/admin/settings`, matikan saklar **`Izinkan login peserta baru`** (`is_exam_active`) → coba login peserta baru → pastikan ditolak dengan pesan Bahasa Indonesia yang jelas.
2. Aktifkan kembali saklar **`Izinkan login peserta baru`**.
3. Uji login peserta di `http://<IP-SERVER>:3000` menggunakan:
   - Token salah → ditolak.
   - Token gelombang aktif + No. peserta + sandi benar → berhasil masuk ke `/student/select-subject`, lalu klik **Mulai ujian**.

### Skenario 4 — Kokpit Pengawas, Anti-Cheat, & Kirim Paksa 2 Mode
1. Login pengawas ruang di `http://<IP-SERVER>:3000/supervisor/login` → masuk `/supervisor`.
2. Uji **Mode proyektor** untuk menampilkan token & QR besar.
3. Di perangkat peserta 1: pindah tab/aplikasi 3 kali → pastikan layar peserta **Terkunci** dan status di `/supervisor` berubah menjadi **Terkunci** dalam ≤ 4 detik → klik **Buka kunci** → pastikan peserta dapat melanjutkan tanpa kehilangan jawaban.
4. Di perangkat peserta 1 (tetap terbuka): klik **Kirim paksa** → pilih mode **`trigger`** (*Kirim dari perangkat peserta yang masih terbuka*) → pastikan dalam ≤ 15 detik layar peserta otomatis mengirim jawaban dan status menjadi **Selesai**.
5. Di perangkat peserta 2 (simulasikan tab ditutup / perangkat mati): klik **Kirim paksa** → pilih mode **`close`** (*Tutup sesi — perangkat mati atau hang*) → pastikan sesi langsung ditutup.
6. Di perangkat peserta 3: uji **Reset** lalu login ulang dari browser/perangkat berbeda.

### Skenario 5 — Hasil Terpadu, Koreksi Esai, & Backup/Restore
1. Buka `/admin/results`:
   - Uji filter gelombang, kelas, ruang, dan pencarian peserta.
   - Unduh **Rekap nilai** dalam format **Excel (XLSX)**, **PDF**, dan **CSV**.
   - Jika paket memiliki esai, klik tautan ke `/admin/results/essays`, beri skor (kelipatan `0.5`), simpan, dan verifikasi total skor di `/admin/results` ikut terbarui; unduh **Lembar jawaban esai** (XLSX/PDF/CSV).
   - Buka `/admin/results/analysis` dan verifikasi tabel tingkat kesukaran butir soal.
   - Cek panel **Pengiriman gagal** di bagian bawah `/admin/results` serta `GET /api/debug/queue` (`pending=0, processing=0, failed=0`).
2. Di Panel Proktor Desktop tab **Pemeliharaan** (atau `./aether-cbt backup`):
   - Klik **Buat backup lengkap (.tar.gz)**, lalu uji **Pulihkan dari arsip backup** dan pastikan seluruh nilai hasil uji tetap utuh.

Gunakan [LAB_TEST_CHECKLIST.md](./LAB_TEST_CHECKLIST.md) sebagai lembar centang selama pengujian berlangsung.
