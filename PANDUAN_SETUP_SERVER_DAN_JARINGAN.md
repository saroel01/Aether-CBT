# Panduan Setup Server & Infrastruktur Jaringan Aether CBT

**Pedoman Teknis untuk Proktor Desktop, Teknisi Jaringan Sekolah, dan Administrator**

---

## 1. Keunggulan Operasional di Sekolah

1. **Zero-Dependency & Lintas OS**: Tidak membutuhkan XAMPP, Apache, Nginx, MySQL, atau PostgreSQL. Seluruh mesin server, UI web, dan SQLite WAL terpaket utuh dalam **Panel Proktor Desktop** (`aether-cbt-proctor`) atau biner tunggal `aether-cbt` untuk **Windows 10/11** dan **Linux**.
2. **100% Berjalan Tanpa Internet**: Dirancang untuk intranet/LAN sekolah; kabel WAN router dapat dicabut selama ujian agar peserta tidak dapat mengakses internet.
3. **Tahan Beban & Listrik Padam**: Pengiriman jawaban ditulis lebih dulu secara atomik ke antrean disk (`data/queue/`) sebelum diproses batch ke SQLite WAL, sehingga aman dari lonjakan ratusan pengumpulan serentak maupun listrik padam mendadak.

---

## 2. Rekomendasi Perangkat Keras Server

| Skala Ujian | Kapasitas Peserta | CPU Server | RAM | Penyimpanan |
| :--- | :--- | :--- | :--- | :--- |
| **Uji Coba Mandiri** | 1 – 10 peserta | Core i3 / setara | 4 GB | SSD / HDD |
| **1 Lab Komputer** | 30 – 50 peserta | Core i5 / Ryzen 5 | 8 GB | **Wajib SSD** (SATA III) |
| **Multi-Lab / 1 Gedung** | 60 – 120 peserta | Core i5/i7 gen 8+ | 16 GB | **Wajib SSD NVMe** |
| **Skala Sekolah Penuh** | 150 – 250+ peserta | Core i7 / Xeon | 16 – 32 GB | **Wajib SSD NVMe** |

> **Mengapa SSD wajib untuk >30 peserta?** Penulisan file antrean `data/queue/`, WAL SQLite, dan pencatatan status anti-cheat terjadi serentak. SSD mencegah bottleneck I/O saat ratusan peserta menekan tombol kirim secara bersamaan.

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
1. **Server wajib memakai kabel LAN (Ethernet)**: Jangan hubungkan komputer server lewat Wi-Fi agar tidak berebut kanal nirkabel dengan perangkat peserta.
2. **Matikan `AP Isolation` / `Client Isolation`** di pengaturan Access Point agar perangkat peserta bisa menghubungi IP server.
3. **Prioritaskan Wi-Fi 5 GHz** untuk ruang berisi 30–40 ponsel/tablet (1 Access Point dual-band per 30–35 perangkat).
4. **Pastikan ukuran DHCP Pool mencukupi** seluruh perangkat peserta + laptop pengawas (lease time 120–240 menit).
5. **Matikan mode Sleep / Hibernate** pada komputer server (di Windows: *Settings → Power & sleep → Never*; di Linux: nonaktifkan suspend otomatis saat tercolok listrik).

---

## 4. Setup Server dengan Panel Proktor Desktop (Direkomendasikan)

**Panel Proktor Desktop (`aether-cbt-proctor`)** berjalan native di **Windows 10/11** dan **Linux** serta mengotomatisasi hampir seluruh pekerjaan jaringan dan operasional:

1. **Jalankan Panel Proktor Desktop** (`aether-cbt-proctor.exe` di Windows atau `./aether-cbt-proctor` di Linux).
2. **Atur IP Statis & Uji Router** (tab **Jaringan & Klien**):
   - Lihat daftar antarmuka jaringan aktif (Ethernet/Wi-Fi, IPv4, gateway, DNS, DHCP/Statis).
   - Klik **Uji router** untuk memastikan latensi ke gateway sehat.
   - Bila perlu mengunci alamat server agar tidak berubah saat restart, gunakan formulir **Konfigurasi IP Statis** (Windows memakai `netsh` tanpa jendela CMD berkedip; Linux memakai `pkexec nmcli`). Tersedia tombol **Kembalikan ke DHCP** jika ingin mengembalikan pengaturan jaringan seperti semula.
3. **Buka Port Firewall 1-Klik** (tab **Jaringan & Klien** atau tombol cepat di **Ringkasan**):
   - **Windows 10/11**: Jika belum berjalan sebagai Administrator, klik **Jalankan sebagai Admin (UAC)**, lalu klik **Buka port** untuk menambahkan aturan inbound TCP (default port `3000`).
   - **Linux**: Klik **Buka port** (`pkexec` untuk `ufw` atau `firewall-cmd`), atau salin perintah manual yang ditampilkan bila `pkexec` tidak tersedia.
4. **Konfigurasi Port, Folder, & Autostart** (tab **Pengaturan**):
   - Pastikan Host bind = `0.0.0.0` (semua antarmuka) atau IP LAN spesifik server.
   - Klik **Periksa port** untuk memverifikasi port `3000` bebas konflik (panel memberi saran port alternatif bila bentrok).
   - Aktifkan **Jalankan otomatis saat komputer menyala** (Registry HKCU di Windows / XDG autostart di Linux, tanpa butuh admin) dan **Otomatis nyalakan server saat panel dibuka** jika komputer didedikasikan sebagai server ujian.
5. **Buat Akun Admin & Jalankan Diagnostik** (tab **Pemeliharaan**):
   - Buat akun Admin pertama di panel **Akun admin dan reset kata sandi** (minimal 8 karakter).
   - Klik **Periksa ulang** pada panel **Diagnostik sistem** (`Doctor`) dan pastikan semua pemeriksaan berstatus **Baik**.
6. **Nyalakan Server** (tab **Ringkasan**):
   - Klik **Mulai server ujian**. Panel langsung menampilkan URL LAN (misal `http://192.168.1.10:3000`), QR akses LAN, serta daftar **Token ujian** gelombang yang sedang aktif.

### Jalur Alternatif: Server Headless / CLI (`aether-cbt`)

Jika komputer server berjalan tanpa GUI (misalnya Ubuntu Server / Windows Server Core):

```bash
# 1. Buat akun admin pertama
./aether-cbt create-admin --username admin --password '<sandi-kuat-min-8>'

# 2. Periksa kesehatan sistem & alamat IP LAN
./aether-cbt doctor

# 3. Buka port firewall
# Linux (UFW):
sudo ufw allow 3000/tcp
# Windows (PowerShell Admin):
# New-NetFirewallRule -DisplayName "Aether CBT (Port 3000)" -Direction Inbound -LocalPort 3000 -Protocol TCP -Action Allow -Profile Any

# 4. Jalankan server
./aether-cbt serve --host 0.0.0.0 --port 3000
```

---

## 5. SOP Pelaksanaan Ujian

### Fase 1: H-1 Persiapan (Admin Sekolah di `/admin`)
Ikuti 7 langkah terpandu di Dasbor Admin:
- [ ] **Mata pelajaran** (`/admin/mapel`) — daftarkan seluruh mapel ujian.
- [ ] **Kelas dan kurikulum** (`/admin/classes`) — buat kelas beserta tingkat (`X`/`XI`/`XII`) dan centang mapelnya.
- [ ] **Ruang dan pengawas** (`/admin/rooms`) — buat ruang dan akun pengawas masing-masing ruang (sandi ≥ 8 karakter).
- [ ] **Peserta ujian** (`/admin/students`) — unduh template CSV lalu impor peserta berbasis nama (`no_id,nama_peserta,kelas,ruang,jenis_kelamin,password`).
- [ ] **Paket soal** (`/admin/soal-packages`) — unggah arsip ZIP HTML5 iSpring dan pastikan status kunci jawaban terdeteksi.
- [ ] **Definisi ujian** (`/admin/exams`) — tautkan mata pelajaran dengan paket soal, durasi, dan KKM.
- [ ] **Jadwal dan gelombang** (`/admin/exam-sessions`) — jadwalkan gelombang, tautkan kelas/ruang, atur **Token ujian** (6–7 karakter tanpa `O/0/I/1`), lalu aktifkan gelombang saat siap.
- [ ] **Cetak dokumen**:
  - **Kartu Peserta** (`/admin/students/print-cards`) — QR kartu hanya berisi `no_id` (tanpa token ujian).
  - **Daftar Hadir** & **Berita Acara** (dari menu **Ruang dan pengawas**; Berita Acara otomatis mengisi gelombang & jadwal bila 1 gelombang aktif cocok dengan ruang).
- [ ] **Uji coba 1 perangkat peserta** di Wi-Fi ujian dan pastikan saklar **`Izinkan login peserta baru`** di `/admin/settings` dalam posisi aktif.

### Fase 2: Hari-H Pelaksanaan
- [ ] **Nyalakan Server** lewat Panel Proktor Desktop (pastikan 5 tahap kesiapan di tab **Ringkasan** hijau) atau `./aether-cbt serve`.
- [ ] **Pengawas Ruang masuk** di `http://192.168.1.10:3000/supervisor/login` → otomatis diarahkan ke kokpit `/supervisor`.
- [ ] **Proyeksikan Token ujian**: Klik **Mode proyektor** di kokpit Pengawas (atau tuliskan token gelombang di papan tulis).
- [ ] **Peserta masuk** di `http://192.168.1.10:3000`: pindai QR kartu peserta (atau ketik No. peserta), masukkan kata sandi & **Token ujian** dari pengawas, lalu mulai ujian.
- [ ] **Pemantauan Real-Time (`/supervisor`, refresh otomatis 4 detik)**:
  - Status peserta: `Belum masuk` → `Mengerjakan` (menampilkan progres soal & jumlah pindah tab) → `Selesai`.
  - Jika peserta pindah tab/aplikasi mencapai batas (default 3 kali), status berubah menjadi **Terkunci**. Klik **Buka kunci** untuk memulihkan akses tanpa menghapus jawaban.
  - Jika waktu hampir habis dan peserta lupa menekan kirim, gunakan **Kirim paksa**:
    - Pilih *Kirim dari perangkat peserta yang masih terbuka* (`trigger`) agar perangkat otomatis mengirim jawaban.
    - Pilih *Tutup sesi (perangkat mati atau hang)* (`close`) bila perangkat tidak bisa dinyalakan kembali.
  - Gunakan **Reset** hanya jika peserta harus pindah ke perangkat lain.

### Fase 3: Pasca Ujian & Penutupan
- [ ] Pastikan seluruh peserta di kokpit `/supervisor` berstatus **Selesai** dan tidak ada entri tertinggal di panel **Pengiriman gagal**.
- [ ] Di `/admin/results`:
  - Unduh **Rekap nilai** (`Excel` / `PDF` / `CSV`) sesuai filter gelombang/kelas/ruang.
  - Jika ada soal esai, koreksi di `/admin/results/essays` atau unduh **Lembar jawaban esai** (`Excel` / `PDF` / `CSV`).
  - Tinjau kualitas butir soal di `/admin/results/analysis`.
- [ ] **Buat Backup Terverifikasi**: Klik **Buat backup lengkap (.tar.gz)** di tab **Pemeliharaan** Panel Proktor Desktop (atau jalankan `./aether-cbt backup`), lalu salin file arsip tersebut ke penyimpanan cadangan/flashdisk sekolah. *(Jangan menyalin `data/cbt_aether.db` mentah saat server masih menyala.)*
- [ ] **Matikan Server dengan Aman**: Klik **Hentikan server** di Panel Proktor Desktop (atau tekan `Ctrl+C` pada mode CLI).

---

## 6. Pemecahan Masalah (Troubleshooting)

| Gejala | Kemungkinan Penyebab | Solusi |
| :--- | :--- | :--- |
| **Perangkat peserta gagal membuka alamat server (Timeout)** | 1. Terhubung ke Wi-Fi berbeda.<br>2. Firewall server menutup port `3000`.<br>3. *AP Isolation* di Access Point aktif. | 1. Samakan Wi-Fi dengan jaringan server.<br>2. Buka tab **Jaringan & Klien** di Panel Proktor Desktop → klik **Buka port**.<br>3. Nonaktifkan *AP/Client Isolation* di router/AP. |
| **Muncul pesan *"Waktu gelombang ujian untuk token ini sudah berakhir."* atau *"Gelombang ujian untuk token ini belum dimulai. Tunggu instruksi pengawas."*** | Jam/tanggal komputer server meleset atau di luar rentang jadwal gelombang. | Sinkronkan jam & zona waktu server, lalu cek rentang waktu di **Jadwal dan gelombang** (`/admin/exam-sessions`). |
| **Muncul pesan *"Nomor peserta tidak terdaftar..."*, *"Kata sandi peserta salah..."*, atau *"Nomor peserta atau kata sandi tidak sesuai."*** | Salah ketik nomor peserta atau kata sandi. | Verifikasi `no_id` di **Peserta ujian** (`/admin/students`) dan reset sandi peserta bila perlu (minimal 6 karakter). |
| **Muncul pesan *"Token ujian salah atau tidak ditemukan..."* atau *"Gelombang ujian untuk token ini belum diaktifkan."*** | Token salah ketik, gelombang belum berstatus `Aktif`, atau kelas peserta belum ditautkan ke gelombang. | Cek token pada kokpit `/supervisor` atau `/admin/exam-sessions`; pastikan kelas peserta sudah tertaut dan gelombang berstatus `Aktif`. |
| **Muncul pesan *"Portal ujian sedang ditutup sementara oleh admin. Hubungi pengawas ruang."*** | Saklar `Izinkan login peserta baru` di `/admin/settings` sedang mati. | Buka `/admin/settings` dan aktifkan kembali saklar **Izinkan login peserta baru**. |
| **Layar peserta Terkunci (*"Sesi ujian Anda sedang terkunci..."*)** | Peserta berpindah tab/aplikasi mencapai ambang batas (default 3 kali). | Pengawas mengklik **Buka kunci** pada baris peserta di kokpit `/supervisor`. |
| **Ada hasil muncul di panel Pengiriman gagal** | Pengiriman masuk melewati batas toleransi (+5 menit sesudah waktu habis) atau token sesi sudah ditutup. | Periksa detail di panel **Pengiriman gagal** pada `/admin/results` atau `/supervisor` dan lihat [docs/runbooks/queue-and-litestream.md](docs/runbooks/queue-and-litestream.md). |
