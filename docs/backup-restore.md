# Panduan Backup & Restore Aether CBT

Dokumen ini menjelaskan prosedur resmi untuk mencadangkan dan memulihkan data Aether CBT secara aman di **Windows 10/11** maupun **Linux**.

> **Peringatan Penting**: **Jangan pernah** menyalin file `data/cbt_aether.db` secara manual (Copy–Paste) saat server masih menyala. SQLite berjalan dalam mode WAL (`-wal` dan `-shm`), sehingga penyalinan mentah dapat menghasilkan salinan database yang korup atau tidak lengkap.

---

## 1. Metode 1: Panel Proktor Desktop (Direkomendasikan untuk Sekolah)

Aplikasi **Aether CBT Proctor** menyediakan backup & restore arsip **`.tar.gz`** (berisi snapshot SQLite terverifikasi + folder `data/soal/`) melalui dialog berkas native:

### Membuat Backup
1. Buka tab **Pemeliharaan**.
2. Pada bagian **Backup dan restore arsip (.tar.gz)**, klik **Buat backup lengkap (.tar.gz)**.
3. Pilih lokasi tujuan (misalnya flashdisk arsip atau folder cadangan).
4. Panel otomatis menjalankan `VACUUM INTO` atomik, memverifikasi `PRAGMA integrity_check` dan `PRAGMA foreign_key_check`, lalu memaketkan database dan paket soal ke file `.tar.gz` **tanpa harus mematikan server**.

### Melakukan Restore
1. Buka tab **Pemeliharaan** → klik **Pulihkan dari arsip backup**.
2. Pilih file `.tar.gz` (atau file `.db` hasil `aether-cbt backup`) yang sudah terverifikasi.
3. Konfirmasi dialog. Panel secara otomatis:
   - Menghentikan server sementara,
   - Membuat **backup keamanan pra-restore** dari database aktif saat ini,
   - Memulihkan database (dan paket soal jika arsip `.tar.gz`) serta memverifikasi integritasnya,
   - Menyalakan kembali server secara otomatis jika sebelumnya sedang aktif.

---

## 2. Metode 2: CLI Biner Tunggal (`aether-cbt`, Lintas OS)

Seluruh fungsi backup, restore, dan diagnostik sudah tertanam di biner utama `aether-cbt` (tidak membutuhkan instalasi Go, PowerShell, maupun CLI `sqlite3` eksternal).

### Backup Database (Dapat Dijalankan Saat Server Aktif)

```bash
# Linux / macOS
./aether-cbt backup --db data/cbt_aether.db

# Windows (PowerShell / CMD)
.\aether-cbt.exe backup --db data\cbt_aether.db
```

Secara default, file hasil backup tersimpan di `data/backups/cbt_aether_<timestamp>.db`. Anda juga dapat menentukan lokasi khusus dengan `--output <path>`.

Yang dilakukan perintah `backup` (`internal/ops/backup.go`):
1. Membuat snapshot atomik via `VACUUM INTO` (aman saat server menerima transaksi WAL).
2. Membuka file hasil backup secara terpisah dan menjalankan `PRAGMA integrity_check` + `PRAGMA foreign_key_check`.
3. Jika salah satu gagal, file rusak dihapus otomatis dan perintah keluar dengan exit code non-zero.

### Restore Database

1. **Hentikan server Aether CBT terlebih dahulu** (`systemctl stop aether-cbt`, `Ctrl+C`, atau tombol **Hentikan server** di Panel Desktop).
2. Jalankan perintah restore dengan flag `--yes`:
   ```bash
   # Linux / macOS
   ./aether-cbt restore --from data/backups/cbt_aether_20261203_100000.db --db data/cbt_aether.db --yes

   # Windows
   .\aether-cbt.exe restore --from data\backups\cbt_aether_20261203_100000.db --db data\cbt_aether.db --yes
   ```
3. `restore` memverifikasi file sumber lebih dulu, menyimpan salinan keamanan pra-restore dari database lama, menimpa target secara bersih (menghapus sisa `-wal`/`-shm` lama), lalu memverifikasi integritas hasil pemulihan.
4. Jalankan diagnostik sebelum menyalakan server:
   ```bash
   ./aether-cbt doctor
   ```
5. Nyalakan kembali server Aether CBT.

---

## 3. Apa Saja yang Perlu Dicadangkan?

| Komponen | Lokasi Default | Cara Backup |
| :--- | :--- | :--- |
| **Database utama** | `data/cbt_aether.db` | `aether-cbt backup` atau Backup arsip `.tar.gz` Desktop |
| **Paket soal iSpring** | `data/soal/` | Otomatis termasuk di Backup arsip `.tar.gz` Desktop; pada CLI/VPS salin folder `data/soal/` terpisah |
| **Antrean pengiriman** | `data/queue/` | Salin bila ingin menyimpan jejak submission mentah (lihat [runbooks/queue-and-litestream.md](./runbooks/queue-and-litestream.md)) |
| **Konfigurasi env** | `.env` atau `aether-desktop.json` | Simpan di brankas/penyimpanan terenkripsi sekolah (memuat `JWT_SECRET`) |

---

## 4. Jadwal Backup yang Disarankan

- **H-1 (setelah seluruh master data & paket soal siap)**: 1 kali backup arsip penuh.
- **Setiap akhir sesi / gelombang ujian**: 1 kali backup via Panel Desktop atau `aether-cbt backup`.
- **Server VPS / Cloud**: Jalankan cron harian `./aether-cbt backup` (lihat [DEPLOYMENT_LINUX_VPS.md](../DEPLOYMENT_LINUX_VPS.md)) atau replikasi berkelanjutan dengan Litestream ([litestream-config.example.yml](./litestream-config.example.yml)).
- **Aturan 3-2-1**: Simpan salinan di server lokal, flashdisk/drive eksternal panitia, dan satu salinan arsip pasca-ujian di komputer terpisah.
