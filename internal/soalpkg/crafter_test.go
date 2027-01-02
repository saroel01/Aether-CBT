package soalpkg

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/saroel01/aether-cbt/internal/crafter"
	"github.com/saroel01/aether-cbt/internal/ispring"
)

func crafterZIP(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "crafter", "testdata", name+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// repack writes the files of an archive again after edit; a nil result drops the file.
func repack(t *testing.T, raw []byte, edit func(name string, data []byte) (string, []byte)) []byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range r.File {
		in, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(in)
		if err != nil {
			t.Fatal(err)
		}
		name, data := edit(f.Name, data)
		if data == nil {
			continue
		}
		to, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := to.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestStoreCrafterPackages(t *testing.T) {
	for _, name := range []string{"ujian", "slide", "suara", "ujian-nilai", "judul-hasil"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			opts := StoreOptions{TenantSlug: "sekolah", MaxBytes: 64 << 20, MaxFiles: 2000}
			raw := crafterZIP(t, name)
			res, err := Store(bytes.NewReader(raw), base, opts)
			if err != nil {
				t.Fatal(err)
			}
			if !MadeInCrafter(res.EntryPath) || res.AnswerKeyStatus == ispring.AnswerKeyNone || res.AnswerKeyJSON == "" || res.ClientKeyExposure != "server_only" {
				t.Fatalf("%+v", res)
			}
			dir := filepath.Join(base, "sekolah", res.PackageUUID)
			report, err := CheckPackage(dir, nil)
			if err != nil || report.ErrorCount != 0 || report.Source != "crafter" {
				t.Fatalf("%+v %v", report, err)
			}
			doc, err := LoadDocument(dir)
			if err != nil || doc.Drawn() == 0 {
				t.Fatal(doc, err)
			}
			key, err := ispring.ReadKey(res.AnswerKeyJSON)
			if err != nil {
				t.Fatal(err)
			}
			content, err := ReadContent(dir)
			if err != nil || len(content) != len(key.Questions) {
				t.Fatalf("%d questions listed, %d in the key, %v", len(content), len(key.Questions), err)
			}
			// Zipping the folder itself gives one folder around everything.
			again, err := Store(bytes.NewReader(repack(t, raw, func(n string, d []byte) (string, []byte) { return "Ujian/" + n, d })), base, opts)
			if err != nil {
				t.Fatal(err)
			}
			matches, err := ComparePackages(dir, filepath.Join(base, "sekolah", again.PackageUUID))
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range matches {
				if m.Status != QuestionSame {
					t.Errorf("%+v", m)
				}
			}
		})
	}
}

func TestStoreRefusesAChangedCrafterPackage(t *testing.T) {
	raw := crafterZIP(t, "ujian")
	for name, c := range map[string]struct {
		edit func(string, []byte) (string, []byte)
		want error
	}{
		"edited quiz": {func(n string, d []byte) (string, []byte) {
			if n == "quiz.json" {
				d = append(d, ' ')
			}
			return n, d
		}, crafter.ErrDamaged},
		"no manifest": {func(n string, d []byte) (string, []byte) {
			if n == "manifest.json" {
				d = nil
			}
			return n, d
		}, crafter.ErrDamaged},
		"newer rules": {func(n string, d []byte) (string, []byte) {
			if n == "manifest.json" {
				d = bytes.Replace(d, []byte("crafter-1"), []byte("crafter-9"), 1)
			}
			return n, d
		}, crafter.ErrUpdate},
	} {
		base := t.TempDir()
		_, err := Store(bytes.NewReader(repack(t, raw, c.edit)), base, StoreOptions{TenantSlug: "sekolah", MaxBytes: 64 << 20, MaxFiles: 2000})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if left, _ := os.ReadDir(filepath.Join(base, "sekolah")); len(left) != 0 {
			t.Errorf("%s: files left", name)
		}
	}
}
