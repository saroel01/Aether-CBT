# Cara Mendapatkan XML Asli dari iSpring QuizMaker

Panduan pengembang untuk menangkap berkas `quizReport` XML asli dari versi iSpring QuizMaker yang digunakan sekolah tertentu dan menyimpannya sebagai fixture uji parser (`internal/ispring/`).

---

## Kapan Panduan Ini Digunakan?

Repositori sudah menyertakan fixture XML asli di `tests/fixtures/ispring/kimia-xii-uas-2025-real-20260525.xml` yang diverifikasi otomatis oleh `internal/ispring/parser_test.go`. Gunakan skrip capture di bawah ini apabila sekolah memakai versi iSpring QuizMaker baru atau tipe soal khusus yang ingin ditambahkan ke suite pengujian.

---

## Menjalankan Skrip Capture (Lintas OS, Tanpa Dependency Eksternal)

Jalankan server proxy lokal dengan Node.js dari root repositori:

```bash
node scripts/capture-real-ispring-xml.mjs
```

Skrip ini otomatis:
1. Menyajikan paket kuis iSpring pada `http://localhost:4000/` dengan mengarahkan endpoint pelaporan ke proxy lokal.
2. Menangkap payload `POST` `quizReport` XML asli ketika Anda menyelesaikan kuis di browser sungguhan.
3. Menyimpan hasil XML dan metadata JSON ke `tests/fixtures/ispring/`.

---

## Langkah Pengambilan Fixture

1. Pastikan folder paket HTML5 iSpring yang ingin diuji tersedia (default skrip merujuk ke `contoh_soal/KIMIA_XII_UAS_2025 (Published)` — sesuaikan path di skrip jika menguji paket lain).
2. Jalankan `node scripts/capture-real-ispring-xml.mjs`.
3. Buka `http://localhost:4000/` di browser sungguhan (Chrome / Edge / Firefox — **jangan** gunakan headless browser seperti Puppeteer/Playwright karena player iSpring sensitif terhadap lingkungan browser).
4. Jawab beberapa soal hingga selesai, lalu klik **Submit / Finish**.
5. Verifikasi file `.xml` baru tersimpan di `tests/fixtures/ispring/`.
6. Jalankan uji parser Go:
   ```bash
   go test -v ./internal/ispring
   ```

---

## Troubleshooting

| Masalah | Solusi |
| :--- | :--- |
| Port `4000` sudah terpakai | Hentikan proses di port `4000` atau ubah nomor port di `scripts/capture-real-ispring-xml.mjs`. |
| Kuis gagal dimuat | Pastikan folder sumber berisi publikasi HTML5 iSpring yang utuh (lengkap dengan `index.html` dan `data/`). |
| Tidak ada XML yang tertangkap | Pastikan opsi **Send quiz result to server** aktif saat publikasi di iSpring QuizMaker dan Anda menekan tombol Submit sampai layar hasil tampil. |
