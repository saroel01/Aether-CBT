# Checklist Uji Coba Lab Sekolah — Aether CBT

Lembar periksa singkat pendamping [LAB_TEST_GUIDE.md](./LAB_TEST_GUIDE.md). Centang setiap poin selama gladi bersih di lab sekolah.

---

## 1. Server & Panel Proktor Desktop
- [ ] Komputer server memakai SSD dan terhubung via kabel LAN Ethernet (bukan Wi-Fi).
- [ ] Mode Sleep/Hibernate dimatikan; jam & zona waktu server akurat.
- [ ] Aplikasi `aether-cbt-proctor` (atau `./aether-cbt serve`) berjalan normal.
- [ ] **Data dan akun → Pemeriksaan sistem** bertuliskan **Semua baik** (atau `aether-cbt doctor` semuanya `OK`).
- [ ] Satu HP di Wi-Fi lab bisa membuka `http://<IP-SERVER>:3000`, dan kartu **Kesiapan** menulis **Perangkat lain sudah bisa masuk**.
- [ ] Semua baris di kartu **Kesiapan** sudah bertanda centang, termasuk jam komputer dan pengisi daya.
- [ ] **Nyalakan ulang** dan **Matikan** selesai dalam beberapa detik walaupun ada HP yang masih membuka halaman ujian.
- [ ] Setelah komputer dihidupkan ulang, server menyala sendiri (jika sakelarnya dinyalakan di **Pengaturan**).
- [ ] Cadangan otomatis tersalin ke flashdisk.

## 2. Portal Admin Sekolah (`/admin`)
- [ ] Akun admin aktif menggunakan sandi kuat minimal 8 karakter.
- [ ] Master data lengkap: `Mata pelajaran`, `Kelas dan kurikulum` (dengan `Tingkat`), `Ruang ujian`, dan `Peserta ujian`.
- [ ] Impor CSV peserta (`contoh_impor_peserta.csv`) berbasis nama kelas & nama ruang berhasil; baris salah ditolak dengan pesan error per baris.
- [ ] Paket soal ZIP HTML5 iSpring berhasil diunggah dan kunci jawaban terdeteksi.
- [ ] Definisi ujian tertaut ke paket soal; gelombang di `/admin/exam-sessions` tertaut ke minimal 1 kelas dan memiliki **Token ujian** 6–7 karakter.
- [ ] Tombol **Acak token ujian** memperbarui token di Dasbor Admin, Kokpit Pengawas, dan Panel Desktop.
- [ ] Dasbor Admin menampilkan **Kartu Serah Terima (Siap Ujian)**.
- [ ] Pratinjau cetak **Kartu Peserta**, **Daftar Hadir**, dan **Berita Acara** tampil hitam-putih bersih dan otomatis terisi dengan benar.

## 3. Pengawasan & Pelaksanaan Peserta
- [ ] Saklar **Izinkan login peserta baru** di `/admin/settings` menahan login baru saat dimatikan tanpa mengganggu peserta yang sedang mengerjakan.
- [ ] Admin menerbitkan pasangan guru di **Jadwal pengawas**. Masuk sebagai guru di `/teacher/login` → **Mengawas** → **Buka ruang**. Pastikan kokpit memuat ruang yang benar, diperbarui tiap 4 detik dan **Mode proyektor** terbaca jelas.
- [ ] Guru tanpa jadwal tidak mendapat akses ruang. Dari akun yang bertugas, periksa formulir cetak, daftar hadir digital dan berita acara di **Dokumen ujian**.
- [ ] Peserta berhasil masuk dengan Nomor peserta + kata sandi + **Token ujian**; tampilan soal rapi di desktop maupun HP tanpa terpotong.
- [ ] Pindah tab 3 kali mengunci peserta (**Terkunci**) dan **Buka kunci** memulihkan akses tanpa menghapus jawaban.
- [ ] **Pindah perangkat** membuka ujian di perangkat lain dengan jawaban yang sudah terisi dan sisa waktu yang sama.
- [ ] **Kumpulkan jawaban sekarang** mengirim jawaban dari perangkat yang masih terbuka dalam ≤ 15 detik.
- [ ] **Kumpulkan jawaban yang tersimpan** menilai jawaban terakhir dari perangkat yang mati.
- [ ] Perangkat yang dimatikan sampai waktu habis: 5 menit kemudian jawabannya dinilai sendiri dan pengawas melihat **Dikumpulkan otomatis**.
- [ ] **Mulai ulang ujian** membuat lembar jawaban kosong. Tidak dipakai untuk ganti perangkat.
- [ ] Uji putus Wi-Fi singkat saat submit tetap mengirim jawaban otomatis saat Wi-Fi tersambung kembali.

## 4. Hasil, Ekspor, & Backup
- [ ] Seluruh nilai peserta muncul di `/admin/results`.
- [ ] Ekspor **Rekap nilai** (`Excel`, `PDF`, `CSV`) dan **Lembar jawaban esai** (`Excel`, `PDF`, `CSV`) terbuka rapi di perangkat korektor.
- [ ] Penilaian di **Koreksi esai** (`/admin/results/essays`) langsung memperbarui skor total peserta.
- [ ] **Analisis butir soal** (`/admin/results/analysis`) tampil normal.
- [ ] Panel **Pengiriman gagal** di `/admin/results` kosong.
- [ ] **Buat backup lengkap (.tar.gz)** (atau `aether-cbt backup`) dan uji pemulihan berjalan sukses tanpa kehilangan data.
