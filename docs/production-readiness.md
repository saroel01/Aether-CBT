# Checklist Kesiapan Produksi — Aether CBT v2

Dokumen ini menjadi gerbang evaluasi teknis dan operasional sebelum Aether CBT dipakai untuk ujian resmi sekolah.

---

## 1. Jaminan Arsitektur & Pengujian Terverifikasi

- **Integritas pengiriman**: jalankan [simulasi terisolasi](../tests/load/README.md) dari revisi yang akan dipakai dan cocokkan jumlah peserta, bukti penerimaan, dan hasil tersimpan. Angka 500 peserta pada [laporan lama](../tests/load/E2E_RESULTS.md) berasal dari skenario yang telah dihentikan, bukan batas kapasitas yang dijamin.
- **Keamanan Hardened**:
  - `JWT_SECRET` wajib (≥ 32 karakter acak di produksi, menolak nilai lemah).
  - Revokasi token instan berbasis `token_version` di `users`, `teacher_account`, dan `peserta`.
  - Password 100% `bcrypt` tanpa fallback plaintext; tanpa akun default `admin123`.
  - `CORS_ALLOWED_ORIGINS` wajib di produksi; rate limit login 2 lapis (per akun + per IP) + `TRUSTED_PROXIES`.
  - Batas body per rute (2 MB umum, 1 MB webhook, streaming upload paket soal).
  - Penilaian skor di sisi server dari kunci jawaban paket (`score_source`), validasi `attempt_token`, dan jendela grace period +5 menit (`submission_failure`).
- **Kontrak Pengujian**: Seluruh `TestGolden*`, test unit/integrasi Go, cek tipe TypeScript ketat Svelte 5 (`web/` & `desktop/frontend/`), dan kompilasi silang Windows `CGO_ENABLED=0` menjadi bagian dari CI (`.github/workflows/ci.yml`).

---

## 2. Checklist Pra-Ujian (Wajib Centang di Mesin Target)

### Infrastruktur & Jaringan
- [ ] Komputer server menggunakan **SSD** (NVMe untuk >60 peserta) dan tersambung melalui **kabel LAN Ethernet** (bukan Wi-Fi).
- [ ] Mode Sleep/Hibernate/Screen Lock komputer server dimatikan.
- [ ] *AP Isolation / Client Isolation* di seluruh Access Point Wi-Fi **nonaktif**; DHCP pool mencukupi jumlah peserta + pengawas.
- [ ] Port server (default `3000/TCP`) terbuka di firewall (uji dengan 1 HP peserta; kartu **Kesiapan** di Panel Proktor Desktop menulis **Perangkat lain sudah bisa masuk**).
- [ ] Jam sistem & zona waktu komputer server akurat.

### Keamanan & Kredensial
- [ ] Akun Admin dibuat dengan kata sandi kuat (≥ 8 karakter) dan `SETUP_ADMIN_PASSWORD` sudah dihapus dari `.env`.
- [ ] Setiap guru memakai akun pribadi dengan kata sandi kuat (≥ 8 karakter). Guru yang bertugas sudah dapat melihat jadwal terbit di **Mengawas**.
- [ ] Seluruh peserta memiliki kata sandi masing-masing (≥ 6 karakter, bukan `siswa123`).
- [ ] Setiap gelombang aktif di `/admin/exam-sessions` memiliki **Token ujian** unik (6–7 karakter, tanpa `O/0/I/1`).
- [ ] Jika menggunakan reverse proxy (Nginx/Coolify/Traefik), `TRUSTED_PROXIES` dan `CORS_ALLOWED_ORIGINS` sudah diisi benar.
- [ ] Jika menggunakan Safe Exam Browser, `SEB_REQUIRED_CONFIG_KEY_HASH` sudah diuji dengan berkas `.seb` resmi sekolah.

### Data Ujian & Paket Soal
- [ ] Diagnostik `aether-cbt doctor` (atau **Data dan akun → Pemeriksaan sistem** di Panel Desktop) seluruhnya berstatus `OK` / `Baik`.
- [ ] Semua baris kartu **Kesiapan** di **Beranda** Panel Proktor Desktop dan 7 langkah persiapan Dasbor Admin sudah hijau hingga menampilkan **Kartu Serah Terima (tahap ke-8)**.
- [ ] Semua paket soal iSpring di `/admin/soal-packages` menampilkan status kunci jawaban terdeteksi (bukan *"Tanpa kunci — unggah ulang"*) dan telah diuji submit 1 kali end-to-end dengan paket asli sekolah.
- [ ] Saklar **`Izinkan login peserta baru`** di `/admin/settings` dalam kondisi aktif saat ujian dimulai.
- [ ] Kartu Peserta (QR tanpa token), Daftar Hadir, dan Berita Acara ruang sudah dicetak.

### Backup & Pemulihan
- [ ] Antrean awal bersih (`GET /api/debug/queue`: `pending=0`, `processing=0`, `failed=0`) dan panel **Pengiriman gagal** di `/admin/results` kosong.
- [ ] Latihan backup (`aether-cbt backup` atau **Buat cadangan** di Panel Desktop) dan latihan restore sudah pernah dicoba di mesin target sebelum hari-H.
- [ ] Server menyala sendiri setelah komputer dihidupkan ulang (sakelar di **Pengaturan** panel, atau systemd service).

---

## 3. Gerbang Verifikasi Pengembang (Sebelum Rilis)

```bash
gofmt -w cmd internal desktop
go vet ./cmd/... ./internal/...
go test -count=1 ./cmd/... ./internal/...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/...
cd web && npm run check && npm run build
cd ../desktop/frontend && npm run check && npm run build
cd .. && go vet ./... && go test -count=1 ./... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
```
