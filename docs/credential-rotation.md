# Panduan Rotasi Kredensial Produksi Aether CBT

Dokumen ini adalah prosedur resmi untuk mengamankan dan merotasi seluruh kredensial (Admin Sekolah, Pengawas Ruang, Peserta, **Token ujian** gelombang, serta rahasia server `JWT_SECRET`) sebelum dan sesudah ujian.

---

## 1. Prinsip Keamanan Akun di Aether CBT v2

- **Tidak ada akun admin bawaan (`admin123`)**: Migrasi `033_remove_default_admin.sql` menghapus hash default lama. Akun admin pertama dibuat secara eksplisit lewat Panel Proktor Desktop (**Pemeliharaan**), CLI `aether-cbt create-admin`, atau env `SETUP_ADMIN_PASSWORD`.
- **Revokasi sesi instan (`token_version`)**: Setiap perubahan kata sandi pada akun **Admin**, **Pengawas Ruang**, maupun **Peserta** langsung menaikkan `token_version` di database sehingga seluruh JWT lama otomatis tidak berlaku.
- **Tidak ada token global di Pengaturan**: **Token ujian** dikelola langsung pada tiap **Jadwal dan gelombang** (`/admin/exam-sessions`, kolom `exam_session.token`), bukan di `/admin/settings`.
- **Bcrypt ketat (tanpa plaintext)**: Semua kata sandi di-hash dengan bcrypt cost 10. Database lama yang masih berisi sandi plaintext wajib dimigrasi sekali dengan `aether-cbt migrate-passwords`.

---

## 2. Daftar Kredensial & Jadwal Rotasi

| Kredensial | Panjang Minimum | Tempat Mengubah / Merotasi | Jadwal Rotasi |
| :--- | :--- | :--- | :--- |
| **Akun Admin / Superadmin** | ≥ 8 karakter (tolak sandi lemah) | `/admin/settings` (*Keamanan akun administrator*), Panel Proktor Desktop (**Pemeliharaan**), atau `aether-cbt create-admin --force` | Saat instalasi awal, setiap awal semester, atau saat pergantian panitia |
| **Akun Pengawas Ruang** | ≥ 8 karakter | Mandiri oleh pengawas di `/supervisor` (**Ganti sandi**) atau oleh Admin di `/admin/rooms` | Sebelum tiap periode ujian (UTS/UAS/Ujian Sekolah) |
| **Kata Sandi Peserta** | ≥ 6 karakter (`siswa123` ditolak di impor baru) | `/admin/students` (edit satuan atau impor CSV berbasis nama) | Setiap periode ujian baru / cetak kartu baru |
| **Token Ujian Gelombang** | 6–7 karakter (`mixed`/`letters`/`digits`, tanpa `O/0/I/1`) | `/admin/exam-sessions` (saat buat/edit gelombang atau tombol **Acak token ujian**) | Setiap gelombang / hari ujian, atau segera jika bocor |
| **`JWT_SECRET`** | ≥ 32 karakter acak (`openssl rand -hex 32`) | File `.env` server (Panel Proktor Desktop membuatnya otomatis di `aether-desktop.json`) | Setiap pergantian tahun ajaran atau saat insiden kebocoran server |

---

## 3. Prosedur Rotasi Langkah demi Langkah

### A. Membuat / Mereset Akun Admin Sekolah
1. **Via Portal Web (`/admin/settings`)**:
   - Login sebagai Admin → buka **Pengaturan dan akun**.
   - Pada kartu **Keamanan akun administrator**, isi kata sandi saat ini dan kata sandi baru (minimal 8 karakter), lalu simpan. Sesi lama otomatis keluar.
2. **Via Panel Proktor Desktop (Windows 10/11 & Linux)**:
   - Buka tab **Pemeliharaan** → panel **Akun admin dan reset kata sandi**.
   - Masukkan username, nama lengkap, peran (`admin`/`superadmin`), dan kata sandi baru (minimal 8 karakter), lalu simpan.
3. **Via CLI `aether-cbt` (Darurat / Server Headless)**:
   ```bash
   ./aether-cbt create-admin --username admin --password '<sandi-kuat-min-8>' --role admin --force
   ```
   *(Hapus variabel `SETUP_ADMIN_PASSWORD` dari `.env` setelah akun admin pertama berhasil dibuat.)*

### B. Rotasi Akun Pengawas Ruang
- **Oleh Admin**: Buka **Ruang dan pengawas** (`/admin/rooms`) → klik ubah pada ruang terkait → gunakan kolom kata sandi (tersedia tombol generator sandi acak bawaan pada `PasswordField`) → simpan.
- **Mandiri oleh Pengawas**: Login ke `/supervisor` → klik **Ganti sandi** di bilah atas → masukkan sandi lama & sandi baru (minimal 8 karakter). Pengawas akan otomatis logout untuk login ulang dengan sandi baru.

### C. Rotasi Kata Sandi Peserta (Massal via CSV)
1. Unduh template dari `/admin/students` (**Unduh template CSV**).
2. Isi kolom `no_id,nama_peserta,kelas,ruang,jenis_kelamin,password` dengan sandi baru minimal 6 karakter per peserta.
3. Unggah di `/admin/students` (**Impor CSV**). Peserta yang sudah ada akan diperbarui sandinya dan sesi lamanya otomatis dicabut. *(Jika ingin mempertahankan sandi lama peserta tertentu, kosongkan kolom `password` untuk baris tersebut.)*

### D. Rotasi Token Ujian Gelombang
1. Buka **Jadwal dan gelombang** (`/admin/exam-sessions`).
2. Pada gelombang aktif/terjadwal, klik **Acak token ujian** (`POST /api/admin/exam-sessions/:id/rotate-token`).
3. Pilih mode (**Campuran**, **Huruf saja**, atau **Angka saja**) dan panjang (**6** atau **7 karakter**; karakter `O`, `0`, `I`, `1` selalu dikecualikan), lalu konfirmasi.
4. Token baru langsung tampil di Dasbor Admin (Kartu Serah Terima), Kokpit Pengawas (`/supervisor`), dan tab **Ringkasan** Panel Proktor Desktop.

### E. Membuat Kata Sandi Kuat
- Di antarmuka web Admin, gunakan tombol generator bawaan langsung di kolom kata sandi (`PasswordField`).
- Untuk kebutuhan offline di terminal developer/operator:
  ```bash
  go run ./cmd/password-generator -count 5 -length 14
  ```
- Untuk `JWT_SECRET` server:
  ```bash
  openssl rand -hex 32
  ```

---

## 4. Checklist Sebelum Hari-H

- [ ] Backup database dibuat terlebih dahulu via Panel Desktop atau `./aether-cbt backup`.
- [ ] Variabel `SETUP_ADMIN_PASSWORD` sudah dihapus dari `.env` setelah admin awal dibuat.
- [ ] Seluruh akun `ruang_a`/`ruang123` dan `siswa123` (bila pernah menjalankan seed dev) tidak digunakan di produksi.
- [ ] Setiap gelombang aktif memiliki **Token ujian** unik yang hanya dibagikan di ruang ujian saat hari-H (tidak dicetak di QR kartu peserta).
- [ ] `aether-cbt doctor` seluruh pemeriksaan berstatus `OK`.
- [ ] Untuk versi cetak teks polos, lihat [PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt](./PANDUAN_ROTASI_KREDENSIAL_PRODUKSI.txt).
