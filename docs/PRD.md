# Product Requirements Document (PRD) — Aether CBT v2

**Status:** Produksi / Terimplementasi  
**Platform:** Server Lintas-OS (Windows 10/11 & Linux), Web Modern (Desktop & Mobile Browser), dan Panel Proktor Desktop (Wails v2)

---

## 1. Visi Produk

Aether CBT adalah platform Computer-Based Testing (CBT) mandiri, ringan, dan multi-tenant yang dirancang khusus untuk kebutuhan sekolah di Indonesia — berjalan 100% tanpa internet di jaringan LAN/Wi-Fi sekolah maupun online di VPS/Coolify, dengan integrasi penuh terhadap paket soal HTML5 **iSpring QuizMaker**.

---

## 2. Profil Pengguna & Empat Peran Utama

1. **Proktor Desktop (Teknisi / Operator Server Lab)**:
   - Mengelola server lokal, konfigurasi jaringan LAN (IP statis/DHCP, firewall, cek port), kesiapan sistem, akun admin awal, serta backup/restore `.tar.gz` melalui aplikasi desktop native **Aether CBT Proctor** tanpa harus menghafal perintah terminal.
2. **Admin Sekolah (Panitia Ujian)**:
   - Mengelola master data (`Mata pelajaran`, `Kelas dan kurikulum`, `Ruang ujian`, `Peserta ujian`), mengunggah `Paket soal` iSpring HTML5, membuat `Definisi ujian` & `Jadwal dan gelombang`, mencetak kartu peserta / daftar hadir / berita acara, serta mengelola nilai, koreksi esai, dan ekspor di `/admin/results`.
   - *Superadmin* mengelola banyak sekolah/tenant beserta akun admin awalnya melalui `/admin/tenants`.
3. **Guru**:
   - Masuk dengan akun pribadi untuk mengelola paket soal, koreksi dan analisis sesuai tugas mengajar. Akses pengawasan dibatasi pada penugasan ruang dan gelombang yang sudah diterbitkan.
   - Memproyeksikan **Token ujian** & QR login, memantau progres & pelanggaran pindah tab peserta di ruangnya secara real-time, membuka kunci peserta **Terkunci**, memindahkan perangkat dengan jawaban yang ikut, mengulang ujian dari awal, dan mengumpulkan jawaban (`trigger`, `saved`, atau `close`).
4. **Peserta (Siswa)**:
   - Login cepat via scan QR kartu (`no_id` terisi otomatis) + sandi + **Token ujian** gelombang, memilih gelombang yang aktif, dan mengerjakan soal iSpring dengan perlindungan anti-cheat serta ketahanan terhadap gangguan jaringan singkat.

---

## 3. Kebutuhan Fungsional Utama

### A. Panel Proktor Desktop (Wails v2)
- Menjalankan mesin server HTTP Go secara *in-process* (tanpa proses eksternal) dan mencegah dua instance berjalan bersamaan (`SingleInstanceLock`).
- Menyediakan 5 menu: **Beranda** (dengan kartu **Kesiapan**), **Siswa terhubung**, **Data dan akun** (akun admin, cadangan `.tar.gz` manual dan otomatis, `Doctor`), **Pengaturan**, dan **Bantuan teknis** (jaringan, izin firewall, catatan server).
- Mendukung Windows 10/11 (hak administrator diminta per tindakan tanpa menutup server, `netsh` tersembunyi tanpa flash CMD, Registry autostart) dan Linux (`pkexec`, `ufw`/`firewalld`, `nmcli`, XDG autostart).

### B. Administrasi & Persiapan Ujian Terpandu
- Dasbor Admin menampilkan **7 langkah persiapan berurutan** hingga otomatis berganti ke **tahap ke-8 (Kartu Serah Terima / Siap Ujian)** begitu minimal satu gelombang aktif/terjadwal memiliki paket soal dan ≥ 1 kelas tertaut.
- **Impor CSV Peserta berbasis nama**: Template unduhan UTF-8 BOM (`no_id,nama_peserta,kelas,ruang,jenis_kelamin,password`), resolusi nama kelas/ruang case-insensitive, deteksi `,`/`;`, validasi atomik dengan laporan error per baris.
- **Token Ujian Per Gelombang (`exam_session.token`)**: 6–7 karakter, pilihan mode `mixed`/`letters`/`digits`, tanpa karakter ambigu (`O`, `0`, `I`, `1`), dengan fitur rotasi token per gelombang. Pengaturan umum memuat judul ujian, nama proktor utama, teks catatan kaki dokumen, dan saklar portal `is_exam_active` (*Izinkan login peserta baru*).
- **Cetak Dokumen Siap Print (Forced Light Mode)**:
  - Kartu Peserta memuat QR `no_id` **tanpa token ujian** dan kolom tulis tangan sandi.
  - Daftar Hadir dan Berita Acara per ruang (Berita Acara mengisi gelombang & jadwal otomatis jika tepat 1 gelombang aktif/terjadwal cocok dengan ruang).

### C. Pelaksanaan Ujian, Anti-Cheat, & Integrasi iSpring
- Layar ujian buatan sendiri untuk semua jenis soal. Paket iSpring hanya sumber soal; siswa menerima soal tanpa kunci lewat `GET /api/exam/content/questions` (cookie `aether_exam`) dan mengirim jawaban ke `POST /api/exam/submit`.
- Penilaian di sisi server berdasarkan kunci jawaban yang diekstrak saat unggah paket ([aturannya](penilaian-soal.md)), ditambah dukungan koreksi esai manual di `/admin/results/essays`.
- Anti-cheat pindah tab dengan ambang penguncian server-side (`ANTICHEAT_LOCK_THRESHOLD`, default 3), 1 sesi aktif per peserta (`idx_cek_login_one_active_session`), batas grace period +5 menit, serta dukungan opsional Safe Exam Browser (`SEB_REQUIRED_CONFIG_KEY_HASH`).
- Ketahanan offline sisi klien memakai antrean retry `localStorage` dan antrean disk sisi server (`data/queue/`) dengan batch worker SQLite WAL.

### D. Pengawasan & Pelaporan Hasil
- Kokpit Pengawas (`/supervisor`) menyegarkan data otomatis tiap 4 detik; klien peserta menyinkronkan waktu/status/force-submit tiap 15 detik.
- Pengumpulan oleh pengawas: `trigger` (memicu pengiriman dari perangkat yang masih aktif via `cek_login.force_submit`), `saved` (menilai jawaban terakhir di `exam_answer_copy` bila perangkat mati), dan `close` (menutup ujian; jawaban yang tersimpan menunggu keputusan).
- Perangkat yang mati sampai waktu dan toleransi 5 menit habis: jawaban terakhir di server dikumpulkan dan dinilai sendiri (`submission_intake.collected='auto'`), juga setelah server sempat mati. Perangkat yang tersambung sesudahnya dengan jawaban sama mendapat tanda terima yang sama; jawaban yang berbeda menunggu keputusan dan hanya menggantikan bila disetujui. Bila waktu ditambah, percobaan itu dibuka lagi dari jawaban terbaru.
- Halaman terpadu `/admin/results` menyediakan filter gelombang/kelas/ruang/pencarian, ekspor **Excel (XLSX)**, **PDF**, dan **CSV** untuk rekap nilai maupun lembar jawaban esai, tautan cepat ke koreksi esai, serta panel permanen pengiriman gagal (`submission_failure`).

---

## 4. Kebutuhan Non-Fungsional

- **Keamanan**: `bcrypt` ketat (tanpa plaintext), `JWT_SECRET` wajib (≥ 32 karakter di produksi), revokasi token per akun (`token_version`), rate limiting login 2 lapis, CORS allow-list wajib di produksi, batas ukuran body per rute, dan proteksi zip-slip/zip-bomb.
- **Performa & Skalabilitas**: Pure-Go SQLite WAL + filesystem queue mampu menyerap lonjakan ratusan pengiriman hasil serentak (500/500 lulus uji E2E integritas data) pada perangkat keras standar ber-SSD.
- **Portabilitas**: Kompilasi silang `CGO_ENABLED=0` ke Windows amd64 dan Linux amd64/arm64 tanpa dependensi runtime eksternal.
- **Aksesibilitas Visual**: Light Mode, Dark Mode, System, dan Forced Light Mode untuk cetak; font lokal offline (`Plus Jakarta Sans` + `Inter` dengan `tabular-nums`); bebas overflow horizontal pada desktop (`1440×900`) dan ponsel (`390×844`).
