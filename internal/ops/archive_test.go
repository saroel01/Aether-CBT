package ops

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/saroel01/aether-cbt/internal/db"
)

func TestBackupAndRestoreArchive(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "data", "cbt_aether.db")
	soalDir := filepath.Join(tmp, "data", "soal")
	if err := os.MkdirAll(filepath.Join(soalDir, "default", "pkg-1"), 0o755); err != nil {
		t.Fatalf("mkdir soal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(soalDir, "default", "pkg-1", "index.html"), []byte("<h1>Soal</h1>"), 0o644); err != nil {
		t.Fatalf("write soal file: %v", err)
	}

	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	if err := db.RunMigrations(db.DB, ""); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO mapel (tenant_id, nama_mapel, kode_mapel) VALUES (1, 'Kimia', 'KIM')`); err != nil {
		t.Fatalf("seed mapel: %v", err)
	}
	_ = db.Close()

	archivePath := filepath.Join(tmp, "backups", "full.tar.gz")
	backupRes, err := BackupArchive(dbPath, soalDir, archivePath, "2.0.0")
	if err != nil {
		t.Fatalf("BackupArchive: %v", err)
	}
	if backupRes.SoalFileCount != 1 {
		t.Fatalf("SoalFileCount = %d, want 1", backupRes.SoalFileCount)
	}
	if backupRes.SizeBytes == 0 {
		t.Fatal("expected non-empty archive")
	}

	// Wipe live DB entry and soal file to verify restore recovers both.
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if _, err := db.DB.Exec(`DELETE FROM mapel WHERE kode_mapel = 'KIM'`); err != nil {
		t.Fatalf("delete mapel: %v", err)
	}
	_ = db.Close()
	_ = os.RemoveAll(soalDir)

	restoreRes, err := RestoreArchive(archivePath, dbPath, soalDir)
	if err != nil {
		t.Fatalf("RestoreArchive: %v", err)
	}
	if restoreRes.SoalFileCount != 1 {
		t.Fatalf("restored SoalFileCount = %d, want 1", restoreRes.SoalFileCount)
	}
	if restoreRes.SafetyBackup == "" {
		t.Error("expected pre-restore safety backup path")
	}

	// Verify restored soal file exists.
	gotHTML, err := os.ReadFile(filepath.Join(soalDir, "default", "pkg-1", "index.html"))
	if err != nil {
		t.Fatalf("read restored soal file: %v", err)
	}
	if string(gotHTML) != "<h1>Soal</h1>" {
		t.Fatalf("restored soal content = %q, want <h1>Soal</h1>", string(gotHTML))
	}

	// Verify restored DB record exists.
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("reconnect post-restore: %v", err)
	}
	var count int
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM mapel WHERE kode_mapel = 'KIM'`).Scan(&count); err != nil {
		t.Fatalf("query restored mapel: %v", err)
	}
	_ = db.Close()
	if count != 1 {
		t.Fatalf("restored mapel count = %d, want 1", count)
	}
}

func TestRestoreArchive_RejectsPathTraversal(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	evilArchive := filepath.Join(tmp, "evil.tar.gz")
	f, err := os.Create(evilArchive)
	if err != nil {
		t.Fatalf("create evil archive: %v", err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	payload := []byte("owned")
	_ = tw.WriteHeader(&tar.Header{
		Name: "../../escape.txt",
		Mode: 0o644,
		Size: int64(len(payload)),
	})
	_, _ = tw.Write(payload)
	_ = tw.Close()
	_ = gw.Close()
	_ = f.Close()

	_, err = RestoreArchive(evilArchive, filepath.Join(tmp, "cbt.db"), filepath.Join(tmp, "soal"))
	if err == nil {
		t.Fatal("expected path traversal archive to be rejected")
	}
}

func TestRestoreArchive_KeepsPreviousSoalWhenSnapshotFails(t *testing.T) {
	dir := t.TempDir()
	dbPath, soal := filepath.Join(dir, "live.db"), filepath.Join(dir, "soal")
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec("CREATE TABLE fixture(id INTEGER); INSERT INTO fixture VALUES(1)"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := BackupDatabase(dbPath, dbPath); err == nil {
		t.Fatal("cannot overwrite source")
	}
	if err := os.MkdirAll(soal, 0700); err != nil {
		t.Fatal(err)
	}
	item := filepath.Join(soal, "item.txt")
	if err := os.WriteFile(item, []byte("archived"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "backup.tar.gz")
	if _, err := BackupArchive(dbPath, soal, archive, "test"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(item, []byte("current"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backups"), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreArchive(archive, dbPath, soal); err == nil {
		t.Fatal("expected failed pre-restore snapshot")
	}
	if data, err := os.ReadFile(item); err != nil || string(data) != "current" {
		t.Fatalf("old soal not restored: %q, %v", data, err)
	}
}

func TestArchiveBackupAndRestoreUseSameEntryLimit(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "cbt_aether.db")
	soal := filepath.Join(tmp, "soal")
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(soal, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxArchiveFiles-2; i++ {
		if err := os.WriteFile(filepath.Join(soal, fmt.Sprintf("asset-%05d", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	atLimit := filepath.Join(tmp, "at-limit.tar.gz")
	if _, err := BackupArchive(dbPath, soal, atLimit, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreArchive(atLimit, filepath.Join(tmp, "restored.db"), filepath.Join(tmp, "restored-soal")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(soal, "one-more"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	overLimit := filepath.Join(tmp, "over-limit.tar.gz")
	if _, err := BackupArchive(dbPath, soal, overLimit, "test"); err == nil {
		t.Fatal("backup reported success for an archive recovery cannot accept")
	}
	if _, err := os.Stat(overLimit); !os.IsNotExist(err) {
		t.Fatalf("invalid backup was published: %v", err)
	}
}

func TestRestoreArchiveRollsBackBothAfterInstallVerificationFailure(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "cbt_aether.db")
	soal := filepath.Join(tmp, "soal")
	path := filepath.Join(soal, "index.html")
	if err := os.Mkdir(soal, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("archived"), 0600); err != nil {
		t.Fatal(err)
	}
	writeDB := func(value string) {
		t.Helper()
		if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB.Exec(`CREATE TABLE IF NOT EXISTS fixture (value TEXT NOT NULL); DELETE FROM fixture; INSERT INTO fixture VALUES(?)`, value); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	readDB := func(p string) string {
		t.Helper()
		conn, err := sql.Open("sqlite", db.DSN(p))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var value string
		if err := conn.QueryRow("SELECT value FROM fixture").Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	writeDB("archived")
	archive := filepath.Join(tmp, "backup.tar.gz")
	if _, err := BackupArchive(dbPath, soal, archive, "test"); err != nil {
		t.Fatal(err)
	}
	writeDB("previous")
	if err := os.WriteFile(path, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	failedVerification := errors.New("forced install verification failure")
	if _, err := restoreArchive(archive, dbPath, soal, func(p string) error {
		if value := readDB(p); value != "archived" {
			t.Fatalf("must verify installed archive, got %q", value)
		}
		return failedVerification
	}); !errors.Is(err, failedVerification) {
		t.Fatalf("expected verification error, got %v", err)
	}
	if got := readDB(dbPath); got != "previous" {
		t.Errorf("expected pre-restore SQLite file, got %q", got)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "previous" {
		t.Errorf("expected pre-restore package, got %q (%v)", b, err)
	}
}

func TestRestoreCompleteArchiveClearsPriorPackageDirectoryEvenWhenEmpty(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "cbt_aether.db")
	soal := filepath.Join(tmp, "soal")
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(tmp, "empty-packages.tar.gz")
	if _, err := BackupArchive(dbPath, soal, archive, "test"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(soal, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(soal, "added-after-backup"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreArchive(archive, dbPath, soal); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(soal)
	if err != nil || len(files) != 0 {
		t.Fatalf("complete archive should restore the empty package directory, got %v (%v)", files, err)
	}
}

func TestArchiveBudgetRejectsOneByteOverLimit(t *testing.T) {
	var budget archiveBudget
	if err := budget.add(maxArchiveTotalBytes - 1); err != nil {
		t.Fatal(err)
	}
	if err := budget.add(1); err != nil {
		t.Fatal(err)
	}
	if err := budget.add(1); err == nil {
		t.Fatal("one byte past the shared budget must be rejected")
	}
}
