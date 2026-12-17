# Panduan verifikasi Atlas

Atlas memperbarui portal admin, peserta, guru, dan panel proktor desktop. File soal iSpring HTML5 serta data sekolah lama tetap memakai alur impor yang sama. Cadangkan data sebelum mencoba pembaruan. Uji dari salinan, bukan dari server yang sedang menjalankan ujian.

## Verifikasi dari sumber

Gunakan Go 1.26 dan Node.js 24. Dari direktori proyek:

```sh
npm --prefix web ci
npm --prefix web run check
npm --prefix web run build
node --experimental-strip-types --test web/tests/*.test.ts
go vet ./cmd/... ./internal/...
go test ./cmd/... ./internal/...

npm --prefix desktop/frontend ci
npm --prefix desktop/frontend run check
npm --prefix desktop/frontend run build
(cd desktop && go test ./...)
```

Paket server Linux untuk uji lokal:

```sh
go run scripts/release.go -skip-web -version 2.0.0-atlas.1 -targets linux/amd64 -out release
(cd release && sha256sum -c SHA256SUMS.txt)
```

## Gladi bersih sebelum dipakai

1. Gunakan basis data dan akun simulasi. Cek admin dapat menyiapkan peserta, paket soal, jadwal, dan mencetak kartu.
2. Masuk sebagai guru dan buka ruang melalui **Mengawas**. Cocokkan peserta dan gelombang, tayangkan token, serta uji prosedur pindah perangkat menggunakan akun simulasi.
3. Masuk sebagai peserta dengan satu perangkat per jenis yang akan dipakai. Kerjakan paket iSpring yang akan digunakan, lalu uji putus dan sambung kembali di tengah ujian. Cocokkan bukti pengiriman, hasil dan ekspor.
4. Jika memakai panel Wails, jalankan sendiri pada Windows atau Linux yang akan dipakai. Cek kesiapan jaringan dan uji cadangan serta pemulihan ke direktori terpisah.
5. Gunakan jumlah perangkat dan pola akses yang setara dengan hari ujian untuk uji beban. Tampilan 350 baris peserta bukan bukti kapasitas 350 perangkat aktif bersamaan.
