# Aether CBT di satu VPS Linux

Aether CBT melayani web, API, dan paket soal dari satu proses. Gunakan **satu replika pada satu VPS**, dengan SSD lokal untuk SQLite, WAL, antrean jawaban, dan paket soal. Jangan tempatkan direktori data di NFS/SMB, object storage, atau volume lintas host. Jangan jalankan dua biner terhadap direktori yang sama, termasuk saat pembaruan. [Mengapa SQLite WAL memerlukan host yang sama](https://sqlite.org/wal.html).

Panduan ini memakai Docker Engine **28 atau lebih baru**, Docker Compose V2, Nginx di host, dan satu domain HTTPS. Untuk Coolify lihat [panduan terpisah](DEPLOYMENT_COOLIFY.md). Sebagai titik awal uji, gunakan 2 vCPU dan RAM 4 GiB (lebih bila VPS menampung aplikasi lain), bukan jaminan kapasitas peserta. Batas aplikasi saja adalah 1536 MiB pada contoh; bukan sizing seluruh host. OS, runtime container, proxy, build/deploy, Coolify dan aplikasinya membutuhkan RAM, CPU dan disk sendiri. Uji di host/tier yang benar sebelum membeli kapasitas atau menjadwalkan ujian. Paket bermedia berat, kecepatan unggah, ruang SSD, dan hasil gladi harus menentukan ukuran akhir.

## Siapkan direktori dan konfigurasi

Blok pembuatan direktori di bawah ini hanya untuk pemasangan baru. Jika sudah ada volume, jangan ubah kepemilikan atau izin volume sebelum [salinan pra-migrasi diverifikasi](#pembaruan-pertama-dari-instalasi-lama).

Jalankan dari checkout versi yang sudah direview. Jangan memakai checkout yang berubah otomatis selama ujian. Instal Docker/Compose dan Nginx yang dipelihara oleh distribusi Anda. Aktifkan firewall; SSH dibatasi untuk operator, hanya 80/443 untuk akses web publik. **Jangan buka port 3000 atau 3080 dari Internet.** Docker Engine lama punya pengecualian akses layer-2 untuk port yang dipublikasikan ke localhost; lihat [dokumentasi Docker](https://docs.docker.com/engine/network/port-publishing/).

```bash
sudo install -d -m 0770 -o root -g 10001 /srv/aether-cbt
sudo install -d -m 0700 -o 10001 -g 10001 /srv/aether-cbt/{data,scratch}
sudo install -d -m 0700 /etc/aether-cbt
sudo sh -c 'test -e /etc/aether-cbt/vps.env || install -m 0600 deploy/vps/config.env.example /etc/aether-cbt/vps.env'
sudoedit /etc/aether-cbt/vps.env
```

Cocokkan `AETHER_GIT_REV` dengan `git rev-parse HEAD`, dan beri `AETHER_IMAGE` tag unik, misalnya `aether-cbt:git-<commit-lengkap>`. Jangan membangun versi lain ke tag yang sama. Atur `AETHER_ORIGIN` ke alamat publik persis (contoh `https://cbt.sekolah.sch.id`, tanpa garis miring akhir). Isi `JWT_SECRET` dengan hasil `openssl rand -hex 32`. Jangan kirim rahasia ke Git atau log. Jangan menggantinya saat ujian berjalan: peserta/pengawas dapat kehilangan sesi. Simpan cadangan rahasia secara terpisah dan terenkripsi. Untuk penerapan lama, ubah kepemilikan data hanya setelah cadangan diverifikasi dan aplikasi berhenti; jangan memasukkan folder media lain ke operasi tersebut. Direktori `scratch` terpisah untuk unggahan sementara, tidak masuk cadangan. Jangan ubah `DATABASE_URL`, `QUEUE_DIR`, atau `SOAL_DIR` keluar dari volume bila ingin menggunakan prosedur pemulihan ini.

Atur DNS domain ke VPS. Di server block HTTPS Nginx untuk domain tersebut, gunakan [`deploy/vps/nginx-location.conf`](../deploy/vps/nginx-location.conf); samakan port di kedua blok bila diubah. Pakai sertifikat sah dan pengalihan HTTP ke HTTPS. Untuk Let's Encrypt gunakan satu nama DNS; sertifikat wildcard memerlukan DNS-01, bukan HTTP-01. [Panduan Let's Encrypt](https://letsencrypt.org/docs/challenge-types/).

Nginx harus **mengganti** `X-Forwarded-For` dengan alamat klien yang dilihatnya, bukan meneruskan rantai dari klien. Konfigurasi Compose mempercayai satu IP gateway bridge sebagai penghubung dari Nginx host. Bila subnet bertabrakan ubah subnet dan gateway sekaligus. Verifikasi peer proxy dan pengelompokan IP pada gladi; jangan percaya seluruh subnet publik. Topologi contoh belum mencakup CDN/proxy tambahan. [Aturan header Nginx](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_set_header).

Proxy dan Go sama-sama membatasi unggahan paket ke **100 MiB badan multipart**, termasuk pembungkus. Contoh: gunakan ZIP di bawah 99 MiB agar ada ruang untuk pembungkus. Go membatasi pembacaan permintaan 60 detik dan penulisan respons 10 menit; proxy tidak boleh memperpendek batas tersebut. Lokasi contoh memakai 65/610 detik untuk upstream. Ukur unggahan dan pengambilan paket terbesar tanpa membebaninya bersama ujian; jika paket gagal, kecilkan medianya dan ukur kecepatan jalur. Khusus rute impor serah terima `/api/admin/handoff/import` (dengan atau tanpa garis miring akhir), contoh Nginx memberi ruang 129 MiB untuk berkas dan pembungkus multipart. Aplikasi tetap menerapkan batas tepatnya. Batas unggah ZIP soal dan batas badan biasa/webhook tidak ikut dilonggarkan.

## Mulai layanan dan lakukan gladi

Contoh berikut untuk **pemasangan baru**, oleh operator yang berwenang memakai Docker dan membaca berkas env. Jika sudah ada data, ikuti [pembaruan dari instalasi lama](#pembaruan-pertama-dari-instalasi-lama) terlebih dahulu. Alias untuk contoh: `aether() { docker compose --env-file /etc/aether-cbt/vps.env -f compose.vps.yaml "$@"; }`

```bash
aether config --quiet || exit 1
# Bandingkan Git revisi konfigurasi dengan HEAD sebelum membangun.
git rev-parse HEAD
aether build || exit 1
# Masukkan sandi awal kuat; simpan variabel hanya di subshell.
(
  read -rs -p 'Sandi admin awal: ' ADMIN_PASS || exit 1
  printf '\n'
  aether run --rm --no-deps app /app/server create-admin --username admin --password "$ADMIN_PASS" --role admin
) || exit 1
aether up -d --no-build --wait || exit 1
curl -fsS http://127.0.0.1:3080/api/health
curl -fsS http://127.0.0.1:3080/api/ready
```

Akun dengan peran `admin` cukup untuk satu sekolah. Gunakan `--role superadmin` hanya untuk pengelola beberapa sekolah/tenant. Jangan menjalankan `create-admin` saat pembaruan atas data lama: perintah itu menjalankan migrasi. Pertahankan akun yang sudah ada.

Contoh Compose ini memerlukan rilis yang memiliki `GET /api/ready`. Probe `/api/ready` memeriksa folder penyimpanan dan akses baca basis data setelah pemulihan antrean saat startup; tidak membuktikan alur ujian atau kapasitas server. `/api/health` hanya menunjukkan proses HTTP dapat merespons. Container berjalan non-root, root filesystem baca-saja, dengan batas CPU/RAM/proses dan log berotasi. Batas RAM contoh 1,5 GiB untuk container, Go memiliki sasaran lunak 1050 MiB; keduanya bukan batas peserta. Periksa ruang yang cukup di folder data dan scratch, pertumbuhan WAL, antrean tertunda/gagal, penggunaan RAM, dan layanan setelah reboot. Gunakan `docker compose config --quiet`, bukan menyalin keluaran konfigurasi berisi rahasia ke chat atau tiket.

1. Dari jaringan peserta dan dengan akun **simulasi**, uji HTTPS, login, mulai ujian, paket dengan media, simpan jawaban, kirim, dan lihat hasil/unduh. Ulangi setelah restart terkendali; gunakan data uji terpisah.
2. Uji banyak siswa dari satu IP publik (NAT), termasuk percobaan ulang wajar. Batas per akun 10/menit dan IP staf 100/menit tetap terpisah. Contoh batas khusus IP siswa 500/menit **bukan** hasil uji kapasitas VPS ini; sesuaikan secara terbatas dengan hasil gladi sebelum ujian, bukan selama ujian.
3. Pakai akun sungguhan hanya setelah gladi dan drill pemulihan berhasil. Jadwalkan pembaruan di luar gelombang; matikan proses lama sebelum mulai yang baru. Jangan menjalankan rolling deploy pada volume yang sama.

## Pembaruan pertama dari instalasi lama

Ikuti bagian ini bila rilis terpasang belum mengenal `backup-instance` dan `restore-instance`, termasuk bila arsip yang tersedia baru berupa `.db` atau arsip Panel Desktop.

1. **Catat versi dan lokasi data lama.** Catat ID/digest image atau checksum biner lama, konfigurasi, dan letak SQLite, antrean, serta paket soal yang benar-benar dipakai. Periksa sumber mount dan pengaturan `DATABASE_URL`, `QUEUE_DIR`, dan `SOAL_DIR`, bukan hanya nilai bawaan. Simpan biner/image lama yang masih bisa dijalankan. Simpan rahasia, termasuk JWT lama, terpisah dari arsip aplikasi.
2. **Berhenti lebih dulu.** Selesaikan gelombang dan periksa kiriman tertunda/gagal. Tutup akses peserta di proxy, nonaktifkan deploy otomatis, dan hentikan container/service lama beserta semua penulis lain. Pastikan proses tidak hidup kembali. Jangan jalankan aplikasi baru, `create-admin`, atau migrasi pada data sumber.
3. **Ambil salinan dingin lengkap.** Buat snapshot disk lokal atau salin seluruh direktori/mount data setelah berhenti ke penyimpanan privat terpisah. Pertahankan struktur, kepemilikan, isi antrean dan paket, serta semua file SQLite termasuk `-wal` dan `-shm` bila masih ada; jangan hapus file pendamping. Jika data tersebar di beberapa volume, cadangkan semuanya saat seluruh penulis berhenti. Uji bahwa snapshot/cadangan dapat dikembalikan ke lokasi baru. Ini juga jalur pemulihan bila skema lama atau ukuran data tidak bisa diproses oleh CLI baru.
4. **Bila perlu buat arsip portabel**, gunakan biner atau image pemeliharaan **baru yang versinya dipatok**, hanya untuk `backup-instance` pada salinan kerja dingin yang terpisah, bukan pada sumber asli atau snapshot yang harus tetap utuh. CLI membuat snapshot SQLite tanpa menyalakan HTTP/worker atau menjalankan migrasi; ia dapat melakukan checkpoint WAL pada salinan kerja. Susun salinan kerja menjadi `cbt_aether.db`, `queue/`, dan `soal/`, termasuk file pendamping dengan nama DB yang cocok. Bila image baru memerlukan UID 10001, sesuaikan kepemilikan **salinan kerja/tujuan**, bukan volume sumber.
5. **Jika `soal/` pada rilis lama tidak ada, jangan tebak.** Periksa lokasi soal sebenarnya dan referensi dalam data lama (misalnya tabel `soal_package` dan tautan ujian untuk skema yang memilikinya), serta inventaris penyimpanan lama. Tidak adanya folder atau tabel pada satu lokasi bukan bukti tidak ada paket. Direktori kosong hanya boleh dibuat pada salinan kerja jika sudah dipastikan memang tidak ada paket yang perlu dipertahankan. Bila paket terdaftar tetapi berkas hilang atau lokasi tidak diketahui, hentikan pembaruan. Perlakukan `queue/` yang tidak ada dengan cara yang sama: pastikan tidak ada antrean berkas di lokasi lain, bukan sekadar membuat direktori kosong.
6. **Uji pemulihan lama sebelum migrasi.** Untuk arsip portabel, pakai CLI pemeliharaan baru yang sama untuk `restore-instance` ke folder baru. Untuk snapshot dingin, pulihkan seluruh struktur serta mount lama pada salinan terisolasi. Periksa SQLite, jumlah peserta/hasil, isi antrean, dan keberadaan berkas paket; lalu buka salinan uji dengan **biner/image aplikasi lama persis** untuk memeriksa login, gelombang, paket soal, status pengiriman dan hasil tanpa trafik nyata. CLI yang memverifikasi arsip bukan pengganti uji pemulihan dengan aplikasi lama.
7. **Uji pembaruan pada salinan lain.** Pulihkan lagi dari cadangan pra-migrasi yang terverifikasi, baru jalankan versi baru pada salinan terpisah itu agar migrasi terjadi di sana. Periksa `/api/ready` dan alur lengkap. Untuk pemakaian, pasang hanya satu instans baru ke direktori hasil yang lulus; simpan data dan versi lama sebagai jalur pemulihan. Jika sudah ada kiriman baru, jangan berpindah kembali ke DB lama tanpa rekonsiliasi.

Contoh langkah 4–6 untuk Docker. `tool_image_id` adalah ID image pemeliharaan baru yang sudah diperiksa; `legacy_copy`, `backup_dir`, dan `restore_parent` adalah path absolut terpisah. Pastikan `backup_dir` berada pada disk cadangan yang benar-benar terpasang, dan ketiganya dapat diakses UID 10001 (tujuan harus dapat ditulis). Jangan memakai folder data aktif sebagai salah satu path.

```bash
docker run --rm --network none --user 10001:10001 \
  --mount type=bind,src="$legacy_copy",dst=/work \
  --mount type=bind,src="$backup_dir",dst=/backup \
  --entrypoint /app/server "$tool_image_id" \
  backup-instance --offline --data-dir /work --output /backup/aether-pra-migrasi.tar.gz || exit 1

docker run --rm --network none --user 10001:10001 \
  --mount type=bind,src="$restore_parent",dst=/restore \
  --mount type=bind,src="$backup_dir",dst=/backup,readonly \
  --entrypoint /app/server "$tool_image_id" \
  restore-instance --from /backup/aether-pra-migrasi.tar.gz --data-dir /restore/uji-versi-lama || exit 1
```

Buat checksum arsip dan catat **dua identitas terpisah**: image/biner aplikasi lama yang menghasilkan data dan image/biner pemeliharaan yang menghasilkan arsip. Untuk biner tanpa Docker, jalankan subperintah yang sama dengan path salinan kerja dan path tujuan; jangan jalankan biner tanpa subperintah.

## Cadangan instans utuh

Prosedur rutin ini berlaku jika rilis yang berjalan sudah mendukung `backup-instance`. Untuk rilis lebih lama, ikuti [prosedur pra-migrasi](#pembaruan-pertama-dari-instalasi-lama), bukan menjalankan image lama tanpa subperintah.

`backup` membuat snapshot SQLite saja, aman untuk cadangan DB lebih sering, tetapi **tidak mencadangkan paket soal atau antrean berkas**. `backup-instance` memberi satu arsip yang memuat `cbt_aether.db`, `queue/`, dan `soal/` termasuk folder kosong. Profil/segel/tanda tangan dan kiriman baru yang tersimpan di SQLite ikut tercakup. File env, sertifikat, log, dan scratch tidak disalin. Jangan menyalin DB utama saja saat app aktif. SQLite menyatakan [VACUUM INTO adalah snapshot konsisten untuk DB](https://www.sqlite.org/lang_vacuum.html); konsistensi antar-DB dan folder baru didapat dengan menghentikan penulis.

Di sela ujian, setelah memastikan tidak ada siswa yang masih bekerja, catat hasil/antrean, hentikan aplikasi dan semua pekerja lain yang mengakses direktori. Jaga mode pemeliharaan di proxy agar traffic tidak masuk saat layanan dipindah; bila belum bisa memastikan berhenti, batalkan. **`--offline` adalah konfirmasi dari operator, bukan detektor proses.** WAL yang tertinggal setelah crash bukan alasan untuk menghapusnya. Periksa ruang disk pada sumber, staging, dan tujuan; jangan tunggu hingga volume penuh.

```bash
# /mnt/cadangan harus volume terpisah yang benar-benar sudah terpasang
# dan memiliki direktori privat yang dapat ditulis UID 10001.
mountpoint -q /mnt/cadangan || exit 1
# Catat identitas image dari container aktual, bukan dari tag "terbaru".
cid=$(aether ps --status running -q app) || exit 1
test -n "$cid" || exit 1
image_id=$(docker inspect --type container --format '{{.Image}}' "$cid") || exit 1
revision=$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image_id") || exit 1
case "$revision" in ""|unknown|"<no value>") exit 1;; esac
data_path=$(docker inspect --type container --format '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{.Source}}{{end}}{{end}}' "$cid") || exit 1
test -n "$data_path" || exit 1
aether stop app || exit 1
running=$(aether ps --status running -q app) || exit 1
test -z "$running" || exit 1
stamp=$(date -u +%Y%m%d-%H%M%S)
docker run --rm --network none --user 10001:10001 \
  --mount type=bind,src="$data_path",dst=/app/data \
  --mount type=bind,src=/mnt/cadangan/aether,dst=/backup \
  "$image_id" /app/server backup-instance --offline --data-dir /app/data \
  --output "/backup/aether-$stamp.tar.gz" || exit 1
# Simpan checksum dan ID image bersama arsip. Pastikan folder berizin 0700.
set -o pipefail
(
  umask 077
  cd /mnt/cadangan/aether || exit 1
  printf 'git_revision=%s\nimage_id=%s\n' "$revision" "$image_id"
  sha256sum "aether-$stamp.tar.gz"
) | (umask 077; set -o noclobber; cat > "/mnt/cadangan/aether/aether-$stamp.release.txt") || exit 1
```

Jika ada kegagalan, jangan mengganti atau menghapus cadangan lama. Simpan rilis lama yang dipakai setiap cadangan: catat digest registry bila ada, atau ekspor image lokal dengan `docker image save -o IMAGE-FILE.tar "$image_id"`; verifikasi checksum file image juga. Jangan hapus image sebelum jalur pemulihan diuji. Simpan konfigurasi dan rahasia terenkripsi di luar arsip. Jangan pakai tag bergerak sebagai identitas pemulihan. Jika pemeriksaan lulus dan tidak sedang pindah data, nyalakan instans asli. Arsip mengandung identitas siswa, jawaban dan kredensial ter-hash. Enkripsi di luar aplikasi, kirim salinan ke penyimpanan terpisah yang operatornya berwenang, dan verifikasi checksum setelah transfer. Manifest mendeteksi kerusakan, bukan autentikasi; cocokkan checksum dengan catatan dari sumber yang dipercaya. Simpan beberapa generasi, ukur usia cadangan terakhir dan waktu pemulihan. Buat cadangan utuh sebelum ujian, setelah tiap sesi/hari sesuai kebutuhan, dan sebelum migrasi. Jangan menjadwalkan stop otomatis tanpa memastikan semua ujian sudah selesai.

CLI mengarsipkan paling banyak 100.000 entri dan 16 GiB isi. Jika batas tercapai, jangan abaikan direktori karena ingin hasil cepat. Gunakan snapshot block volume lokal yang dilakukan dalam keadaan layanan berhenti, dokumentasikan seluruh tiga bagian, dan lakukan uji pemulihan. Jangan menjalankan kloning volume atau Litestream sebagai pengganti cadangan semua bagian tanpa prosedur uji. **Litestream DB-only tidak memulihkan paket/antrean berkas.**

## Pulihkan tanpa menimpa instans lama

Periksa checksum arsip dan siapkan ruang disk. Ambil **ID/digest image dan Git commit dari catatan cadangan**. Bila perlu muat image lama dari salinan terverifikasi. Periksa `docker image inspect` dan cocokkan ID/digest sebelum menyentuh data. Untuk cadangan rutin, pemulihan dan uji pertama memakai rilis yang sama. Untuk cadangan pra-migrasi, ekstrak dengan CLI pemeliharaan yang tercatat dan uji dengan rilis aplikasi lama yang tercatat. Migrasi baru harus menjadi tahap terpisah setelah hasil lama berhasil diuji. Perintah ini menolak direktori yang sudah ada. Bila memakai container, direktori induk hasil pemulihan harus bisa ditulis UID 10001 dan cadangan dapat dibaca olehnya.

```bash
# uji di direktori baru, bukan direktori data milik instans lama
docker run --rm --network none --user 10001:10001 \
  --mount type=bind,src=/srv/aether-cbt,dst=/work \
  --mount type=bind,src=/mnt/cadangan/aether,dst=/backup,readonly \
  "$image_id" /app/server restore-instance \
  --from /backup/aether-TIMESTAMP.tar.gz --data-dir /work/recovered-TIMESTAMP
```

Biarkan direktori lama utuh. **Sebelum ada akses peserta**, jalankan gladi pemulihan pada instans terisolasi atas salinan pemulihan (jangan mengarahkan siswa atau mentransmisikan data nyata), pastikan paket bisa dibuka, jawaban selesai hadir tepat sekali, dan antrean pulih. Jika data uji lulus, hentikan produksi dan semua penulis, arahkan `AETHER_DATA_PATH` ke direktori hasil pemulihan, pastikan ID dari `docker image inspect --format '{{.Id}}' "$AETHER_IMAGE"` sama dengan yang lulus gladi (tetapkan tag unik kembali ke ID arsip bila perlu), lalu `aether up -d --no-build --force-recreate --wait`. Periksa kesiapan, akun, dokumen, hasil, dan tautan paket sebelum membuka akses proxy kembali. Bila gagal dan belum ada tulisan baru, kembalikan konfigurasi lama. Bila sudah menerima jawaban baru, jangan beralih balik otomatis atau menggabungkan dua antrean; hentikan dan rekonsiliasi dahulu agar hasil tidak hilang.

Untuk biner Linux + systemd, direktori dan urutan sama. Pakai user layanan khusus, `EnvironmentFile=` privat, `UMask=0077`, `ExecStart=/path/aether-cbt serve --data-dir /srv/aether-cbt/data --host 127.0.0.1 --port 3080`, dan `TimeoutStopSec=45`. Ganti perintah Compose stop dengan `systemctl stop aether-cbt` dan pastikan proses berhenti. Perintah backup/restore adalah subperintah biner yang sama. Gunakan `TRUSTED_PROXIES=127.0.0.1` hanya bila proxy lokal betul-betul merupakan peer.
