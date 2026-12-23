# Bahan uji kisi-kisi dan ganti soal

Kuis percobaan "Air dan Perubahan Wujud", 13 soal, diekspor dari iSpring QuizMaker 11.9. Bukan soal ujian sekolah.

| Berkas | Isi | Hasil di aplikasi |
| --- | --- | --- |
| `soal-awal-ASLI.zip` | Ekspor pertama, tanpa diubah | Ditolak, karena pengiriman nilai belum dinyalakan di iSpring |
| `soal-diubah-ASLI.zip` | Ekspor kedua, kalimat soal 1, 3, dan 4 diubah | Ditolak, alasan yang sama |
| `soal-awal-siap-uji.zip` | Sama dengan yang asli, pengiriman nilai dinyalakan | Diterima |
| `soal-diubah-siap-uji.zip` | Sama dengan yang asli, pengiriman nilai dinyalakan | Diterima |
| `soal-judul-lupa-diganti.zip` | `soal-diubah-siap-uji.zip` dengan judul kuis "Matematika Kelas XI" | Diterima |
| `kisi-kisi-percobaan.xlsx` | Kisi-kisi 12 soal untuk soal awal, memakai template aplikasi | Lihat langkah 2 |

Fitur ini ada di branch `fitur/soal-bersama`, belum di `main`.

## Langkah mencoba

1. Masuk sebagai guru, lalu unggah `soal-awal-siap-uji.zip`.
2. Buka **Isi kisi-kisi**, lalu unggah `kisi-kisi-percobaan.xlsx`. Semua 12 baris berstatus "Perlu diperiksa", karena template ini diunduh dari pemasangan lain. Centang semuanya di kedua halaman, lalu simpan.
3. Buka menu titik tiga di sebelah soal, pilih **Ganti soal**, lalu unggah `soal-diubah-siap-uji.zip`.
4. Hasil yang benar: 9 soal tetap, 3 soal berubah (nomor 1, 3, dan 4), dan kisi-kisi 9 soal ikut pindah.
5. Ganti lagi dengan `soal-judul-lupa-diganti.zip`. Hasil yang benar: 12 soal tetap.

Soal nomor 13 (esai) tidak masuk kisi-kisi, karena di iSpring soal itu tidak diberi nilai.
