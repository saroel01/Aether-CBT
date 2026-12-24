# Panduan menyiapkan server Aether CBT

## Pilih cara menjalankan ujian

- **Lokal:** Jalankan server di komputer sekolah dengan Panel Proktor Desktop atau CLI. Perangkat ujian mengakses server melalui jaringan lokal. Alur ini tidak memerlukan internet selama paket soal dan data sudah tersedia di server.
- **VPS:** Jalankan server dengan HTTPS, penyimpanan persisten dan cadangan yang diuji. Ikuti [panduan VPS](DEPLOYMENT_LINUX_VPS.md) atau [panduan Coolify](DEPLOYMENT_COOLIFY.md).
- **Gabungan:** Siapkan ujian di VPS, laksanakan ujian di server lokal, lalu kembalikan hasil ke VPS. Ikuti [alur serah terima antarserver](docs/runbooks/exam-handoff.md). Cadangan instalasi bukan alat untuk menggabungkan hasil dari dua server.

## Sebelum ujian

1. Untuk instalasi lokal melalui Panel Proktor Desktop, buka **Data dan akun** untuk menyiapkan akun admin, lalu buka **Beranda → Nyalakan server** dan ikuti kartu **Kesiapan**. Untuk instalasi CLI, ikuti [Quickstart](QUICKSTART.md).
2. Mintalah pengelola jaringan memastikan perangkat peserta dan guru dapat menjangkau server. Batasi akses administrasi dan pengaturan jaringan kepada petugas yang berwenang. Pada instalasi lokal, bagikan alamat akses melalui saluran internal sekolah.
3. Masuk sebagai admin. Siapkan mata pelajaran, kelas, ruang dan peserta. Unggah paket soal, buat ujian, lalu atur waktu, kelas dan ruang pada **Jadwal dan gelombang**.
4. Di **Jadwal pengawas → Akun guru**, buat akun pribadi guru. Di **Penugasan**, pilih dua guru per ruang dan gelombang, lalu terbitkan jadwal. Pengawas masuk melalui **Guru** dan memilih ruang dari **Mengawas → Jadwal saya**.
5. Periksa zona waktu, tanggal dan jam pada perangkat yang akan dipakai. Uji satu gelombang simulasi: masuk sebagai guru dan peserta, buka soal, kirim jawaban, periksa hasil dan cetak dokumen. Gunakan [checklist uji lab](docs/LAB_TEST_CHECKLIST.md) dan [checklist kesiapan produksi](docs/production-readiness.md).

## Saat dan setelah ujian

- Setelah gelombang dibuka, guru yang bertugas dapat membagikan token atau menayangkan QR lewat **Mode proyektor**. Simpan akses admin dan kata sandi guru terpisah dari informasi yang dibagikan kepada peserta.
- Dari **Dokumen ujian**, siapkan [daftar hadir dan berita acara](docs/DOKUMEN_PENGAWAS.md) untuk dicetak atau ditandatangani pada perangkat pengawas sesuai kebutuhan sekolah.
- Sebelum menghentikan server, cocokkan jumlah peserta dan kiriman yang diterima. Periksa kiriman yang masih menunggu atau perlu ditinjau. Cadangkan data dan paket soal sesuai [panduan cadangan dan pemulihan](docs/backup-restore.md).

Lihat [Panduan penggunaan](USAGE_GUIDE.md) untuk langkah tiap peran, dan [Panduan jadwal pengawas](docs/JADWAL_PENGAWAS.md) untuk penugasan serta jadwal cetak.
