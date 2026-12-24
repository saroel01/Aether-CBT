# Tryout

Satu tryout berisi beberapa mapel dengan satu token. Nilai semua mapel terkumpul dalam satu tabel.

## Cara memakai

1. Buka **Ujian > Tryout**, lalu **Buat tryout**. Isi nama, pilih kelas, lalu tambahkan mapel, soal, jam mulai, dan lama mengerjakan. **Urutkan jam otomatis** menyusun jam semua mapel setelah mapel pertama.
2. Tandai **Mapel pilihan** untuk mapel yang hanya diambil sebagian siswa. Isi pilihan setiap siswa di **Mapel pilihan siswa**, langsung di aplikasi atau lewat Excel. Pilihan ini cukup diisi sekali untuk semua tryout.
3. Bagikan token. Siswa masuk sekali, lalu halamannya membuka mapel yang sedang berjalan untuk siswa itu.
4. Pantau setiap mapel, tambah waktu, atau ganti token dari halaman tryout.
5. Unduh rekap Excel berisi semua mapel, rata-rata, dan peringkat.
6. Setelah semua mapel selesai, buka bagian **Hasil untuk siswa** di halaman tryout. **Hitung skor IRT** menghitung skor latihan, **Tampilkan ke siswa** membuka hasilnya, dan **Lembar hasil** membuat PDF satu halaman per siswa.
7. Siswa membuka hasilnya lewat **Lihat hasil tryout** di halaman masuk, dengan nomor peserta dan kata sandi, tanpa token.

## Aturan

- Jam membuka dan menutup setiap mapel. Mapel ditutup 10 menit setelah lama mengerjakan, untuk siswa yang terlambat masuk.
- Mapel wajib tidak boleh berimpit dengan mapel lain. Dua mapel pilihan boleh di jam yang sama, selama tidak ada siswa yang memilih keduanya.
- Selama sebuah mapel belum selesai, daftar siswanya mengikuti pilihan terbaru. Setelah selesai, daftar itu tidak berubah lagi.
- Mapel yang sudah dimulai tidak bisa diganti atau dihapus. Mapel berikutnya masih bisa diubah.
- Kalau grup soal di iSpring mengambil sebagian soal secara acak, siswa mengerjakan soal yang berbeda. Formulir tryout menuliskan jumlahnya di bawah pilihan soal.
- Rata-rata dan peringkat hanya untuk siswa yang nilainya lengkap di semua mapelnya. Nilai kosong tidak dihitung nol. Rata-rata yang sama mendapat peringkat yang sama.
- Jika siswa mengambil mapel pilihan yang berbeda, aplikasi mengingatkan bahwa rata-ratanya tidak sepenuhnya sebanding.
- Peringkat hanya terlihat oleh admin dan guru. Guru melihat siswa di kelas yang diajarnya, di menu **Nilai > Tryout**.
- Tryout tidak memunculkan daftar susulan, tidak memakai KKM, dan tidak bisa dipindahkan ke server lain.

## Bentuk berurutan (UTBK)

Pilih **Berurutan (UTBK)** di formulir tryout. Formulirnya langsung berisi tujuh subtes UTBK 2027: Penalaran Umum, Pengetahuan dan Pemahaman Umum, Pemahaman Bacaan dan Menulis, Pengetahuan Kuantitatif, Literasi Ilmu Pengetahuan, Literasi Bahasa Inggris, dan Penalaran Matematika. Urutan, waktu, dan bagiannya boleh diubah.

- Satu bagian memakai satu paket soal. Mapel dengan nama bagian itu dibuat sendiri oleh aplikasi saat tryout disimpan.
- Nama subtes mengikuti pengumuman SNPMB 2027 (15 Desember 2026). Waktu per subtes 2027 belum ditemukan, jadi memakai waktu 2026. Dua subtes yang waktunya 42,5 menit dibulatkan menjadi 43.
- Semua siswa mengikuti jam yang sama. Siswa bisa masuk sampai satu jam sebelumnya dan menunggu di halamannya. Siswa yang terlambat masuk hanya mendapat sisa waktu bagian itu.
- Siswa menekan **Mulai ujian** sekali. Saat waktu habis, jawabannya terkirim sendiri, lalu bagian berikutnya terbuka setelah jeda. Siswa yang selesai lebih cepat menunggu, dan bagian yang sudah lewat tidak bisa dibuka lagi.
- Panitia bisa menekan **Atur mulai** untuk memajukan atau mengundurkan bagian berikutnya, dan **Tambah waktu** untuk bagian yang sedang dikerjakan. Bagian sesudahnya ikut bergeser.
- Setelah listrik padam, **Tambah waktu** juga membuka lagi bagian terakhir yang sempat dikerjakan, selama belum ada siswa yang membuka bagian sesudahnya dan belum lewat dua jam. Siswa yang jawabannya sudah dikumpulkan otomatis melanjutkan dari jawaban terakhirnya. Kalau server mati sebentar, siswa tetap mengerjakan di perangkatnya dan jawabannya terkirim setelah tersambung.
- Mapel pilihan tidak tersedia di bentuk ini.
- Soal dari guru mapel mana pun boleh dipakai untuk sebuah bagian. Aplikasi membuat salinannya untuk bagian itu, jadi soal, kelas, dan mapel gurunya tidak berubah.
- Halaman **Pantau** admin pindah sendiri ke bagian berikutnya begitu bagian itu mulai.

## Skor IRT latihan

Skor ini mengenalkan siswa pada cara penilaian IRT. Ini bukan perkiraan nilai TKA atau UTBK. Nilai biasa tetap menjadi nilai utama dan tetap menentukan peringkat.

- Skornya 200 sampai 800, dengan rata-rata peserta 500. Dihitung untuk setiap mapel secara terpisah.
- Sebuah mapel dihitung bila pesertanya paling sedikit 30 dan soalnya paling sedikit 5. Jika kurang, aplikasi menuliskan alasannya.
- Soal dihitung benar hanya bila benar penuh. Soal yang tidak didapat siswa karena acak dilewati, bukan dianggap salah. Esai tidak ikut dihitung.
- Rata-rata skor IRT hanya ada bila semua mapel siswa itu punya skor IRT.
- Jika jawaban atau kunci berubah setelah dihitung, misalnya karena koreksi nilai, aplikasi meminta hitung ulang.
- Skor dari dua tryout yang berbeda tidak bisa dibandingkan, karena 500 selalu berarti rata-rata peserta tryout itu.
- Perhitungannya memakai model 2PL dengan patokan awal (marginal MAP), di `internal/irt`. Hasilnya dicocokkan dengan perhitungan terpisah di tes paket itu.

## Yang dilihat siswa

- Siswa melihat nilainya sendiri, jumlah jawaban benar, soal mudah, sedang, dan sulit, serta skor IRT latihan. Peringkat dan nama siswa lain tidak ditampilkan.
- Hasil baru bisa ditampilkan setelah semua mapel selesai dan semua jawaban diproses. Panitia bisa menyembunyikannya lagi kapan saja.
- Pembahasan berisi soal, jawaban siswa, dan kunci. Paket iSpring tidak memuat teks pembahasan, jadi aplikasi tidak menampilkan penjelasan langkah demi langkah.
- Pembahasan bisa dimatikan. Selama soal yang sama masih dipakai ujian lain yang belum selesai, pembahasannya tertutup otomatis.
- Aplikasi mengenali salinan soal dan berkas ZIP yang sama persis. Soal yang diekspor ulang dari iSpring dianggap soal lain; matikan pembahasan jika soal seperti itu masih akan dipakai.
- Nilai yang esainya belum dikoreksi ditampilkan sebagai nilai sementara.
