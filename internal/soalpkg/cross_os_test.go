package soalpkg

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestStore_UnwrapsMacOSAndWindowsSingleFolderArchive(t *testing.T) {
	baseDir := t.TempDir()
	zipBytes := buildZip(t, map[string]string{
		"Ujian_Biologi/index.html":       versionedIndexHTML,
		"Ujian_Biologi/data/player.js":   "console.log('ok');",
		"__MACOSX/Ujian_Biologi/._index": "appledouble",
		"Ujian_Biologi/.DS_Store":        "finder-meta",
		"Ujian_Biologi/data/._player.js": "appledouble",
	})

	res, err := Store(bytes.NewReader(zipBytes), baseDir, defaultOpts("default"))
	if err != nil {
		t.Fatalf("Store wrapped macOS/Windows ZIP failed: %v", err)
	}
	if res.EntryPath != "index.html" {
		t.Errorf("EntryPath = %q, want index.html", res.EntryPath)
	}
	if res.IspringVersion == nil || *res.IspringVersion != "11.9.0.4" {
		t.Errorf("IspringVersion = %v, want 11.9.0.4", res.IspringVersion)
	}

	extracted := filepath.Join(baseDir, "default", res.PackageUUID)
	if _, err := os.Stat(filepath.Join(extracted, "index.html")); err != nil {
		t.Fatalf("unwrapped index.html missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(extracted, "data", "player.js")); err != nil {
		t.Fatalf("unwrapped data/player.js missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(extracted, ".DS_Store")); err == nil {
		t.Error(".DS_Store should have been ignored during extraction")
	}
}

func TestServeContent_CaseInsensitiveFallbackOnLinux(t *testing.T) {
	pkgDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pkgDir, "Data", "Images"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := "PNGDATA"
	if err := os.WriteFile(filepath.Join(pkgDir, "Data", "Images", "Slide01.PNG"), []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := ServeContent(&buf, pkgDir, "data/images/slide01.png"); err != nil {
		t.Fatalf("case-insensitive ServeContent failed: %v", err)
	}
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}
