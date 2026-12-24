# Panduan Backup & Restore Aether CBT

Panduan langkah demi langkah untuk mencadangkan dan memulihkan data Aether CBT di **Windows 10/11** maupun **Linux**.

> **Penting**: Jangan menyalin file `data/cbt_aether.db` secara manual (Copy–Paste) saat server sedang menyala. Selalu gunakan fitur backup di Panel Proktor Desktop atau perintah `aether-cbt backup` agar salinan database konsisten dan terverifikasi.

---

## 1. Menggunakan Panel Proktor Desktop (Direkomendasikan)

Aplikasi **Aether CBT Proctor** mencadangkan database SQLite terverifikasi beserta folder paket soal dalam satu berkas `.tar.gz`. Arsip Desktop **tidak menyertakan antrean berkas** dan berbeda dari arsip `backup-instance` meskipun ekstensi filenya sama.

### Cara Backup
SQLite sendiri konsisten walaupun layanan aktif, tetapi untuk menjamin kecocokan dengan paket soal, hentikan perubahan paket sebelum cadangan.

1. Buka **Data dan akun**.
2. Pada bagian **Cadangan data**, tekan **Buat cadangan**.
3. Pilih folder tujuan (misalnya flashdisk arsip atau drive cadangan) lalu simpan.
4. Tunggu hingga muncul konfirmasi berhasil beserta ukuran arsip dan jumlah file paket soal yang dicadangkan.

### Cadangan otomatis
Panel membuat cadangan sendiri setelah data berubah dan tidak ada perangkat lain yang terhubung, juga saat server dimatikan dan saat aplikasi ditutup. Berkasnya ada di `backups/otomatis` di dalam folder data. Yang disimpan cadangan terbaru dari tiap hari, untuk tujuh hari.

Di **Salinan di luar komputer**, pilih flashdisk atau folder lain, misalnya folder Google Drive di komputer itu, supaya cadangan terbaru ikut disalin. Panel memberi tahu kalau folder itu tidak ditemukan dan menyalin lagi saat sudah terpasang.

### Cara Restore
1. Buka **Data dan akun** → tekan **Pulihkan dari cadangan**.
2. Tekan **Pilih berkas**, lalu pilih berkas cadangan `.tar.gz` (atau `.db` hasil `aether-cbt backup`).
3. Jika server sedang hidup, Panel menghentikannya sementara. Panel menyimpan salinan pengaman, memulihkan dan memverifikasi data, lalu menyalakan kembali server jika sebelumnya memang hidup dan pemulihan berhasil. Jika pemulihan gagal, server tetap berhenti. Periksa cadangan dan data lama sebelum menyalakannya kembali. Pemulihan dari berkas `.db` hanya mengganti SQLite; paket dan antrean bukan bagian dari cadangan ini.

---

## 2. Menggunakan CLI `aether-cbt` (Linux & Windows)

### Cadangan SQLite saja (bisa saat server menyala)

```bash
# Linux / macOS
./aether-cbt backup --db data/cbt_aether.db

# Windows (PowerShell / CMD)
.\aether-cbt.exe backup --db data\cbt_aether.db
```

Dengan lokasi DB bawaan, hasil tersimpan di `data/backups/cbt_aether_<timestamp>.db`. Integritas SQLite dan relasi datanya diperiksa. Tambahkan `--output <path>` untuk menentukan tujuan. Snapshot ini tidak menyertakan paket soal atau antrean berkas.

### Cara Restore

1. **Hentikan server Aether CBT terlebih dahulu** (`systemctl stop aether-cbt`, `Ctrl+C`, atau tombol **Matikan** di Beranda Panel Desktop).
2. Jalankan perintah restore:
   ```bash
   # Linux / macOS
   ./aether-cbt restore --from data/backups/cbt_aether_20261203-100000.db --db data/cbt_aether.db --yes

   # Windows (PowerShell / CMD)
   .\aether-cbt.exe restore --from data\backups\cbt_aether_20261203-100000.db --db data\cbt_aether.db --yes
   ```
   Perintah ini otomatis memverifikasi berkas sumber, menyimpan salinan pengaman data lama, lalu memulihkan database target.
3. Periksa kesehatan instalasi sebelum menyalakan server:
   ```bash
   ./aether-cbt doctor
   ```
4. Nyalakan kembali server Aether CBT.

---

## 3. Data yang Perlu Dicadangkan

| Data | Lokasi Default | Cara Backup |
| :--- | :--- | :--- |
| **Database utama** | `data/cbt_aether.db` | **Buat cadangan (.tar.gz)** di Panel Desktop atau `aether-cbt backup` |
| **Paket soal iSpring** | `data/soal/` | Termasuk di arsip Desktop dan `backup-instance`; untuk snapshot manual salin bersama DB dan antrean saat penulis berhenti |
| **Antrean pengiriman** | `data/queue/` | Wajib untuk cadangan instans utuh; jangan salin folder ini saat worker sedang memindahkan file (lihat [runbooks/queue-and-litestream.md](./runbooks/queue-and-litestream.md)) |
| **Konfigurasi rahasia** | `.env` atau `aether-desktop.json` | Simpan di penyimpanan aman panitia (memuat `JWT_SECRET`) |

---

## 4. Jadwal Backup yang Disarankan

- **H-1 (setelah master data & paket soal selesai)**: buat satu cadangan instans utuh sebelum akses peserta dibuka.
- **Setiap selesai gelombang atau hari ujian**: cadangkan ke penyimpanan terpisah setelah semua penulis berhenti.
- **Server VPS / Cloud**: Pakai cadangan SQLite berkala sebagai lapisan tambahan. Cadangan utuh dilakukan di luar ujian dengan semua penulis berhenti dan dikirim ke penyimpanan terpisah, lihat [panduan VPS](../DEPLOYMENT_LINUX_VPS.md#cadangan-instans-utuh).
- **Prinsip 3-2-1**: Simpan salinan di komputer server, flashdisk panitia, dan satu salinan arsip di komputer terpisah.

## CLI: cadangan instans utuh

`backup-instance --offline --data-dir PATH --output FILE.tar.gz` memverifikasi SQLite dan mencatat checksum setiap berkas di folder DB, paket soal, dan antrean. Flag hanya menandakan operator telah menghentikan **seluruh penulis**, bukan mendeteksi server aktif. Simpan di luar volume data. Folder sumber harus memakai tata letak `cbt_aether.db`, `queue/`, dan `soal/`. Untuk lokasi yang disebar atau versi lama yang belum mendukung subperintah ini, ikuti [prosedur salinan dingin pra-migrasi](../DEPLOYMENT_LINUX_VPS.md#pembaruan-pertama-dari-instalasi-lama); buat folder kosong pada salinan kerja hanya jika memang tidak ada paket yang perlu dipertahankan.

`restore-instance --from FILE.tar.gz --data-dir NEW_PATH` menerima arsip format instans tersebut, bukan arsip Desktop lama. Tool menolak folder yang sudah ada. Uji hasil di lingkungan terisolasi dengan versi aplikasi asal sebelum melakukan migrasi atau menjadikannya data produksi. Periksa paket, jawaban, dan antrean. Cadangkan rahasia secara terpisah.
