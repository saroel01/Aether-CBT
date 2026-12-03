# Panduan Backup & Restore Aether CBT

Panduan langkah demi langkah untuk mencadangkan dan memulihkan data Aether CBT di **Windows 10/11** maupun **Linux**.

> **Penting**: Jangan menyalin file `data/cbt_aether.db` secara manual (Copy–Paste) saat server sedang menyala. Selalu gunakan fitur backup di Panel Proktor Desktop atau perintah `aether-cbt backup` agar salinan database konsisten dan terverifikasi.

---

## 1. Menggunakan Panel Proktor Desktop (Direkomendasikan)

Aplikasi **Aether CBT Proctor** mencadangkan database SQLite terverifikasi beserta seluruh folder paket soal dalam satu berkas `.tar.gz`.

### Cara Backup (Aman Saat Server Menyala)
1. Buka tab **Pemeliharaan**.
2. Pada bagian **Backup dan restore arsip (.tar.gz)**, klik **Buat backup lengkap (.tar.gz)**.
3. Pilih folder tujuan (misalnya flashdisk arsip atau drive cadangan) lalu simpan.
4. Tunggu hingga muncul konfirmasi berhasil beserta ukuran arsip dan jumlah file paket soal yang dicadangkan.

### Cara Restore
1. Buka tab **Pemeliharaan** → klik **Pulihkan dari arsip backup**.
2. Konfirmasi dialog, lalu pilih berkas cadangan `.tar.gz` (atau `.db` hasil `aether-cbt backup`).
3. Panel akan menghentikan server sementara, menyimpan salinan pengaman data saat ini terlebih dahulu, memulihkan data dari arsip, memverifikasi integritasnya, lalu menyalakan kembali server secara otomatis.

---

## 2. Menggunakan CLI `aether-cbt` (Linux & Windows)

### Cara Backup (Aman Saat Server Menyala)

```bash
# Linux / macOS
./aether-cbt backup --db data/cbt_aether.db

# Windows (PowerShell / CMD)
.\aether-cbt.exe backup --db data\cbt_aether.db
```

Secara default, file hasil backup tersimpan di `data/backups/cbt_aether_<timestamp>.db` dan otomatis diperiksa integritas serta relasi datanya. Tambahkan `--output <path>` bila ingin menyimpan ke lokasi lain.

### Cara Restore

1. **Hentikan server Aether CBT terlebih dahulu** (`systemctl stop aether-cbt`, `Ctrl+C`, atau tombol **Hentikan server** di Panel Desktop).
2. Jalankan perintah restore:
   ```bash
   # Linux / macOS
   ./aether-cbt restore --from data/backups/cbt_aether_20261203_100000.db --db data/cbt_aether.db --yes

   # Windows (PowerShell / CMD)
   .\aether-cbt.exe restore --from data\backups\cbt_aether_20261203_100000.db --db data\cbt_aether.db --yes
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
| **Database utama** | `data/cbt_aether.db` | **Buat backup lengkap (.tar.gz)** di Panel Desktop atau `aether-cbt backup` |
| **Paket soal iSpring** | `data/soal/` | Otomatis termasuk di arsip `.tar.gz` Panel Desktop; di server CLI/VPS salin folder `data/soal/` secara berkala |
| **Antrean pengiriman** | `data/queue/` | Salin bila ingin mengarsipkan jejak submission mentah (lihat [runbooks/queue-and-litestream.md](./runbooks/queue-and-litestream.md)) |
| **Konfigurasi rahasia** | `.env` atau `aether-desktop.json` | Simpan di penyimpanan aman panitia (memuat `JWT_SECRET`) |

---

## 4. Jadwal Backup yang Disarankan

- **H-1 (setelah master data & paket soal selesai)**: 1 kali backup arsip penuh.
- **Setiap selesai gelombang / hari ujian**: 1 kali backup arsip ke penyimpanan eksternal.
- **Server VPS / Cloud**: Jadwalkan cron harian `./aether-cbt backup` (lihat [DEPLOYMENT_LINUX_VPS.md](../DEPLOYMENT_LINUX_VPS.md)) atau gunakan Litestream ([litestream-config.example.yml](./litestream-config.example.yml)).
- **Prinsip 3-2-1**: Simpan salinan di komputer server, flashdisk panitia, dan satu salinan arsip di komputer terpisah.
