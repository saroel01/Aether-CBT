# Panduan Penggunaan Aether CBT

Panduan langkah demi langkah untuk menjalankan ujian berbasis komputer di sekolah bersama seluruh tim: **Proktor Desktop**, **Admin Sekolah**, **Guru**, dan **Peserta**.

---

## 1. Istilah yang Dipakai di Aplikasi

| Istilah | Arti |
| :--- | :--- |
| **Proktor Desktop** | Petugas komputer server yang menyalakan server, mengatur jaringan LAN/firewall, dan melakukan backup lewat aplikasi **Aether CBT Proctor**. |
| **Admin Sekolah** | Panitia ujian yang mengelola data sekolah, paket soal, jadwal gelombang, cetak dokumen, serta hasil nilai di portal `/admin`. |
| **Guru** | Masuk dengan akun pribadi di `/teacher/login` untuk mengajar, menganalisis hasil atau mengawasi ruang sesuai penugasan. |
| **Peserta** | Siswa yang mengikuti ujian melalui browser di HP, tablet, atau komputer lab. |
| **Paket soal** | File `.zip` hasil publikasi HTML5 dari iSpring QuizMaker yang diunggah ke menu **Paket soal**. |
| **Jadwal dan gelombang** | Sesi pelaksanaan ujian yang menetapkan mata pelajaran, waktu mulai–selesai, kelas/ruang peserta, dan **Token ujian**. |
| **Token ujian** | Kode 6–7 karakter milik masing-masing gelombang yang digunakan peserta saat masuk ke ujian. |
| **Terkunci** | Status peserta yang melampaui batas pelanggaran pindah tab/aplikasi sehingga layar ujian dibekukan sampai dibuka oleh Pengawas Ruang. |

---

## 2. Panduan Proktor Desktop (Komputer Server)

Gunakan aplikasi **Aether CBT Proctor** (Windows 10/11 atau Linux) di komputer server sekolah.

### Menyiapkan dan menyalakan server
1. Buka aplikasi **Aether CBT Proctor**.
2. Kalau belum ada akun admin, buka **Data dan akun**, isi **Akun admin** (kata sandi minimal 8 karakter), lalu tekan **Buat akun**. Untuk mengganti kata sandi akun yang sudah ada, nyalakan **Ganti kata sandi akun yang sudah ada** dan tekan **Simpan akun**.
3. Buka **Beranda**, lalu tekan **Nyalakan server**. Bagikan alamat atau kode QR yang muncul.
4. Lihat kartu **Kesiapan**. Yang bertanda peringatan punya tombol **Perbaiki** atau penjelasan singkat:
   - **Perangkat lain**: kalau diblokir atau belum pasti, buka **Bantuan teknis** dan tekan **Izinkan**. Bukti terbaik adalah satu HP yang berhasil membuka alamat ujian: tulisannya berubah menjadi **Perangkat lain sudah bisa masuk**.
   - **Alamat ujian**: alamat dari router bisa berubah saat router dinyalakan ulang. Supaya tidak berubah, atur **Alamat tetap** di **Bantuan teknis**.
   - **Pengisi daya** dan **Jam komputer**: laptop harus terhubung ke listrik, dan jamnya harus benar karena jadwal ujian memakai jam komputer ini.
5. Supaya server menyala lagi sendiri setelah listrik padam, nyalakan **Buka aplikasi dan nyalakan server sendiri** di **Pengaturan**. Aplikasi terbuka setelah masuk ke Windows atau Linux.

### Selama ujian
- Jangan tutup layar laptop. Menutup layar atau menekan tombol daya tetap membuat komputer tidur.
- **Siswa terhubung** menunjukkan siapa yang tersambung dan siapa yang **Terputus**, beserta kapan terakhir terlihat. Daftarnya 20 baris per halaman. Tekan judul kolom untuk mengurutkan (misalnya **Status**, supaya yang terkunci dan terputus berada di atas), dan pilih ruang, kelas, ujian, atau status untuk menyaringnya. Data diperbarui sendiri tanpa memindahkan baris yang sedang Anda baca; bila urutannya sudah berubah, muncul **Urutkan ulang**.
- Kalau alamat komputer berubah, **Beranda** menampilkan alamat lama dan yang baru. Bagikan yang baru, lalu tekan **Sudah dibagikan**.
- Kalau port sedang dipakai aplikasi lain, tekan **Pakai port …** di **Beranda**, lalu bagikan alamat yang baru.
- Kejadian di server dapat dibaca di **Bantuan teknis → Catatan server**. Catatan lengkap tiap hari tersimpan sebagai berkas di folder `logs` di dalam folder data, selama 30 hari.

### Cadangan data
1. Cadangan otomatis dibuat setelah data berubah dan tidak ada perangkat lain yang terhubung, juga saat server dimatikan dan saat aplikasi ditutup. Yang disimpan cadangan terbaru dari tiap hari, untuk tujuh hari.
2. Di **Data dan akun → Salinan di luar komputer**, pilih flashdisk atau folder lain supaya cadangan otomatis ikut disalin ke sana, di folder bernama **Cadangan Aether CBT** dan nama komputernya. Kalau flashdisk dicabut, penyalinan dilanjutkan saat dipasang lagi.
3. Tekan **Buat cadangan** untuk menyimpan cadangan ke tempat pilihan Anda. Ini aman dilakukan saat server menyala.
4. Untuk memulihkan, tekan **Pulihkan dari cadangan** lalu pilih berkas `.tar.gz` atau `.db`. Server mati sebentar, data sekarang disimpan dulu sebagai pengaman, lalu server menyala lagi setelah pemulihan berhasil.

> Jangan menyalin file `data/cbt_aether.db` secara manual saat server sedang menyala. Selalu gunakan tombol **Buat cadangan** di panel atau perintah `aether-cbt backup`.

---

## 3. Panduan Admin Sekolah (`/admin`)

Buka `http://<IP-SERVER>:3000/admin` dan masuk menggunakan akun Admin. Dasbor akan memandu Anda melalui **7 langkah persiapan berurutan** hingga berubah menjadi **Kartu Serah Terima (Siap Ujian)**.

### Urutan Persiapan di Sidebar Admin

1. **Mata pelajaran** (`/admin/mapel`)
   - Tambahkan semua mata pelajaran yang akan diujikan beserta kode mapelnya. Anda dapat menambah, mengubah, maupun menghapus data kapan saja.
2. **Kelas dan kurikulum** (`/admin/classes`)
   - Buat setiap kelas lengkap dengan **Tingkat** (misalnya `X`, `XI`, `XII`), lalu centang mata pelajaran yang diikuti oleh kelas tersebut.
3. **Ruang ujian** (`/admin/rooms`)
   - Masukkan nama ruang, lalu klik **Tambah ruang**.
   - Dari halaman ini juga Anda dapat langsung mencetak **Daftar hadir** dan **Berita acara** untuk setiap ruang.
4. **Peserta ujian** (`/admin/students`)
   - Tambahkan peserta satu per satu, atau impor massal lewat berkas CSV.

#### Cara Impor Peserta Lewat CSV
1. Buka menu **Peserta ujian** → klik **Unduh template CSV** (`contoh_impor_peserta.csv`).
2. Buka berkas template di Microsoft Excel atau LibreOffice Calc, lalu isi data peserta:
   ```csv
   no_id,nama_peserta,kelas,ruang,jenis_kelamin,password
   2026001,Ahmad Fauzi,XII IPA 1,Ruang A,L,Kuat#2026
   ```
   - `kelas` dan `ruang`: tuliskan langsung **nama kelas** dan **nama ruang** yang sudah didaftarkan (huruf besar/kecil bebas).
   - `jenis_kelamin`: isi `L` atau `P`.
   - `password`: wajib minimal **6 karakter** untuk peserta baru (hindari sandi lemah seperti `siswa123`). Untuk peserta yang sudah terdaftar, kosongkan kolom ini agar sandi lama tetap dipakai; isi sandi baru jika ingin menggantinya.
   - Format koma (`,`) maupun titik koma (`;`) dari Excel diterima otomatis.
3. Simpan sebagai CSV, lalu unggah di menu **Peserta ujian** → **Impor CSV**. Jika ada baris yang keliru, daftar kesalahannya ditampilkan per baris dan impor dibatalkan secara utuh agar data tetap bersih.

5. **Paket soal** (`/admin/soal-packages`)
   - Unggah file `.zip` hasil publikasi HTML5 dari iSpring QuizMaker.
   - Pastikan status kunci jawaban terdeteksi agar penilaian otomatis berjalan di server. Jika muncul keterangan *"Tanpa kunci — unggah ulang"*, publikasikan ulang paket HTML5 iSpring lalu unggah kembali.
6. **Daftar ujian** (`/admin/exams`)
   - Buat definisi ujian dengan memilih **Mata pelajaran**, **Paket soal**, lama ujian (bisa diubah lagi di setiap jadwal), nilai KKM, serta pengaturan acak soal/jawaban.
7. **Jadwal dan gelombang** (`/admin/exam-sessions`)
   - Klik **Buat gelombang**, pilih **Ujian**, isi nama gelombang serta waktu mulai–selesai, pilih **Kelas** peserta (dan filter **Ruang** bila perlu), lalu tentukan **Token ujian**.
   - Atur panjang token (**6** atau **7 karakter**) dan mode (**Campuran**, **Huruf saja**, atau **Angka saja**). Sistem otomatis menghindari karakter yang mudah tertukar (`O`, `0`, `I`, `1`).
   - Ubah status gelombang menjadi **Aktif** (atau **Terjadwal**) setelah paket soal dan minimal satu kelas terpasang.
   - Kapan saja diperlukan, klik **Acak token ujian** untuk membuat token baru bagi gelombang tersebut.
8. **Jadwal pengawas** (`/admin/staffing`)
   - Buat akun pribadi melalui **Akun guru → Tambah guru**. Pada tab **Penugasan**, pilih dua guru per ruang untuk gelombang terkait lalu klik **Terbitkan jadwal**. Draf belum muncul di akun guru. [Panduan lengkap](docs/JADWAL_PENGAWAS.md).

### Mencetak Dokumen Ujian
Semua halaman cetak otomatis tampil hitam-putih kontras tinggi untuk kertas A4:
- **Kartu Peserta**: Buka **Peserta ujian** → klik **Cetak kartu**. QR pada kartu mengisi nomor peserta otomatis saat dipindai, sementara kata sandi ditulis tangan dan **Token ujian** diambil peserta dari papan Pengawas Ruang.
- **Daftar hadir dan berita acara per gelombang**: Buka **Dokumen ujian** dan pilih ruang serta gelombang yang sesuai. Gunakan **Cetak daftar hadir**, **Cetak dengan tanda tangan**, atau **Cetak tanpa tanda tangan**. Berita acara tersedia setelah setengah waktu ujian.
- Untuk mencetak formulir per ruang, buka **Ruang ujian** dan pilih **Daftar hadir** atau **Berita acara**. Untuk menandatangani di layar, ikuti [panduan dokumen digital](docs/DOKUMEN_PENGAWAS.md).

### Pengaturan Umum & Keamanan Akun (`/admin/settings`)
- **Konfigurasi umum ujian**: Atur *Judul ujian*, *Nama proktor utama*, dan *Teks catatan kaki dokumen* (tampil pada kartu dan berita acara), serta saklar **Izinkan login peserta baru**. Mematikan saklar ini menahan login peserta baru tanpa mengganggu peserta yang sudah sedang mengerjakan.
- **Keamanan akun administrator**: Ganti username atau kata sandi akun admin Anda (minimal 8 karakter). Setelah disimpan, Anda akan diminta masuk kembali.

### Mengelola Hasil, Koreksi Esai, & Analisis (`/admin/results`)
- **Hasil ujian (`/admin/results`)**:
  - Saring data berdasarkan **Gelombang**, **Kelas**, **Ruang**, atau cari nama/nomor peserta.
  - Unduh **Rekap nilai** atau **Lembar jawaban esai** dalam format **Excel (XLSX)**, **PDF**, atau **CSV** sesuai filter yang aktif.
  - Semua nilai memakai skala 0–100 dengan satu angka di belakang koma. **Tuntas** atau **Belum tuntas** ditentukan dari KKM ujian. Selama esai belum dikoreksi, yang tampil adalah **Nilai sementara** dari soal selain esai, tanpa Tuntas atau Belum tuntas. Di berkas unduhan nilai itu bertanda "(sementara)". Setelah semua esai dinilai, nilainya berganti menjadi nilai akhir. Kalau semua soalnya esai, nilainya tertulis **Menunggu koreksi**. Guru membuka nilai kelasnya sendiri lewat tab **Nilai** di panel guru.
  - Periksa panel **Pengiriman gagal** di bagian bawah halaman bila ada pengiriman yang melewati batas waktu toleransi (+5 menit) atau gagal masuk.
- **Koreksi esai (`/admin/results/essays`)**:
  - Klik tautan esai dari baris peserta di **Hasil ujian** atau buka langsung menu **Koreksi esai**.
  - Masukkan nilai setiap butir esai (kelipatan `0,5`) lalu simpan — nilai peserta langsung diperbarui otomatis.
- **Analisis butir soal (`/admin/results/analysis`)**:
  - Pilih paket soal untuk meninjau rata-rata ketepatan, soal kategori sukar, dan soal kategori mudah.

### Kisi-kisi
- **Unduh kisi-kisi** menghasilkan PDF tanpa pertanyaan, jadi aman dibagikan ke siswa. Aplikasi memberi tahu lebih dulu bila ada isian kosong atau kalimat soal yang ikut tersalin.
- **Unduh lembar isian guru**, di dalam **Isi kisi-kisi**, menghasilkan Excel berawalan `RAHASIA`. Lembar ini memuat potongan soal dan hanya untuk guru. Isi, lalu pilih **Unggah lembar isian**.

### Manajemen Tenant (`/admin/tenants`, Khusus Superadmin)
Jika satu server melayani beberapa sekolah, akun **Superadmin** dapat menambahkan sekolah/tenant baru dan membuat akun admin sekolah untuk masing-masing tenant melalui menu **Manajemen tenant**.

---

## 4. Panduan Guru saat Mengawas

1. Masuk di `http://<IP-SERVER>:3000/teacher/login` dengan akun guru pribadi. Buka **Mengawas → Jadwal saya**. Saat giliran Anda berlangsung, pilih **Buka ruang**. Jika jadwal belum ada, minta admin memeriksa penugasan dan menerbitkan jadwal.
2. Di kokpit pengawas (`/supervisor`):
   - **Bagikan token ujian**: Lihat panel kanan (**Token ujian**). Klik **Mode proyektor** untuk menampilkan token dan QR login berukuran besar di layar kelas, atau klik **Salin token ujian**.
   - **Pantau ruang secara langsung**: Tabel peserta diperbarui otomatis setiap 4 detik. Gunakan filter status (`Semua`, `Mengerjakan`, `Terkunci`, `Selesai`, `Belum masuk`) dan kolom pencarian untuk menemukan peserta tertentu.
   - **Tampilkan nilai**: Nilai disembunyikan setiap kali halaman dibuka. Tekan tombol ini bila perlu melihatnya.
   - **Keluar layar**: Jumlahnya tetap terlihat setelah peserta selesai dan setelah kuncinya dibuka.
   - **Buka kunci**: Jika peserta berpindah tab/aplikasi mencapai batas (default 3 kali), statusnya menjadi **Terkunci**. Klik **Buka kunci** pada baris peserta tersebut agar ia dapat melanjutkan tanpa kehilangan jawaban.
   - **Tindakan untuk siswa**: Tekan nama siswa yang sedang mengerjakan. Di sana tertulis berapa jawabannya yang sudah tersimpan di server dan pukul berapa terakhir tersimpan. Pilih sesuai keadaannya:
     1. **Pindah perangkat**: untuk HP atau komputer yang rusak. Siswa masuk di perangkat baru dan melanjutkan dari jawaban terakhir di server, dengan sisa waktu yang sama. Kalau perangkat lama masih menyala tetapi terputus, sambungkan dulu dan tunggu sebentar agar jawaban terakhirnya ikut.
     2. **Mulai ulang ujian**: siswa mengerjakan dari awal dan semua jawabannya tidak ikut. Jangan dipakai untuk ganti perangkat.
     3. **Kumpulkan jawaban sekarang**: meminta layar siswa yang masih terbuka mengirim jawabannya, paling lama sekitar 15 detik.
     4. **Kumpulkan jawaban yang tersimpan**: untuk perangkat yang mati dan tidak diganti. Jawaban terakhir di server langsung dinilai dan ujian siswa itu selesai.
     5. **Akhiri tanpa jawaban**: menutup ujian siswa tanpa menilai apa pun. Kalau ada jawaban yang tersimpan di server, jawaban itu masuk ke daftar yang menunggu diperiksa.
   - **Dikumpulkan otomatis**: Kalau perangkat siswa mati atau terputus sampai waktunya habis, server mengumpulkan dan menilai sendiri jawaban terakhir yang tersimpan, 5 menit setelah waktu siswa itu habis. Pengawas tidak perlu menekan apa pun. Di daftar siswa muncul tulisan **Dikumpulkan otomatis** dengan jumlah soal yang terjawab. Ini tetap berjalan kalau server sempat mati: jawaban dikumpulkan begitu server menyala lagi.
   - **Jawaban yang menunggu diperiksa**: Kalau perangkat itu kemudian tersambung dan jawabannya sama, tidak ada yang perlu dilakukan. Kalau jawabannya berbeda, server tidak bisa memastikan kapan jawaban itu ditulis, jadi yang dinilai tetap jawaban dari server dan kiriman baru masuk ke daftar ini. **Setujui dan nilai** membuat kiriman itu menggantikannya, **Tolak** membiarkan nilai yang ada. Kiriman terlambat dari siswa yang jawabannya belum pernah sampai ke server juga masuk ke sini, dan belum dinilai sebelum disetujui.
   - **Setelah ujian selesai**: Ruang masih bisa dibuka 15 menit setelah jam ujian berakhir untuk melihat hasil pengumpulan. Sesudah itu daftar yang menunggu dibuka admin di **Hasil ujian**. Untuk ulangan harian, guru membukanya di halaman ulangan.
   - **Ganti sandi**: Perubahan berlaku untuk akun guru Anda (minimal 8 karakter). Masuk kembali setelah mengganti kata sandi.

---

## 5. Panduan Peserta (`/` atau `/student/login`)

1. Sambungkan HP, tablet, atau laptop ke Wi-Fi lokal ujian.
2. Buka alamat server dari proktor (misal `http://192.168.1.10:3000`) atau pindai QR pada **Kartu Peserta** / layar **Pengawas Ruang**.
3. Lengkapi **Nomor peserta**, **Kata sandi**, dan **Token ujian** dari pengawas, lalu klik **Masuk**.
4. Pilih gelombang ujian yang muncul, lalu klik **Mulai ujian**.
5. Selama mengerjakan:
   - Tetap berada di tab ujian dan hindari membuka aplikasi lain agar akun tidak terkunci.
   - Perhatikan sisa waktu di bilah atas dan tekan **Selesai**, lalu **Kumpulkan**, setelah menjawab seluruh soal. **Daftar soal** menunjukkan nomor yang belum dijawab.
   - Jawaban tersimpan sendiri di perangkat, dan salinannya dikirim ke server sekitar 10 detik setelah ada perubahan. Kalau perangkat mati atau halaman dimuat ulang, masuk lagi di perangkat yang sama dan lanjutkan. Kalau perangkatnya rusak, minta pengawas memindahkan perangkat.
   - Kalau sambungan terputus, tetap kerjakan. Tulisan di atas soal berganti menjadi **Tersimpan di perangkat ini** sampai tersambung lagi.
   - Kalau perangkat baru menyala setelah ujian ditutup, buka alamat ujian di perangkat itu dan tekan **Kirim jawaban**. Kalau sudah lewat 5 menit, jawaban yang tersimpan di server sudah dikumpulkan lebih dulu, dan kiriman yang berbeda diperiksa pengawas atau admin.
   - Jika Wi-Fi sempat terputus saat menekan kirim, tetap tunggu di halaman tersebut — aplikasi menyimpan jawaban sementara di browser dan mengirim ulang otomatis saat koneksi tersambung kembali.

---

## 6. Menyiapkan Paket Soal di iSpring QuizMaker

iSpring dipakai untuk menulis soal. Siswa mengerjakannya di layar ujian Aether CBT.

1. **Pengaturan ujian tidak perlu disentuh**:
   - Pengiriman nilai, batas waktu, judul, halaman sampul, isian nama, jumlah percobaan, dan pesan benar/salah diatur Aether CBT sendiri saat ujian. Lama ujian dipilih di jadwal.
   - Yang tetap diatur di iSpring: isi soal, kunci, nilai tiap soal, pengurangan nilai, dan pengacakan soal atau pilihan jawaban.
   - Soal esai boleh diekspor tanpa nilai maksimal. Isi nilainya di Aether CBT lewat **Lihat soal** sebelum ujian dimulai.
2. **Publikasikan sebagai HTML5 & kompres ke ZIP**:
   - Pilih **Publish** → **My Computer** → format **HTML5**.
   - Kompres folder hasil publikasi menjadi berkas `.zip` (pastikan `index.html` berada di akar atau satu folder di dalam ZIP), lalu unggah melalui menu **Paket soal** di Portal Admin.

### Pengecekan otomatis saat unggah

Setiap paket yang diunggah guru atau admin langsung diperiksa, lalu **Hasil pemeriksaan** terbuka dengan daftar yang sudah diperiksa. Tombol **Salin daftar perbaikan** menyalin semua catatan untuk dibawa ke komputer yang memiliki iSpring.

- **Perlu diperbaiki**: jawaban benar belum ditentukan, nilai 0, gambar atau berkas lain hilang, kosong, atau rusak, atau paketnya survei tanpa nilai. Paket tidak disimpan. Perbaiki di iSpring QuizMaker, ekspor ulang, lalu unggah lagi.
- **Perlu dilihat**: paket tetap tersimpan. Contohnya pilihan dengan teks yang sama, jawaban salah yang mengurangi nilai, judul iSpring yang masih menyebut tingkat lain, atau grup yang diatur mengambil lebih banyak soal acak daripada isinya. Mengambil sebagian soal dari sebuah grup adalah hal yang wajar dan tidak dicatat.

Gunakan tombol **Periksa** atau **Periksa paket** untuk memeriksa ulang paket yang sudah tersimpan, termasuk paket lama berstatus **Belum diperiksa**. Pemeriksaan ulang tidak pernah menghapus paket. Sistem memastikan kunci sudah diisi, bukan bahwa kuncinya benar.

Cara tiap jenis soal dinilai dijelaskan di [docs/penilaian-soal.md](docs/penilaian-soal.md).
