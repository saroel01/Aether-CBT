# Desain Aether CBT

Sumber tunggal arah tampilan `web/` dan `desktop/frontend/`. Kajian lengkap: https://claude.ai/artifact/C3M6hACwAMrkYZTJxoggGi

## Untuk siapa

- **Siswa** mengerjakan ujian di ponsel atau komputer lab, sering dalam keadaan tegang.
- **Guru pengawas** berdiri sambil memegang ponsel. Yang dicari: siapa yang perlu dibantu sekarang.
- **Panitia (admin)** menyiapkan ujian semester. Yang dicari: apa yang belum siap.

Mereka bukan orang teknis. Aplikasi berjalan di jaringan sekolah tanpa internet.

## Arah

Meja panitia yang tertata: tenang, resmi, jelas. Putih dan abu-abu sejuk mengisi hampir seluruh layar. Warna dipakai karena ada artinya, bukan untuk menghias.

## Warna

| Token | Terang | Gelap | Peran |
| --- | --- | --- | --- |
| `--bg-canvas` | `#FFFFFF` | `#10141C` | Latar halaman |
| `--bg-surface` | `#FFFFFF` | `#171C27` | Isi, jendela, menu |
| `--bg-subtle` | `#F3F5F8` | `#232B39` | Panel, pilihan, baris disorot |
| `--bg-exam-stage` | `#EDF0F5` | `#0C1017` | Sekeliling lembar soal |
| `--border-default` | `#DDE1E8` | `#323B4C` | Pemisah |
| `--border-strong` | `#A9B1C0` | `#56627A` | Pemisah saat disorot |
| `--border-control` | `#7F899B` | `#75829B` | Tepi isian dan tombol kedua |
| `--text-primary` | `#1B2436` | `#E8EBF1` | Tulisan utama |
| `--text-secondary` | `#3C4659` | `#C5CCD9` | Tulisan pendukung |
| `--text-muted` | `#566073` | `#A3ACBD` | Keterangan |
| `--accent` | `#2B3F63` | `#B9C8E6` | Tombol utama, pilihan aktif, tautan |
| `--accent-hover` | `#1D2C48` | `#D3DEF3` | |
| `--accent-fg` | `#FFFFFF` | `#16203A` | |
| `--accent-soft` | `#EDF0F5` | `#26314A` | |
| `--status-success` | `#2F6049` | `#9ACCB3` | Siap, selesai |
| `--status-success-soft` | `#EAF2ED` | `#1D2F28` | |
| `--status-warning` | `#7A4212` | `#EBBD8E` | Perlu perhatian |
| `--status-warning-soft` | `#F8EFE4` | `#362A1F` | |
| `--status-danger` | `#9B332E` | `#F0A19A` | Tindakan berisiko, gagal |
| `--status-danger-fg` | `#FFFFFF` | `#33110E` | |
| `--status-danger-soft` | `#F9ECEA` | `#3A211F` | |

- Tombol tindakan memakai biru malam, juga di dalam bagian “perlu perhatian”. Tembaga hanya untuk latar dan tulisan keadaan.
- Merah hanya untuk tindakan yang bisa menghilangkan jawaban atau data. Jangan ulangi tombol merah di setiap baris.
- Keadaan selalu ditulis dengan kata, tidak hanya warna.

## Tulisan

Satu keluarga huruf: **Atkinson Hyperlegible Next**, disimpan di aplikasi. Angka memakai `tabular-nums`.

| Kelas | Ukuran | Pemakaian |
| --- | --- | --- |
| `.t-section` | 28px (32px mulai layar 48rem), 600 | Judul halaman |
| `.t-body` | 16px | Isi, tombol, isian |
| `.t-sm` | 14px | Keterangan |
| `.t-dense` | 13px | Hanya sel tabel padat dan dokumen |

## Bentuk

- Kelompokkan dengan jarak dan garis tipis. Jangan menaruh kotak di dalam kotak.
- Sudut: 8px untuk kontrol, 12px untuk panel, 14px untuk jendela. Bayangan hanya untuk yang melayang.
- Satu tombol utama per layar. Bidang sentuh minimal 44px di ponsel.
- Tidak ada garis tebal di satu sisi kotak, gradasi, kaca buram, tulisan kecil di atas judul, atau emoji.
- Pilihan tema (terang, gelap, ikuti perangkat) berada di menu akun.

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
