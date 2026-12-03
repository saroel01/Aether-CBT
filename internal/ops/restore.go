package ops

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
	_ "modernc.org/sqlite"
)

// RestoreResult summarizes a completed cross-OS database restore.
type RestoreResult struct {
	RestoredFrom    string
	TargetPath      string
	SafetyBackup    string
	RemovedSidecars []string
}

// RestoreDatabase safely replaces targetPath with a verified backup from backupPath.
// It verifies the backup first, snapshots the current database if present, removes
// stale -wal/-shm sidecar files, copies the backup atomically via temp file + fsync,
// and re-verifies integrity and WAL mode on the restored database.
//
// Callers must stop any running Aether CBT server before calling RestoreDatabase.
func RestoreDatabase(backupPath, targetPath string) (*RestoreResult, error) {
	if strings.TrimSpace(backupPath) == "" {
		return nil, fmt.Errorf("backup file path is required")
	}
	if strings.TrimSpace(targetPath) == "" {
		return nil, fmt.Errorf("target database path is required")
	}
	if _, err := os.Stat(backupPath); err != nil {
		return nil, fmt.Errorf("backup file not found (%s): %w", backupPath, err)
	}

	// Step 1: Verify the backup before touching the live database.
	if err := VerifySQLiteFile(backupPath); err != nil {
		return nil, fmt.Errorf("backup file is corrupt or invalid: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return nil, fmt.Errorf("create target directory: %w", err)
	}

	res := &RestoreResult{
		RestoredFrom: backupPath,
		TargetPath:   targetPath,
	}

	// Step 2: If an existing database exists, checkpoint WAL and create a pre-restore safety snapshot.
	if _, err := os.Stat(targetPath); err == nil {
		if existingDB, openErr := sql.Open("sqlite", db.DSN(targetPath)); openErr == nil {
			_, _ = existingDB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
			_ = existingDB.Close()
		}
		stamp := time.Now().Format("20060102-150405")
		safetyPath := filepath.Join(filepath.Dir(targetPath), "backups", fmt.Sprintf("pre_restore_%s.db", stamp))
		if bRes, bErr := BackupDatabase(targetPath, safetyPath); bErr == nil {
			res.SafetyBackup = bRes.BackupPath
		}
	}

	// Step 3: Remove stale WAL/SHM sidecar files so SQLite does not replay old WAL frames onto the restored DB.
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := targetPath + suffix
		if _, err := os.Stat(sidecar); err == nil {
			if err := os.Remove(sidecar); err != nil {
				return nil, fmt.Errorf("remove stale sidecar %s (is the server still running?): %w", sidecar, err)
			}
			res.RemovedSidecars = append(res.RemovedSidecars, sidecar)
		}
	}

	// Step 4: Copy backup to a temporary sibling file, fsync, then rename into place.
	tmpPath := targetPath + ".restoring"
	if err := copyFileDurable(backupPath, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("stage restored database: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("replace target database (ensure server is stopped): %w", err)
	}

	// Step 5: Verify the restored file opens cleanly with WAL + FK + integrity_check.
	if err := VerifySQLiteFile(targetPath); err != nil {
		return nil, fmt.Errorf("post-restore verification failed: %w", err)
	}

	return res, nil
}

func copyFileDurable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
