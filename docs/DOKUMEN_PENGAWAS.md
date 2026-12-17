# Dokumen ujian

## Pengawas

1. Masuk melalui **Guru** dengan akun pribadi dan buka **Mengawas → Jadwal saya**. Pilih **Dokumen ujian** pada jadwal terkait, atau **Buka ruang → Dokumen ujian** bila sedang berlangsung. Untuk gelombang yang sudah berakhir, lihat tab **Selesai**. Daftar hadir digital tersedia sejak jadwal dimulai.

   Untuk tanda tangan di kertas, pilih **Cetak daftar hadir** atau **Cetak untuk tanda tangan manual**. Pencetakan tidak mengirim dokumen digital.
2. Pilih **Isi daftar hadir**. Tentukan kehadiran setiap peserta, atau gunakan **Tandai semua hadir** lalu ubah peserta yang absen menjadi **Tidak hadir**. Masuk ke aplikasi atau mengirim jawaban tidak otomatis berarti hadir.
3. Periksa nama pengawas dari jadwal, pilih **Pratinjau**, dan periksa daftar. Bubuhkan tanda tangan sendiri dengan jari, pena layar, atau tetikus. **Hapus** untuk mengulang. **Ubah isian** membuang tanda tangan sebelumnya.
4. Pilih **Tanda tangani & kirim**. Tunggu konfirmasi penerimaan. Jika koneksi terputus, gunakan **Kirim ulang** tanpa menutup halaman. Jika sudah tertutup, buka kembali **Dokumen ujian** untuk memeriksa status. Tidak ada salinan tanda tangan atau draf yang disimpan di peramban.
5. Setelah daftar hadir diterima dan gelombang selesai (ditutup atau jadwal berakhir), pilih **Isi berita acara**. Jumlah peserta dan peserta yang absen diambil dari daftar hadir yang sudah ditandatangani. Pilih **Tidak ada kejadian** atau **Catat kejadian**. Pilih **Keduanya** untuk tanda tangan bergantian di satu perangkat, atau **Saya saja** bila rekan tidak menandatangani. Periksa pratinjau dan kirim.

**Buat koreksi** menghasilkan versi baru yang memerlukan tanda tangan baru. Versi lama tetap tersimpan. Jika daftar hadir dikoreksi, pilih **Perbarui** pada berita acara dan tanda tangani ulang. Dokumen baru tidak menimpa dokumen lama.

## Admin

Buka **Pelaksanaan → Dokumen ujian**. Filter **Belum lengkap** menampilkan sesi ruang yang masih membutuhkan dokumen. Gunakan **Unduh PDF** untuk mengambil dokumen, atau **Riwayat dokumen** untuk versi sebelumnya. Daftar diperbarui tiap 30 detik saat halaman terbuka, atau melalui **Segarkan**. Cetak formulir kosong dari menu ruang tetap tersedia untuk proses kertas.

- Pastikan kelas, ruang, dan peserta sudah dipetakan sebelum ujian. Peserta harus terdaftar di kelas gelombang dan ruang yang sesuai. Peserta tanpa ruang hanya dimasukkan otomatis jika gelombang ditautkan ke tepat satu ruang. Jika tidak, tetapkan ruang peserta dahulu. Ruang tanpa peserta dan tanpa dokumen tidak dihitung sebagai sesi yang perlu dilengkapi.
- Sesi draf, dibatalkan, belum dimulai, atau dihapus tidak menerima tanda tangan. Dokumen yang sudah diterima tetap dapat diunduh sebagai arsip. Berita acara mengikuti daftar hadir yang ditandatangani, bukan perubahan data peserta setelahnya.
- Server menyimpan penugasan, identitas pengirim, waktu penerimaan, data saat ditandatangani dan PDF di SQLite. Lindungi basis data, cadangan dan salinan unduhan. Gunakan HTTPS dan perangkat tepercaya.
- Nama penanda tangan mengikuti penugasan yang diterbitkan. Daftar hadir digital memuat tanda tangan pengirim; berita acara memuat satu atau dua tanda tangan pengawas. Tanda tangan kedua di perangkat bersama bukan autentikasi akun kedua. Ini bukan tanda tangan elektronik tersertifikasi.
