# Panduan Pengelolaan & Rotasi Kredensial Aether CBT

Panduan praktis untuk membuat, mengganti, dan merotasi seluruh kredensial keamanan Aether CBT sebelum dan sesudah periode ujian.

---

## 1. Standar Kredensial

| Kredensial | Syarat Minimum | Tempat Mengatur / Mengganti | Waktu Rotasi Disarankan |
| :--- | :--- | :--- | :--- |
| **Akun Admin / Superadmin** | Minimal 8 karakter kuat | Portal Admin (`/admin/settings`), Panel Proktor Desktop (**Pemeliharaan**), atau CLI `aether-cbt create-admin` | Saat instalasi awal, awal semester, atau pergantian panitia |
| **Akun Pengawas Ruang** | Minimal 8 karakter | Mandiri oleh pengawas di `/supervisor` (**Ganti sandi**) atau oleh Admin di `/admin/rooms` | Sebelum setiap periode ujian |
| **Kata Sandi Peserta** | Minimal 6 karakter | Menu **Peserta ujian** (`/admin/students`) secara satuan atau impor CSV | Sebelum setiap periode ujian / cetak kartu baru |
| **Token Ujian Gelombang** | 6–7 karakter (bebas `O`, `0`, `I`, `1`) | Menu **Jadwal dan gelombang** (`/admin/exam-sessions`) | Setiap gelombang atau segera bila token bocor |
| **`JWT_SECRET` Server** | Minimal 32 karakter acak (`openssl rand -hex 32`) | File `.env` server (otomatis dibuat pada Panel Proktor Desktop) | Setiap tahun ajaran atau bila server berpindah tangan |

> Setiap kali kata sandi Admin, Pengawas Ruang, atau Peserta diubah, seluruh sesi login lama milik akun tersebut otomatis keluar demi keamanan.

---

## 2. Langkah Pengelolaan per Peran

### A. Mengganti atau Mereset Sandi Admin Sekolah

1. **Lewat Portal Admin (`/admin/settings`)**:
   - Masuk ke `/admin` → buka menu **Pengaturan dan akun**.
   - Pada panel **Keamanan akun administrator**, isi kata sandi saat ini dan kata sandi baru (minimal 8 karakter), lalu simpan.
2. **Lewat Panel Proktor Desktop**:
   - Buka tab **Pemeliharaan** → bagian **Akun admin dan reset kata sandi**.
   - Isi username, nama lengkap, peran (`Admin Sekolah` / `Superadmin`), serta kata sandi baru (minimal 8 karakter).
   - Aktifkan opsi **Reset kata sandi jika username sudah ada** bila ingin mengganti sandi akun yang sudah terdaftar, lalu klik **Simpan / Reset admin**.
3. **Lewat CLI (untuk server tanpa GUI / lupa sandi)**:
   ```bash
   ./aether-cbt create-admin --username admin --password '<sandi-kuat-min-8>' --role admin --force
   ```
   *(Jika Anda menggunakan variabel `SETUP_ADMIN_PASSWORD` di `.env` saat pertama kali menyalakan server, hapus baris tersebut setelah akun admin selesai dibuat.)*

### B. Mengganti Sandi Pengawas Ruang

- **Oleh Admin**: Buka **Ruang dan pengawas** (`/admin/rooms`) → ubah ruang yang dituju → ketik sandi baru (atau klik ikon generator sandi di kolom input) → simpan.
- **Mandiri oleh Pengawas**: Masuk ke `/supervisor` → klik **Ganti sandi** di bilah atas → masukkan sandi lama dan sandi baru (minimal 8 karakter) → simpan, lalu masuk kembali.

### C. Mengganti Kata Sandi Peserta Secara Massal (CSV)

1. Buka **Peserta ujian** (`/admin/students`) → klik **Unduh template CSV**.
2. Isi kolom `no_id,nama_peserta,kelas,ruang,jenis_kelamin,password` dengan sandi baru minimal 6 karakter per peserta. *(Kosongkan kolom `password` pada baris peserta yang sandinya tidak ingin diubah.)*
3. Unggah berkas di **Peserta ujian** → **Impor CSV**.

### D. Mengacak Token Ujian Gelombang

1. Buka **Jadwal dan gelombang** (`/admin/exam-sessions`).
2. Klik **Acak token ujian** pada gelombang yang ingin diganti tokennya.
3. Pilih mode karakter (**Campuran**, **Huruf saja**, atau **Angka saja**) dan panjang (**6** atau **7 karakter**), lalu simpan.
4. Token baru langsung muncul di Dasbor Admin, Kokpit Pengawas (`/supervisor`), dan tab **Ringkasan** Panel Proktor Desktop.

### E. Membuat Kata Sandi Kuat Secara Offline

Selain tombol generator bawaan di kolom sandi Portal Admin, operator juga dapat menghasilkan daftar sandi acak dari terminal:

```bash
go run ./cmd/password-generator -count 5 -length 14
```

Untuk kunci `JWT_SECRET` di file `.env`:

```bash
openssl rand -hex 32
```

---

## 3. Daftar Periksa Sebelum Ujian Dimulai

- [ ] Backup database terbaru sudah disimpan lewat Panel Desktop (**Buat backup lengkap (.tar.gz)**) atau `./aether-cbt backup`.
- [ ] `SETUP_ADMIN_PASSWORD` sudah dihapus dari `.env` setelah admin awal dibuat.
- [ ] Seluruh akun admin dan pengawas menggunakan kata sandi unik minimal 8 karakter.
- [ ] Seluruh peserta menggunakan kata sandi minimal 6 karakter (bukan sandi contoh).
- [ ] Setiap gelombang aktif memiliki **Token ujian** baru yang hanya dibagikan pengawas saat hari-H.
- [ ] Seluruh pemeriksaan di `./aether-cbt doctor` (atau tab **Pemeliharaan** Panel Desktop) berstatus **Baik** / `OK`.

Versi ringkas siap cetak tersedia di [PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt](./PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt).
