# Quick Start — Menjalankan Aether CBT Secara Lokal

Panduan cepat untuk menjalankan server backend, antarmuka web, dan Panel Proktor Desktop di komputer pengembangan Anda.

---

## Prasyarat

- **Go 1.26+**
- **Node.js 22.17+** dan `npm`
- **Git**
- *(Opsional, untuk menjalankan Panel Proktor Desktop)* **Wails CLI v2** (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`). Di Linux modern (Ubuntu 24.04+ / Debian 13+), pasang juga `libwebkit2gtk-4.1-dev` dan `libgtk-3-dev`.

---

## 1. Pasang Dependensi

Dari direktori root repositori:

```bash
npm install
cd web && npm install && cd ..
```

---

## 2. Siapkan File `.env`

Salin `.env.example` menjadi `.env`:

```bash
cp .env.example .env
```

Buka `.env`, lalu isi tiga variabel berikut:

```bash
ENV=development
JWT_SECRET=<tempel hasil perintah: openssl rand -hex 32>
SETUP_ADMIN_PASSWORD=<buat kata sandi admin, minimal 8 karakter>
```

> Jika Anda mengosongkan `SETUP_ADMIN_PASSWORD`, Anda bisa membuat akun admin kapan saja lewat perintah:
> ```bash
> go run ./cmd/server create-admin --username admin --password '<sandi-min-8-karakter>' --role superadmin
> ```

---

## 3. Jalankan Aplikasi

Dari root repositori:

```bash
npm run dev
```

Perintah ini menyalakan dua proses sekaligus:
- **Backend API**: `http://localhost:3000`
- **Frontend Web**: `http://localhost:5173`

Pada startup pertama, server otomatis membuat database di `data/cbt_aether.db`, menyiapkan seluruh tabel, dan membuat akun `admin` sesuai `SETUP_ADMIN_PASSWORD`.

---

## 4. (Opsional) Isi Data Contoh

Buka terminal baru, lalu jalankan:

```bash
npm run seed
```

Perintah ini mengisi database lokal dengan data contoh siap pakai:
- **3 kelas**: `XII IPA 1`, `XII IPA 2`, `XII IPS 1`
- **4 mata pelajaran**: Matematika, Bahasa Indonesia, Bahasa Inggris, Fisika
- **2 ruang**: `Ruang A` dan `Ruang B`. Buat akun guru secara terpisah di **Jadwal pengawas → Akun guru**.
- **8 peserta**: No. peserta `2024001`–`2024008` dengan kata sandi `siswa123`

---

## 5. Coba Alur Ujian Pertama Anda

1. **Masuk sebagai Admin** di `http://localhost:5173/admin` dengan `admin` dan kata sandi yang Anda buat di langkah 2.
2. Ikuti kartu panduan di Dasbor Admin:
   - Pastikan **Mata pelajaran**, **Kelas dan kurikulum**, **Ruang ujian**, dan **Peserta ujian** sudah terisi (bila menjalankan `npm run seed`, keempatnya sudah siap).
   - Buka **Paket soal**, lalu unggah arsip `.zip` kuis HTML5 iSpring.
   - Buka **Daftar ujian**, buat satu ujian yang menautkan mata pelajaran dengan paket soal tersebut.
   - Buka **Jadwal dan gelombang**, buat satu gelombang, tautkan minimal satu kelas, lalu aktifkan gelombang tersebut. Catat **Token ujian** yang muncul.
   - Di **Jadwal pengawas** (`/admin/staffing`), pilih dua guru per ruang untuk gelombang tersebut dan klik **Terbitkan jadwal**.
3. **Masuk sebagai Guru** di `http://localhost:5173/teacher/login`. Di **Mengawas → Jadwal saya**, klik **Buka ruang** saat gelombang berlangsung. Cocokkan token ujian dan daftar peserta dengan jadwal Anda.
4. **Masuk sebagai Peserta** di `http://localhost:5173/` memakai No. peserta `2024001`, kata sandi `siswa123`, dan **Token ujian** dari langkah 2. Pilih gelombang lalu klik **Mulai ujian**.

---

## 6. (Opsional) Jalankan Panel Proktor Desktop

Untuk menjalankan aplikasi desktop Wails v2 dalam mode pengembangan:

```bash
cd desktop/frontend && npm install && cd ..

# Linux (Ubuntu 24.04+ / Debian 13+ / WebKitGTK 4.1):
wails dev -tags webkit2_41

# Windows:
wails dev
```

Untuk membangun paket rilis produksi:

```bash
npm run release        # Biner server tunggal lintas OS (frontend tersemat) -> release/
npm run build:desktop  # Aplikasi Panel Proktor Desktop -> desktop/build/bin/
```

---

## Ringkasan Perintah Sehari-hari

| Perintah | Kegunaan |
| :--- | :--- |
| `npm run dev` | Menjalankan backend Go dan frontend SvelteKit bersama-sama |
| `npm run seed` | Mengisi data contoh ke database lokal (hanya mode development) |
| `npm run build` | Membangun aset produksi frontend ke `web/build/` |
| `npm run release` | Membangun biner server tunggal dengan frontend tersemat |
| `npm run build:desktop` | Membangun aplikasi Panel Proktor Desktop |
| `npm run clean` | Menghapus folder hasil build (tidak menghapus `data/`) |
| `go run ./cmd/server doctor` | Memeriksa kesehatan database, folder data, dan IP LAN |
| `go run ./cmd/server backup` | Membuat backup SQLite terverifikasi ke `data/backups/` |
| `go run ./cmd/server restore --from <file>.db --yes` | Memulihkan database dari file backup |
| `go run ./cmd/server create-admin --username admin --password '<sandi>' --force` | Membuat atau mereset akun admin |
| `go run ./cmd/server migrate-passwords` | Memastikan semua sandi peserta ter-hash bcrypt |

---

## Langkah Berikutnya

- Panduan operasional sekolah (Admin, Pengawas, Peserta, iSpring): [USAGE_GUIDE.md](USAGE_GUIDE.md)
- Setup LAN lab sekolah & SOP hari-H: [PANDUAN_SETUP_SERVER_DAN_JARINGAN.md](PANDUAN_SETUP_SERVER_DAN_JARINGAN.md)
- Deployment produksi: [DEPLOYMENT_LINUX_VPS.md](DEPLOYMENT_LINUX_VPS.md) · [DEPLOYMENT_COOLIFY.md](DEPLOYMENT_COOLIFY.md)
