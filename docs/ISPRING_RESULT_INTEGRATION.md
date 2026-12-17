# iSpring Result Integration

Dokumen ini adalah rujukan final untuk penerimaan hasil iSpring di Aether CBT.

## Status Implementasi

Aether CBT menerima hasil kuis melalui `POST /api/ispring/webhook` (body maksimal 1 MB). Endpoint ini menerima parameter standar iSpring, memvalidasi bahwa siswa masih memiliki sesi aktif di `cek_login`, menolak kiriman yang melewati masa toleransi waktu, menyimpan XML mentah dari `dr`, menilai ulang skor dari kunci jawaban paket, dan memecah jawaban per soal ke `hasil_tes_detail`.

Parser detail iSpring berada di `internal/ispring`. Parser ini membaca bentuk `quizReport` iSpring, termasuk XML dengan namespace `http://www.ispringsolutions.com/ispring/quizbuilder/quizresults`.

## Parameter POST Yang Dipakai

| Parameter | Fungsi |
| --- | --- |
| `sid` | Nomor peserta. Diprioritaskan untuk mencocokkan `peserta.no_id`. |
| `USER_NAME` | Fallback nomor peserta jika `sid` tidak dikirim. |
| `sp` | Skor yang dilaporkan klien (tak tepercaya; hanya dipakai untuk paket tanpa kunci). |
| `tp` | Skor maksimum yang dilaporkan klien (tak tepercaya). |
| `dr` | XML detail hasil iSpring (tak tepercaya). Disimpan mentah, diparse, lalu dinilai ulang server. |
| `attempt_token` | Token per sesi ujian yang diterbitkan oleh `POST /api/student/start`. Wajib cocok dengan `cek_login.attempt_token`. |
| `v`, `qt`, `t`, `ps`, `psp`, `ut`, `fut` | Diterima sebagai bagian format iSpring, tetapi belum semuanya disimpan sebagai kolom terpisah. |

## Bentuk XML Detail

`dr` yang kompatibel menggunakan root `quizReport`, bukan format internal seperti `<report>` atau `<quiz>`.

```xml
<quizReport xmlns="http://www.ispringsolutions.com/ispring/quizbuilder/quizresults" version="9">
  <quizSettings>
    <passingPercent>70</passingPercent>
  </quizSettings>
  <summary passed="true" percent="85" finishTimestamp="2026-05-25T09:00:00Z" />
  <questions>
    <multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct">
      <direction><text>Contoh soal?</text></direction>
      <answers correctAnswerIndex="0" userAnswerIndex="0">
        <answer><text>Jawaban benar</text></answer>
      </answers>
    </multipleChoiceQuestion>
  </questions>
  <groups />
</quizReport>
```

## Tipe Soal Yang Diparse

Parser mendukung tipe utama berikut:

- `trueFalseQuestion`
- `multipleChoiceQuestion`
- `multipleResponseQuestion`
- `matchingQuestion`
- `sequenceQuestion`
- `typeInQuestion`
- `fillInTheBlankQuestion`
- `fillInTheBlankQuestionEx`
- `essayQuestion`
- `multipleChoiceTextQuestion`
- `wordBankQuestion`
- `numericQuestion`
- `dndQuestion`

Tipe yang belum dikenal tetap tidak boleh dianggap sebagai jawaban valid otomatis. Parser menyimpan fallback sebatas jawaban teks atau atribut `userAnswer` bila tersedia.

## Aturan Penyimpanan

- `hasil_tes.validasi` menggunakan format **`tenant_id + no_id + session_id`** (model sesi, Req 14.2). Sebelum model sesi, formatnya `tenant_id + no_id + mapel_id`; hasil lama tetap terbaca karena struktur kolom & indeks tidak berubah, hanya komposisi string-nya. Saat `session_id` tidak tersedia (data warisan), handler fallback ke format lama.
- `hasil_tes(tenant_id, validasi)` memiliki unique index sehingga satu peserta hanya memiliki satu hasil final per kunci validasi (kini per-sesi) dalam satu tenant (Property 9, idempoten terhadap kiriman ulang).
- `cek_login(tenant_id, peserta_id, session_id)` memiliki unique index (migrasi `025`, `idx_cek_login_unique_session`) dan indeks parsial satu sesi aktif per peserta (migrasi `028`, `idx_cek_login_one_active_session`); indeks lama `idx_cek_login_unique_exam_session` (migrasi `017`) tetap dipertahankan untuk kompatibilitas riwayat migrasi.
- `cek_login.attempt_token` menyimpan rahasia per sesi. Kiriman hasil tanpa token ini ditolak dengan HTTP `403`.
- Setelah hasil diterima & diproses worker, baris `cek_login` untuk sesi yang tepat dihapus (scoped by `attempt_token` agar sesi saudara tidak terkena, Req 11.3).

## Penilaian Server dan `score_source`

Semua isi `sp`/`tp`/`dr` dikirim browser siswa, jadi dianggap data tak tepercaya. Saat paket diunggah, server mengekstrak kunci jawaban ke `soal_package.answer_key` (`answer_key_status`: `full`/`partial`/`none`). Worker menilai setiap soal di `dr` terhadap kunci itu (dicocokkan per id, lalu per teks soal) dan mengabaikan `awardedPoints` klien. Skor maksimum berasal dari kunci. Hasilnya diberi label `hasil_tes.score_source`:

| Nilai | Label ekspor | Arti |
| --- | --- | --- |
| `server` | server | Semua soal dinilai dari kunci. |
| `mixed` | campuran | Sebagian soal tidak dapat dinilai server (poin klien di-clamp ke batas soal; soal di luar kunci bernilai 0). |
| `client` | dilaporkan klien | Paket tanpa kunci (mis. diunggah sebelum fitur ini). Skor klien dipakai setelah dicek konsisten dengan `dr`. |
| `unmatched` | kunci tidak cocok | Kunci ada, tetapi tidak satu pun soal `dr` cocok; skor 0 dan server mencatat log `[GRADE]`. Periksa apakah paket sesi benar, lalu unggah ulang. |

**Paket lama wajib diunggah ulang**: paket yang diunggah sebelum ekstraksi kunci berstatus `none` (tampil "Tanpa kunci — unggah ulang" di daftar paket) dan skornya hanya "dilaporkan klien" sampai diunggah ulang.

Batasan: kunci jawaban tetap ada di file paket yang dimuat browser (player iSpring menilai di klien), sehingga siswa yang teknis dapat membacanya. Penilaian server mencegah manipulasi skor, bukan kebocoran kunci.

## Batas Waktu (Grace)

Webhook menolak hasil yang tiba lebih dari durasi ujian + 5 menit setelah login sesi dengan HTTP `409 grace period exceeded`, tanpa memasukkannya ke antrean. Penolakan dicatat sekali per `attempt_token` di tabel `submission_failure` (pesan `grace period exceeded`) sehingga tampil pada komponen `SubmissionFailuresBanner` di kokpit pengawas (`/supervisor`), dasbor admin (`/admin`), dan secara permanen di halaman hasil terpadu (`/admin/results`). Halaman ujian siswa berhenti mencoba ulang, menghapus payload tertunda, dan menampilkan pesan agar siswa menghubungi pengawas.

## Konfigurasi Export iSpring (wajib sebelum hari-H)

Di iSpring QuizMaker → **Reporting**, aktifkan **"Send quiz result to server"** saat export.
**Kolom alamat server boleh berupa placeholder apa pun** — shim yang disuntikkan server pada
`index.html` saat disajikan meng-override tujuan ke `/api/ispring/webhook` same-origin dan
menambahkan `attempt_token`/`tenant_id`/`sid` otomatis. Tanpa setting ini, player tidak
mengirim POST dan shim tidak ada yang diintercept. Lihat `tests/load/SHIM_VERIFICATION.md`
untuk checklist verifikasi manual end-to-end.

## Pengujian dengan data sintetis

Jalankan dari direktori utama proyek:

```sh
go test -count=1 ./internal/ispring
```

`TestParseDetailedResultsHandlesSyntheticV2Report` membuat laporan versi 2
langsung di memori: 64 soal pilihan ganda, 14 jawaban benar (21,9%) dan
ambang kelulusan 25%. Tes memeriksa urutan dan identitas soal, pilihan,
kunci, dan ringkasan dari XML. Contoh untuk jenis soal lain tersedia di
`internal/ispring/parser_test.go`.

Untuk menguji versi QuizMaker yang dipakai sekolah, buat kuis contoh dengan
soal rekaan dan akun uji di lingkungan lokal terpisah. Ikuti
[pemeriksaan alur pengiriman](../tests/load/SHIM_VERIFICATION.md).
Jangan sertakan paket ujian sekolah, hasil peserta, XML mentah, atau data
sesi dalam commit, log publik, maupun lampiran laporan masalah. Jika ada
perbedaan format, tambahkan contoh sintetis minimal di tes parser.

## Batasan Saat Ini

Aether CBT belum melakukan validasi XSD penuh seperti sample PHP iSpring. Parser memakai kontrak struktur XML yang diuji otomatis, dan XML invalid ditolak dengan HTTP `400`. Uji kuis contoh dengan versi QuizMaker sekolah sebelum hari ujian. Tes parser saja tidak membuktikan bahwa pengiriman dari pemutar kuis berfungsi.
