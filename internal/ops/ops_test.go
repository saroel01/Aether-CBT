package ops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/saroel01/aether-cbt/internal/db"
)

func TestBackupRestoreAndDoctor(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "sub", "cbt_aether.db")
	queueDir := filepath.Join(tmp, "queue")
	soalDir := filepath.Join(tmp, "soal")

	// db.Connect must auto-create parent directory "sub/".
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("db.Connect failed: %v", err)
	}
	if err := db.RunMigrations(db.DB, ""); err != nil {
		t.Fatalf("RunMigrations failed: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO mapel (tenant_id, nama_mapel, kode_mapel) VALUES (1, 'Fisika', 'FIS')`); err != nil {
		t.Fatalf("seed mapel: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}

	// Backup
	backupPath := filepath.Join(tmp, "backups", "snap.db")
	bRes, err := BackupDatabase(dbPath, backupPath)
	if err != nil {
		t.Fatalf("BackupDatabase failed: %v", err)
	}
	if bRes.SizeBytes == 0 {
		t.Fatal("expected non-empty backup file")
	}

	// Mutate live DB and leave a stale -wal file to verify Restore cleans sidecars.
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if _, err := db.DB.Exec(`DELETE FROM mapel WHERE kode_mapel = 'FIS'`); err != nil {
		t.Fatalf("delete mapel: %v", err)
	}
	_ = db.Close()
	_ = os.WriteFile(dbPath+"-wal", []byte("stale"), 0o644)

	// Restore
	rRes, err := RestoreDatabase(backupPath, dbPath)
	if err != nil {
		t.Fatalf("RestoreDatabase failed: %v", err)
	}
	if rRes.SafetyBackup == "" {
		t.Error("expected safety backup to be created before restore")
	}

	// Verify restored data is intact.
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("reconnect after restore: %v", err)
	}
	var count int
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM mapel WHERE kode_mapel = 'FIS'`).Scan(&count); err != nil {
		t.Fatalf("query restored mapel: %v", err)
	}
	_ = db.Close()
	if count != 1 {
		t.Errorf("restored mapel count = %d, want 1", count)
	}

	// Doctor checks must all pass.
	checks := RunDoctor(dbPath, queueDir, soalDir)
	for _, c := range checks {
		if !c.OK {
			t.Errorf("doctor check %q failed: %s", c.Name, c.Detail)
		}
	}
}
