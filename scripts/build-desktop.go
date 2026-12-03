//go:build ignore

// Cross-platform desktop builder for Aether CBT Proctor (Wails v2).
// Builds web/ (student/supervisor/admin portal), stages web/build into internal/webui/dist
// for single-binary `-tags embedweb` embedding, and runs `wails build` for Linux
// (`webkit2_41,embedweb`) and/or Windows 10/11 (`windows/amd64`, `-tags embedweb`, optional `-nsis`).
//
// Usage:
//
//	go run scripts/build-desktop.go -targets linux,windows -nsis
package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	targetsFlag := flag.String("targets", "linux,windows", "Comma-separated desktop targets: linux,windows")
	withNSIS := flag.Bool("nsis", true, "Build Windows NSIS installer when building windows target")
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

	fmt.Println("[3/3] Building Wails v2 desktop binaries...")
	for _, raw := range strings.Split(*targetsFlag, ",") {
		target := strings.ToLower(strings.TrimSpace(raw))
		switch target {
		case "":
			continue
		case "linux":
			fmt.Println("  -> linux/amd64 (tags: webkit2_41,embedweb)")
			runWails(wailsBin, []string{"build", "-tags", "webkit2_41,embedweb"}, nil)
		case "windows":
			args := []string{"build", "-platform", "windows/amd64", "-tags", "embedweb"}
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

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "build-desktop error: "+format+"\n", args...)
	os.Exit(1)
}
