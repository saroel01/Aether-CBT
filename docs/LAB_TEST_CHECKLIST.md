# Checklist Uji Coba Lab Sekolah — Aether CBT v2

Lembar verifikasi singkat pendamping [LAB_TEST_GUIDE.md](./LAB_TEST_GUIDE.md). Cetak atau centang langsung selama gladi bersih di lab sekolah.

---

## 1. Lingkungan & Panel Proktor Desktop
- [ ] Server memakai SSD dan terhubung via kabel LAN Ethernet (bukan Wi-Fi).
- [ ] Mode Sleep/Hibernate komputer server nonaktif; jam & zona waktu akurat.
- [ ] Aplikasi `aether-cbt-proctor` (atau `./aether-cbt serve`) menyala normal dan *SingleInstanceLock* mencegah instance ganda.
- [ ] Diagnostik **Doctor** seluruh item berstatus **Baik** / `OK`.
- [ ] Port `3000/TCP` terbuka di firewall & perangkat klien di Wi-Fi lab dapat membuka `http://<IP-SERVER>:3000`.
- [ ] Perangkat klien muncul di tab **Jaringan & Klien** → **Perangkat LAN terhubung**.

## 2. Administrasi Sekolah (`/admin`)
- [ ] Akun admin pertama berhasil dibuat (sandi ≥ 8 karakter, tanpa sandi default).
- [ ] Master data lengkap sesuai urutan: `Mata pelajaran` → `Kelas dan kurikulum` (dengan `Tingkat`) → `Ruang dan pengawas` → `Peserta ujian`.
- [ ] Impor CSV peserta berbasis nama kelas/ruang (`contoh_impor_peserta.csv`) berhasil; baris invalid ditolak atomik dengan pesan error per baris.
- [ ] Paket soal ZIP HTML5 iSpring berhasil diunggah dan status kunci jawaban terdeteksi.
- [ ] Definisi ujian tertaut ke paket soal; gelombang di `/admin/exam-sessions` tertaut ke ≥ 1 kelas dan memiliki **Token ujian** 6–7 karakter bebas `O/0/I/1`.
- [ ] Rotasi token gelombang (**Acak token ujian**) tersinkron ke Dasbor Admin, Kokpit Pengawas, dan Panel Desktop.
- [ ] Dasbor Admin beralih dari 7 langkah persiapan ke **Kartu Serah Terima (tahap ke-8)**.
- [ ] Cetak **Kartu Peserta** (QR hanya `no_id`, tanpa token), **Daftar Hadir**, dan **Berita Acara** (auto-fill gelombang & jadwal) tampil kontras hitam-putih bersih.

## 3. Pengawasan & Pelaksanaan Peserta
- [ ] Saklar **`Izinkan login peserta baru`** di `/admin/settings` memblokir login baru saat dimatikan tanpa memutus peserta yang sedang mengerjakan.
- [ ] Pengawas login di `/supervisor/login` → kokpit `/supervisor` aktif dengan refresh otomatis 4 detik dan **Mode proyektor** terbaca jelas.
- [ ] Peserta berhasil login dengan No. peserta + sandi + **Token ujian** gelombang dan soal iSpring tampil penuh tanpa potongan/overflow di desktop maupun HP.
- [ ] Pindah tab 3 kali mengunci peserta (**Terkunci**) dan tombol **Buka kunci** memulihkan akses tanpa menghilangkan jawaban.
- [ ] **Kirim paksa** mode `trigger` memicu pengiriman otomatis dari perangkat terbuka dalam ≤ 15 detik.
- [ ] **Kirim paksa** mode `close` menutup sesi perangkat yang mati/hang.
- [ ] **Reset** mengizinkan peserta berpindah ke perangkat pengganti.
- [ ] Simulasi putus Wi-Fi sesaat saat submit tetap mengirim jawaban otomatis saat Wi-Fi tersambung kembali.

## 4. Hasil, Ekspor, & Backup
- [ ] Seluruh skor peserta muncul di `/admin/results` dengan label sumber skor (`server` / `mixed` / dll.) yang benar.
- [ ] Ekspor **Rekap nilai** (`Excel`, `PDF`, `CSV`) dan **Lembar jawaban esai** (`Excel`, `PDF`, `CSV`) terbuka rapi tanpa karakter rusak.
- [ ] Koreksi esai di `/admin/results/essays` langsung memperbarui total nilai.
- [ ] Analisis butir soal tampil normal di `/admin/results/analysis`.
- [ ] Panel **Pengiriman gagal** di `/admin/results` dan `GET /api/debug/queue` bersih (`pending=0`, `processing=0`, `failed=0`).
- [ ] Backup arsip `.tar.gz` (atau `aether-cbt backup`) dan uji restore berjalan sukses tanpa kehilangan data.
