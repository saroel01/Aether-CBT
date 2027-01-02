//go:build ignore

// Writes PIHAK_KETIGA.txt: the licenses of everything third-party that is compiled into the
// server and the panel. Run it after `npm ci` in web/ and desktop/frontend/, and again when a
// dependency changes. Both release builders run it themselves.
//
//	go run scripts/notices.go
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// The web bundles are built from these packages. The others in package.json only run at build time.
var bundled = []string{
	"web/node_modules/svelte",
	"web/node_modules/@sveltejs/kit",
	"web/node_modules/tailwindcss",
}

var extra = []string{
	"web/static/fonts/crafter/NOTICES.txt",
	"web/static/fonts/geist-OFL.txt",
	"web/static/fonts/noto-sans-math-OFL.txt",
	"web/static/fonts/tanda-tangan-OFL.txt",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "notices error:", err)
		os.Exit(1)
	}
}

func run() error {
	var out bytes.Buffer
	out.WriteString("KOMPONEN PIHAK KETIGA DI AETHER CBT\n\n" +
		"Aether CBT sendiri berlisensi GNU AGPL versi 3, lihat LICENSE. Komponen di bawah ini\n" +
		"tetap memakai lisensinya masing-masing. Dibuat oleh scripts/notices.go.\n")

	modules := map[string]string{}
	builds := []struct{ dir, goos, tags, pkg string }{
		{".", "windows", "", "./cmd/server"},
		{".", "linux", "", "./cmd/server"},
		{"desktop", "windows", "desktop,production", "."},
		{"desktop", "linux", "desktop,production,webkit2_41", "."},
	}
	for _, b := range builds {
		// -e: the embedded frontend does not have to be built for a list of modules.
		cmd := exec.Command("go", "list", "-e", "-deps", "-tags", b.tags, "-f",
			"{{with .Module}}{{if .Version}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", b.pkg)
		cmd.Dir = b.dir
		cmd.Env = append(os.Environ(), "GOARCH=amd64", "GOOS="+b.goos)
		if b.dir == "desktop" && b.goos == "linux" {
			cmd.Env = append(cmd.Env, "CGO_ENABLED=1")
		} else {
			cmd.Env = append(cmd.Env, "CGO_ENABLED=0")
		}
		cmd.Stderr = os.Stderr
		list, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("go list %s for %s: %w", b.pkg, b.goos, err)
		}
		for _, line := range strings.Split(string(list), "\n") {
			part := strings.Split(strings.TrimSpace(line), "\t")
			if len(part) == 3 && part[2] != "" && part[1] != "v0.0.0" {
				modules[part[0]+" "+part[1]] = part[2]
			}
		}
	}
	if len(modules) < 20 {
		return fmt.Errorf("only %d Go modules found", len(modules))
	}
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	modules["Go runtime and standard library"] = strings.TrimSpace(string(goroot))

	for _, dir := range bundled {
		raw, err := os.ReadFile(filepath.Join(filepath.FromSlash(dir), "package.json"))
		if err != nil {
			return fmt.Errorf("%w (run npm ci first)", err)
		}
		var meta struct{ Name, Version string }
		if err := json.Unmarshal(raw, &meta); err != nil {
			return err
		}
		modules[meta.Name+" "+meta.Version] = filepath.FromSlash(dir)
	}

	names := make([]string, 0, len(modules))
	for name := range modules {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		files, err := licenseFiles(modules[name])
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return fmt.Errorf("no license text for %s in %s", name, modules[name])
		}
		if err := section(&out, name, files); err != nil {
			return err
		}
	}
	for _, file := range extra {
		if err := section(&out, file, []string{filepath.FromSlash(file)}); err != nil {
			return err
		}
	}
	return os.WriteFile("PIHAK_KETIGA.txt", out.Bytes(), 0o644)
}

func licenseFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		base, _, _ := strings.Cut(strings.ToLower(e.Name()), ".")
		base, _, _ = strings.Cut(base, "-")
		switch base {
		case "license", "licence", "copying", "notice", "notices", "patents":
			if !e.IsDir() && !strings.HasSuffix(e.Name(), ".go") {
				files = append(files, filepath.Join(dir, e.Name()))
			}
		}
	}
	return files, nil
}

func section(out *bytes.Buffer, name string, files []string) error {
	fmt.Fprintf(out, "\n%s\n%s\n", strings.Repeat("=", 78), name)
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "\n%s\n", strings.TrimSpace(strings.ReplaceAll(string(text), "\r\n", "\n")))
	}
	return nil
}
