//go:build linux

package sysops

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestKeepAwakeStartsOnceAndReleases(t *testing.T) {
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	script := "#!/bin/sh\necho x >> '" + started + "'\nexec cat\n"
	if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	var k KeepAwake
	for range 3 {
		if err := k.Set(true); err != nil {
			t.Fatal(err)
		}
	}
	exited := k.exited
	deadline := time.Now().Add(5 * time.Second)
	for {
		if raw, _ := os.ReadFile(started); len(raw) > 0 {
			if string(raw) != "x\n" {
				t.Fatalf("helper started more than once: %q", raw)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("helper never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := k.Set(false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	default:
		t.Fatal("helper still running after release")
	}
}
