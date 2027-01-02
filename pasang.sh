#!/usr/bin/env bash
# Pasang atau perbarui Aether CBT Proctor di Ubuntu 22.04+, Debian 12+, dan turunannya:
#
#   curl -fsSL https://raw.githubusercontent.com/saroel01/Aether-CBT/main/pasang.sh | bash
#
# Pilihan, lewat variabel lingkungan di depan "bash":
#   AETHER_VERSI=2.1.0-rc.1   pasang versi tertentu (bawaan: rilis terbaru)
#   AETHER_SUMBER=/folder     pakai folder atau alamat yang berisi daftar SHA-256 dan paketnya
set -euo pipefail

nama='Aether CBT Proctor'
repo='saroel01/Aether-CBT'
daftar='SHA256SUMS-desktop.txt'
paket='aether-cbt-proctor'

gagal() { printf '\n%s\n' "$1" >&2; exit 1; }

ambil() { # ambil SUMBER NAMA TUJUAN
  if [ -d "$1" ]; then cp -- "$1/$2" "$3"; else curl -fL --retry 3 --progress-bar -o "$3" "$1/$2"; fi
}

# Alamat folder unduhan dari rilis terbaru yang memang berisi instaler.
rilis() {
  if [ -n "${AETHER_SUMBER:-}" ]; then printf '%s' "${AETHER_SUMBER%/}"; return; fi
  if [ -n "${AETHER_VERSI:-}" ]; then printf 'https://github.com/%s/releases/download/v%s' "$repo" "${AETHER_VERSI#v}"; return; fi
  local isi alamat
  isi=$(curl -fsSL --retry 3 "https://api.github.com/repos/$repo/releases?per_page=20") || return 1
  alamat=$(grep -o "https://github.com/$repo/releases/download/[^\"]*/$daftar" <<<"$isi" | sed -n 1p) || return 1
  [ -n "$alamat" ] || return 1
  printf '%s' "${alamat%/*}"
}

main() {
  command -v apt-get >/dev/null || gagal "Skrip ini hanya untuk Ubuntu, Debian, dan turunannya (paket .deb)."
  [ "$(dpkg --print-architecture)" = amd64 ] || gagal "$nama baru tersedia untuk komputer 64-bit Intel atau AMD."
  command -v curl >/dev/null || gagal "Pasang curl dulu: sudo apt install curl"
  local sudo=()
  if [ "$(id -u)" -ne 0 ]; then
    command -v sudo >/dev/null || gagal "Jalankan skrip ini sebagai root."
    sudo=(sudo)
  fi

  local sumber berkas
  sumber=$(rilis) || gagal "Rilis $nama tidak ditemukan. Periksa sambungan internet, atau lihat https://github.com/$repo/releases"
  kerja=$(mktemp -d)
  trap 'rm -rf -- "$kerja"' EXIT
  chmod 755 "$kerja" # apt membaca paket sebagai pengguna _apt

  ambil "$sumber" "$daftar" "$kerja/$daftar" || gagal "Daftar berkas rilis tidak bisa diambil dari $sumber"
  berkas=$(awk '{print $2}' "$kerja/$daftar" | grep -E "^${paket}_[0-9A-Za-z.+~-]+_amd64\.deb$" | sed -n 1p)
  [ -n "$berkas" ] || gagal "Rilis ini belum punya paket .deb."
  echo "Mengunduh $berkas"
  ambil "$sumber" "$berkas" "$kerja/$berkas" || gagal "Paket tidak bisa diunduh. Coba lagi."
  (cd "$kerja" && grep -F "  $berkas" "$daftar" | sha256sum -c --quiet -) ||
    gagal "Unduhan rusak atau tidak utuh, jadi tidak dipasang. Coba lagi."

  echo "Memasang $nama. Kata sandi komputer mungkin diminta."
  "${sudo[@]}" apt-get update -qq || echo "Daftar paket tidak bisa diperbarui. Pemasangan tetap dicoba." >&2
  "${sudo[@]}" env DEBIAN_FRONTEND=noninteractive apt-get install -y --reinstall --allow-downgrades "$kerja/$berkas" ||
    gagal "Pemasangan gagal. Pesan dari apt ada di atas."
  printf '\n%s terpasang. Buka dari menu aplikasi, atau jalankan: %s\nMencopot: sudo apt remove %s\n' "$nama" "$paket" "$paket"
}

main
