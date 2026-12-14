# Dokumen ujian

## Pengawas

1. Masuk dengan akun ruang, buka **Dokumen ujian**, lalu pilih ruang dan gelombang yang benar. Daftar hadir tersedia sejak jadwal dimulai, termasuk setelah sesi selesai.
2. Pilih **Isi daftar hadir**. Tentukan kehadiran setiap peserta, atau gunakan **Tandai semua hadir** lalu ubah peserta yang absen menjadi **Tidak hadir**. Masuk ke aplikasi atau mengirim jawaban tidak otomatis berarti hadir.
3. Isi nama pengawas, pilih **Pratinjau**, dan periksa daftar. Bubuhkan tanda tangan sendiri dengan jari, pena layar, atau tetikus. **Hapus** untuk mengulang. **Ubah isian** membuang tanda tangan sebelumnya.
4. Pilih **Tanda tangani & kirim**. Tunggu konfirmasi penerimaan. Jika koneksi terputus, gunakan **Kirim ulang** tanpa menutup halaman. Jika sudah tertutup, buka kembali **Dokumen ujian** untuk memeriksa status. Tidak ada salinan tanda tangan atau draf yang disimpan di peramban.
5. Setelah daftar hadir diterima dan gelombang selesai (ditutup atau jadwal berakhir), pilih **Isi berita acara**. Jumlah peserta dan peserta yang absen diambil dari daftar hadir yang sudah ditandatangani. Pilih **Tidak ada kejadian** atau **Catat kejadian**, isi nama, periksa pratinjau, lalu tanda tangani dan kirim dokumen ini secara terpisah.

**Buat koreksi** menghasilkan versi baru yang memerlukan tanda tangan baru. Versi lama tetap tersimpan. Jika daftar hadir dikoreksi, pilih **Perbarui** pada berita acara dan tanda tangani ulang. Dokumen baru tidak menimpa dokumen lama.

## Admin

Buka **Pelaksanaan → Dokumen ujian**. Filter **Belum lengkap** menampilkan sesi ruang yang masih membutuhkan dokumen. Gunakan **Unduh PDF** untuk mengambil dokumen, atau **Riwayat dokumen** untuk versi sebelumnya. Daftar diperbarui tiap 30 detik saat halaman terbuka, atau melalui **Segarkan**. Cetak formulir kosong dari menu ruang tetap tersedia untuk proses kertas.

- Pastikan kelas, ruang, dan peserta sudah dipetakan sebelum ujian. Peserta harus terdaftar di kelas gelombang dan ruang yang sesuai. Peserta tanpa ruang hanya dimasukkan otomatis jika gelombang ditautkan ke tepat satu ruang. Jika tidak, tetapkan ruang peserta dahulu. Ruang tanpa peserta dan tanpa dokumen tidak dihitung sebagai sesi yang perlu dilengkapi.
- Sesi draf, dibatalkan, belum dimulai, atau dihapus tidak menerima tanda tangan. Dokumen yang sudah diterima tetap dapat diunduh sebagai arsip. Berita acara mengikuti daftar hadir yang ditandatangani, bukan perubahan data peserta setelahnya.
- Server menyimpan dokumen di basis data SQLite yang sama, termasuk nama yang diisikan, akun ruang, waktu server, data saat ditandatangani, dan PDF. Tidak ada berkas tanda tangan terpisah. Lindungi basis data, cadangan, dan salinan unduhan. Gunakan HTTPS dan perangkat tepercaya; atur zona waktu server sesuai lokasi sekolah, misalnya TZ=Asia/Jakarta.
- Setiap PDF memuat satu tanda tangan tulisan tangan pengawas. Autentikasi menggunakan akun ruang, bukan verifikasi identitas individu atau tanda tangan elektronik tersertifikasi. Tanda tangan peserta atau proktor tidak ditambahkan. Bila diperlukan, gunakan formulir cetak.
