# Akun guru, jadwal pengawas, dan dokumen ujian

## Sebelum ujian: admin sekolah

1. Di **Pelaksanaan → Jadwal pengawas → Akun guru**, buat satu akun pribadi per guru dan isi **Kode pengawas** (2–4 huruf kapital/angka, unik per sekolah) untuk ditampilkan pada jadwal cetak resmi. Gunakan kata sandi sementara yang unik dan sampaikan langsung kepada guru melalui jalur sekolah yang tepercaya.
2. Siapkan kelas, ujian, ruang, dan gelombang. Di **Jadwal pengawas**, pilih gelombang lalu isi dua guru berbeda untuk setiap ruang. Admin juga dapat memakai **Usulkan draf** untuk menghitung usulan pasangan pada slot yang masih kosong (pratinjau baca-saja, tidak menimpa penugasan terkunci, dan tidak otomatis terbit). Jika gelombang tidak membatasi ruang, periksa semua ruang yang terisi peserta dari kelas gelombang tersebut.
3. Simpan draf bila belum lengkap. Pilih **Terbitkan jadwal** ketika semua ruang sudah memiliki pasangan pengawas dan tidak ada bentrok. Ini menerbitkan penugasan di akun guru, bukan membuka ujian untuk peserta.
4. Bila ada pengganti yang benar-benar bertugas, ubah penugasan di gelombang yang masih berjalan, cantumkan alasannya, lalu terbitkan perubahan. Periksa ulang penugasan setelah mengubah waktu, kelas atau ruang ujian. Jangan memakai PDF jadwal lama untuk roster yang sudah berubah.

## Untuk guru

Masuk melalui **Guru** (`/teacher/login`) dengan akun pribadi. Di **Mengawas → Jadwal saya**, periksa ujian, tanggal, jam, ruang dan rekan pengawas. Pilih **Buka ruang** saat giliran Anda berlangsung. Untuk jadwal sebelumnya, pilih **Selesai → Dokumen ujian**.

Di **Dokumen ujian** ada dua cara menangani daftar hadir:

- **Lembar tanda tangan siswa**: cetak jika sekolah meminta siswa menandatangani kertas. Siswa menandatangani kolom kiri dan kanan secara bergantian mengikuti nomor urut. Polanya berlanjut pada halaman berikutnya. Mencetak lembar tidak mencatat siswa hadir.
- **Daftar hadir digital**: pengawas memeriksa kehadiran peserta, melihat pratinjau, menggambar tanda tangannya sendiri, lalu mengirimnya ke server.

**Berita acara di kertas:** pilih **Cetak untuk tanda tangan manual**. Formulir dapat disiapkan sebelum ujian tanpa tanda tangan digital atau daftar hadir digital. Isian yang belum tercatat diisi setelah ujian; cetak tidak mengirim dokumen ke admin.

**Berita acara digital** dapat dikirim setelah gelombang selesai dan daftar hadir digital sudah diterima. Salah satu pengawas masuk dengan akun pribadinya. Bila keduanya hadir, masing-masing menggambar tanda tangan pada bagiannya di layar yang sama. Bila rekan berhalangan, guru yang masuk dapat memilih satu tanda tangan dan menandatangani atas namanya sendiri. Nama rekan yang tidak menandatangani tidak berarti rekan tersebut tidak hadir.

Admin dapat mengunduh PDF yang sudah diterima dari **Pelaksanaan → Dokumen ujian**. Perubahan pada dokumen yang ditandatangani memerlukan versi baru. Arsip yang sudah diterima tetap utuh.

## Meminta pengganti atau menukar jadwal pengawas

Ajukan perubahan setelah jadwal terbit dan sebelum tugas dimulai. **Cari pengganti** berarti guru lain mengambil satu tugas Anda. **Tukar jadwal** berarti Anda dan guru lain saling mengambil satu tugas di ruang ujian. Kedua tugas harus berbeda, sudah terbit, belum dimulai, dan tidak bertumpang tindih. Piket tidak termasuk.

1. **Guru yang mengajukan:** di **Mengawas → Jadwal saya**, pilih **Ajukan perubahan** pada tugas yang dimaksud. Pilih guru pengganti atau jadwal yang akan ditukar. Isi alasan bila perlu, lalu pilih **Kirim permintaan**.
2. **Guru yang diminta:** di **Mengawas → Perubahan jadwal pengawas**, periksa tanggal, jam, dan ruang. Pilih **Bersedia** untuk penggantian, **Setuju tukar** untuk pertukaran, atau **Tolak**.
3. **Admin:** setelah guru yang diminta bersedia, buka **Pelaksanaan → Jadwal pengawas → Penugasan**. Di bagian **Perubahan jadwal pengawas**, pilih **Setujui**, **Setujui pertukaran**, atau **Tolak**.

**Jadwal baru berlaku hanya setelah admin menyetujui.** Untuk pertukaran, kedua tugas berubah sekaligus. Selama menunggu, jadwal terbit tetap berlaku dan guru yang mengajukan dapat membatalkan. Jika salah satu jadwal berubah, sudah dimulai, atau bentrok dengan tugas lain, pertukaran tidak berlaku. Dokumen yang sudah diarsipkan tidak berubah.

## Mencatat kehadiran pengawas

Saat ujian berlangsung, salah satu guru yang ditugaskan memilih **Buka ruang → Kehadiran pengawas**. Pilih **Hadir** atau **Tidak hadir** untuk masing-masing pengawas, lalu **Simpan**. Tidak perlu tanda tangan atau persetujuan admin. Jika belum dicatat, statusnya **Belum diisi**, bukan **Tidak hadir**.

Setelah gelombang selesai, admin membuka **Pelaksanaan → Jadwal pengawas → Rekap kehadiran**. Saring menurut tanggal atau gelombang, lalu buka **Pengawas ruang** atau **Piket**. Kehadiran dihitung dari catatan yang tersimpan, bukan dari jadwal atau tanda tangan pada berita acara. Admin dapat mengisi atau mengoreksi catatan melalui **Rincian guru** dan mencatat kehadiran piket di sana. Pilih **Unduh PDF** pada tab yang diperlukan; PDF piket terpisah dari PDF pengawas ruang.

Rekap bertanda **Sementara** jika ada catatan yang belum diisi atau tersimpan di server lain. Pada [ujian gabungan VPS dan server lokal](runbooks/exam-handoff.md), kehadiran tidak ikut terkirim bersama berkas hasil atau dokumen ujian. Jika rincian di VPS menunjukkan **Di server pelaksana**, unduh rekap dari server tersebut sebelum menutupnya.

## Cetak jadwal resmi

1. Isi **Data sekolah → Profil sekolah**. Periksa nama sekolah serta nama Kepala Sekolah dan Wakil Kepala Sekolah Bidang Kesiswaan. Pengunggahan logo, tanda tangan pejabat, dan stempel hanya dilakukan oleh admin yang berwenang mengelola aset sekolah.
2. Dari **Jadwal pengawas**, buka **Cetak jadwal**. Pilih rentang tanggal dan zona waktu (atau kosongkan tanggal untuk seluruh ujian terbit). Jadwal menampilkan waktu/sesi pada baris dan **RUANG UJIAN** pada kolom (terbagi menjadi panel ruang jika jumlah ruang banyak), lengkap dengan kolom **Piket** opsional serta legenda **Kode → Nama Pengawas**. Jika jadwal bersambung, kepala tabel dicetak kembali.
3. Gunakan PDF tanpa tanda tangan untuk pengesahan manual. Sertakan tanda tangan dan stempel yang tersimpan hanya setelah diberi wewenang untuk menerbitkan jadwal tersebut. Periksa pratinjau, lalu unduh PDF atau cetak A4 mendatar.

Aset pengesahan jadwal tidak dipakai sebagai pengganti tanda tangan pengawas pada daftar hadir atau berita acara. Simpan unduhan resmi dan cadangan basis data di tempat yang hanya dapat diakses petugas berwenang.

## Pemeriksaan sebelum ujian

Uji satu ruang dengan dua akun guru simulasi. Pastikan masing-masing guru dapat melihat jadwal pribadi, membuka ruang yang ditugaskan dan memeriksa dokumen yang benar. Bila jadwal belum muncul, periksa akun aktif dan status penerbitan jadwal di **Jadwal pengawas**.
