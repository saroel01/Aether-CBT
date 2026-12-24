# Panduan Uji Coba Lab Sekolah — Aether CBT

Panduan langkah demi langkah untuk melakukan gladi bersih di jaringan lab sekolah sebelum pelaksanaan ujian resmi.

---

## 1. Persiapan Perangkat Uji

- **Komputer server** (Windows 10/11 atau Linux) terhubung dengan kabel LAN ke switch/router lab.
- **Aplikasi Panel Proktor Desktop** (`aether-cbt-proctor`) atau biner server `aether-cbt`. *(Jika menguji dari source code: Go 1.26+, Node.js 22.17+, `.env` terisi `JWT_SECRET` & `SETUP_ADMIN_PASSWORD`, lalu jalankan `npm run dev`.)*
- **1 laptop/tablet Pengawas Ruang** dan **2–5 perangkat Peserta** (HP, tablet, atau PC lab) terhubung ke Wi-Fi/LAN yang sama.
- **1 file `.zip` paket soal HTML5** asli hasil publikasi iSpring QuizMaker sekolah. Pengiriman hasil di iSpring tidak perlu diatur.

---

## 2. Langkah Pengujian End-to-End

### Tahap 1 — Menyalakan Server & Cek Jaringan (Panel Proktor Desktop)
1. Buka `aether-cbt-proctor`.
2. Buka **Data dan akun**:
   - Pastikan **Pemeriksaan sistem** bertuliskan **Semua baik**.
   - Jika belum ada admin, buat akun admin pertama (minimal 8 karakter).
   - Di **Salinan di luar komputer**, pilih flashdisk.
3. Buka **Beranda**, lalu tekan **Nyalakan server**.
4. Pindai kode QR dengan satu HP di Wi-Fi yang sama. Di kartu **Kesiapan** harus muncul **Perangkat lain sudah bisa masuk**. Jika HP tidak bisa membuka alamatnya, buka **Bantuan teknis** dan tekan **Izinkan**.
5. Selesaikan baris lain di kartu **Kesiapan** yang masih bertanda peringatan, terutama alamat ujian dan pengisi daya.
6. Tekan **Nyalakan ulang** selagi HP tadi masih membuka halaman ujian. Server harus menyala lagi dalam beberapa detik dan HP tersambung lagi sendiri.

### Tahap 2 — Menyiapkan Data Ujian (Portal Admin `/admin`)
Masuk di `http://<IP-SERVER>:3000/admin` lalu ikuti langkah berikut:
1. **Mata pelajaran (`/admin/mapel`)**: tambah minimal 1 mata pelajaran; coba juga ubah dan hapus data uji.
2. **Kelas dan kurikulum (`/admin/classes`)**: tambah kelas lengkap dengan **Tingkat** (misal `XII IPA 1`, tingkat `XII`) dan centang mata pelajarannya.
3. **Ruang ujian (`/admin/rooms`)**: tambahkan nama ruang (misalnya `Ruang A`).
4. **Peserta ujian (`/admin/students`)**:
   - Klik **Unduh template CSV**, isi 3–5 peserta uji memakai nama kelas & nama ruang (`XII IPA 1`, `Ruang A`), dengan sandi ≥ 6 karakter.
   - Uji validasi: masukkan 1 baris dengan nama kelas yang salah atau sandi < 6 karakter, lalu unggah → pastikan sistem menampilkan daftar error per baris dan membatalkan impor.
   - Perbaiki berkas CSV dan unggah ulang → pastikan seluruh peserta masuk.
5. **Paket soal (`/admin/soal-packages`)**: unggah arsip `.zip` HTML5 iSpring dan pastikan status kunci jawaban terdeteksi.
6. **Daftar ujian (`/admin/exams`)**: hubungkan mata pelajaran dengan paket soal, atur durasi (misal 15 menit) dan KKM.
7. **Jadwal dan gelombang (`/admin/exam-sessions`)**:
   - Buat gelombang dari definisi ujian tersebut, tautkan kelas `XII IPA 1`, atur **Token ujian** (6–7 karakter), lalu aktifkan gelombang.
   - Uji tombol **Acak token ujian** dan pastikan token baru langsung tampil di Dasbor Admin (Kartu Serah Terima).
8. **Jadwal pengawas (`/admin/staffing`)**: buat dua akun guru simulasi, tetapkan keduanya ke ruang dan gelombang uji, lalu terbitkan jadwal.
9. **Dokumen cetak**:
   - Buka **Kartu Peserta** (`/admin/students/print-cards`) → periksa pratinjau cetak (hitam-putih jelas, QR memindai ke halaman login dengan nomor peserta terisi otomatis).
   - Buka **Dokumen ujian** → periksa daftar hadir dan berita acara untuk gelombang terkait. Periksa juga cetakan per ruang dari **Ruang ujian**.

### Tahap 3 — Uji Saklar Portal & Masuk Peserta
1. Di **Pengaturan dan akun** (`/admin/settings`), matikan saklar **Izinkan login peserta baru** → coba login dari perangkat peserta → pastikan ditolak dengan pesan bahwa portal ujian sedang ditutup.
2. Aktifkan kembali saklar **Izinkan login peserta baru**.
3. Di perangkat peserta, buka `http://<IP-SERVER>:3000`:
   - Uji token salah → pastikan muncul pesan error yang jelas.
   - Masuk dengan Nomor peserta, kata sandi, dan **Token ujian** gelombang aktif → pilih gelombang → klik **Mulai ujian**.

### Tahap 4 — Uji Kokpit Pengawas, Anti-Cheat, & Pindah Perangkat
1. Masuk sebagai guru di `http://<IP-SERVER>:3000/teacher/login` → **Mengawas** → **Buka ruang** saat giliran berlangsung.
2. Klik **Mode proyektor** untuk memastikan token & QR terbaca jelas dari jarak pandang ruang kelas.
3. **Uji Anti-Cheat (Peserta 1)**: pindah tab/aplikasi 3 kali → pastikan layar peserta terkunci dan status di `/supervisor` berubah menjadi **Terkunci** dalam ≤ 4 detik → klik **Buka kunci** → pastikan peserta dapat melanjutkan tanpa kehilangan jawaban.
4. **Uji Pindah Perangkat (Peserta 2)**: jawab beberapa soal, tunggu 15 detik, lalu matikan perangkatnya. Tekan nama peserta → **Pindah perangkat** → pastikan tertulis jumlah jawaban yang tersimpan → masuk di perangkat lain → pastikan jawabannya sudah terisi dan sisa waktunya tetap.
5. **Uji Kumpulkan, Perangkat Terbuka (Peserta 1)**: tekan nama peserta → **Kumpulkan jawaban sekarang** → tunggu ≤ 15 detik dan pastikan statusnya berubah menjadi **Selesai**.
6. **Uji Kumpulkan, Perangkat Mati (Peserta 3)**: jawab beberapa soal, tunggu 15 detik, lalu tutup browsernya. Tekan nama peserta → **Kumpulkan jawaban yang tersimpan** → pastikan statusnya **Selesai** dan nilainya muncul.
7. **Uji Putus Koneksi Singkat**: matikan Wi-Fi perangkat peserta sesaat sebelum menekan kirim, lalu nyalakan kembali Wi-Fi → pastikan jawaban tetap terkirim otomatis.

### Tahap 5 — Uji Hasil, Koreksi Esai, Ekspor, & Backup/Restore
1. Buka **Hasil ujian** (`/admin/results`):
   - Uji filter gelombang, kelas, ruang, dan pencarian peserta.
   - Unduh **Rekap nilai** dalam format **Excel (XLSX)**, **PDF**, dan **CSV**, lalu buka hasilnya.
   - Jika paket memiliki soal esai, klik tautan esai menuju **Koreksi esai** (`/admin/results/essays`), beri nilai (kelipatan `0,5`), simpan, lalu pastikan skor total di `/admin/results` terbarui; unduh **Lembar jawaban esai** (XLSX/PDF/CSV).
   - Buka **Analisis butir soal** (`/admin/results/analysis`) dan pastikan tabel analisis muncul normal.
   - Pastikan panel **Pengiriman gagal** di bagian bawah `/admin/results` kosong.
2. Buka **Data dan akun** di Panel Proktor Desktop (atau gunakan `./aether-cbt backup` & `./aether-cbt restore`):
   - Tekan **Buat cadangan**, lalu uji **Pulihkan dari cadangan** dan pastikan semua nilai hasil uji tetap utuh.

Gunakan [LAB_TEST_CHECKLIST.md](./LAB_TEST_CHECKLIST.md) untuk mencatat hasil centang selama gladi bersih.
