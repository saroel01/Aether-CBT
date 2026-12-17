package ops

import (
	"database/sql"
	"errors"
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
	return restoreDatabase(backupPath, targetPath, VerifySQLiteFile)
}

func restoreDatabase(backupPath, targetPath string, verifyInstalled func(string) error) (*RestoreResult, error) {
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

	// Checkpointed sidecars belong to the pre-restore database, not the staged one.
	if res.RemovedSidecars, err = removeDatabaseSidecars(targetPath); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return nil, fmt.Errorf("replace target database (ensure server is stopped): %w", err)
	}

	if err := verifyInstalled(targetPath); err != nil {
		verifyErr := fmt.Errorf("post-restore verification failed: %w", err)
		if rollbackErr := rollbackDatabase(targetPath, res.SafetyBackup, stage); rollbackErr != nil {
			return res, errors.Join(verifyErr, fmt.Errorf("basis data lama belum pulih; salinan pengaman: %q: %w", res.SafetyBackup, rollbackErr))
		}
		return res, verifyErr
	}

	return res, nil
}

func removeDatabaseSidecars(target string) ([]string, error) {
	var removed []string
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := target + suffix
		if err := os.Remove(sidecar); err == nil {
			removed = append(removed, sidecar)
		} else if !os.IsNotExist(err) {
			return removed, fmt.Errorf("remove stale sidecar %s (is the server still running?): %w", sidecar, err)
		}
	}
	return removed, nil
}

func rollbackDatabase(target, backup, stage string) error {
	if backup == "" {
		if _, err := removeDatabaseSidecars(target); err != nil {
			return err
		}
		return os.Remove(target) // The destination did not exist before restore.
	}
	replacement := filepath.Join(stage, "rollback.db")
	if err := copyFileDurable(backup, replacement); err != nil {
		return err
	}
	if err := VerifySQLiteFile(replacement); err != nil {
		return err
	}
	if _, err := removeDatabaseSidecars(target); err != nil {
		return err
	}
	if err := os.Rename(replacement, target); err != nil {
		return err
	}
	return VerifySQLiteFile(target)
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
