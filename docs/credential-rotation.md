# Panduan Pengelolaan & Rotasi Kredensial Aether CBT

Panduan praktis untuk membuat, mengganti, dan merotasi seluruh kredensial keamanan Aether CBT sebelum dan sesudah periode ujian.

---

## 1. Standar Kredensial

| Kredensial | Syarat Minimum | Tempat Mengatur / Mengganti | Waktu Rotasi Disarankan |
| :--- | :--- | :--- | :--- |
| **Akun Admin / Superadmin** | Minimal 8 karakter kuat | Portal Admin (`/admin/settings`), Panel Proktor Desktop (**Data dan akun**), atau CLI `aether-cbt create-admin` | Saat instalasi awal, awal semester, atau pergantian panitia |
| **Akun Guru** | Minimal 8 karakter | Mandiri di profil guru atau oleh admin di **Jadwal pengawas → Akun guru** | Sebelum setiap periode ujian |
| **Kata Sandi Peserta** | Minimal 6 karakter | Menu **Peserta ujian** (`/admin/students`) secara satuan atau impor CSV | Sebelum setiap periode ujian / cetak kartu baru |
| **Token Ujian Gelombang** | 6–7 karakter (bebas `O`, `0`, `I`, `1`) | Menu **Jadwal dan gelombang** (`/admin/exam-sessions`) | Setiap gelombang atau segera bila token bocor |
| **`JWT_SECRET` Server** | Minimal 32 karakter acak (`openssl rand -hex 32`) | File `.env` server (otomatis dibuat pada Panel Proktor Desktop) | Setiap tahun ajaran atau bila server berpindah tangan |

> Setiap kali kata sandi Admin, Guru, atau Peserta diubah, seluruh sesi login lama milik akun tersebut otomatis keluar demi keamanan.

---

## 2. Langkah Pengelolaan per Peran

### A. Mengganti atau Mereset Sandi Admin Sekolah

1. **Lewat Portal Admin (`/admin/settings`)**:
   - Masuk ke `/admin` → buka menu **Pengaturan dan akun**.
   - Pada panel **Keamanan akun administrator**, isi kata sandi saat ini dan kata sandi baru (minimal 8 karakter), lalu simpan.
2. **Lewat Panel Proktor Desktop**:
   - Buka **Data dan akun** → bagian **Akun admin**.
   - Isi nama pengguna, nama lengkap, dan kata sandi baru (minimal 8 karakter).
   - Untuk akun yang sudah ada, nyalakan **Ganti kata sandi akun yang sudah ada**, lalu tekan **Simpan akun**. Peran akun itu tidak berubah. Akun baru selalu menjadi admin sekolah; Superadmin dibuat lewat CLI.
3. **Lewat CLI (untuk server tanpa GUI / lupa sandi)**:
   ```bash
   ./aether-cbt create-admin --username admin --password '<sandi-kuat-min-8>' --role admin --force
   ```
   *(Jika Anda menggunakan variabel `SETUP_ADMIN_PASSWORD` di `.env` saat pertama kali menyalakan server, hapus baris tersebut setelah akun admin selesai dibuat.)*

### B. Mengganti Sandi Guru

- **Oleh Admin**: Buka **Jadwal pengawas → Akun guru** (`/admin/staffing?tab=guru`) → **Ubah** pada guru yang dituju → isi kata sandi baru → simpan.
- **Mandiri oleh Guru**: Buka **Guru** (`/teacher`) → pilih profil di kanan atas → **Ganti kata sandi** → masukkan sandi saat ini dan sandi baru (minimal 8 karakter) → **Simpan kata sandi**. Masuk kembali.

### C. Mengganti Kata Sandi Peserta Secara Massal (CSV)

1. Buka **Peserta ujian** (`/admin/students`) → klik **Unduh template CSV**.
2. Isi kolom `no_id,nama_peserta,kelas,ruang,jenis_kelamin,password` dengan sandi baru minimal 6 karakter per peserta. *(Kosongkan kolom `password` pada baris peserta yang sandinya tidak ingin diubah.)*
3. Unggah berkas di **Peserta ujian** → **Impor CSV**.

### D. Mengacak Token Ujian Gelombang

1. Buka **Jadwal dan gelombang** (`/admin/exam-sessions`).
2. Klik **Acak token ujian** pada gelombang yang ingin diganti tokennya.
3. Pilih mode karakter (**Campuran**, **Huruf saja**, atau **Angka saja**) dan panjang (**6** atau **7 karakter**), lalu simpan.
4. Token baru langsung muncul di Dasbor Admin dan Kokpit Pengawas (`/supervisor`).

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
- [ ] Seluruh akun admin dan guru menggunakan kata sandi unik minimal 8 karakter.
- [ ] Seluruh peserta menggunakan kata sandi minimal 6 karakter (bukan sandi contoh).
- [ ] Setiap gelombang aktif memiliki **Token ujian** baru yang hanya dibagikan pengawas saat hari-H.
- [ ] Seluruh pemeriksaan di `./aether-cbt doctor` (atau **Data dan akun** di Panel Desktop) berstatus **Baik** / `OK`.

Versi ringkas siap cetak tersedia di [PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt](./PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt).
