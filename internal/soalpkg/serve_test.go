package soalpkg

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePath_RejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"../../etc/passwd", "data/../../../secret", ".."} {
		if _, err := ResolvePath(dir, rel); err != ErrPathTraversal {
			t.Errorf("ResolvePath(%q) = %v, want ErrPathTraversal", rel, err)
		}
	}
}

func TestResolvePath_AcceptsValid(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"index.html", "data/player.js", "data/sub/asset.css"} {
		if _, err := ResolvePath(dir, rel); err != nil {
			t.Errorf("ResolvePath(%q) = %v, want nil", rel, err)
		}
	}
}

func TestServeContent_StreamsAsset(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "player.js"), []byte("PLAYER_JS"), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := ServeContent(&buf, dir, "data/player.js"); err != nil {
		t.Fatalf("ServeContent: %v", err)
	}
	if buf.String() != "PLAYER_JS" {
		t.Errorf("served %q, want PLAYER_JS", buf.String())
	}
}

func TestServeContent_RejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	if err := ServeContent(io.Discard, dir, "../../etc/passwd"); err != ErrPathTraversal {
		t.Errorf("ServeContent traversal: got %v, want ErrPathTraversal", err)
	}
}
