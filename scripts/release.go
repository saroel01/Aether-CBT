//go:build ignore

// Cross-platform release builder for Aether CBT.
// Builds the SvelteKit static frontend once, embeds it into internal/webui/dist,
// and cross-compiles standalone single-binary executables for Windows and Linux
// (amd64 and arm64) without requiring PowerShell, bash, or CGO.
//
// Usage:
//
//	go run scripts/release.go
//	go run scripts/release.go -version 2.0.0 -targets linux/amd64,windows/amd64
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type target struct {
	goos   string
	goarch string
}

var defaultTargets = []target{
	{"windows", "amd64"},
	{"linux", "amd64"},
	{"linux", "arm64"},
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "release error: %v\n", err)
		os.Exit(1)
	}
}

var releaseVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?(\+[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$`)

func run() error {
	version := flag.String("version", "2.1.0-rc.1", "Release version string")
	outDir := flag.String("out", "release", "Output directory for release archives")
	targetList := flag.String("targets", "", "Comma-separated GOOS/GOARCH list (default: windows/amd64,linux/amd64,linux/arm64)")
	skipWeb := flag.Bool("skip-web", false, "Skip `npm run build` in web/ (use existing web/build)")
	flag.Parse()
	if flag.NArg() != 0 || !releaseVersion.MatchString(*version) {
		return fmt.Errorf("expected a semantic version such as 2.0.0 or 2.0.0-rc.1 and no positional arguments")
	}

	targets := defaultTargets
	if strings.TrimSpace(*targetList) != "" {
		targets = nil
		seen := map[target]bool{}
		for _, item := range strings.Split(*targetList, ",") {
			parts := strings.Split(strings.TrimSpace(item), "/")
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				return fmt.Errorf("invalid target %q (expected GOOS/GOARCH)", item)
			}
			t := target{goos: parts[0], goarch: parts[1]}
			if t != (target{"windows", "amd64"}) && t != (target{"windows", "arm64"}) &&
				t != (target{"linux", "amd64"}) && t != (target{"linux", "arm64"}) {
				return fmt.Errorf("unsupported target %q", item)
			}
			if seen[t] {
				return fmt.Errorf("duplicate target %q", item)
			}
			seen[t] = true
			targets = append(targets, t)
		}
	}

	if !*skipWeb {
		fmt.Println("[1/4] Building SvelteKit frontend...")
		cmd := exec.Command("npm", "run", "build")
		cmd.Dir = "web"
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("frontend build failed: %v", err)
		}
	}

	if _, err := os.Stat(filepath.Join("web", "build", "index.html")); err != nil {
		return fmt.Errorf("web/build/index.html missing: %v", err)
	}

	notices := exec.Command("go", "run", "scripts/notices.go")
	notices.Stdout = os.Stdout
	notices.Stderr = os.Stderr
	if err := notices.Run(); err != nil {
		return fmt.Errorf("collect third-party licenses: %w", err)
	}

	// Stage web/build into internal/webui/dist for //go:embed.
	stageDir := filepath.Join("internal", "webui", "dist")
	fmt.Println("[2/4] Staging embedded frontend assets...")
	if err := os.Mkdir(stageDir, 0o755); err != nil {
		return fmt.Errorf("reserve embed directory %s (existing files are left intact): %w", stageDir, err)
	}
	defer os.RemoveAll(stageDir)
	if err := copyDir(filepath.Join("web", "build"), stageDir); err != nil {
		return fmt.Errorf("stage web assets: %v", err)
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return fmt.Errorf("create out dir: %v", err)
	}

	workDir, err := os.MkdirTemp(*outDir, ".aether-release-")
	if err != nil {
		return fmt.Errorf("create release workspace: %w", err)
	}
	defer os.RemoveAll(workDir)

	fmt.Printf("[3/4] Cross-compiling single-binary releases (%d targets)...\n", len(targets))
	var checksumLines, archiveNames []string
	ldflags := fmt.Sprintf("-s -w -X main.AppVersion=%s", *version)

	for _, t := range targets {
		binName := "aether-cbt"
		if t.goos == "windows" {
			binName += ".exe"
		}
		tmpBin := filepath.Join(workDir, fmt.Sprintf(".tmp-%s-%s-%s", t.goos, t.goarch, binName))
		buildCmd := exec.Command("go", "build", "-tags", "embedweb", "-ldflags", ldflags, "-o", tmpBin, "./cmd/server")
		buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t.goos, "GOARCH="+t.goarch)
		buildCmd.Stdout = os.Stdout
		buildCmd.Stderr = os.Stderr
		fmt.Printf("  -> %s/%s\n", t.goos, t.goarch)
		if err := buildCmd.Run(); err != nil {
			return fmt.Errorf("build %s/%s failed: %v", t.goos, t.goarch, err)
		}

		archiveBase := fmt.Sprintf("aether-cbt-%s-%s-%s", *version, t.goos, t.goarch)
		var archivePath string
		if t.goos == "windows" {
			archivePath = filepath.Join(workDir, archiveBase+".zip")
			if err := packageZip(archivePath, tmpBin, binName); err != nil {
				return fmt.Errorf("zip %s: %v", archivePath, err)
			}
		} else {
			archivePath = filepath.Join(workDir, archiveBase+".tar.gz")
			if err := packageTarGz(archivePath, tmpBin, binName); err != nil {
				return fmt.Errorf("tar.gz %s: %v", archivePath, err)
			}
		}
		_ = os.Remove(tmpBin)

		sum, err := fileSHA256(archivePath)
		if err != nil {
			return fmt.Errorf("checksum %s: %v", archivePath, err)
		}
		name := filepath.Base(archivePath)
		archiveNames = append(archiveNames, name)
		checksumLines = append(checksumLines, fmt.Sprintf("%s  %s", sum, name))
	}

	fmt.Println("[4/4] Writing SHA256SUMS.txt...")
	sumFile := filepath.Join(workDir, "SHA256SUMS.txt")
	if err := os.WriteFile(sumFile, []byte(strings.Join(checksumLines, "\n")+"\n"), 0o644); err != nil {
		return fmt.Errorf("write checksums: %v", err)
	}
	for _, name := range append(archiveNames, "SHA256SUMS.txt") {
		if err := os.Rename(filepath.Join(workDir, name), filepath.Join(*outDir, name)); err != nil {
			return fmt.Errorf("publish %s: %w", name, err)
		}
	}
	fmt.Printf("Release complete! Artifacts in %s/\n", *outDir)
	return nil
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
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func serverReadme(program, copyEnv string) string {
	return fmt.Sprintf(`AETHER CBT: SERVER TANPA PANEL

Untuk komputer yang dikelola lewat baris perintah. Untuk komputer server
di sekolah, pakai Aether CBT Proctor.

1. Jalankan: %[2]s
2. Buka berkas .env, lalu isi JWT_SECRET (acak, minimal 32 huruf) dan
   SETUP_ADMIN_PASSWORD (minimal 8 huruf).
3. Jalankan: %[1]s serve
4. Buka http://localhost:3000/admin dan masuk sebagai admin.

Memperbarui: buat cadangan dengan "%[1]s backup", hentikan server, ganti
programnya, lalu jalankan lagi. Folder data dan .env tetap dipakai.
`, program, copyEnv)
}

func packageZip(dstZip, binPath, binName string) error {
	out, err := os.Create(dstZip)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	if err := addFileToZip(zw, binPath, binName); err != nil {
		zw.Close()
		return err
	}
	w, err := zw.Create("BACA_DULU.txt")
	if err == nil {
		_, err = io.WriteString(w, strings.ReplaceAll(serverReadme(`aether-cbt.exe`, "copy .env.example .env"), "\n", "\r\n"))
	}
	if err != nil {
		zw.Close()
		return err
	}
	if _, err := os.Stat(".env.example"); err == nil {
		_ = addFileToZip(zw, ".env.example", ".env.example")
	}
	for _, name := range []string{"LICENSE", "PIHAK_KETIGA.txt"} {
		if err := addFileToZip(zw, name, name); err != nil {
			zw.Close()
			return err
		}
	}
	return zw.Close()
}

func addFileToZip(zw *zip.Writer, srcPath, archiveName string) error {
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

func packageTarGz(dstTar, binPath, binName string) error {
	out, err := os.Create(dstTar)
	if err != nil {
		return err
	}
	defer out.Close()
	gw := gzip.NewWriter(out)
	tw := tar.NewWriter(gw)
	if err := addFileToTar(tw, binPath, binName, 0o755); err != nil {
		tw.Close()
		gw.Close()
		return err
	}
	readme := serverReadme("./aether-cbt", "cp .env.example .env")
	err = tw.WriteHeader(&tar.Header{Name: "BACA_DULU.txt", Mode: 0o644, Size: int64(len(readme)), ModTime: time.Now()})
	if err == nil {
		_, err = io.WriteString(tw, readme)
	}
	if err != nil {
		tw.Close()
		gw.Close()
		return err
	}
	if _, err := os.Stat(".env.example"); err == nil {
		_ = addFileToTar(tw, ".env.example", ".env.example", 0o644)
	}
	for _, name := range []string{"LICENSE", "PIHAK_KETIGA.txt"} {
		if err := addFileToTar(tw, name, name, 0o644); err != nil {
			tw.Close()
			gw.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		gw.Close()
		return err
	}
	return gw.Close()
}

func addFileToTar(tw *tar.Writer, srcPath, archiveName string, mode int64) error {
	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	hdr := &tar.Header{
		Name:    archiveName,
		Mode:    mode,
		Size:    info.Size(),
		ModTime: info.ModTime(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = io.Copy(tw, in)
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
