package ops

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
	_ "modernc.org/sqlite"
)

// BackupResult summarizes a verified SQLite backup.
type BackupResult struct {
	SourcePath string
	BackupPath string
	SizeBytes  int64
}

// BackupDatabase creates an atomic, verified SQLite snapshot using VACUUM INTO
// and validates both PRAGMA integrity_check and PRAGMA foreign_key_check.
// Works identically on Windows, Linux, and macOS without external sqlite3 binaries.
func BackupDatabase(sourcePath, outputPath string) (*BackupResult, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return nil, fmt.Errorf("source database path is required")
	}
	source, err := os.Stat(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("source database not accessible (%s): %w", sourcePath, err)
	}

	if strings.TrimSpace(outputPath) == "" {
		stamp := time.Now().Format("20060102-150405")
		outputPath = filepath.Join(filepath.Dir(sourcePath), "backups", fmt.Sprintf("cbt_aether_%s.db", stamp))
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return nil, fmt.Errorf("create backup directory: %w", err)
	}

	if dest, err := os.Stat(outputPath); err == nil && os.SameFile(source, dest) {
		return nil, fmt.Errorf("tujuan cadangan tidak boleh sama dengan basis data sumber")
	}
	// Never remove the previous backup until the staged replacement is verified.
	stage, err := os.MkdirTemp(filepath.Dir(outputPath), ".snapshot-*")
	if err != nil {
		return nil, fmt.Errorf("prepare backup: %w", err)
	}
	defer os.RemoveAll(stage)
	staged := filepath.Join(stage, "snapshot.db")

	srcDB, err := sql.Open("sqlite", db.DSN(sourcePath))
	if err != nil {
		return nil, fmt.Errorf("open source database: %w", err)
	}
	defer srcDB.Close()

	// Flush WAL into the main DB file before snapshotting (best-effort if readers exist).
	_, _ = srcDB.Exec(`PRAGMA wal_checkpoint(PASSIVE)`)

	escaped := strings.ReplaceAll(filepath.ToSlash(staged), "'", "''")
	if _, err := srcDB.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		return nil, fmt.Errorf("VACUUM INTO %s: %w", outputPath, err)
	}

	if err := VerifySQLiteFile(staged); err != nil {
		return nil, fmt.Errorf("backup verification failed: %w", err)
	}

	if err := os.Rename(staged, outputPath); err != nil {
		return nil, fmt.Errorf("commit verified backup: %w", err)
	}
	info, err := os.Stat(outputPath)
	if err != nil {
		return nil, fmt.Errorf("stat backup file: %w", err)
	}

	return &BackupResult{
		SourcePath: sourcePath,
		BackupPath: outputPath,
		SizeBytes:  info.Size(),
	}, nil
}

// VerifySQLiteFile checks PRAGMA integrity_check and PRAGMA foreign_key_check
// on the given SQLite database file.
func VerifySQLiteFile(dbPath string) error {
	checkDB, err := sql.Open("sqlite", db.DSN(dbPath))
	if err != nil {
		return fmt.Errorf("open %s: %w", dbPath, err)
	}
	defer checkDB.Close()

	var integrity string
	if err := checkDB.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return fmt.Errorf("integrity_check query: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(integrity), "ok") {
		return fmt.Errorf("integrity_check failed: %s", integrity)
	}

	rows, err := checkDB.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("foreign_key_check query: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		return fmt.Errorf("foreign_key_check reported constraint violations")
	}
	return rows.Err()
}
