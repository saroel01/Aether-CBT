# Dokumen ujian

## Pengawas

1. Masuk melalui **Guru** dengan akun pribadi dan buka **Mengawas → Jadwal saya**. Pilih **Dokumen ujian** pada jadwal terkait, atau **Buka ruang → Dokumen ujian** bila sedang berlangsung. Untuk gelombang yang sudah berakhir, lihat tab **Selesai**. Daftar hadir digital tersedia sejak jadwal dimulai.

2. **Daftar hadir.** Pilih **Cetak daftar hadir**. Nama siswa sudah terisi dan kolom tanda tangan kosong untuk ditandatangani siswa dengan pulpen. Kehadiran dicatat otomatis dari ujian: siswa yang sudah membuka soal dihitung hadir. **Tandai kehadiran** hanya diperlukan untuk membetulkan catatan itu, misalnya siswa hadir tetapi belum bisa membuka soal.
3. **Berita acara** terbuka setelah setengah waktu ujian berjalan, dihitung dari siswa pertama di ruang itu yang mulai, atau begitu semua siswa selesai. Pilih **Isi dan tanda tangani**. Isinya otomatis; pengawas hanya memilih **Tidak ada kejadian** atau **Catat kejadian**.
4. Periksa pratinjau, lalu tanda tangani sendiri. **Gambar** memakai jari, pena layar, atau tetikus. **Ketik** mengubah nama menjadi tulisan tangan dengan tiga pilihan gaya, hanya untuk akun yang sedang dipakai. Pilih **Tanda tangani dan simpan** dan tunggu konfirmasi. Jika koneksi terputus, gunakan **Kirim ulang** tanpa menutup halaman.
5. Ruang dengan satu pengawas cukup ditandatangani pengawas itu. Bila ada dua, pengawas kedua bisa menyusul: masuk dengan akunnya sendiri, buka **Dokumen ujian**, lalu pilih **Tanda tangani**. Pengawas pertama tidak perlu mengulang. Kalau hanya ada satu perangkat, pilih **Berdua di perangkat ini**; pengawas kedua menggambar tanda tangannya.
6. Hasilnya bisa dicetak dalam dua bentuk yang isinya sama: **Cetak dengan tanda tangan** dan **Cetak tanpa tanda tangan** (kolom kosong untuk pulpen). Kolom pengawas yang belum tanda tangan dibiarkan kosong.

Bila kehadiran berubah setelah ditandatangani, muncul **Data berubah, perbarui berita acara**. **Perbarui** dan **Ubah** menghasilkan versi baru yang memerlukan tanda tangan baru. Versi lama tetap ada di **Riwayat dokumen**.

## Admin

Buka **Pelaksanaan → Dokumen ujian**. Filter **Belum lengkap** menampilkan sesi ruang yang masih membutuhkan dokumen. Gunakan **Cetak dengan tanda tangan** atau **Cetak tanpa tanda tangan** untuk mengambil berita acara, atau **Riwayat dokumen** untuk versi sebelumnya. Daftar diperbarui tiap 30 detik saat halaman terbuka, atau melalui **Segarkan**. Cetak formulir kosong dari menu ruang tetap tersedia untuk proses kertas.

- Pastikan kelas, ruang, dan peserta sudah dipetakan sebelum ujian. Peserta harus terdaftar di kelas gelombang dan ruang yang sesuai. Peserta tanpa ruang hanya dimasukkan otomatis jika gelombang ditautkan ke tepat satu ruang. Jika tidak, tetapkan ruang peserta dahulu. Ruang tanpa peserta dan tanpa dokumen tidak dihitung sebagai sesi yang perlu dilengkapi.
- Sesi draf, dibatalkan, belum dimulai, atau dihapus tidak menerima tanda tangan. Dokumen yang sudah diterima tetap dapat diunduh sebagai arsip. Kehadiran di berita acara berasal dari ujian; catatan kehadiran pengawas diutamakan, kecuali siswa baru mulai setelah catatan itu dibuat.
- Server menyimpan penugasan, identitas pengirim, waktu penerimaan, data saat ditandatangani dan PDF di SQLite. Lindungi basis data, cadangan dan salinan unduhan. Gunakan HTTPS dan perangkat tepercaya.
- Nama penanda tangan mengikuti penugasan yang diterbitkan. Daftar hadir digital memuat tanda tangan pengirim; berita acara memuat satu atau dua tanda tangan pengawas. Akun dan waktu setiap tanda tangan dicatat, tetapi tidak dicetak. Tanda tangan kedua di perangkat bersama bukan autentikasi akun kedua. Ini bukan tanda tangan elektronik tersertifikasi.
