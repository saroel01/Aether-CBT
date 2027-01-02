# Desain Aether CBT

Sumber tunggal arah tampilan `web/` dan `desktop/frontend/`. Kajian lengkap: https://claude.ai/artifact/C3M6hACwAMrkYZTJxoggGi

## Untuk siapa

- **Siswa** mengerjakan ujian di ponsel atau komputer lab, sering dalam keadaan tegang.
- **Guru pengawas** berdiri sambil memegang ponsel. Yang dicari: siapa yang perlu dibantu sekarang.
- **Panitia (admin)** menyiapkan ujian semester. Yang dicari: apa yang belum siap.

Mereka bukan orang teknis. Aplikasi berjalan di jaringan sekolah tanpa internet.

## Arah

Kartu putih di atas latar abu-abu sejuk, dengan satu bidang biru malam sebagai ciri khas. Setiap layar mengisi ruangnya: ringkasan di atas, isi utama di kiri, pendukung di kanan. Warna cerah hanya untuk keadaan dan kemajuan.

## Warna

| Token | Terang | Gelap | Peran |
| --- | --- | --- | --- |
| `--bg-canvas` | `#F4F6FA` | `#0B101B` | Latar halaman |
| `--bg-surface` | `#FFFFFF` | `#131A2A` | Kartu, jendela, menu |
| `--bg-subtle` | `#EFF2F7` | `#1C2539` | Pilihan, baris disorot |
| `--bg-exam-stage` | `#E8ECF3` | `#080C15` | Sekeliling lembar soal |
| `--border-default` | `#E2E7EF` | `#242E45` | Tepi kartu dan pemisah |
| `--border-strong` | `#C9D0DD` | `#3A4763` | Tepi tombol kedua |
| `--border-control` | `#8691A6` | `#687693` | Tepi isian |
| `--text-primary` | `#121A2C` | `#ECF0F8` | Tulisan utama |
| `--text-secondary` | `#3F4A60` | `#C1CADB` | Tulisan pendukung |
| `--text-muted` | `#5C677D` | `#98A4BC` | Keterangan |
| `--accent` | `#26427F` | `#9BB7F4` | Tombol utama, pilihan aktif, tautan |
| `--accent-hover` | `#1C3266` | `#B5CAF9` |  |
| `--accent-fg` | `#FFFFFF` | `#0D1833` |  |
| `--accent-soft` | `#EAEFFA` | `#1D2B4D` | Latar pilihan dan jadwal |
| `--accent-vivid` | `#4A72D4` | `#6F94EA` | Ikon, titik, dan batang kemajuan |
| `--night` | `#101A33` | `#0E1628` | Menu samping, kartu token, halaman masuk |
| `--status-success` | `#17694A` | `#84D3AE` | Siap, selesai |
| `--status-success-soft` | `#E4F4EC` | `#14302A` |  |
| `--status-success-vivid` | `#27A571` | `#3BB985` | Titik dan batang |
| `--status-warning` | `#864A0B` | `#F0BE7C` | Perlu perhatian |
| `--status-warning-soft` | `#FDF3E2` | `#33271A` |  |
| `--status-warning-vivid` | `#DD8F24` | `#DD9A3C` | Titik dan batang |
| `--status-danger` | `#B0332C` | `#F3A29B` | Tindakan berisiko, gagal |
| `--status-danger-fg` | `#FFFFFF` | `#33110E` |  |
| `--status-danger-soft` | `#FCECEA` | `#3A2023` |  |

- Bidang biru malam dipakai untuk menu samping, kartu token, kepala kartu ujian siswa, dan halaman masuk. Paling banyak satu kartu biru malam per layar.
- Tombol tindakan memakai biru malam, juga di dalam bagian “perlu perhatian”. Tembaga hanya untuk latar dan tulisan keadaan.
- Merah hanya untuk tindakan yang bisa menghilangkan jawaban atau data. Jangan ulangi tombol merah di setiap baris.
- Keadaan selalu ditulis dengan kata, tidak hanya warna.
- Tiap mata pelajaran punya warna tetap lewat `subjectHue` dan `.subject-tint`: terang dan kepekatannya sama, hanya ronanya berbeda. Warna mapel selalu disertai nama atau singkatannya, dan tidak dipakai untuk keadaan.

## Tulisan

Satu keluarga huruf: **Geist**, disimpan di aplikasi. Angka dalam tabel memakai `tabular-nums`.

Ada satu pengecualian. Ujian yang memakai tampilan Quiz Crafter ditampilkan dengan halaman siswa dari Aether Quiz Crafter, lengkap dengan hurufnya: **Onest**, **JetBrains Mono** untuk kode, dan **Noto Sans Math** untuk lambang matematika. Hurufnya hanya dimuat di halaman itu dan di contohnya, dan disimpan di `web/static/fonts/crafter` bersama izinnya (`NOTICES.txt`). Berkasnya disalin dengan `go run ./scripts/copycrafter`, jadi ubah di repositori Quiz Crafter.

| Kelas | Ukuran | Pemakaian |
| --- | --- | --- |
| `.t-section` | 24px (28px mulai layar 48rem), 600 | Judul halaman |
| Angka ringkasan | 30px, 600 | Kartu ringkasan |
| `.t-body`, `.card-title` | 15px | Isi, tombol, judul kartu (600) |
| `.t-sm` | 13,5px | Keterangan |
| `.t-dense` | 12,5px | Label keadaan, sel padat |

Isian di layar sentuh selalu 16px agar ponsel tidak memperbesar halaman.

## Bentuk

- Panel memakai `.card`: putih, garis tipis, bayangan halus, sudut 14px. Jangan menaruh kartu di dalam kartu.
- Sudut kontrol 8px. Tombol setinggi 40px dengan tetikus, 44px di layar sentuh.
- Jarak antar-kartu 16 sampai 20px, isi kartu 20px. Tepi kiri judul, isi, dan tombol harus segaris.
- Orang memakai `Avatar` (inisial). Keadaan memakai `StatusBadge` (titik dan kata). Pembagian jumlah memakai batang dengan keterangan.
- Judul dan tombol halaman memakai `PageHead`. Mapel di dalam daftar memakai `SubjectMark`. Tindakan per baris yang jarang dipakai masuk ke `RowMenu`.
- Satu tombol utama per layar. Bidang sentuh minimal 44px di ponsel.
- Tidak ada garis tebal di satu sisi kotak, gradasi di luar bidang biru malam, kaca buram, tulisan kecil di atas judul, atau emoji.
- Pilihan tema (terang, gelap, ikuti perangkat) berada di menu akun.

## Layar ujian

Layar soal siswa, pratinjau soal guru, dan pembahasan memakai satu lembar gaya, `components/exam/soal.css`.

- Sudut 8px untuk semua yang ditekan, diisi, atau dibaca di dalam lembar, 14px untuk lembar soal, 16px untuk jendela.
- Tombol satu bentuk: berbingkai, 48px di ponsel dan 44px di komputer. Hanya satu tombol berwarna penuh di setiap layar. Bila masih ada soal yang belum selesai, tombol itu “Periksa lagi”, bukan “Kumpulkan”.
- Tulisan: soal 17px (18px di komputer), pilihan 16px, tombol 15px, keterangan 14px. Tidak ada ukuran lain di dalam soal, kecuali tulisan Arab yang 1,4 kali lebih besar.
- Jarak: 8px antarpilihan, 12px di dalam kotak, 20px antara soal dan jawaban, 16px tepi layar ponsel. Kepala, soal, dan kaki segaris di kiri dan kanan.
- Pilihan jawaban selalu kotak terpisah, baik satu jawaban, beberapa jawaban, maupun gambar. Garis putus berarti kotak kosong yang harus diisi, garis penuh berwarna berarti sudah terisi.
- Di daftar soal, nomor berwarna penuh sudah dijawab, nomor berbingkai belum.
- Di komputer lebar lembar selalu sama. Soal dengan bacaan atau gambar dibagi dua, dan kedua sisi bergulir sendiri. Di ponsel, tombol “Lihat jawaban” muncul bila pilihannya berada di bawah layar.
- Tidak ada tombol atau kotak di atas gambar soal. Bagian gambar yang harus diberi nama ditandai angka, dan kotaknya berada di samping atau di bawah gambar.
- Petunjuk cara menjawab hanya untuk jenis soal yang caranya tidak terlihat dari bentuknya.
- Pesan muncul di bilah yang tingginya tetap. Isi soal tidak pernah bergeser karena pesan.
- Siswa disapa “Anda”.

## Ikon

Satu set buatan sendiri untuk web, layar ujian, dan panel desktop: `lib/icons.ts`, salinannya sama persis di `web/` dan `desktop/frontend/`.

- Digambar di bidang 16 × 16, garis 1,5 dengan ujung bulat, jarak antargaris minimal 1. Periksa di ukuran 16px, bukan hanya saat diperbesar.
- `Icon` menjaga tebal garis 1,5px saat ikon lebih besar dari 16px. Ukuran di tombol dan menu 16px, di navigasi 18px, di keadaan kosong 20px.
- Satu gambar satu arti. Hapus memakai `trash`, nonaktifkan `ban`, pulihkan `undo`, tutup `x`. Token memakai `ticket`, kata sandi `key`. Pantau memakai `watch`, lihat `eye`.
- Ikon selalu menemani tulisan. Tombol yang hanya berisi ikon wajib punya `aria-label`.

## Papan ujian dan susulan

- `ExamBoard` menampilkan satu hari: ruang di baris, jam mulai di kolom. Di ponsel, daftar per jam. Kotak memakai warna mapel dan selalu memuat nama ujian, jam, dan pengawas.
- Satu ruang biasa berisi satu mapel. Hanya ruang susulan yang boleh campuran, dan di sana nama mapel tampil di setiap siswa.
- Siswa susulan tidak pernah dipilih satu per satu. Panitia memilih ujian, waktu, dan ruang; sistem menghubungkan siswanya.

## Gerak

- Tombol mengecil ke 0,97 saat ditekan, 140ms, `cubic-bezier(0.23, 1, 0.32, 1)`.
- Menu muncul dari tombol asalnya, 150–200ms. Jendela 200–250ms, dari skala 0,97. Keluar lebih cepat.
- Hanya `transform` dan `opacity`. Hormati `prefers-reduced-motion`. Efek arahkan-kursor hanya untuk perangkat dengan kursor.
- Tidak ada animasi untuk navigasi, pembaruan daftar otomatis, dan layar mengerjakan soal.

## Bahasa

Bahasa sehari-hari yang sopan, huruf kapital hanya di awal kalimat. Satu hal memakai satu nama:

| Jangan | Pakai |
| --- | --- |
| Gelombang, sesi | Jadwal ujian |
| Paket soal | Soal |
| Peserta | Siswa (tetap “peserta” di dokumen resmi dan “nomor peserta”) |
| Pindah tab | Keluar dari layar ujian |
| Kirim paksa | Kumpulkan jawaban sekarang |
| Tutup sesi | Akhiri tanpa jawaban |
| Server, antrean penilaian, salinan lokal | Jelaskan akibatnya bagi pengguna |

Teks bantuan hanya ditulis bila tanpa teks itu pengguna bisa salah atau kehilangan data, nama kontrol tidak dapat diperjelas lagi, dan teks muncul tepat saat dibutuhkan.

Gangguan di layar siswa memakai tiga pola: **Jawaban sudah terkirim**, **Sedang mengirim, jangan tutup halaman ini**, dan **Angkat tangan, panggil pengawas**.
