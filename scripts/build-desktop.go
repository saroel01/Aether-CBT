//go:build ignore

// Cross-platform desktop builder & release packager for Aether CBT Proctor (Wails v2).
// Builds web/ (student/teacher/admin portal), stages web/build into internal/webui/dist
// for single-binary `-tags embedweb` embedding, runs `wails build` for Linux
// (`webkit2_41,embedweb`, optional `.deb` package) and/or Windows 10/11
// (`windows/amd64`, `-tags embedweb`, optional `-nsis`), and packages complete distribution
// archives + SHA256SUMS-desktop.txt into release/. The Windows installer and the .deb are also
// released on their own: pasang.ps1 and pasang.sh download them and check them against that file.
//
// Usage:
//
//	go run scripts/build-desktop.go -targets linux,windows -nsis -deb
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// The sample comes from Aether Quiz Crafter. An iSpring export carries iSpring's own player, which
// this project may not pass on.
const (
	sampleQuiz     = "internal/crafter/testdata/ujian.zip"
	sampleQuizName = "contoh-paket-soal.zip"
)

// guides are packed with the same folders as in the repository, so that they find each other.
var guides = []string{
	"docs/USAGE_GUIDE.md",
	"docs/PANDUAN_SETUP_SERVER_DAN_JARINGAN.md",
	"docs/ULANGAN_GURU.md",
	"docs/TRYOUT.md",
	"docs/JADWAL_PENGAWAS.md",
	"docs/DOKUMEN_PENGAWAS.md",
	"docs/penilaian-soal.md",
	"docs/backup-restore.md",
	"docs/LAB_TEST_GUIDE.md",
	"docs/LAB_TEST_CHECKLIST.md",
}

var markdownLink = regexp.MustCompile(`\]\(([^)#\s]+)(#[^)\s]*)?\)`)

// guideText points links to files that are not in the package at the repository instead.
func guideText(guide, version string) ([]byte, error) {
	text, err := os.ReadFile(filepath.FromSlash(guide))
	if err != nil {
		return nil, err
	}
	return markdownLink.ReplaceAllFunc(text, func(link []byte) []byte {
		m := markdownLink.FindSubmatch(link)
		target := string(m[1])
		if strings.Contains(target, ":") {
			return link
		}
		file := path.Join(path.Dir(guide), target)
		if slices.Contains(guides, file) {
			return link
		}
		return []byte(fmt.Sprintf("](https://github.com/saroel01/Aether-CBT/blob/v%s/%s%s)", version, file, m[2]))
	}), nil
}

func main() {
	version := flag.String("version", "2.1.0-rc.1", "Desktop release version string")
	targetsFlag := flag.String("targets", "linux,windows", "Comma-separated desktop targets: linux,windows")
	withNSIS := flag.Bool("nsis", true, "Build Windows NSIS installer when building windows target")
	withDeb := flag.Bool("deb", true, "Build Debian/Ubuntu .deb package when building linux target")
	withPackage := flag.Bool("package", true, "Package release archives & SHA256SUMS-desktop.txt into -out dir")
	outDir := flag.String("out", "release", "Output directory for packaged release archives")
	skipWeb := flag.Bool("skip-web", false, "Skip `npm run build` in web/ (use existing web/build)")
	flag.Parse()

	if !*skipWeb {
		fmt.Println("[1/4] Building Aether CBT web portal (web/)...")
		cmd := exec.Command("npm", "run", "build")
		cmd.Dir = "web"
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fatalf("web build failed: %v", err)
		}
	}

	if _, err := os.Stat(filepath.Join("web", "build", "index.html")); err != nil {
		fatalf("web/build/index.html missing: %v", err)
	}

	stageDir := filepath.Join("internal", "webui", "dist")
	fmt.Println("[2/4] Staging web/build into internal/webui/dist...")
	_ = os.RemoveAll(stageDir)
	if err := copyDir(filepath.Join("web", "build"), stageDir); err != nil {
		fatalf("stage web assets: %v", err)
	}
	defer func() {
		_ = os.RemoveAll(stageDir)
	}()

	wailsBin := "wails"
	if home, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(home, "go", "bin", "wails")
		if _, statErr := os.Stat(candidate); statErr == nil {
			wailsBin = candidate
		}
	}

	if err := checkVersion(*version); err != nil {
		fatalf("%v", err)
	}
	notices := exec.Command("go", "run", "scripts/notices.go")
	notices.Stdout = os.Stdout
	notices.Stderr = os.Stderr
	if err := notices.Run(); err != nil {
		fatalf("collect third-party licenses: %v", err)
	}

	ldflags := fmt.Sprintf("-X main.AppVersion=%s", *version)

	var builtLinux, builtWindows bool
	fmt.Println("[3/4] Building Wails v2 desktop binaries...")
	for _, raw := range strings.Split(*targetsFlag, ",") {
		target := strings.ToLower(strings.TrimSpace(raw))
		switch target {
		case "":
			continue
		case "linux":
			fmt.Printf("  -> linux/%s (tags: webkit2_41,embedweb, deb=%v)\n", runtime.GOARCH, *withDeb)
			runWails(wailsBin, []string{"build", "-tags", "webkit2_41,embedweb", "-ldflags", ldflags}, nil)
			if *withDeb {
				buildDebPackage(*version, runtime.GOARCH)
			}
			builtLinux = true
		case "windows":
			args := []string{"build", "-platform", "windows/amd64", "-tags", "embedweb", "-ldflags", ldflags}
			if *withNSIS {
				args = append(args, "-nsis")
			}
			fmt.Printf("  -> windows/amd64 (tags: embedweb, nsis=%v)\n", *withNSIS)
			runWails(wailsBin, args, []string{"GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0"})
			builtWindows = true
		default:
			fatalf("unknown target %q (supported: linux, windows)", target)
		}
	}

	if !*withPackage {
		fmt.Println("Desktop build complete! Artifacts in desktop/build/bin/")
		return
	}

	fmt.Printf("[4/4] Packaging desktop release bundles into %s/...\n", *outDir)
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatalf("create out dir %s: %v", *outDir, err)
	}

	if _, err := os.Stat(sampleQuiz); err != nil {
		fatalf("sample question package missing: %v", err)
	}

	var releaseArtifacts []string

	if builtWindows {
		winZip := filepath.Join(*outDir, fmt.Sprintf("aether-cbt-proctor-%s-windows-amd64.zip", *version))
		if err := packageDesktopZip(winZip, "aether-cbt-proctor-windows-amd64", *version, "windows", *withNSIS, false); err != nil {
			fatalf("package windows zip: %v", err)
		}
		fmt.Printf("  -> Packaged %s\n", winZip)
		releaseArtifacts = append(releaseArtifacts, winZip)
		if *withNSIS {
			installer := filepath.Join(*outDir, installerName(*version))
			if err := copyFile(filepath.Join("desktop", "build", "bin", nsisOutput), installer, 0o644); err != nil {
				fatalf("copy the installer into %s: %v", *outDir, err)
			}
			fmt.Printf("  -> Packaged %s\n", installer)
			releaseArtifacts = append(releaseArtifacts, installer)
		}
	}

	if builtLinux {
		debArch := debianArch(runtime.GOARCH)
		linuxZip := filepath.Join(*outDir, fmt.Sprintf("aether-cbt-proctor-%s-linux-%s.zip", *version, debArch))
		if err := packageDesktopZip(linuxZip, fmt.Sprintf("aether-cbt-proctor-linux-%s", debArch), *version, "linux", false, *withDeb); err != nil {
			fatalf("package linux zip: %v", err)
		}
		fmt.Printf("  -> Packaged %s\n", linuxZip)
		releaseArtifacts = append(releaseArtifacts, linuxZip)

		if *withDeb {
			debName := fmt.Sprintf("aether-cbt-proctor_%s_%s.deb", *version, debArch)
			debSrc := filepath.Join("desktop", "build", "bin", debName)
			debDst := filepath.Join(*outDir, debName)
			if err := copyFile(debSrc, debDst, 0o644); err != nil {
				fatalf("copy .deb into %s: %v", *outDir, err)
			}
			fmt.Printf("  -> Packaged %s\n", debDst)
			releaseArtifacts = append(releaseArtifacts, debDst)
		}
	}

	var sumLines []string
	for _, artifact := range releaseArtifacts {
		sum, err := fileSHA256(artifact)
		if err != nil {
			fatalf("sha256 %s: %v", artifact, err)
		}
		sumLines = append(sumLines, fmt.Sprintf("%s  %s", sum, filepath.Base(artifact)))
	}
	sumPath := filepath.Join(*outDir, "SHA256SUMS-desktop.txt")
	if err := os.WriteFile(sumPath, []byte(strings.Join(sumLines, "\n")+"\n"), 0o644); err != nil {
		fatalf("write %s: %v", sumPath, err)
	}
	fmt.Printf("  -> Wrote %s\n", sumPath)
	fmt.Printf("Desktop release complete! Artifacts in %s/\n", *outDir)
}

const nsisOutput = "Aether CBT Proctor-amd64-installer.exe"

func installerName(version string) string {
	return fmt.Sprintf("aether-cbt-proctor-%s-windows-amd64-instaler.exe", version)
}

// checkVersion keeps the number Windows shows, which comes from wails.json, equal to -version.
func checkVersion(version string) error {
	raw, err := os.ReadFile(filepath.Join("desktop", "wails.json"))
	if err != nil {
		return err
	}
	var cfg struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	if number, _, _ := strings.Cut(version, "-"); number != cfg.Info.ProductVersion {
		return fmt.Errorf("version %s does not match productVersion %s in desktop/wails.json", version, cfg.Info.ProductVersion)
	}
	return nil
}

func debianArch(goarch string) string {
	if goarch == "386" {
		return "i386"
	}
	return goarch
}

func buildDebPackage(version, goarch string) {
	dpkgDeb, err := exec.LookPath("dpkg-deb")
	if err != nil {
		fatalf("dpkg-deb not found in PATH (install dpkg or pass -deb=false): %v", err)
	}

	debArch := debianArch(goarch)
	binSrc := filepath.Join("desktop", "build", "bin", "aether-cbt-proctor")
	iconSrc := filepath.Join("desktop", "build", "appicon.png")
	binInfo, err := os.Stat(binSrc)
	if err != nil {
		fatalf("linux binary missing for .deb packaging (%s): %v", binSrc, err)
	}

	stageRoot, err := os.MkdirTemp("", "aether-cbt-deb-*")
	if err != nil {
		fatalf("create temp deb staging dir: %v", err)
	}
	defer os.RemoveAll(stageRoot)
	if err := os.Chmod(stageRoot, 0o755); err != nil {
		fatalf("chmod deb staging dir: %v", err)
	}

	dirs := []string{
		filepath.Join(stageRoot, "DEBIAN"),
		filepath.Join(stageRoot, "usr", "bin"),
		filepath.Join(stageRoot, "usr", "share", "applications"),
		filepath.Join(stageRoot, "usr", "share", "icons", "hicolor", "512x512", "apps"),
		filepath.Join(stageRoot, "usr", "share", "doc", "aether-cbt-proctor"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			fatalf("mkdir %s: %v", d, err)
		}
	}

	if err := copyFile(binSrc, filepath.Join(stageRoot, "usr", "bin", "aether-cbt-proctor"), 0o755); err != nil {
		fatalf("copy binary into deb: %v", err)
	}
	if _, statErr := os.Stat(iconSrc); statErr == nil {
		if err := copyFile(iconSrc, filepath.Join(stageRoot, "usr", "share", "icons", "hicolor", "512x512", "apps", "aether-cbt-proctor.png"), 0o644); err != nil {
			fatalf("copy icon into deb: %v", err)
		}
	}

	license, err := os.ReadFile("LICENSE")
	if err != nil {
		fatalf("read the license: %v", err)
	}
	docDir := filepath.Join(stageRoot, "usr", "share", "doc", "aether-cbt-proctor")
	copyright := "Aether CBT\nCopyright (C) 2026-2027 Syahrul Hamdi\n" +
		"Source: https://github.com/saroel01/Aether-CBT\nLicense: AGPL-3.0\n" +
		"Third-party components: PIHAK_KETIGA.txt in this folder.\n\n" + string(license)
	if err := os.WriteFile(filepath.Join(docDir, "copyright"), []byte(copyright), 0o644); err != nil {
		fatalf("write copyright: %v", err)
	}
	if err := copyFile("PIHAK_KETIGA.txt", filepath.Join(docDir, "PIHAK_KETIGA.txt"), 0o644); err != nil {
		fatalf("copy third-party licenses into deb: %v", err)
	}

	installedKB := (binInfo.Size() + 1023) / 1024
	control := fmt.Sprintf(`Package: aether-cbt-proctor
Version: %s
Section: education
Priority: optional
Architecture: %s
Maintainer: Aether CBT <support@aethercbt.local>
Depends: libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0
Recommends: pkexec | policykit-1, network-manager
Installed-Size: %d
Description: Panel Proktor Desktop Aether CBT
 Aplikasi desktop native untuk mengendalikan server ujian lokal Aether CBT,
 konfigurasi jaringan LAN, firewall, IP statis, diagnostik, dan backup/restore.
`, strings.Replace(version, "-", "~", 1), debArch, installedKB) // 2.1.0~rc.1 sorts before 2.1.0

	if err := os.WriteFile(filepath.Join(stageRoot, "DEBIAN", "control"), []byte(control), 0o644); err != nil {
		fatalf("write DEBIAN/control: %v", err)
	}

	desktopEntry := `[Desktop Entry]
Type=Application
Version=1.0
Name=Aether CBT Proctor
GenericName=Panel Proktor Ujian
Comment=Panel kontrol server lokal dan jaringan LAN untuk Aether CBT
Exec=/usr/bin/aether-cbt-proctor
Icon=aether-cbt-proctor
Terminal=false
Categories=Education;Network;Utility;
StartupWMClass=aether-cbt-proctor
`
	if err := os.WriteFile(filepath.Join(stageRoot, "usr", "share", "applications", "aether-cbt-proctor.desktop"), []byte(desktopEntry), 0o644); err != nil {
		fatalf("write desktop entry: %v", err)
	}

	postScript := `#!/bin/sh
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor || true
fi
exit 0
`
	for _, hook := range []string{"postinst", "postrm"} {
		if err := os.WriteFile(filepath.Join(stageRoot, "DEBIAN", hook), []byte(postScript), 0o755); err != nil {
			fatalf("write DEBIAN/%s: %v", hook, err)
		}
	}

	debOut := filepath.Join("desktop", "build", "bin", fmt.Sprintf("aether-cbt-proctor_%s_%s.deb", version, debArch))
	cmd := exec.Command(dpkgDeb, "--build", "--root-owner-group", stageRoot, debOut)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fatalf("dpkg-deb build failed: %v", err)
	}
	fmt.Printf("  -> Built Debian package: %s\n", debOut)
}

func packageDesktopZip(dstZip, rootFolder, version, targetOS string, includeNSIS, includeDeb bool) error {
	out, err := os.Create(dstZip)
	if err != nil {
		return err
	}
	defer out.Close()

	zw := zip.NewWriter(out)
	addPath := func(srcPath, relName string, mode os.FileMode) error {
		return addFileToZip(zw, srcPath, rootFolder+"/"+relName, mode)
	}
	addBytes := func(data []byte, relName string, mode os.FileMode) error {
		return addBytesToZip(zw, data, rootFolder+"/"+relName, mode)
	}

	if targetOS == "windows" {
		if err := addPath(filepath.Join("desktop", "build", "bin", "aether-cbt-proctor.exe"), "aether-cbt-proctor.exe", 0o755); err != nil {
			zw.Close()
			return err
		}
		if includeNSIS {
			if err := addPath(filepath.Join("desktop", "build", "bin", nsisOutput), installerName(version), 0o755); err != nil {
				zw.Close()
				return err
			}
		}
		if err := addBytes([]byte(renderWindowsReadme(version)), "BACA_DULU.txt", 0o644); err != nil {
			zw.Close()
			return err
		}
	} else {
		debArch := debianArch(runtime.GOARCH)
		if includeDeb {
			debName := fmt.Sprintf("aether-cbt-proctor_%s_%s.deb", version, debArch)
			if err := addPath(filepath.Join("desktop", "build", "bin", debName), debName, 0o644); err != nil {
				zw.Close()
				return err
			}
		}
		if err := addPath(filepath.Join("desktop", "build", "bin", "aether-cbt-proctor"), "aether-cbt-proctor", 0o755); err != nil {
			zw.Close()
			return err
		}
		if err := addBytes([]byte(renderLinuxReadme(version, debArch)), "BACA_DULU.txt", 0o644); err != nil {
			zw.Close()
			return err
		}
	}

	for _, name := range []string{"LICENSE", "PIHAK_KETIGA.txt"} {
		if err := addPath(name, name, 0o644); err != nil {
			zw.Close()
			return err
		}
	}
	if err := addPath(sampleQuiz, sampleQuizName, 0o644); err != nil {
		zw.Close()
		return err
	}
	if err := addBytes([]byte(sampleStudentsCSV()), "contoh-peserta.csv", 0o644); err != nil {
		zw.Close()
		return err
	}

	for _, guide := range guides {
		text, err := guideText(guide, version)
		if err == nil {
			err = addBytes(text, "panduan/"+guide, 0o644)
		}
		if err != nil {
			zw.Close()
			return err
		}
	}

	return zw.Close()
}

func renderWindowsReadme(version string) string {
	return strings.ReplaceAll(fmt.Sprintf(`====================================================================
     AETHER CBT PROCTOR %s — PAKET UJI COBA WINDOWS (AMD64)
====================================================================

ISI PAKET:
1. %s
   -> Installer Windows 10/11 (disarankan; otomatis cek WebView2).
2. aether-cbt-proctor.exe
   -> Versi portable (langsung klik dua kali tanpa instalasi).
3. contoh-paket-soal.zip
   -> Contoh paket dari Aether Quiz Crafter: 17 soal dari semua tipe, siap
      diunggah di Halaman admin. Isinya sengaja beragam (teks panjang,
      gambar, suara) untuk mencoba tampilan, bukan soal ujian sekolah.
4. contoh-peserta.csv
   -> Contoh berkas CSV peserta siap impor (buat kelas "X IPA 1" &
      ruang "Ruang A" terlebih dahulu).
5. panduan/
   -> Panduan admin, guru, dan siswa, ulangan harian, tryout, jaringan,
      cadangan, dan daftar uji coba. Buka dengan Notepad.
6. LICENSE dan PIHAK_KETIGA.txt
   -> Aether CBT berlisensi GNU AGPL versi 3. Komponen pihak ketiga tetap
      memakai lisensinya masing-masing.
      Kode sumber: https://github.com/saroel01/Aether-CBT

LANGKAH CEPAT MEMULAI (TERMASUK SETEL PASSWORD ADMIN):
1. Jalankan aplikasi "Aether CBT Proctor".
   (Jika muncul peringatan Windows SmartScreen, klik "More info" ->
   "Run anyway" karena biner uji coba belum di-code-sign.)
2. Buka "Data dan akun" -> bagian "Akun admin": isi nama pengguna
   (misal: admin), nama lengkap, dan kata sandi baru minimal 8 karakter,
   lalu tekan "Buat akun".
   (Langkah ini tidak memerlukan file .env atau terminal.)
3. Buka "Beranda" -> tekan "Nyalakan server".
4. Pindai kode QR di Beranda dengan satu HP di Wi-Fi yang sama. Jika HP
   tidak bisa membuka alamatnya, buka "Bantuan teknis" -> tekan
   "Izinkan", lalu pilih "Ya" saat Windows bertanya. Pemasang (installer)
   sudah membuat izin ini sendiri.
5. Tekan "Halaman admin" (atau buka http://localhost:3000/admin),
   masuk dengan akun admin dari langkah 2, lalu ikuti 7 langkah panduan
   di Dasbor hingga kartu Siap Ujian muncul.

MEMPERBARUI DARI VERSI LAMA (DATA LAMA TETAP IKUT):
1. Di aplikasi lama, buka "Pemeliharaan" -> "Buat backup lengkap" dan
   simpan berkasnya ke flashdisk. Kalau perlu kembali ke versi lama,
   pulihkan dari berkas itu. Jangan membuka data yang sudah diperbarui
   dengan versi lama.
2. Hentikan server, lalu tutup aplikasinya.
3. Jalankan installer yang baru.
   Versi lama tidak perlu dicopot dulu.
4. Buka aplikasinya dan tekan "Nyalakan server". Data lama disesuaikan
   sendiri saat server pertama kali menyala.
5. Akun ruang pengawas yang lama diganti akun guru. Buat akunnya di
   Halaman admin -> "Jadwal pengawas" -> "Akun guru".

CATATAN DATA:
- Konfigurasi & database tersimpan otomatis di folder AppData user
  (%%AppData%%\AetherCBT\). Anda dapat mengganti lokasi folder data
  kapan saja melalui menu "Pengaturan".
====================================================================
`, version, installerName(version)), "\n", "\r\n")
}

func renderLinuxReadme(version, debArch string) string {
	return fmt.Sprintf(`====================================================================
      AETHER CBT PROCTOR %s — PAKET UJI COBA LINUX (%s)
====================================================================

ISI PAKET:
1. aether-cbt-proctor_%s_%s.deb
   -> Paket installer Debian/Ubuntu (disarankan; memasang pintasan
      menu aplikasi, ikon, dan mengecek dependensi GTK/WebKitGTK).
2. aether-cbt-proctor
   -> Versi portable tanpa instalasi (Ubuntu 24.04+ / Debian 13+).
3. contoh-paket-soal.zip
   -> Contoh paket dari Aether Quiz Crafter: 17 soal dari semua tipe, siap
      diunggah di Halaman admin. Isinya sengaja beragam (teks panjang,
      gambar, suara) untuk mencoba tampilan, bukan soal ujian sekolah.
4. contoh-peserta.csv
   -> Contoh berkas CSV peserta siap impor (buat kelas "X IPA 1" &
      ruang "Ruang A" terlebih dahulu).
5. panduan/
   -> Panduan admin, guru, dan siswa, ulangan harian, tryout, jaringan,
      cadangan, dan daftar uji coba. Buka dengan editor teks.
6. LICENSE dan PIHAK_KETIGA.txt
   -> Aether CBT berlisensi GNU AGPL versi 3. Komponen pihak ketiga tetap
      memakai lisensinya masing-masing.
      Kode sumber: https://github.com/saroel01/Aether-CBT

CARA INSTALASI (.deb — DISARANKAN):
  sudo apt install ./aether-cbt-proctor_%s_%s.deb
  # Lalu buka "Aether CBT Proctor" dari menu aplikasi atau jalankan:
  aether-cbt-proctor

ATAU JALANKAN VERSI PORTABLE:
  chmod +x ./aether-cbt-proctor
  ./aether-cbt-proctor

LANGKAH CEPAT MEMULAI (TERMASUK SETEL PASSWORD ADMIN):
1. Buka aplikasi "Aether CBT Proctor".
2. Buka "Data dan akun" -> bagian "Akun admin": isi nama pengguna
   (misal: admin), nama lengkap, dan kata sandi baru minimal 8 karakter,
   lalu tekan "Buat akun".
3. Buka "Beranda" -> tekan "Nyalakan server".
4. Pindai kode QR di Beranda dengan satu HP di Wi-Fi yang sama. Jika HP
   tidak bisa membuka alamatnya, buka "Bantuan teknis" -> tekan
   "Izinkan" dan masukkan kata sandi komputer.
5. Tekan "Halaman admin" (http://localhost:3000/admin), masuk
   dengan akun admin dari langkah 2, lalu ikuti 7 langkah di Dasbor.

MEMPERBARUI DARI VERSI LAMA (DATA LAMA TETAP IKUT):
1. Di aplikasi lama, buka "Pemeliharaan" -> "Buat backup lengkap" dan
   simpan berkasnya ke flashdisk. Kalau perlu kembali ke versi lama,
   pulihkan dari berkas itu. Jangan membuka data yang sudah diperbarui
   dengan versi lama.
2. Hentikan server, lalu tutup aplikasinya.
3. Pasang berkas .deb yang baru dengan perintah di atas.
   Versi lama tidak perlu dicopot dulu.
4. Buka aplikasinya dan tekan "Nyalakan server". Data lama disesuaikan
   sendiri saat server pertama kali menyala.
5. Akun ruang pengawas yang lama diganti akun guru. Buat akunnya di
   Halaman admin -> "Jadwal pengawas" -> "Akun guru".

CATATAN DATA:
- Konfigurasi & database tersimpan otomatis di ~/.config/AetherCBT/.
  Anda dapat mengubah lokasi folder data melalui menu "Pengaturan".
====================================================================
`, version, strings.ToUpper(debArch), version, debArch, version, debArch)
}

func sampleStudentsCSV() string {
	return "\xef\xbb\xbf" +
		"no_id,nama_peserta,kelas,ruang,jenis_kelamin,password\r\n" +
		"2026001,Ahmad Fauzi,X IPA 1,Ruang A,L,UjiCoba#01\r\n" +
		"2026002,Siti Nurhaliza,X IPA 1,Ruang A,P,UjiCoba#02\r\n" +
		"2026003,Budi Santoso,X IPA 1,Ruang A,L,UjiCoba#03\r\n" +
		"2026004,Dewi Lestari,X IPA 1,Ruang A,P,UjiCoba#04\r\n" +
		"2026005,Rizki Ramadhan,X IPA 1,Ruang A,L,UjiCoba#05\r\n"
}

func zipDirFlat(srcDir, dstZip string) error {
	out, err := os.Create(dstZip)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	err = filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		return addFileToZip(zw, path, filepath.ToSlash(rel), 0o644)
	})
	if err != nil {
		zw.Close()
		return err
	}
	return zw.Close()
}

func addFileToZip(zw *zip.Writer, srcPath, archiveName string, mode os.FileMode) error {
	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = archiveName
	hdr.Method = zip.Deflate
	hdr.SetMode(mode)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = io.Copy(w, in)
	return err
}

func addBytesToZip(zw *zip.Writer, data []byte, archiveName string, mode os.FileMode) error {
	hdr := &zip.FileHeader{
		Name:     archiveName,
		Method:   zip.Deflate,
		Modified: time.Now(),
	}
	hdr.SetMode(mode)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func runWails(bin string, args []string, extraEnv []string) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = "desktop"
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fatalf("wails %s failed: %v", strings.Join(args, " "), err)
	}
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		targetPath := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(targetPath, 0o755)
		}
		return copyFile(path, targetPath, 0o644)
	})
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "build-desktop error: "+format+"\n", args...)
	os.Exit(1)
}
