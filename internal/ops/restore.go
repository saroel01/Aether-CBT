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
	source, err := os.Stat(backupPath)
	if err != nil {
		return nil, fmt.Errorf("backup file not found (%s): %w", backupPath, err)
	}

	if !source.Mode().IsRegular() || source.Size() == 0 {
		return nil, fmt.Errorf("berkas cadangan kosong atau tidak valid")
	}
	if dest, err := os.Stat(targetPath); err == nil && os.SameFile(source, dest) {
		return nil, fmt.Errorf("sumber pemulihan tidak boleh sama dengan basis data tujuan")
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
		existingDB, err := sql.Open("sqlite", db.DSN(targetPath))
		if err != nil {
			return nil, fmt.Errorf("open existing database: %w", err)
		}
		var busy, frames, checkpointed int
		err = existingDB.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &checkpointed)
		_ = existingDB.Close()
		if err != nil {
			return nil, fmt.Errorf("checkpoint before restore: %w", err)
		}
		if busy != 0 || frames != checkpointed {
			return nil, fmt.Errorf("basis data masih digunakan; hentikan server sebelum pemulihan")
		}
		stamp := time.Now().Format("20060102-150405.000000000")
		safetyPath := filepath.Join(filepath.Dir(targetPath), "backups", fmt.Sprintf("pre_restore_%s.db", stamp))
		bRes, err := BackupDatabase(targetPath, safetyPath)
		if err != nil {
			return nil, fmt.Errorf("pemulihan dibatalkan karena salinan pengaman gagal dibuat: %w", err)
		}
		res.SafetyBackup = bRes.BackupPath
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("stat target database: %w", err)
	}

	// Prepare and validate on the destination volume before touching live sidecars.
	stage, err := os.MkdirTemp(filepath.Dir(targetPath), ".db-restore-*")
	if err != nil {
		return nil, fmt.Errorf("prepare restore: %w", err)
	}
	defer os.RemoveAll(stage)
	tmpPath := filepath.Join(stage, "verified.db")
	if err := copyFileDurable(backupPath, tmpPath); err != nil {
		return nil, fmt.Errorf("stage restored database: %w", err)
	}
	if err := VerifySQLiteFile(tmpPath); err != nil {
		return nil, fmt.Errorf("verify staged database: %w", err)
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

	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("replace target database (ensure server is stopped): %w", err)
	}

	// Step 5: Verify the restored file opens cleanly with WAL + FK + integrity_check.
	if err := VerifySQLiteFile(targetPath); err != nil {
		return res, fmt.Errorf("post-restore verification failed: %w", err)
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
