package ops

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstanceBackupColdRestoreRoundTrip(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "original")
	for _, d := range []string{"soal/tenant/simulated", "queue/pending", "queue/retry", "queue/failed"} {
		if err := os.MkdirAll(filepath.Join(source, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	const quiz = "test exam HTML"
	const spool = "{\"token\":\"synthetic pending submission\"}"
	for name, value := range map[string]string{"soal/tenant/simulated/index.html": quiz, "queue/pending/synthetic.json": spool, "queue/retry/synthetic-retry.json": "retry", "queue/failed/synthetic-final.json": "failed"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(source, archiveDBEntryName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("PRAGMA journal_mode=WAL; CREATE TABLE exam_answer(value TEXT); INSERT INTO exam_answer VALUES('simulated completed answer')"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "test-instance.tar.gz")
	if _, err = BackupInstance(source, archive, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err = BackupInstance(source, archive, "test"); err == nil {
		t.Fatal("existing backup overwritten")
	}
	if _, err = BackupInstance(source, filepath.Join(source, "inside.tar.gz"), "test"); err == nil {
		t.Fatal("backup inside live data")
	}
	if _, err = RestoreInstance(archive, source); err == nil {
		t.Fatal("existing instance overwritten")
	}
	tmp := filepath.Join(root, "restored")
	if _, err = RestoreInstance(archive, tmp); err != nil {
		t.Fatal(err)
	}
	db, err = sql.Open("sqlite", filepath.Join(tmp, archiveDBEntryName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	if err = db.QueryRow("SELECT value FROM exam_answer").Scan(&got); err != nil || got != "simulated completed answer" {
		t.Fatalf("%q %v", got, err)
	}
	for name, value := range map[string]string{"soal/tenant/simulated/index.html": quiz, "queue/pending/synthetic.json": spool, "queue/retry/synthetic-retry.json": "retry", "queue/failed/synthetic-final.json": "failed"} {
		data, err := os.ReadFile(filepath.Join(tmp, name))
		if err != nil || string(data) != value {
			t.Fatalf("%s %s %v", name, data, err)
		}
	}
	original, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	truncated := filepath.Join(root, "truncated.tar.gz")
	if err = os.WriteFile(truncated, original[:len(original)-6], 0600); err != nil {
		t.Fatal(err)
	}
	failed := filepath.Join(root, "failed")
	if _, err = RestoreInstance(truncated, failed); err == nil {
		t.Fatal("truncated backup accepted")
	}
	if _, err = os.Stat(failed); !os.IsNotExist(err) {
		t.Fatal("partial restore exposed")
	}
}

func TestInstanceBackupFailsOnUnavailableSources(t *testing.T) {
	root := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(root, archiveDBEntryName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE fixture(a TEXT)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err = BackupInstance(root, filepath.Join(t.TempDir(), "backup.tar.gz"), "test"); err == nil || !strings.Contains(err.Error(), "queue") {
		t.Fatalf("missing queue should be reported, got %v", err)
	}
}
