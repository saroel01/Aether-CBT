//go:build linux || windows

package ops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishInstanceDirDoesNotReplaceEmptyDestination(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, "stage")
	dest := filepath.Join(root, "data")
	for _, dir := range []string{stage, dest} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(stage, "verified.db"), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Model the ordinary race: another operator created an empty target
	// after preflight, but before the publisher attempted to rename.
	if err := publishInstanceDir(stage, dest); !errors.Is(err, os.ErrExist) {
		t.Fatalf("publish over concurrently created empty target: got %v, want ErrExist", err)
	}
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) != 0 {
		t.Fatalf("prior destination was modified: %v %v", entries, err)
	}
	b, err := os.ReadFile(filepath.Join(stage, "verified.db"))
	if err != nil || string(b) != "synthetic" {
		t.Fatalf("stage was damaged: %q %v", b, err)
	}
	newDest := filepath.Join(root, "fresh")
	if err := publishInstanceDir(stage, newDest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(newDest, "verified.db")); err != nil || string(b) != "synthetic" {
		t.Fatalf("fresh destination not published: %q %v", b, err)
	}
}
