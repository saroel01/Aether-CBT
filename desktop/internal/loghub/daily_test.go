package loghub

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDailyFileKeepsNotes(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a", "logs")
	daily := NewDaily(func() string { return dir })
	t.Cleanup(daily.Close)
	hub := New(2)
	hub.KeepDaily(daily)

	for i := range 5 {
		hub.Add("info", "server", fmt.Sprintf("catatan\nke-%d", i))
	}
	hub.Clear()
	raw, err := os.ReadFile(daily.Path(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(raw)), "\n"); len(lines) != 5 || !strings.HasSuffix(lines[4], "[info] server: catatan ke-4") {
		t.Fatalf("daily file holds %q", raw)
	}

	// The data folder moved.
	dir = filepath.Join(root, "b", "logs")
	hub.Add("warn", "server", "pindah")
	if raw, err := os.ReadFile(daily.Path(time.Now())); err != nil || !strings.Contains(string(raw), "pindah") {
		t.Fatalf("new folder: %q %v", raw, err)
	}

	// A folder that cannot be made must not disturb the panel.
	blocked := filepath.Join(root, "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(blocked, "logs")
	hub.Add("info", "server", "tetap tampil")
	if got := hub.List(); len(got) == 0 || got[len(got)-1].Message != "tetap tampil" {
		t.Fatalf("note lost: %+v", got)
	}
}

func TestDailyFilesArePrunedAndLimited(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "milik-sekolah.log")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	daily := NewDaily(func() string { return dir })
	t.Cleanup(daily.Close)
	day := time.Date(2026, 1, 1, 8, 0, 0, 0, time.Local)
	for i := range dailyKeep + 5 {
		daily.write(Entry{Message: "x"}, day.AddDate(0, 0, i))
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != dailyKeep+1 {
		t.Fatalf("%d files left, want %d", len(entries), dailyKeep+1)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("removed a file it did not make")
	}

	last := day.AddDate(0, 0, dailyKeep+4)
	daily.size = dailyMaxBytes
	before, _ := os.ReadFile(daily.Path(last))
	daily.write(Entry{Message: "terlalu banyak"}, last)
	if after, _ := os.ReadFile(daily.Path(last)); string(after) != string(before) {
		t.Fatal("the daily limit was passed")
	}
}
