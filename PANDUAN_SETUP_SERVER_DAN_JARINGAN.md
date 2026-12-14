# Panduan Setup Server & Infrastruktur Jaringan Aether CBT

**Pedoman Teknis untuk Proktor Desktop, Teknisi Jaringan Sekolah, dan Administrator**

---

## 1. Karakteristik Server Sekolah

- **Mandiri (Zero-Dependency)**: Tidak memerlukan XAMPP, Apache, Nginx, MySQL, atau PostgreSQL. Seluruh server, antarmuka web, dan penyimpanan lokal sudah terpaket utuh di dalam **Panel Proktor Desktop** (`aether-cbt-proctor`) atau biner tunggal `aether-cbt` untuk **Windows 10/11** dan **Linux**.
- **100% Intranet (Tanpa Internet)**: Seluruh fitur berjalan penuh di jaringan lokal sekolah; kabel WAN router dapat dicabut selama ujian berlangsung.
- **Penerimaan dan penilaian terpisah**: Server menyimpan kiriman yang sudah diterima ke SQLite sebelum memproses nilai. Setelah restart, kiriman yang diterima bisa diteruskan. Jika tanda terima belum muncul, jangan anggap jawaban sudah sampai; minta peserta tetap di halaman dan lapor pengawas. Jawaban yang belum pernah dikirim tidak dijamin tersimpan.

---

## 2. Rekomendasi Perangkat Keras Server

| Skala Ujian | Kapasitas Peserta | CPU Server | RAM | Penyimpanan |
| :--- | :--- | :--- | :--- | :--- |
| **Uji Coba Mandiri** | 1 – 10 peserta | Core i3 / setara | 4 GB | SSD / HDD |
| **1 Lab Komputer** | 30 – 50 peserta | Core i5 / Ryzen 5 | 8 GB | **Wajib SSD** (SATA III) |
| **Multi-Lab / 1 Gedung** | 60 – 120 peserta | Core i5/i7 gen 8+ | 16 GB | **Wajib SSD NVMe** |
| **Skala Sekolah Penuh** | 150 – 250+ peserta | Core i7 / Xeon | 16 – 32 GB | **Wajib SSD NVMe** |

> Untuk ujian lebih dari 30 peserta serentak, gunakan **SSD** agar antrean penulisan jawaban dan pemantauan ruang tetap responsif tanpa jeda.

---

## 3. Topologi Jaringan Ujian Sekolah

```text
                         ┌────────────────────────────────────┐
                         │   ROUTER UTAMA (MIKROTIK / TPLINK) │
                         │   - IP Gateway  : 192.168.1.1      │
                         │   - DHCP Pool   : 192.168.1.50-250 │
                         │   - Kabel WAN   : Cabut saat ujian │
                         └─────────────────┬──────────────────┘
                                           │ Kabel LAN Gigabit (Cat5e/Cat6)
                                           ▼
                         ┌────────────────────────────────────┐
                         │     GIGABIT SWITCH (8/16/24 PORT)  │
                         └──────┬──────────────────────┬──────┘
                                │                      │
        ┌───────────────────────┘                      └───────────────────────┐
        ▼                                                                      ▼
┌───────────────────────────────┐                              ┌───────────────────────────────┐
│     KOMPUTER SERVER CBT       │                              │      ACCESS POINT WIFI 5 GHz  │
│  - Panel Proktor Desktop      │                              │  - SSID: UJIAN_SEKOLAH_5G     │
│  - IP Statis: 192.168.1.10    │                              │  - AP Isolation: NONAKTIF     │
│  - Port Server: 3000 (TCP)    │                              └───────────────┬───────────────┘
└───────────────────────────────┘                                              │ Wi-Fi 5 GHz
                                                        ┌──────────────────────┼──────────────────────┐
                                                        ▼                      ▼                      ▼
                                                ┌───────────────┐      ┌───────────────┐      ┌───────────────┐
                                                │ Perangkat 1   │      │ Perangkat 2   │      │ Laptop Pengawas│
                                                │ 192.168.1.51  │      │ 192.168.1.52  │      │ 192.168.1.53  │
                                                └───────────────┘      └───────────────┘      └───────────────┘
```

### Aturan Wajib Jaringan LAN/Wi-Fi
1. **Hubungkan komputer server memakai kabel LAN (Ethernet)**: Jangan gunakan Wi-Fi di komputer server agar tidak berebut kanal dengan perangkat peserta.
2. **Matikan `AP Isolation` / `Client Isolation`** di pengaturan Access Point agar perangkat peserta bisa menghubungi IP komputer server.
3. **Gunakan Wi-Fi 5 GHz** untuk ruang berisi 30–40 ponsel/tablet (idealnya 1 Access Point dual-band per 30–35 perangkat).
4. **Pastikan kapasitas DHCP Pool mencukupi** seluruh peserta + laptop pengawas (atur lease time 120–240 menit).
5. **Matikan mode Sleep / Hibernate** di komputer server (Windows: *Settings → Power & sleep → Never*; Linux: matikan *Automatic Suspend* saat tercolok daya).

---

## 4. Setup Server Menggunakan Panel Proktor Desktop (Direkomendasikan)

Aplikasi **Aether CBT Proctor** tersedia untuk **Windows 10/11** dan **Linux** dan menangani hampir seluruh konfigurasi jaringan secara visual:

1. **Buka Panel Proktor Desktop** (`aether-cbt-proctor.exe` di Windows atau `./aether-cbt-proctor` di Linux).
2. **Atur Jaringan & IP Statis** (tab **Jaringan & Klien**):
   - Periksa daftar antarmuka jaringan aktif (Ethernet/Wi-Fi, IPv4, gateway, DNS).
   - Klik **Uji router** untuk memverifikasi koneksi ke gateway.
   - Agar IP server tidak berubah setelah restart, atur **IP statis** pada formulir konfigurasi IP (tersedia tombol **Kembalikan ke DHCP** jika ingin mengembalikannya).
3. **Buka Port Firewall** (tab **Jaringan & Klien** atau tombol cepat di **Ringkasan**):
   - **Windows 10/11**: Jika belum berjalan sebagai Administrator, klik **Jalankan sebagai Admin (UAC)**, lalu klik **Buka port 3000**.
   - **Linux**: Klik **Buka port 3000** (akan meminta izin administrator sistem, atau tampilkan perintah manual yang bisa langsung disalin).
4. **Periksa Port & Autostart** (tab **Pengaturan**):
   - Pastikan Host bind disetel ke `0.0.0.0` (atau IP LAN server), lalu klik **Periksa port** untuk memastikan port `3000` tidak bentrok.
   - Aktifkan **Jalankan otomatis saat komputer menyala** dan **Otomatis nyalakan server saat panel dibuka** untuk komputer server khusus ujian.
5. **Buat Akun Admin & Cek Kesehatan** (tab **Pemeliharaan**):
   - Buat akun Admin pertama pada formulir **Akun admin dan reset kata sandi** (minimal 8 karakter).
   - Klik **Periksa ulang** pada **Diagnostik sistem** dan pastikan seluruh item berstatus **Baik**.
6. **Nyalakan Server** (tab **Ringkasan**):
   - Klik **Mulai server ujian**. Alamat LAN (misalnya `http://192.168.1.10:3000`), QR akses LAN, dan token gelombang aktif langsung muncul di layar.

### Alternatif: Server Tanpa GUI / Mode CLI (`aether-cbt`)

Untuk server headless (Ubuntu Server / Windows Server Core). Jangan jalankan Panel Desktop dan biner CLI bersamaan pada folder data yang sama; kunci satu Panel Desktop tidak menghentikan proses CLI terpisah. Jika sudah ada data dari rilis sebelumnya, [cadangkan dan uji pemulihan](docs/backup-restore.md) sebelum menjalankan biner versi baru:

```bash
# 1. Buat akun admin sekolah (khusus pemasangan baru)
./aether-cbt create-admin --username admin --password '<sandi-kuat-min-8>'

# 2. Periksa kesehatan sistem & IP LAN
./aether-cbt doctor

# 3. Buka port 3000 di firewall
# Linux (UFW):
sudo ufw allow 3000/tcp
# Windows (PowerShell Administrator):
# New-NetFirewallRule -DisplayName "Aether CBT (Port 3000)" -Direction Inbound -LocalPort 3000 -Protocol TCP -Action Allow -Profile Any

# 4. Jalankan server
./aether-cbt serve --host 0.0.0.0 --port 3000
```

---

## 5. SOP Pelaksanaan Ujian

### Fase 1: H-1 Persiapan (Admin Sekolah di `/admin`)
Ikuti 7 langkah panduan di Dasbor Admin secara berurutan:
- [ ] **Mata pelajaran** (`/admin/mapel`) — daftarkan seluruh mapel ujian.
- [ ] **Kelas dan kurikulum** (`/admin/classes`) — buat kelas beserta tingkat (`X`/`XI`/`XII`) dan centang mapelnya.
- [ ] **Ruang dan pengawas** (`/admin/rooms`) — buat ruang dan akun pengawas (sandi ≥ 8 karakter).
- [ ] **Peserta ujian** (`/admin/students`) — unduh template CSV (`contoh_impor_peserta.csv`), isi data dengan nama kelas dan nama ruang, lalu impor.
- [ ] **Paket soal** (`/admin/soal-packages`) — unggah arsip ZIP HTML5 iSpring dan pastikan kunci jawaban terdeteksi.
- [ ] **Definisi ujian** (`/admin/exams`) — tautkan mapel dengan paket soal, durasi, dan KKM.
- [ ] **Jadwal dan gelombang** (`/admin/exam-sessions`) — buat gelombang, tautkan kelas/ruang, atur **Token ujian**, lalu aktifkan saat siap.
- [ ] **Cetak dokumen**: **Kartu Peserta** (`/admin/students/print-cards`), **Daftar Hadir**, dan **Berita Acara** (dari menu **Ruang dan pengawas**).
- [ ] **Uji 1 perangkat peserta** di Wi-Fi ujian dan pastikan saklar **Izinkan login peserta baru** di `/admin/settings` aktif.

### Fase 2: Hari-H Pelaksanaan
- [ ] **Nyalakan Server** lewat Panel Proktor Desktop (pastikan 5 tahap kesiapan di tab **Ringkasan** hijau) atau `./aether-cbt serve`.
- [ ] **Pengawas Ruang masuk** di `http://192.168.1.10:3000/supervisor/login` → kokpit `/supervisor`.
- [ ] **Tampilkan Token ujian**: Klik **Mode proyektor** di kokpit Pengawas (atau tuliskan token di papan tulis).
- [ ] **Peserta masuk** di `http://192.168.1.10:3000` menggunakan Nomor peserta, kata sandi, dan **Token ujian** dari pengawas.
- [ ] **Pantau jalannya ujian (`/supervisor`, refresh otomatis 4 detik)**:
  - Pantau status `Belum masuk` → `Mengerjakan` (progres & pindah tab) → `Selesai`.
  - Jika peserta berstatus **Terkunci**, klik **Buka kunci** untuk memulihkan akses tanpa menghapus jawaban.
  - Gunakan **Kirim paksa** bila waktu hampir habis (pilih *Kirim dari perangkat peserta yang masih terbuka* atau *Tutup sesi* bila perangkat mati/hang).
  - Gunakan **Reset** bila peserta harus berpindah ke perangkat lain.

### Fase 3: Pasca Ujian & Penutupan
- [ ] Pastikan seluruh peserta di `/supervisor` berstatus **Selesai** dan panel **Pengiriman gagal** kosong.
- [ ] Buka `/admin/results` untuk mengunduh **Rekap nilai** (`Excel` / `PDF` / `CSV`), mengoreksi esai di `/admin/results/essays` atau mengunduh **Lembar jawaban esai**, dan meninjau **Analisis butir soal** di `/admin/results/analysis`.
- [ ] **Hentikan server dengan aman** setelah gelombang selesai: klik **Hentikan server** di Panel Proktor Desktop atau tekan `Ctrl+C` pada mode CLI.
- [ ] **Buat cadangan** ke penyimpanan lain. Tombol **Buat backup lengkap (.tar.gz)** di Panel Desktop menyertakan database dan paket soal, tetapi bukan antrean berkas. `./aether-cbt backup` hanya mencadangkan SQLite. Untuk memulihkan seluruh instans, termasuk antrean, gunakan `backup-instance` saat semua penulis berhenti dan ikut [panduan cadangan](docs/backup-restore.md).

---

## 6. Pemecahan Masalah (Troubleshooting)

| Gejala | Kemungkinan Penyebab | Solusi |
| :--- | :--- | :--- |
| **Perangkat peserta gagal membuka alamat server (Timeout)** | 1. Terhubung ke Wi-Fi berbeda.<br>2. Firewall server menutup port `3000`.<br>3. *AP Isolation* di Access Point aktif. | 1. Samakan Wi-Fi dengan jaringan server.<br>2. Di tab **Jaringan & Klien** Panel Proktor Desktop → klik **Buka port 3000**.<br>3. Matikan *AP/Client Isolation* di router/AP. |
| **Muncul pesan *"Waktu gelombang ujian untuk token ini sudah berakhir."* atau *"Gelombang ujian untuk token ini belum dimulai. Tunggu instruksi pengawas."*** | Jam/tanggal komputer server meleset atau di luar rentang jadwal gelombang. | Sinkronkan jam & zona waktu komputer server, lalu periksa rentang waktu di **Jadwal dan gelombang** (`/admin/exam-sessions`). |
| **Muncul pesan *"Nomor peserta tidak terdaftar..."*, *"Kata sandi peserta salah..."*, atau *"Nomor peserta atau kata sandi tidak sesuai."*** | Salah ketik nomor peserta atau kata sandi. | Periksa nomor peserta di **Peserta ujian** (`/admin/students`) dan atur ulang kata sandi bila perlu (minimal 6 karakter). |
| **Muncul pesan *"Token ujian salah atau tidak ditemukan..."* atau *"Gelombang ujian untuk token ini belum diaktifkan."*** | Token salah ketik, gelombang belum berstatus `Aktif`, atau kelas peserta belum ditautkan ke gelombang. | Cek token di kokpit `/supervisor` atau `/admin/exam-sessions`; pastikan kelas peserta sudah tertaut dan gelombang berstatus `Aktif`. |
| **Muncul pesan *"Portal ujian sedang ditutup sementara oleh admin. Hubungi pengawas ruang."*** | Saklar **Izinkan login peserta baru** di `/admin/settings` sedang mati. | Buka `/admin/settings` lalu aktifkan kembali saklar **Izinkan login peserta baru**. |
| **Layar peserta Terkunci (*"Sesi ujian Anda sedang terkunci..."*)** | Peserta berpindah tab/aplikasi mencapai ambang batas (default 3 kali). | Pengawas mengklik **Buka kunci** pada baris peserta di kokpit `/supervisor`. |
| **Ada hasil muncul di panel Pengiriman gagal** | Pengiriman masuk melewati batas toleransi (+5 menit sesudah waktu habis) atau sesi sudah ditutup. | Periksa detailnya di panel **Pengiriman gagal** pada `/admin/results` atau `/supervisor`, dan lihat [docs/runbooks/queue-and-litestream.md](docs/runbooks/queue-and-litestream.md). |
