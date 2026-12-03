# Kajian alur dan UX Aether CBT

Dokumen ini adalah acuan perbaikan. Bukan catatan obrolan, bukan audit kode, dan bukan ulang palet visual.

Dinilai 3 Desember 2026 dari aplikasi yang dijalankan: web di `http://127.0.0.1:5173` dengan API port 3000, dan panel proktor lewat `wails dev -tags webkit2_41`. Data lokal: 1 sekolah, 8 peserta, 3 kelas, 2 ruang, 1 ujian, 1 sesi. Akun admin sementara dan penautan kelas yang dipakai untuk melihat ruang ujian sudah dicabut.

## Cara memakai

Kerjakan bagian [Urutan pengerjaan](#urutan-pengerjaan) dari atas. Jangan mulai dari visual.

Tiap catatan halaman punya verdict:

- **Pertahankan.** Struktur pekerjaan sudah benar. Jangan dibongkar.
- **Perbaiki lokal.** Halaman tetap. Yang salah label, langkah, konfirmasi, pesan, atau data yang ditampilkan.
- **Rombak bagian ini.** Urutan atau interaksi tugas itu diganti. Bukan berarti buang seluruh aplikasi.

Yang tidak dirombak: sistem visual, kartu login tunggal, kokpit pengawas, dan pemutar soal iSpring. Aether tidak membangun navigator soal kedua.

## Keputusan yang mengunci

Empat keputusan ini mengalahkan catatan lama bila ada yang bentrok.

### 1. Satu ujian, satu token

Angka yang diketik siswa hanya satu. Nama di semua layar: `Token ujian`.

Fungsi yang jalan sekarang:

1. Siswa mengetik satu angka. Angka itu disimpan, lalu dikirim lagi saat `Mulai ujian`.
2. Masuk mencari angka itu di `exam_session.token`. Ketemu dan gelombangnya bisa dimasuki: lanjut. Ketemu tetapi belum waktunya: ditolak. Tidak ketemu: dibandingkan dengan `settings.token`. Sama: masuk tanpa terikat gelombang.
3. `Mulai ujian` hanya menerima `exam_session.token` gelombang yang dipilih. `settings.token` tidak diterima di langkah ini.

Yang ditampilkan sekarang tidak sama:

| Peran | Kolom yang dibaca | Label di layar |
|---|---|---|
| Admin, dasbor dan kartu peserta | `settings.token` | Token ujian aktif |
| Pengawas, termasuk proyektor | `settings.token` | Token masuk ruangan |
| Proktor | `exam_session.token` | Token sesi ujian saat ini |
| Jadwal sesi | `exam_session.token` | Token masuk sesi |

Keduanya disalin sama sekali saja, saat migrasi membuat gelombang warisan dari token pengaturan. Setelah itu tidak ada yang menjaga keduanya tetap sama. `Acak` di pengaturan mengubah yang dilihat admin dan pengawas. `Acak` di gelombang mengubah yang dilihat proktor dan yang diterima `Mulai ujian`. Pada data yang dijalankan keduanya masih sama karena belum diacak ulang. Itu kebetulan, bukan sinkron.

Kalau admin, proktor, dan pengawas tidak melihat angka yang sama untuk ujian yang sama, itu bug.

Yang harus terjadi:

- Dasbor, kartu, QR, proyektor pengawas, dan panel proktor membaca token gelombang yang sedang berlaku.
- Pengawas ruang hanya melihat token gelombang yang menautkan ruangnya.
- Login menolak angka yang bukan token gelombang itu. Tidak ada jalan kedua lewat `settings.token`.
- Tombol acak di pengaturan dihapus. Mengacak hanya ada di gelombang, dan setelah diacak ketiga peran menampilkan angka baru yang sama.
- Dua gelombang yang benar-benar bersamaan boleh punya dua angka, karena itu dua ujian. Satu ujian tidak boleh punya dua angka.

### 2. Tiga orang, empat pintu

| Orang | Pintu | Yang dia pegang | Yang tidak diminta dia pahami |
|---|---|---|---|
| Proktor | Panel desktop | Server hidup, port terbuka, alamat LAN | iSpring, CSV, kurikulum, cara membuat gelombang |
| Admin | Portal web | Orang, ruang, soal, gelombang, siapa yang boleh masuk | Firewall, IP, perintah `ufw` |
| Pengawas | Tab Pengawas | Token ujian di papan, dan meja ruangnya | Cara mengunggah soal, cara membuat gelombang |
| Siswa | Kartu login yang sama | Nomor, sandi, token dari papan, lalu lembar soal | Kelas, paket, status, dua macam token |

Di sekolah kecil, proktor dan admin boleh satu orang. Tetap dua pintu. Yang kurang adalah kalimat serah-terima, bukan pintu keempat.

Proktor tidak membuat token, tetapi panelnya menampilkan angka yang sama dengan yang diproyeksikan pengawas. Begitu angka itu beda, cek pagi berwarna merah.

### 3. Aktif berarti bisa dikerjakan

Status `Aktif` hanya boleh bila dua syarat ini benar:

- ujian gelombang itu sudah menempel pada paket soal
- minimal satu kelas atau satu ruang tertaut

Tanpa itu, paling tinggi `Terjadwal`, dan barisnya menulis alasannya. Pengawas yang ruangnya belum tertaut tidak melihat tabel `Belum masuk`. Siswa tidak masuk ke ruang ujian yang soalnya belum terpasang, dan timer tidak berjalan.

### 4. Gagal masuk menyebut kolomnya

API mengirim alasan di field `error`. Klien hanya membaca `message`, lalu menulis `Permintaan gagal (HTTP 401)`. Kalimat Indonesia yang sudah ada di kartu login tidak pernah terpakai. Semua peran terkena, bukan hanya siswa.

Klien membaca `error`. Login menerjemahkan alasan yang dikenal menjadi nomor, sandi, atau token. Kode HTTP tidak pernah tampil.

## Yang terjadi saat dijalankan

1. Siswa login dengan token yang benar. Nama yang tampil `2024001 (2024001)`, karena login tidak mengembalikan nama dan klien mengisi nama dengan nomor.
2. Daftar sesi kosong. Pesannya benar: sesi belum ditautkan ke kelas atau ruang.
3. Di admin, sesi itu berstatus `aktif`. Modal peserta berjudul `Tautkan peserta ke` tanpa nama. Semua kotak kosong. Tidak ada peringatan bahwa siswa tidak akan melihat ujian.
4. Pengawas Ruang A melihat 4 peserta `Belum masuk`, plus token dan QR dari `settings.token`. Tidak ada petunjuk bahwa mereka tidak bisa masuk.
5. Setelah kelas ditautkan, `Mulai ujian` membuka JSON `Exam content is not available` dan kotak `Pretty-print` browser. Timer jalan `1:29:57`. Judul jendela `| Aether CBT`. Tombol `Akhiri ujian` tetap ada.
6. Panel proktor sudah punya checklist 5 langkah dan menulis `Perlu dilengkapi: Unggah Paket Soal iSpring (.zip)`. Checklist itu tetap menganggap 1 sesi aktif cukup, tanpa cek paket menempel dan tanpa cek kelas tertaut.

```mermaid
flowchart TD
  admin[Admin mengaktifkan sesi]
  link{Kelas atau ruang tertaut?}
  paket{Paket soal menempel pada ujian?}
  siswa[Siswa login, token benar]
  kosong[Daftar sesi kosong]
  json[Lembar soal JSON Inggris, timer jalan]
  pengawas[Pengawas melihat Belum masuk]
  admin --> link
  link -->|tidak| siswa
  siswa --> kosong
  admin --> pengawas
  link -->|ya| paket
  paket -->|tidak| json
  paket -->|ya| kerjakan[Siswa mengerjakan di iSpring]
```

## Urutan kerja

Jangan dikerjakan semuanya pagi hari. Yang dilompati pagi hari selalu penautan dan paket.

```mermaid
flowchart LR
  proktor[Panel proktor]
  admin[Portal admin]
  pengawas[Pengawas ruang]
  siswa[Siswa]
  proktor -->|alamat LAN, sekali sehari| siswa
  admin -->|akun pengawas dan gelombang yang menautkan ruangnya| pengawas
  admin -->|nomor dan sandi| siswa
  pengawas -->|token ujian di papan| siswa
```

**Sekali per mesin, proktor.** Nyalakan server, buka port, putuskan alamat. Alamat ini yang ditulis di lab. Bukan token.

**Sekali per tahun ajaran, admin.** Mata pelajaran, kelas beserta mapelnya, ruang beserta akun pengawas, peserta masuk ke kelas dan ruang. Belum ada ujian.

**Tiap mata ujian, admin.** Unggah paket, tempelkan ke definisi ujian. Satu mapel boleh punya satu definisi yang dipakai ulang.

**Tiap gelombang, paling lambat sehari sebelumnya.** Buat gelombang dari definisi itu, beri nama, isi jam, tautkan kelas atau ruang, baru aktifkan. Yang diserahkan ke pengawas: nama ujian, jam, token ujian. Username ruang sudah mereka punya.

**Pagi hari.** Proktor mengulang cek: server hidup, port terbuka, alamat sama, token di panelnya sama dengan yang akan diproyeksikan. Pengawas memproyeksikan token ujian, lalu menonton meja. Siswa mengerjakan. Admin berdiri di lab hanya jika cek pagi merah.

**Selesai.** Pengawas mencetak daftar hadir dan berita acara. Admin atau guru membuka Hasil. Proktor membuat cadangan. Tiga pekerjaan itu tidak saling menunggu di tengah ujian.

Alamat dan token beda benda. Alamat stabil seharian, milik proktor. Token berganti tiap gelombang, milik admin, diproyeksikan pengawas. Jangan dicampur dalam satu QR.

### Saat proktor membuka panel

Satu kalimat: tugas Anda membuat komputer ini bisa dibuka dari ruang, lalu menyerahkan alamatnya.

1. Nyalakan server.
2. Buka port. Jika butuh izin, minta di sini.
3. Data ujian. Jika belum, satu alasan dalam bahasa orang, plus `Buka portal admin`. Contoh: `Gelombang Matematika belum memasukkan XII IPA 1`. Bukan hitungan `0 paket · 1 sesi aktif`.
4. Salin alamat LAN. QR di panel ini adalah QR alamat, bukan QR token.
5. Angka `Token ujian` yang tampil harus sama dengan yang ada di portal admin dan di meja pengawas. Beda: cek gagal, jangan mulai ujian.

Yang tidak muncul di panel ini: impor CSV, formulir peserta, unggah iSpring, tombol acak token.

### Saat admin membuka portal

Menu tetap untuk memperbaiki data lama. Yang dilihat lebih dulu satu kartu, satu pekerjaan.

| Keadaan data | Kartu | Tombol |
|---|---|---|
| Belum ada mapel | Buat mata pelajaran yang akan diujikan | Tambah mapel |
| Mapel ada, kelas belum | Buat kelas, lalu centang mapelnya | Buka kelas |
| Kelas ada, ruang belum | Buat ruang dan akun pengawasnya | Buka ruang |
| Ruang ada, peserta belum | Masukkan peserta ke kelas dan ruang | Tambah atau impor |
| Orang lengkap, paket belum | Unggah paket soal | Unggah paket |
| Paket ada, ujian belum menempel | Hubungkan paket ke mata pelajaran | Buat ujian |
| Ujian ada, gelombang belum | Buat gelombang, masukkan kelas atau ruang, baru aktifkan | Buat gelombang |
| Siap | Serahkan token ujian ke pengawas. Alamat ada di panel proktor | Salin token ujian |

`Aktifkan` tidak ada sebelum paket menempel dan minimal satu kelas atau ruang tertaut. Status adalah akibat langkah, bukan kolom yang diisi lebih dulu.

Kartu terakhir berisi nama gelombang, jam, token ujian, ruang yang tertaut, dan username pengawas. Bukan ekspor CSV. Bukan token kedua.

### Saat pengawas membuka meja

Pengawas tidak menyiapkan ujian. Layar menjawab: apa yang saya proyeksikan, dan siapa yang belum mengerjakan.

Jika ruangnya belum tertaut ke gelombang aktif, jangan tampilkan tabel `Belum masuk`. Tampilkan: `Ruang ini belum dimasukkan ke ujian hari ini. Minta admin menautkan ruang Anda, lalu muat ulang.` Tidak ada token untuk diproyeksikan.

Jika tertaut:

1. Kartu proyektor di atas. Nama ujian, jam, token ujian, tombol `Mode proyektor`. Angka ini sama dengan kartu serah-terima admin dan dengan yang siswa ketik.
2. Meja di bawah: sudah masuk, terkunci, selesai, belum mengetik. `Belum mengetik` hanya untuk orang yang berhak masuk.
3. Tindakan hanya tiga: buka kunci, pindahkan ke perangkat lain, kirim jawaban yang menggantung.

Pengawas yang lupa sandi tidak menghapus ruang. Admin mengganti sandi dari baris ruang.

### Saat siswa membuka kartu login

Tiga kolom. Satu baris bantuan: nomor dan sandi dari kartu, token dari papan pengawas.

| Yang terjadi | Kalimat | Siapa yang dipanggil |
|---|---|---|
| Nomor, sandi, atau token salah | Sebut kolom yang salah | Pengawas |
| Akun tidak ada, atau belum dimasukkan ke gelombang | Anda belum dimasukkan ke ujian ini. Angkat tangan. | Pengawas meneruskan ke admin |
| Gelombang ada, soal belum terpasang | Soal belum dipasang. Tetap di tempat. | Pengawas. Timer tidak jalan |
| Soal ada | Nama ujian, jam, tombol mulai, lalu lembar iSpring | Tidak ada |

Selesai mengerjakan, kartu bertuliskan sudah dikumpulkan. Tidak ada tombol mulai kedua. Nilai tidak tampil di situ.

## Urutan pengerjaan

Satu gelombang dianggap selesai bila admin, proktor, dan pengawas melihat token yang sama, siswa yang salah token mendapat kalimat yang menunjuk kolomnya, dan sesi tanpa paket atau tanpa kelas tidak bisa berstatus aktif.

### 1. Satu token

**Kerja.** Dasbor, kartu peserta, QR, dan proyektor pengawas membaca `exam_session.token` gelombang yang berlaku, bukan `settings.token`. Login tidak lagi menerima `settings.token` sebagai jalan kedua. Tombol acak di pengaturan dihapus. Mengacak hanya di gelombang, dan ketiga peran langsung menampilkan angka yang sama. Pengawas ruang hanya melihat token gelombang yang menautkan ruangnya.

**Selesai bila.** Acak token di gelombang mengubah angka di dasbor admin, panel proktor, dan proyektor pengawas sekaligus. Angka lain ditolak di login dengan kalimat yang menunjuk kolom token, bukan `HTTP 401`. `Mulai ujian` menerima angka yang sama.

### 2. Pesan kesalahan

**Kerja.** Klien API membaca field `error`. Login, mulai ujian, buka kunci, reset, dan ganti sandi menerjemahkan alasan yang dikenal ke bahasa Indonesia. Kode HTTP tidak tampil.

**Selesai bila.** Salah nomor, salah sandi, dan salah token menghasilkan tiga kalimat yang berbeda. Ganti sandi di bawah 8 karakter tidak menampilkan kalimat Inggris.

### 3. Aktif hanya jika bisa dikerjakan

**Kerja.** Server menolak status `Aktif` bila paket belum menempel atau penautan kelas dan ruang kosong. Baris gelombang menulis alasannya. `Mulai ujian` ditolak di daftar sesi bila paket belum ada. Ruang ujian tidak memuat JSON. Timer tidak berjalan. Pengawas yang ruangnya belum tertaut melihat kalimat minta admin, bukan tabel `Belum masuk`.

**Selesai bila.** Mengulang kejadian yang dijalankan tidak lagi menghasilkan daftar kosong diam-diam, tabel `Belum masuk` yang dusta, atau `Exam content is not available`.

### 4. Kartu pekerjaan berikutnya

**Kerja.** Dasbor admin membuka dengan satu kartu sesuai tabel di atas, bukan empat angka. Menu tetap. Urutan Master data: Mata pelajaran, Kelas dan kurikulum, Ruang dan pengawas, Peserta ujian. Checklist proktor memakai dua cek yang sama: paket menempel, kelas atau ruang tertaut. Alasan cek ditulis dalam bahasa orang.

**Selesai bila.** Admin yang baru masuk melihat satu tombol untuk langkah yang belum selesai. Proktor yang paketnya sudah ada tetapi kelas belum tertaut tidak melihat tahap data sebagai selesai.

### 5. Data bisa diperbaiki

**Kerja.** Peserta, kelas, ruang, dan mapel bisa diubah di baris, termasuk sandi pengawas. Impor CSV memakai nama kelas dan nama ruang, plus berkas contoh. Baris yang gagal disebut. Dialog dan toast memakai kata yang sama: nonaktifkan, atau hapus. Batas sandi 8 di peserta, pengawas, dan admin, tertulis di placeholder. Tombol berkas berlabel `Pilih berkas ZIP`.

**Selesai bila.** Salah kelas tidak mengharuskan hapus akun. Impor tidak meminta angka yang tidak tampil di tabel.

### 6. Gelombang dan cetak

**Kerja.** Buat gelombang satu dialog: ujian, nama, jam, token, lalu kelas atau ruang. Tidak bisa selesai tanpa minimal satu tautan. Membuka peserta menampilkan yang sudah tertaut dan bisa melepas. Nama kosong memakai nama ujian. Status tampil `Aktif`, bukan `aktif`. Jendela lebih dari satu hari ditanyakan.

Kartu, daftar hadir, dan berita acara punya `Kembali`. Kartu memakai token gelombang yang dipilih saat cetak, dan garis sandi diberi caption `Tulis tangan, jangan dicetak`. Berita acara mengisi mapel dan jam bila hanya ada satu gelombang untuk ruang itu. `room_id` yang tidak dikenal tidak berjudul `Semua Ruang`.

**Selesai bila.** Gelombang tanpa nama tetap punya judul di kartu siswa. Kartu yang dicetak memuat token yang sama dengan proyektor.

### 7. Siswa dan meja pengawas

**Kerja.** Login mengembalikan nama. Header menampilkan nama dan nomor, bukan nomor dua kali. Kartu sesi selalu punya nama ujian. Setelah terkumpul, kartu bertuliskan `Sudah dikumpulkan`. Overlay kunci tetap, tanpa jalan keluar yang melewati pengawas.

Pengawas: label `Terkunci`, bukan `Terkunci anti-cheat`. Tambah kirim paksa dengan konfirmasi yang menyebut nama. Daftar kosong beda dengan pencarian yang tidak ketemu.

**Selesai bila.** Siswa yang sudah mengumpulkan tidak bisa menekan `Mulai ujian` lagi. Pengawas bisa menutup upaya yang waktu habisnya gagal terkirim.

### 8. Hasil, label, dan panel proktor

**Kerja.** Satu halaman Hasil: nomor, nama, kelas, ruang, skor, status kirim, tautan ke esai orang itu. Ekspor CSV, Excel, dan PDF hanya di sini. Dasbor hanya menautkan. Koreksi esai tetap halaman sendiri.

Panel proktor: `Tutup port`, hentikan server, dan mulai ulang minta konfirmasi yang menyebut siswa terputus. Setelah IP berubah, sodorkan alamat baru dan tombol salin. Tombol yang mati terlihat mati. `Buka portal` disebut membuka browser komputer server, bukan komputer siswa. Label diagnostik diterjemahkan. Badge log hanya untuk error yang belum dibaca.

Tenant tetap tersembunyi untuk admin sekolah. Superadmin yang membuat sekolah harus bisa membuat admin sekolah itu dan masuk sebagai sekolah itu. Jika produknya satu server satu sekolah, halaman tenant tidak perlu ada di navigasi.

**Selesai bila.** Guru tidak mengunduh esai dari dua tempat dengan format bawaan yang berbeda. Menutup port tidak terjadi dalam satu klik.

## Catatan halaman

Catatan ini bukti dan batas perbaikan. Jangan dikerjakan di luar urutan di atas bila menyangkut token, status aktif, atau pesan kesalahan.

### Pintu masuk

Layar: `/`, `/student/login`, `/supervisor/login`, dan `/admin` sebelum masuk. Satu kartu. Light, dark, dan lebar 390 px tidak overflow.

**Pertahankan bentuknya.** Perbaiki pesan, URL peran, dan satu baris bantuan. `/` dan `/student/login` membuka peserta. `/supervisor/login` membuka pengawas. `/admin` membuka admin. QR mengisi token di kartu peserta. Halaman error yang bilang `Kembali ke beranda` kembali ke kartu login. Jangan hanya menawarkan portal siswa.

### Kerangka dan dasbor admin

Shell sidebar nyaman di 1440 px. Yang dirombak adalah pekerjaan dasbor, bukan kulitnya.

Sekarang dasbor menampilkan judul dari pengaturan, empat angka yang tidak bisa diklik, ekspor nilai, ekspor esai, dan token dari `settings.token`. Itu menjawab "berapa datanya", bukan "apa yang menghalangi ujian".

Ganti isi atas sesuai kartu pekerjaan berikutnya. Angka master data jadi tautan. Ekspor pindah ke Hasil. Token yang tampil adalah token gelombang yang akan dipakai, dengan namanya.

Urutan Master data yang sekarang, Peserta lalu Kelas lalu Ruang lalu Mata pelajaran, terbalik dari urutan kerja.

### Peserta

Tabelnya jelas. Jangan diganti jadi kartu.

Tidak ada ubah. Impor meminta `kelas_id` dan `ruang_id` plus `L` atau `P`, tanpa berkas contoh dan tanpa laporan baris gagal. `Cetak kartu QR` bisa diklik saat daftar kosong. Dialog hapus berkata dinonaktifkan, toast berkata dihapus. Sandi di formulir minimal 6.

### Kelas dan kurikulum

Panel pilih kelas lalu centang mapel sudah benar. Jangan dibongkar.

Tiga kelas seed berstatus `Tingkat: Belum diatur` padahal namanya `XII IPA 1`. Tingkat di definisi ujian tidak membaca tingkat kelas. Pilih satu arti, atau tulis bahwa tingkat di ujian adalah tingkat soal. Nama kelas harus bisa diubah. Daftar mapel kosong perlu tautan ke halaman mapel. Ikon hapus perlu teks, bukan hanya ikon merah.

### Ruang dan pengawas

Form buat ruang plus akun pengawas sudah dekat dengan pekerjaan pagi. Tambah ubah nama dan ganti sandi di baris. Setelah simpan, sebut username dan cara masuk: kartu yang sama, pilih Pengawas. Jangan minta ID ruang untuk impor.

### Mata pelajaran

**Pertahankan.** Tambah ubah nama di baris, dan satu tautan ke kelas yang belum punya mapel ini. Tidak perlu halaman baru.

### Paket soal

Halaman kosongnya jujur. Subjudulnya untuk orang yang sudah tahu iSpring. Ganti menjadi satu kalimat: unggah zip hasil terbit HTML5. Label berkas `Pilih berkas ZIP`. Setelah unggah, tawarkan tempelkan ke ujian yang belum punya paket. Halaman unggahnya sendiri tidak diganti.

### Definisi ujian

Jangan digabung dengan jadwal. Draf boleh tanpa paket. Baris menandai `Belum bisa dijadwalkan` bila paket atau mapel kosong. KKM 0 tampil sebagai belum diisi, bukan sebagai kelulusan. Setelah simpan, satu tindakan: buat gelombang. Pada data yang dijalankan, `Ujian Warisan` tidak punya paket, tingkatnya `-`, KKM-nya 0, dan tetap dipakai sesi aktif.

### Jadwal dan sesi

**Rombak alur buatnya, bukan tabelnya.**

Yang terlihat: satu sesi tanpa nama, jendela 4 Desember 2016 sampai 29 November 2036, status `aktif` huruf kecil, modal peserta tanpa tautan yang tersimpan. Menyimpan lagi tanpa memuat tautan lama berisiko menimpa.

Buat gelombang memaksa nama, jam, token, dan minimal satu kelas atau ruang. `Aktif` hanya setelah syarat di keputusan 3. Status tampil dengan label form: Draf, Terjadwal, Aktif, Selesai, Dibatalkan. Jendela lebih dari satu hari ditanyakan.

### Hasil

Koreksi esai dan analisis butir kosong dengan kalimat yang benar. Pertahankan keduanya.

Yang kurang adalah daftar nilai. Rekap hanya `Unduh CSV` di dasbor. Ekspor esai ada dua kali: dasbor bawaan Excel, koreksi bawaan PDF. Satu halaman Hasil, satu set unduh. Pita pengiriman ditolak jangan hanya muncul bila sudah ada gagal. Sediakan antrian tetap, kosong bila tidak ada.

### Pengaturan dan akun

Halaman ini menerbitkan token yang tidak dipakai untuk mulai ujian. Itu yang dirombak, bukan susunan dua kolomnya.

Hapus `Token global ujian` dan tombol acaknya dari jalan manusia. Kolom `settings.token` tidak ditampilkan dan tidak diterima login. Identitas ujian, nama proktor, catatan kaki, dan saklar portal tetap. Saklar harus menulis akibatnya: siswa baru tidak bisa masuk, atau gelombang yang sedang berjalan ikut berhenti. Pilih satu.

Sandi admin minimal 8. Placeholder sandi saat ini masih bertuliskan minimal 6. Samakan.

### Tenant

Admin sekolah yang membuka halaman ini dikembalikan ke dasbor. Itu benar untuk satu sekolah.

Superadmin, dari kode, bisa membuat sekolah lalu berhenti. Tidak ada pindah sekolah, tidak ada buat admin sekolah itu. Jika multi-sekolah tidak dijual, jangan tampilkan halaman ini. Jika dijual, rombak hanya alur buat sekolah dan masuk ke sekolah itu. Jangan rombak admin sekolah gara-gara halaman yang mereka tidak lihat.

### Cetak

Kartu, daftar hadir, dan berita acara adalah artefak yang tepat. Jangan diganti jadi unduhan lain.

QR kartu sekarang memakai `settings.token`. Ganti ke token gelombang yang dipilih saat cetak. Garis sandi diberi caption tulis tangan. Tambah `Kembali`. Berita acara mengisi mapel dan jam bila hanya ada satu gelombang untuk ruang itu. Judul `Semua Ruang` tidak boleh muncul bila penyaringnya satu `room_id` yang tidak dikenal.

### Siswa

Login dipertahankan. Ruang ujian saat soal gagal dirombak.

Setelah token benar, daftar sesi jujur bila kelas belum tertaut. Kartu tanpa nama ujian bila nama gelombang kosong. Ruang ujian yang dilihat bukan lembar soal: JSON Inggris, timer 90 menit, judul `| Aether CBT`, `Akhiri ujian` tetap aktif. Kalimat `Lembar soal gagal dimuat` yang sudah ada di kode tidak terpasang untuk jawaban JSON.

Login mengembalikan nama. `Mulai ujian` ditolak di daftar bila paket belum ada. Jika lembar gagal, ganti iframe dengan penjelasan, timer mati, tidak pura-pura mengirim. Setelah terkumpul, tidak ada tombol mulai kedua. Overlay kunci tidak punya jalan keluar selain pengawas. Navigator nomor soal tidak ditambahkan.

### Pengawas web

**Pertahankan meja ini.** Jangan dijadikan dasbor admin kedua.

Yang dilihat sudah benar bentuknya: metrik, saringan, token besar, QR, proyektor, salin. Yang salah adalah sumber tokennya, dan `Belum masuk` yang tidak membedakan terlambat dengan tidak berhak.

Ganti sumber token sesuai keputusan 1. Ganti keadaan belum tertaut sesuai keputusan 3. Label `Terkunci`. Tambah kirim paksa. Bedakan daftar kosong dengan pencarian yang tidak ketemu. Reset yang sudah ada tetap, dengan konfirmasi yang menyebut sesi perangkat lain dihapus.

### Panel proktor

**Pertahankan.** Ini pola yang portal admin harus tiru.

Yang sudah benar: lima tahap, alasan paket belum ada, perintah firewall yang bisa disalin, host `0.0.0.0` dijelaskan, diagnostik, cadangan, log.

Yang dilengkapi: cek paket menempel dan cek kelas tertaut. Token yang disalin adalah token gelombang yang sama dengan admin dan pengawas. Tombol mati terlihat mati. `Buka Portal Admin` saat server berhenti sekarang tetap berwarna tombol utama. Tutup port, hentikan, dan mulai ulang minta konfirmasi. Setelah IP berubah, sodorkan alamat baru. Terjemahkan `Database directory`, `Queue directory`, `Soal package directory`, `integrity_check`, dan `Doctor`. Badge log bukan untuk baris info.

Portal membuka browser komputer server, bukan komputer siswa. Kalimatnya harus mengatakan itu.

## Istilah

| Sekarang | Pakai ini |
|---|---|
| Peserta, siswa | Peserta. Siswa hanya dalam kalimat ke pengawas, bila perlu |
| Pengawas, proktor | Pengawas untuk akun ruang. Proktor hanya untuk panel desktop dan tanda tangan berita acara |
| Token ujian, token aktif, token global, token masuk ruangan, token masuk sesi | Token ujian. Satu angka, satu kolom |
| Username | Nama pengguna, kecuali username ruang yang memang dibuat admin |
| anti-cheat | Terkunci |
| aktif, terjadwal, draft | Aktif, Terjadwal, Draf |

Hapus dan nonaktifkan tidak bertukar antara dialog dan toast. Batas sandi satu angka: 8. ID internal tidak menjadi syarat impor bila tidak ditampilkan.

## Selesai

Selesai berarti, tanpa panduan di luar aplikasi:

1. Proktor membuka panel dan tahu langkah berikutnya sampai alamat tersalin.
2. Admin membuka portal dan melihat satu kartu, bukan sebelas menu yang setara.
3. Admin, proktor, dan pengawas melihat token ujian yang sama untuk gelombang yang sama.
4. Pengawas memproyeksikan angka itu. Siswa yang salah token tahu kolom mana yang salah.
5. Gelombang tanpa paket atau tanpa kelas tidak bisa aktif, dan tidak membuka JSON.
6. Setelah ujian, guru membuka satu halaman Hasil. Pengawas mencetak absen dan berita acara. Proktor membuat cadangan.
