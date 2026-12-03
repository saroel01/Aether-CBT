//go:build ignore

// Cross-platform desktop builder for Aether CBT Proctor (Wails v2).
// Builds web/ (student/supervisor/admin portal), stages web/build into internal/webui/dist
// for single-binary `-tags embedweb` embedding, and runs `wails build` for Linux
// (`webkit2_41,embedweb`, optional `.deb` package) and/or Windows 10/11
// (`windows/amd64`, `-tags embedweb`, optional `-nsis`).
//
// Usage:
//
//	go run scripts/build-desktop.go -targets linux,windows -nsis -deb
package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func main() {
	version := flag.String("version", "2.0.0", "Desktop release version string")
	targetsFlag := flag.String("targets", "linux,windows", "Comma-separated desktop targets: linux,windows")
	withNSIS := flag.Bool("nsis", true, "Build Windows NSIS installer when building windows target")
	withDeb := flag.Bool("deb", true, "Build Debian/Ubuntu .deb package when building linux target")
	skipWeb := flag.Bool("skip-web", false, "Skip `npm run build` in web/ (use existing web/build)")
	flag.Parse()

	if !*skipWeb {
		fmt.Println("[1/3] Building Aether CBT web portal (web/)...")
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
	fmt.Println("[2/3] Staging web/build into internal/webui/dist...")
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

	ldflags := fmt.Sprintf("-X main.AppVersion=%s", *version)

	fmt.Println("[3/3] Building Wails v2 desktop binaries...")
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
		case "windows":
			args := []string{"build", "-platform", "windows/amd64", "-tags", "embedweb", "-ldflags", ldflags}
			if *withNSIS {
				args = append(args, "-nsis")
			}
			fmt.Printf("  -> windows/amd64 (tags: embedweb, nsis=%v)\n", *withNSIS)
			runWails(wailsBin, args, []string{"GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0"})
		default:
			fatalf("unknown target %q (supported: linux, windows)", target)
		}
	}

	fmt.Println("Desktop build complete! Artifacts in desktop/build/bin/")
}

func buildDebPackage(version, goarch string) {
	dpkgDeb, err := exec.LookPath("dpkg-deb")
	if err != nil {
		fatalf("dpkg-deb not found in PATH (install dpkg or pass -deb=false): %v", err)
	}

	debArch := goarch
	if debArch == "386" {
		debArch = "i386"
	}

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
`, version, debArch, installedKB)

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
