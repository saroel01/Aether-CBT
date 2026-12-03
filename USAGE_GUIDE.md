# Panduan Penggunaan Aether CBT

Panduan operasional lengkap untuk seluruh pihak yang terlibat dalam pelaksanaan ujian berbasis komputer di sekolah menggunakan **Aether CBT v2**.

---

## 1. Glosarium Standar

Agar komunikasi di lapangan konsisten antara tim IT, panitia ujian, guru, dan siswa, seluruh antarmuka Aether CBT menggunakan istilah baku berikut:

| Istilah | Makna |
| :--- | :--- |
| **Proktor Desktop** | Operator komputer server sekolah yang mengendalikan server, jaringan LAN, firewall, dan backup melalui **Panel Proktor Desktop** (`aether-cbt-proctor`) atau CLI `aether-cbt`. |
| **Admin Sekolah** | Pengelola data ujian melalui portal web `/admin` (master data, paket soal, penjadwalan gelombang, cetak dokumen, dan rekap hasil). |
| **Pengawas Ruang** | Petugas yang login dengan akun ruang di `/supervisor` untuk memproyeksikan token ujian dan memantau peserta di ruang ujiannya. |
| **Peserta** | Siswa yang mengikuti ujian melalui portal `/` atau `/student/login`. |
| **Paket soal** | Arsip ZIP hasil publikasi HTML5 dari iSpring QuizMaker yang diunggah ke `/admin/soal-packages`. |
| **Jadwal dan gelombang** | Sesi pelaksanaan ujian (`exam_session`) yang mengikat 1 definisi ujian, rentang waktu mulai–selesai, daftar kelas/ruang peserta, dan 1 **Token ujian** unik. |
| **Token ujian** | Kode 6–7 karakter (bebas karakter ambigu `O`, `0`, `I`, `1`) yang melekat pada tiap gelombang aktif untuk mengizinkan peserta login dan memulai ujian. |
| **Terkunci** | Status peserta yang melampaui ambang pelanggaran pindah tab/aplikasi (default 3 kali) hingga dibuka kembali oleh Pengawas Ruang. |

---

## 2. Alur Peran 1 — Proktor Desktop (Windows 10/11 & Linux)

Aplikasi **Panel Proktor Desktop** (`aether-cbt-proctor`) menggantikan kebutuhan terminal manual di komputer server sekolah.

### Menyiapkan & Menyalakan Server
1. Buka aplikasi **Aether CBT Proctor** (hanya satu instance yang diizinkan berjalan sekaligus).
2. Di tab **Pemeliharaan**:
   - Jalankan **Diagnostik sistem** (`Doctor`) untuk memastikan folder data, paket soal, dan basis data SQLite WAL sehat.
   - Jika belum ada akun admin, buat akun Admin pertama di panel **Akun admin dan reset kata sandi** (sandi minimal 8 karakter dan tidak boleh sandi lemah).
3. Di tab **Pengaturan** (opsional):
   - Tentukan host bind (default `0.0.0.0` agar dapat diakses seluruh LAN), port (default `3000`, klik **Periksa port** untuk mendeteksi bentrok), folder data/soal, serta opsi **Jalankan otomatis saat komputer menyala** dan **Otomatis nyalakan server saat panel dibuka**.
4. Di tab **Ringkasan**:
   - Klik **Mulai server ujian**.
   - Ikuti **Alur persiapan hingga ujian berjalan (5 tahap)**:
     1. Server lokal aktif.
     2. Akun admin sekolah tersedia.
     3. Koneksi LAN & port firewall terbuka (klik cepat **Buka port** bila masih tertutup).
     4. Kelengkapan data ujian di Portal Admin (membaca jumlah mapel, kelas, ruang, peserta, paket soal, dan gelombang aktif langsung dari SQLite).
     5. Bagikan alamat LAN / QR / token ujian dan buka **Portal Pengawas** atau **Portal Peserta**.
5. Di tab **Jaringan & Klien**:
   - Uji koneksi ke gateway router (**Uji router**), kelola aturan firewall Windows/Linux (**Buka port** / **Tutup port**), pasang **IP statis** (dengan opsi **Kembalikan ke DHCP** kapan saja), dan pantau **Peserta ujian aktif** serta **Perangkat LAN terhubung**.
6. Di tab **Log Server**:
   - Pantau log HTTP/sistem real-time (maksimal 500 baris), filter berdasarkan level (`Error`, `Peringatan`, `HTTP`), atau salin log untuk pelaporan kendala.

> **Backup & Restore Aman**: Gunakan tombol **Buat backup lengkap (.tar.gz)** di tab **Pemeliharaan** (atau perintah `aether-cbt backup` di CLI). Jangan menyalin berkas `data/cbt_aether.db` secara manual saat server masih menyala karena berisiko merusak konsistensi WAL.

---

## 3. Alur Peran 2 — Admin Sekolah (`/admin`)

Login di `http://<IP-SERVER>:3000/admin`. Dasbor Admin menampilkan **7 langkah persiapan berurutan** dan otomatis berubah menjadi **Kartu Serah Terima (tahap ke-8 / Siap Ujian)** setelah seluruh prasyarat terpenuhi.

### Susunan Menu Sidebar Admin (5 Grup)

1. **Ringkasan**: `Dasbor` (`/admin`)
2. **Master data**:
   - `Mata pelajaran` (`/admin/mapel`)
   - `Kelas dan kurikulum` (`/admin/classes`)
   - `Ruang dan pengawas` (`/admin/rooms`)
   - `Peserta ujian` (`/admin/students`)
3. **Operasional ujian**:
   - `Paket soal` (`/admin/soal-packages`)
   - `Definisi ujian` (`/admin/exams`)
   - `Jadwal dan gelombang` (`/admin/exam-sessions`)
4. **Hasil dan penilaian**:
   - `Hasil ujian` (`/admin/results`)
   - `Koreksi esai` (`/admin/results/essays`)
   - `Analisis butir soal` (`/admin/results/analysis`)
5. **Sistem**:
   - `Pengaturan dan akun` (`/admin/settings`)
   - `Manajemen tenant` (`/admin/tenants`, khusus `superadmin`)

### Langkah 1–4: Mengisi Master Data
1. **Mata pelajaran (`/admin/mapel`)**: Tambahkan daftar mata pelajaran dan kode mapel (CRUD lengkap: tambah, ubah, hapus).
2. **Kelas dan kurikulum (`/admin/classes`)**: Buat kelas beserta **Tingkat** (misal `X`, `XI`, `XII`), lalu centang mata pelajaran yang diikuti kelas tersebut.
3. **Ruang dan pengawas (`/admin/rooms`)**: Buat ruang ujian beserta akun **Pengawas Ruang** (`username` dan kata sandi minimal 8 karakter). Di halaman ini tersedia tombol cepat **Daftar hadir** dan **Berita acara** untuk tiap ruang.
4. **Peserta ujian (`/admin/students`)**: Tambahkan peserta secara manual atau gunakan **Impor CSV**.

#### Format Impor CSV Peserta Berbasis Nama
- Klik **Unduh template CSV** di `/admin/students` (`contoh_impor_peserta.csv`, sudah ber-UTF-8 BOM untuk Microsoft Excel).
- Kolom yang digunakan:
  ```csv
  no_id,nama_peserta,kelas,ruang,jenis_kelamin,password
  2026001,Ahmad Fauzi,XII IPA 1,Ruang A,L,Kuat#2026
  ```
- **Keunggulan impor terbaru**:
  - Kolom `kelas` dan `ruang` langsung menerima **nama kelas/ruang** yang terdaftar (tidak peka huruf besar/kecil; ID numerik juga tetap diterima).
  - Pemisah koma (`,`) dan titik koma (`;`, bawaan Excel regional Indonesia) dideteksi otomatis, dan UTF-8 BOM dibersihkan otomatis.
  - Kolom `jenis_kelamin` diisi `L` atau `P`.
  - Kolom `password` **wajib minimal 6 karakter** untuk peserta baru (nilai bawaan contoh `"siswa123"` ditolak untuk peserta baru). Untuk peserta yang sudah ada, kosongkan agar sandi lama dipertahankan; jika diisi, sandi diperbarui dan sesi lama peserta dicabut otomatis.
  - Validasi bersifat **atomik**: jika ada baris yang keliru, seluruh daftar error per baris ditampilkan jelas tanpa merusak data yang sudah ada.

### Langkah 5–7: Paket Soal, Definisi Ujian, & Jadwal Gelombang
5. **Paket soal (`/admin/soal-packages`)**: Unggah arsip `.zip` hasil publikasi **HTML5** dari iSpring QuizMaker. Server otomatis mengekstrak kunci jawaban untuk penilaian di sisi server. Jika muncul label *"Tanpa kunci — unggah ulang"*, unggah ulang arsip HTML5 agar penilaian server aktif.
6. **Definisi ujian (`/admin/exams`)**: Hubungkan **Mata pelajaran** dengan **Paket soal**, lalu atur durasi pengerjaan (menit), nilai KKM, dan opsi acak soal/jawaban. Paket soal tidak dapat dilepas selama ujian memiliki gelombang berstatus `Terjadwal` atau `Aktif`.
7. **Jadwal dan gelombang (`/admin/exam-sessions`)**:
   - Buat atau ubah gelombang dalam satu dialog terpadu: pilih Definisi ujian, nama gelombang, waktu mulai–selesai, tautkan minimal 1 **Kelas** (dan opsional filter **Ruang**), serta atur **Token ujian**.
   - **Token ujian (`TokenField`)**: Panjang **6 atau 7 karakter**, mode **Campuran**, **Huruf saja**, atau **Angka saja**, otomatis menyaring karakter ambigu (`O`, `0`, `I`, `1`).
   - Gelombang hanya dapat diaktifkan jika definisi ujian sudah memiliki **Paket soal** dan minimal **1 kelas tertaut**.
   - Gunakan tombol **Acak token ujian** kapan saja bila perlu merotasi token gelombang (`POST /api/admin/exam-sessions/:id/rotate-token`).

### Cetak Dokumen Ujian (Forced Light Mode)
Semua tampilan cetak otomatis menggunakan hitam-putih kontras tinggi walaupun antarmuka sedang berada di Dark Mode:
- **Kartu Peserta (`/admin/students/print-cards`)**:
  - QR pada kartu **hanya memuat tautan nomor peserta (`/?no_id=<no_id>`) tanpa token ujian**, sehingga kartu aman dicetak jauh hari sebelum hari-H.
  - Kolom kata sandi disediakan sebagai garis tulis tangan (*"Tulis tangan, jangan dicetak"*). Token ujian diambil peserta dari papan **Pengawas Ruang**.
- **Daftar Hadir (`/admin/rooms/print-attendance?room_id=<id>`)**: Tabel peserta per ruang dengan kolom tanda tangan selang-seling dan blok tanda tangan Pengawas Ruang.
- **Berita Acara (`/admin/rooms/print-report?room_id=<id>`)**: Otomatis mengisi nama ruang, tanggal Indonesia, jumlah peserta terdaftar, nama **Proktor Utama** (dari `/admin/settings`), serta **mengisi otomatis Mata pelajaran / Gelombang & Waktu pelaksanaan** jika tepat satu gelombang aktif/terjadwal cocok dengan ruang tersebut.

### Pengaturan Umum & Keamanan Akun (`/admin/settings`)
- **Konfigurasi umum ujian**: Judul ujian, Nama proktor utama, Teks catatan kaki dokumen, dan saklar **`Izinkan login peserta baru`** (`is_exam_active`). Mematikan saklar ini mencegah login peserta baru sementara peserta yang sedang mengerjakan tetap dapat menyelesaikan dan mengirim jawaban. *(Token ujian tidak diatur di sini — atur langsung di tiap gelombang.)*
- **Keamanan akun administrator**: Ubah username atau kata sandi admin sendiri (minimal 8 karakter); sesi lama langsung dicabut otomatis.

### Hasil Ujian, Koreksi Esai, & Analisis (`/admin/results`)
- **`/admin/results` (Hasil ujian)**:
  - Filter berdasarkan **Gelombang**, **Kelas**, **Ruang**, atau cari nama/no. peserta.
  - **Ekspor terpadu**: Unduh **Rekap nilai** maupun **Lembar jawaban esai** dalam format **Excel (XLSX)**, **PDF**, atau **CSV** sesuai filter aktif.
  - Klik tautan esai pada baris peserta untuk langsung melompat ke penilaian jawaban esai peserta tersebut.
  - Panel permanen **Pengiriman gagal** di bagian bawah menampilkan rekaman `submission_failure` (misal pengiriman melewati batas +5 menit *grace period*) agar panitia segera menindaklanjuti.
- **`/admin/results/essays` (Koreksi esai)**: Filter berdasarkan kelas, mapel, atau `no_id`; masukkan skor esai secara inline (kelipatan `0.5`) — total nilai peserta langsung dihitung ulang di server.
- **`/admin/results/analysis` (Analisis butir soal)**: Evaluasi tingkat kesukaran dan daya serap per butir soal per paket soal.

### Manajemen Tenant (`/admin/tenants`, Khusus Superadmin)
Superadmin dapat melihat daftar sekolah/tenant, menambahkan tenant baru, dan membuat akun admin awal untuk tenant tersebut langsung dari UI tanpa perlu kueri SQL manual.

---

## 4. Alur Peran 3 — Pengawas Ruang (`/supervisor`)

1. Buka `http://<IP-SERVER>:3000/supervisor/login` dan login dengan akun ruang dari Admin (misal `ruang_a`).
2. Di kokpit `/supervisor`:
   - **Panel kanan (`Token ujian`)**: Menampilkan nama gelombang aktif, rentang jadwal, **Token ujian**, QR login (`/?token=<TOKEN>`), tombol **Salin token ujian**, dan **Mode proyektor** untuk menampilkan token & QR berukuran besar ke proyektor kelas.
   - **Pemantauan real-time (refresh otomatis tiap 4 detik)**: 4 ringkasan metrik (`Total peserta`, `Sedang mengerjakan`, `Terkunci`, `Selesai mengumpulkan`), filter status (`Semua`, `Mengerjakan`, `Terkunci`, `Selesai`, `Belum masuk`), progres jawaban, dan hitungan pindah tab.
   - **Tindakan per peserta**:
     - **Buka kunci**: Memulihkan peserta berstatus **Terkunci** (akibat pindah tab/aplikasi ≥ 3 kali) tanpa menghilangkan jawaban.
     - **Kirim paksa (2 mode)**:
       1. **Kirim dari perangkat peserta yang masih terbuka (`trigger`)**: Mengirim sinyal ke layar peserta (terbaca dalam ≤ 15 detik) agar iSpring otomatis memicu pengiriman jawaban ke server.
       2. **Tutup sesi — perangkat mati atau hang (`close`)**: Menutup sesi aktif di server secara langsung saat perangkat peserta tidak dapat dihidupkan kembali (jawaban yang belum dikirim klien tidak dapat ditarik).
     - **Reset**: Menghapus ikatan sesi perangkat agar peserta bisa login ulang di perangkat pengganti.
   - **Ganti sandi**: Pengawas dapat mengganti sandi ruangnya sendiri dari bilah atas (minimal 8 karakter).

---

## 5. Alur Peran 4 — Peserta (`/` atau `/student/login`)

1. Hubungkan HP/tablet/laptop ke Wi-Fi lokal ujian, lalu pindai QR di **Kartu Peserta** (otomatis mengisi nomor peserta) atau QR di papan proyektor Pengawas (otomatis mengisi **Token ujian**).
2. Lengkapi **Nomor peserta**, **Kata sandi**, dan **Token ujian** dari pengawas, lalu klik **Masuk**.
3. Pilih gelombang ujian yang tersedia di `/student/select-subject` dan klik **Mulai ujian**.
4. Saat mengerjakan (`/student/exam`):
   - Jangan berpindah tab atau membuka aplikasi lain (pelanggaran dihitung dan akan mengunci layar di ambang ke-3).
   - Timer berjalan berdasarkan waktu server dan menyinkronkan status tiap 15 detik.
   - Jika jaringan sempat terputus saat menekan tombol selesai/kirim, jawaban disimpan aman di `localStorage` dan otomatis dicoba kirim ulang saat koneksi kembali.

---

## 6. Menyiapkan Paket Soal di iSpring QuizMaker

1. **Identitas Peserta Otomatis (`sid`)**:
   - Di iSpring QuizMaker, buka **Introduction** → **User Info**.
   - Tambahkan field wajib dengan **Variable Name** = `sid` (dapat disembunyikan dari pop-up karena diisi otomatis oleh iframe Aether CBT).
2. **Pengiriman Hasil ke Server**:
   - Buka **Properties** → **Reporting**, centang **Send quiz result to server**.
   - URL tujuan boleh diisi URL placeholder apa pun (misal `http://localhost/submit`): saat paket disajikan, shim Aether CBT secara otomatis mengalihkan pengiriman ke `/api/ispring/webhook` dan menyisipkan `attempt_token` serta identitas tenant/sesi secara aman.
3. **Publikasi & Unggah**:
   - Pilih **Publish** → **My Computer** → format **HTML5**, kompres folder hasil terbit menjadi `.zip` (pastikan `index.html` berada di akar atau satu tingkat di dalam ZIP), lalu unggah di menu **Paket soal** (`/admin/soal-packages`).

Detail kontrak XML dan seluruh 13 tipe soal iSpring yang didukung tersedia di [docs/ISPRING_RESULT_INTEGRATION.md](docs/ISPRING_RESULT_INTEGRATION.md).
