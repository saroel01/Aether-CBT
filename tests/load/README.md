# Simulasi ujian terisolasi

Jalankan dari akar repositori di Linux atau WSL dengan Go sesuai `go.mod`:

```sh
go test ./tests/load
go run ./tests/load -scenario=lan-readiness -concurrency=4
```

Perintah kedua membangun server, membuat basis data dan paket soal sementara, lalu menguji alur lewat HTTPS di loopback. Tidak perlu menyalakan server sekolah, mengubah batas permintaan, memuat soal asli, atau mengosongkan antrean. Server anak dihentikan dan direktori sementara dibersihkan saat program keluar normal.

- Admin memeriksa antrean. Guru mengakses ruang tugasnya. Peserta masuk ke gelombang aktif, membuka soal dan media, mengecek waktu, lalu mengirim jawaban. Sebagian peserta menyambung ulang.
- Simulasi memeriksa pengiriman ulang, penolakan penimpaan, dan pemulihan setelah proses server dimulai ulang. Jumlah permintaan, bukti penerimaan, nilai dan hasil tersimpan harus cocok. Gunakan kode keluar **0** dan pesan **READINESS PASSED** sebagai bukti kelulusan, bukan sekadar adanya laporan.
- Gelombang dan jadwal pengawas sudah disiapkan dalam data sintetis. Simulasi HTTP ini tidak menguji pembuatan gelombang dari antarmuka, interaksi peramban, ataupun daya tampung Wi-Fi sekolah.

## Pilihan

| Opsi | Fungsi |
| --- | --- |
| `-scenario` | `lan-readiness` (bawaan) atau `vps-readiness` (alias, tetap di loopback) |
| `-concurrency` | 1–350 peserta, bawaan 4. Gunakan 36 untuk melewati batas satu ruang. |
| `-crafter` | `ujian` atau `kemampuan`. Memakai kuis Aether Quiz Crafter dan layarnya, lihat di bawah. |
| `-server-bin` | Gunakan berkas server yang sudah dibangun, alih-alih membangunnya lagi. |
| `-report-out` | Tambahkan hasil ke berkas Markdown yang ditentukan. |

## Kuis Aether Quiz Crafter

```sh
go run ./tests/load -crafter=kemampuan -concurrency=200
```

Admin mengunggah ZIP, lalu siswa menjawab dan menyimpan sedikit demi sedikit. Di tengah ujian seluruh data dihapus dan dipulihkan dari cadangan. Server dimatikan paksa saat siswa menyimpan, saat Bagian 1 dikumpulkan, dan saat ujian dikumpulkan. Simulasi gagal bila satu jawaban yang sudah dikonfirmasi server hilang, nilai atau soal Bagian 2 salah, atau 5% penyimpanan lebih lama dari 250 ms. Perangkat seperempat siswa dianggap mati, jadi jawabannya dikumpulkan server setelah waktu habis. Mematikan proses tidak sama dengan listrik padam: kerusakan pada disk tidak diuji.

## Riwayat

Mode lama berbasis mata pelajaran, termasuk `all`, `full-cycle`, dan `-e2e`, telah dihentikan. Ujian saat ini memerlukan identitas gelombang (`session_id`), bukan sekadar `mapel_id`. CLI tidak menerima alamat server, basis data, ataupun identitas sekolah sebagai sasaran uji.

[Hasil antrean lama](E2E_RESULTS.md) dan [pengukuran terdahulu](LAN_READINESS_RESULTS.md) hanya arsip, bukan jaminan untuk revisi saat ini.

## Pengujian antarmuka di Chrome

CI Ubuntu menjalankan pemeriksaan terpisah pada hasil build web. Untuk mengulanginya, gunakan Python 3.12 dengan Playwright 1.62.0 dan Chrome atau Chromium setempat:

```sh
(cd web && npm ci && npm run build)
python3 -m pip install playwright==1.62.0
chrome="$(command -v google-chrome || command -v chromium)"
test -x "$chrome" && AETHER_TEST_CHROME="$chrome" go test -timeout 90s -count=1 -run '^TestBrowserSmoke$' ./tests/load
```

Admin mengaktifkan gelombang terjadwal, guru membuka ruang yang ditugaskan, peserta memulai ujian dan mengirim jawaban, lalu admin menutup gelombang. Pengujian mencocokkan tanda terima di peramban dengan satu hasil yang dinilai server. Setelah gelombang ditutup, admin mencocokkan skor pada tabel hasil dan rekap CSV, lalu mengunduh Daftar Hadir PDF untuk tanda tangan manual. Ketiga peran menggunakan sesi peramban terpisah. Peserta menjawab paket satu soal di layar ujian Aether, memuat ulang halaman untuk memastikan jawabannya tetap ada, lalu mengumpulkannya. Tanpa `AETHER_TEST_CHROME`, pengujian peramban dilewati ketika menjalankan tes Go biasa.
