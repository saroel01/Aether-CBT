# Ujian bergantian antara VPS dan server lokal

Gunakan satu server saja bila persiapan, ujian, dan analisis bisa berlangsung di tempat yang sama. Tidak perlu memindahkan apa pun. Bila soal disiapkan di VPS tetapi ujian berlangsung di jaringan sekolah, pindahkan **sesi yang akan dijalankan lokal**, bukan seluruh basis data. Sesi lain tetap bisa berjalan di VPS.

## Sebelum memulai

- Gunakan instalasi terpisah dengan versi Aether yang sama, identitas sekolah yang cocok, serta daftar siswa, kelas, dan ruang yang sama untuk sesi tersebut. Setiap siswa di kelas sesi harus punya ruang. Akun, sandi, dan kode sesi tidak ikut dipindahkan. Pastikan siswa bisa masuk ke server lokal dengan akun lokalnya.
- Pasangkan kedua server pada menu **Serah-terima ujian**, jika tersedia di rilis Anda. Cocokkan sidik jari identitas kedua server melalui jalur terpisah, misalnya dengan membandingkan kode pada kedua layar bersama panitia. Jangan pasangkan kode dari orang yang tidak dikenal. Jangan buat server kedua dengan menyalin basis data yang sudah dipasangkan, karena itu menduplikasi identitas perangkat.
- Sediakan paket iSpring dan tautkan kelas serta ruang di VPS sebelum membuat berkas persiapan. Kisi-kisi Excel bersifat opsional. Soal dan kisi-kisi yang tersimpan akan terbawa, sehingga guru tidak perlu mengunggah ZIP atau Excel dua kali.
- Selesaikan kiriman yang masih diproses atau disengketakan sebelum mengambil hasil. Dokumen bertanda tangan dikirim terpisah dari hasil.

## Urutan kerja

1. **VPS:** pilih sesi, pilih server lokal yang sudah dipasangkan, lalu unduh berkas persiapan.
2. **Server lokal:** impor berkas persiapan, lalu unduh bukti bahwa sesi sudah disiapkan. Sesi belum dapat digunakan siswa pada tahap ini.
3. **VPS:** unggah bukti siap dan unduh berkas izin mulai. Sejak bukti diterima, sesi tidak dapat dijalankan dari VPS. Soal, jadwal, kisi-kisi, dan daftar terkait dikunci sampai hasil kembali.
4. **Server lokal:** unggah izin mulai, kemudian jalankan sesi seperti biasa dengan kode dari server lokal. Tidak memerlukan internet selama ujian.
5. **Server lokal:** selesaikan sesi dan pastikan kiriman tidak sedang diproses. Unduh berkas hasil.
6. **VPS:** impor hasil ke sesi asal, lalu cocokkan jumlah peserta yang mengirim dan yang tidak mengirim. Hasil yang sama tidak dicatat dua kali. Versi yang berbeda ditolak, bukan menimpa hasil sebelumnya. Status kiriman bukan bukti hadir atau tidak hadir.

Jika pengawas memindahkan perangkat peserta, selesaikan ujiannya dan pastikan jawaban sudah dinilai sebelum mengirim hasil. Jejak pemindahan ikut bersama hasil; simpan catatan asli di server lokal. Kedua server perlu versi baru untuk mengirim hasil yang memuat jejak pindah perangkat. Berkas lama tanpa jejak tersebut masih dapat diterima di versi baru.

Koreksi esai yang belum selesai dapat dilanjutkan di VPS. Riwayat koreksi yang dilakukan di server lokal ikut bersama hasil. Kiriman terlambat atau yang memerlukan penyelesaian khusus mengikuti pembatasan pada daftar kiriman; jangan menyamakannya dengan esai yang belum dikoreksi.

Berkas dapat dipindahkan lewat penyimpanan sekolah atau media lepas-pasang. Walaupun isinya terenkripsi untuk server pasangan, tetap simpan dan pindahkan dengan prosedur panitia untuk berkas ujian.

## Daftar hadir dan berita acara

1. **Sebelum membuat berkas persiapan:** terbitkan penugasan dua pengawas untuk setiap ruang di VPS. Buat akun guru yang ditugaskan di server lokal dengan nama pengguna dan nama lengkap yang sama. Kata sandi tidak disalin.
2. **Di server lokal:** guru membuka ruang dari jadwalnya di **Mengawas**. Isi daftar hadir, lalu tanda tangani berita acara yang terkait pada versi daftar hadir tersebut. Satu tanda tangan tetap sah untuk alur ini bila hanya satu pengawas bisa menandatangani. Tanda tangani sebelum daftar peserta atau penugasan ruang berubah.
3. **Sesudah sesi selesai:** unduh **Dokumen ujian** dari server lokal dan impor pada gelombang asal di VPS. Ini boleh dilakukan setelah nilai dikirim. Dokumen yang sama tidak menambah salinan; tanda tangan maupun isi PDF tidak dibuat ulang di VPS.

Opsi ini tidak muncul pada gelombang yang dibuat sebelum dukungan dokumen tersedia atau yang tidak memiliki penugasan lengkap saat disiapkan. Cetakan yang belum ditandatangani tidak masuk dalam berkas dokumen.

## Jika berkas hilang atau rencana berubah

- **Bukti siap belum diterima VPS:** persiapan masih bisa dibatalkan di VPS. Draf lama di lokal tetap tidak dapat dibuka peserta dan tidak membekukan daftar siswa. Jika harus menyiapkan ulang, buat berkas baru dari VPS dan gunakan sesi baru yang ditunjukkan saat impor, bukan draf lama. Jangan mengedit basis data untuk menghapus draf.
- **Bukti siap sudah diterima VPS:** jangan membuka kembali sesi di VPS. Unduh ulang izin mulai dari VPS dan gunakan pada server lokal pasangan yang sama. Jika berkas terlambat, tetap hormati jam ujian; izin itu tidak memperpanjang sesi.
- **Berkas hasil hilang:** unduh lagi dari server lokal. Setelah disegel, unduhan hasil berasal dari arsip terenkripsi yang sama. Jangan hapus arsip/basis data lokal sebelum impor di VPS terverifikasi.
- **Data atau paket dinyatakan berbeda:** jangan mengganti berkas dengan cadangan mentah atau memaksa impor. Periksa bahwa identitas perangkat sama dan bahwa kelas, ruang, paket, serta kisi-kisi yang diperiksa adalah milik sesi tersebut. Cadangan seluruh instalasi adalah alat pemulihan, bukan cara menggabungkan hasil.
