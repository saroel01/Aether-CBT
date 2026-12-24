# Penilaian soal

Server menilai semua jawaban. Kunci jawaban tidak pernah dikirim ke perangkat siswa, dan nilai dari perangkat siswa tidak dipakai.

Aturannya mengikuti iSpring QuizMaker 11.9. Hitungan server sudah dibandingkan dengan nilai dari pemutar iSpring untuk ribuan jawaban acak pada semua jenis soal, hanya dengan mencocokkan hasilnya.

## Aturan umum

- Nilai tiap soal dibulatkan dua angka di belakang koma. Jumlah nilai siswa tidak pernah di bawah 0.
- Jawaban salah mendapat 0, atau mengurangi nilai kalau pengurangan nilai diatur di iSpring.
- Nilai sebagian hanya diberikan kalau pilihan itu dinyalakan di iSpring.

| Jenis soal | Benar penuh | Nilai sebagian |
| --- | --- | --- |
| Pilihan ganda, benar atau salah | Memilih kuncinya | Tidak ada, kecuali tiap pilihan diberi nilai sendiri |
| Pilihan ganda kompleks | Semua kunci dipilih, tanpa pilihan salah | nilai × pilihan benar ÷ (jumlah kunci + pilihan salah) |
| Isian singkat | Sama dengan salah satu jawaban yang diterima | Tidak ada |
| Isian angka | Memenuhi aturan angkanya (sama dengan, antara, lebih dari, dan seterusnya) | Tidak ada |
| Mengurutkan, mencocokkan, menempatkan pilihan | Semua tepat | Menurut banyaknya yang tepat |
| Mengisi kalimat, memilih kata, menyusun kata | Semua kotak tepat | Menurut banyaknya kotak yang tepat |
| Menandai gambar | Semua area benar ditandai, tanpa tanda di luar | nilai × area yang tepat ÷ (jumlah area benar + tanda yang salah) |
| Esai | Dikoreksi guru | Nilai dari guru |

Selama masih ada esai yang belum dinilai, nilai yang tampil adalah nilai sementara: poin soal selain esai dibagi nilai maksimalnya. Esai yang sudah dinilai baru ikut dihitung setelah semuanya selesai.

Soal esai yang diekspor iSpring tanpa nilai maksimal tetap ditampilkan. Guru mengisi nilai maksimalnya lewat **Lihat soal** sebelum ujian dimulai.

## Soal acak

Guru sering menyiapkan soal lebih banyak daripada yang dikerjakan, lalu iSpring mengambil sebagian secara acak dari setiap grup. Contoh Kimia XII berisi 80 soal, dan setiap siswa mendapat 45.

- Nilai siswa dihitung dari soal yang ia dapat. Soal yang tidak ia dapat bukan jawaban salah.
- Formulir ulangan, tryout, dan ujian menampilkan jumlah soal per siswa. Waktu yang ditulis di iSpring menjadi isian awal lama mengerjakan, dan tetap bisa diubah.
- Saat soal diunggah, aplikasi mengingatkan kalau nilai soal di satu grup acak berbeda-beda, dan kalau pilihan beserta kunci sebuah soal sama persis dengan soal lain. Yang kedua biasanya tertinggal saat menyalin soal.
- Umpan balik bawaan iSpring, misalnya "Jawaban benar.", bukan pembahasan dan tidak ditampilkan kepada siswa.

## Yang sengaja berbeda dari iSpring

- Soal yang dikosongkan mendapat 0 dan tidak pernah mengurangi nilai.
- Soal memilih kata dan menyusun kata yang belum lengkap mendapat 0 kalau nilai sebagian tidak dinyalakan.
- Angka dengan koma, misalnya 2,5, dibaca sebagai 2,5.
- Spasi ganda pada jawaban tertulis tidak membuat jawaban salah.
- Soal mengurutkan yang tidak disentuh dianggap belum dijawab. Siswa yang merasa urutannya sudah benar menekan **Urutannya sudah sesuai**.

## Di dalam kode

- `internal/soal`: bentuk soal Aether, pengacakan per siswa, dan pembacaan jawaban.
- `internal/ispring/document.go`: mengubah paket iSpring ke bentuk itu.
- `internal/ispring/grade.go`: penilaiannya.
