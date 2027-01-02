package handoff

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
)

func samplePackage(t *testing.T) (root, id string) {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"wrapper/Index.html":     "<html><head></head><body>exam</body></html>",
		"wrapper/data/Player.js": "a\x00b\xff", "wrapper/data/z.mp4": "", "wrapper/data-2.png": "image",
	} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	pkg, err := soalpkg.Store(bytes.NewReader(buf.Bytes()), root, soalpkg.StoreOptions{TenantSlug: "school", MaxFiles: 10, MaxBytes: 1024 * 1024})
	if err != nil {
		t.Fatal(err)
	}
	return root, pkg.PackageUUID
}

func TestCaptureAndInstallMedia(t *testing.T) {
	src, id := samplePackage(t)
	media, err := CaptureMedia(src, "school", id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(media)
	if err != nil {
		t.Fatal(err)
	}
	a, ap := device(t)
	b, bp := device(t)
	wire, err := Seal(a, bp, Exam, data)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Open(b, ap, Exam, wire)
	if err != nil {
		t.Fatal(err)
	}
	var received Media
	if err = json.Unmarshal(plain, &received); err != nil {
		t.Fatal(err)
	}
	entry, err := received.File("index.html")
	if err != nil || string(entry) != "<html><head></head><body>exam</body></html>" {
		t.Fatalf("wrong entry: %v", err)
	}
	dst := filepath.Join(t.TempDir(), "soal")
	newid, err := InstallMedia(dst, "school2", &received)
	if err != nil || newid == id || uuid.Validate(newid) != nil {
		t.Fatalf("install: %v", err)
	}
	copied, err := CaptureMedia(dst, "school2", newid)
	if err != nil || media.Digest != copied.Digest || !bytes.Equal(media.Payload, copied.Payload) {
		t.Fatalf("snapshot did not round-trip: %v", err)
	}
	for _, name := range []string{"index.html", "data/Player.js", "data/z.mp4", "data-2.png"} {
		orig, err := os.ReadFile(filepath.Join(src, "school", id, name))
		if err != nil {
			t.Fatal(err)
		}
		actual, err := os.ReadFile(filepath.Join(dst, "school2", newid, name))
		if err != nil || !bytes.Equal(orig, actual) {
			t.Fatalf("asset %s: %v", name, err)
		}
	}
	if err = os.WriteFile(filepath.Join(dst, "school2", newid, "data", "z.mp4"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := CaptureMedia(dst, "school2", newid)
	if err != nil || changed.Digest == media.Digest {
		t.Fatal("missed changed bytes")
	}
	if err := RemoveMedia(dst, "school2", newid); err != nil {
		t.Fatal(err)
	}
	if dirs, err := os.ReadDir(filepath.Join(dst, "school2")); err != nil || len(dirs) != 0 {
		t.Fatal("rollback left files")
	}
}

func TestMediaRejectsTamperTraversalAndInvalidRecords(t *testing.T) {
	root, id := samplePackage(t)
	m, err := CaptureMedia(root, "school", id)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	reject := func(media *Media) {
		t.Helper()
		if got, err := InstallMedia(dst, "school", media); err == nil || got != "" {
			t.Fatal("installed invalid content")
		}
	}
	reject(nil)
	reject(&Media{Digest: m.Digest, Payload: append(bytes.Clone(m.Payload), 0)})
	for _, oldNew := range [][2]string{
		{"index.html", "other.html"}, {"data/z.mp4", "../invalid"}, {"data/z.mp4", "/file/name"},
		{"data/z.mp4", "data\\z.mp4"}, {"data/z.mp4", "data/x:ads"},
		{"data/z.mp4", "data/../z.mp4"}, {"data/z.mp4", "data/CON.x"},
		{"data/z.mp4", "data/Z.mp4."},
	} {
		body := bytes.Replace(m.Payload, []byte(oldNew[0]), []byte(oldNew[1]), 1)
		reject(&Media{Digest: mediaDigest(body), Payload: body})
	}
	for _, body := range [][]byte{nil, m.Payload[:len(m.Payload)-1], append(bytes.Clone(m.Payload), m.Payload...), bytes.Repeat([]byte{0xff}, 64)} {
		reject(&Media{Digest: mediaDigest(body), Payload: body})
	}
	for _, unsafe := range []string{"", ".", "..", "../other", "a/b", "a\\b", "file:stream"} {
		if _, err := InstallMedia(dst, unsafe, m); err == nil {
			t.Fatal("accepted invalid slug")
		}
		if err := RemoveMedia(root, "school", unsafe); err == nil {
			t.Fatal("unsafe cleanup")
		}
	}
	if dirs, err := os.ReadDir(dst); err != nil || len(dirs) != 0 {
		t.Fatal("invalid payload touched disk")
	}
}

func TestMediaRejectsSymlinkAndSizeOverflow(t *testing.T) {
	root, id := samplePackage(t)
	path := filepath.Join(root, "school", id)
	f, err := os.Create(filepath.Join(path, "large"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(MaxMediaBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = CaptureMedia(root, "school", id); !errors.Is(err, soalpkg.ErrTooLarge) {
		t.Fatalf("large file: %v", err)
	}
	if err = os.Remove(f.Name()); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(t.TempDir(), filepath.Join(path, "link")); err != nil {
		t.Skip("symlinks unsupported")
	}
	if _, err = CaptureMedia(root, "school", id); err == nil {
		t.Fatal("accepted link in source")
	}
	if err = os.Symlink(path, filepath.Join(root, "redirect")); err != nil {
		t.Fatal(err)
	}
	if _, err = CaptureMedia(root, "redirect", id); err == nil {
		t.Fatal("followed redirected tenant")
	}
}

func TestMediaRejectsPortabilityConflictsBeforeStaging(t *testing.T) {
	for _, names := range [][]string{{"A.png", "a.png", "index.html"}, {"Assets/a.png", "assets/b.png", "index.html"}, {"a", "a/b", "index.html"}, {"data/a\nb", "index.html"}, {"data/COM1.js", "index.html"}} {
		var raw []byte
		for _, name := range names {
			raw = binary.BigEndian.AppendUint64(raw, uint64(len(name)))
			raw = append(raw, name...)
			raw = binary.BigEndian.AppendUint64(raw, 1)
			raw = append(raw, 'x')
		}
		m := &Media{Digest: mediaDigest(raw), Payload: raw}
		if _, err := m.File("index.html"); err == nil {
			t.Errorf("accepted path conflict %q", names)
		}
	}
}
