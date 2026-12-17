package ops

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxArchiveFiles      = 10000
	maxArchiveTotalBytes = int64(2) << 30 // 2 GiB safety limit against tar bombs
	archiveDBEntryName   = "cbt_aether.db"
	archiveManifestName  = "manifest.json"
	archiveSoalDirPrefix = "soal/"
)

type archiveBudget struct {
	entries int
	bytes   int64
}

func (b *archiveBudget) add(size int64) error {
	if b.entries >= maxArchiveFiles {
		return fmt.Errorf("cadangan melebihi batas %d entri (termasuk basis data dan manifest)", maxArchiveFiles)
	}
	if size < 0 || size > maxArchiveTotalBytes-b.bytes {
		return errors.New("cadangan melebihi batas 2 GiB sebelum kompresi")
	}
	b.entries++
	b.bytes += size
	return nil
}

// ArchiveManifest records metadata embedded inside every .tar.gz backup archive.
type ArchiveManifest struct {
	FormatVersion int    `json:"formatVersion"`
	CreatedAt     string `json:"createdAt"`
	AppVersion    string `json:"appVersion"`
	DatabaseBytes int64  `json:"databaseBytes"`
	SoalFileCount int    `json:"soalFileCount"`
}

// ArchiveBackupResult summarizes a completed .tar.gz backup archive.
type ArchiveBackupResult struct {
	ArchivePath   string `json:"archivePath"`
	SizeBytes     int64  `json:"sizeBytes"`
	DatabaseBytes int64  `json:"databaseBytes"`
	SoalFileCount int    `json:"soalFileCount"`
	CreatedAt     string `json:"createdAt"`
}

// ArchiveRestoreResult summarizes a completed .tar.gz (or .db) restore.
type ArchiveRestoreResult struct {
	RestoredFrom  string `json:"restoredFrom"`
	TargetDB      string `json:"targetDb"`
	TargetSoalDir string `json:"targetSoalDir"`
	SafetyBackup  string `json:"safetyBackup"`
	SoalFileCount int    `json:"soalFileCount"`
}

// BackupArchive packages an atomic verified SQLite snapshot plus the entire soal/ directory
// into a portable .tar.gz archive using pure Go.
func BackupArchive(dbPath, soalDir, outputTarGz, appVersion string) (*ArchiveBackupResult, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, errors.New("source database path is required")
	}
	if strings.TrimSpace(outputTarGz) == "" {
		stamp := time.Now().Format("20060102-150405")
		outputTarGz = filepath.Join(filepath.Dir(dbPath), "backups", fmt.Sprintf("aether-cbt-backup-%s.tar.gz", stamp))
	}
	if err := os.MkdirAll(filepath.Dir(outputTarGz), 0o755); err != nil {
		return nil, fmt.Errorf("create backup directory: %w", err)
	}

	stageDir, err := os.MkdirTemp("", "aether-backup-*")
	if err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	defer os.RemoveAll(stageDir)

	stagedDB := filepath.Join(stageDir, archiveDBEntryName)
	dbBackup, err := BackupDatabase(dbPath, stagedDB)
	if err != nil {
		return nil, fmt.Errorf("snapshot database: %w", err)
	}

	if strings.TrimSpace(soalDir) != "" {
		dir, err := filepath.Abs(soalDir)
		if err != nil {
			return nil, err
		}
		dest, err := filepath.Abs(outputTarGz)
		if err != nil {
			return nil, err
		}
		if ensureWithinBase(dir, dest) == nil {
			return nil, errors.New("simpan cadangan di luar folder soal")
		}
	}
	outFile, err := os.CreateTemp(filepath.Dir(outputTarGz), ".archive-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create temporary archive: %w", err)
	}

	tmpArchive := outFile.Name()
	gw := gzip.NewWriter(outFile)
	tw := tar.NewWriter(gw)

	closeFail := func(wrapErr error) (*ArchiveBackupResult, error) {
		_ = tw.Close()
		_ = gw.Close()
		_ = outFile.Close()
		_ = os.Remove(tmpArchive)
		return nil, wrapErr
	}

	var budget archiveBudget
	if err := writeFileToTar(tw, stagedDB, archiveDBEntryName, &budget); err != nil {
		return closeFail(fmt.Errorf("write database to archive: %w", err))
	}

	soalFileCount := 0
	if strings.TrimSpace(soalDir) != "" {
		info, statErr := os.Lstat(soalDir)
		if statErr == nil && !info.IsDir() {
			return closeFail(errors.New("folder paket soal bukan direktori biasa"))
		}
		if statErr != nil && !os.IsNotExist(statErr) {
			return closeFail(fmt.Errorf("periksa folder paket soal: %w", statErr))
		}
		if statErr == nil {
			walkErr := filepath.WalkDir(soalDir, func(p string, d fs.DirEntry, wErr error) error {
				if wErr != nil {
					return wErr
				}
				if d.IsDir() {
					return nil
				}
				if !d.Type().IsRegular() {
					return fmt.Errorf("berkas paket soal bukan berkas biasa: %s", p)
				}
				rel, err := filepath.Rel(soalDir, p)
				if err != nil {
					return err
				}
				tarName := archiveSoalDirPrefix + filepath.ToSlash(rel)
				if err := writeFileToTar(tw, p, tarName, &budget); err != nil {
					return err
				}
				soalFileCount++
				return nil
			})
			if walkErr != nil {
				return closeFail(fmt.Errorf("archive soal directory: %w", walkErr))
			}
		}
	}

	createdAt := time.Now().Format(time.RFC3339)
	manifest := ArchiveManifest{
		FormatVersion: 1,
		CreatedAt:     createdAt,
		AppVersion:    appVersion,
		DatabaseBytes: dbBackup.SizeBytes,
		SoalFileCount: soalFileCount,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return closeFail(fmt.Errorf("encode manifest: %w", err))
	}
	if err := budget.add(int64(len(manifestBytes))); err != nil {
		return closeFail(err)
	}
	if err := writeBytesToTar(tw, archiveManifestName, manifestBytes); err != nil {
		return closeFail(fmt.Errorf("write manifest: %w", err))
	}

	if err := tw.Close(); err != nil {
		return closeFail(fmt.Errorf("finalize tar: %w", err))
	}
	if err := gw.Close(); err != nil {
		return closeFail(fmt.Errorf("finalize gzip: %w", err))
	}
	if err := outFile.Sync(); err != nil {
		return closeFail(fmt.Errorf("sync archive: %w", err))
	}
	if err := outFile.Close(); err != nil {
		_ = os.Remove(tmpArchive)
		return nil, fmt.Errorf("close archive: %w", err)
	}
	// Use the same archive reader as recovery before publishing.
	// The database snapshot itself has already passed VerifySQLiteFile.
	count, err := extractArchiveSafely(tmpArchive, "")
	if err != nil || count != soalFileCount {
		_ = os.Remove(tmpArchive)
		if err == nil {
			err = errors.New("jumlah berkas soal tidak cocok")
		}
		return nil, fmt.Errorf("cadangan tidak dapat diverifikasi: %w", err)
	}
	if err := os.Rename(tmpArchive, outputTarGz); err != nil {
		_ = os.Remove(tmpArchive)
		return nil, fmt.Errorf("commit archive: %w", err)
	}

	info, err := os.Stat(outputTarGz)
	if err != nil {
		return nil, fmt.Errorf("stat final archive: %w", err)
	}

	return &ArchiveBackupResult{
		ArchivePath:   outputTarGz,
		SizeBytes:     info.Size(),
		DatabaseBytes: dbBackup.SizeBytes,
		SoalFileCount: soalFileCount,
		CreatedAt:     createdAt,
	}, nil
}

// RestoreArchive safely restores either a .tar.gz full backup archive or a standalone .db file.
// Callers must stop any running Aether CBT server before calling RestoreArchive.
func RestoreArchive(archivePath, targetDBPath, targetSoalDir string) (*ArchiveRestoreResult, error) {
	return restoreArchive(archivePath, targetDBPath, targetSoalDir, VerifySQLiteFile)
}

func restoreArchive(archivePath, targetDBPath, targetSoalDir string, verifyInstalled func(string) error) (*ArchiveRestoreResult, error) {
	if strings.TrimSpace(archivePath) == "" {
		return nil, errors.New("backup archive path is required")
	}
	if strings.TrimSpace(targetDBPath) == "" {
		return nil, errors.New("target database path is required")
	}

	// Backward compatibility: allow restoring a direct .db snapshot.
	if strings.HasSuffix(strings.ToLower(archivePath), ".db") {
		dbRes, err := restoreDatabase(archivePath, targetDBPath, verifyInstalled)
		if err != nil {
			return nil, err
		}
		return &ArchiveRestoreResult{
			RestoredFrom:  archivePath,
			TargetDB:      dbRes.TargetPath,
			TargetSoalDir: targetSoalDir,
			SafetyBackup:  dbRes.SafetyBackup,
			SoalFileCount: 0,
		}, nil
	}

	stageDir, err := os.MkdirTemp("", "aether-restore-*")
	if err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	defer os.RemoveAll(stageDir)

	soalCount, err := extractArchiveSafely(archivePath, stageDir)
	if err != nil {
		return nil, err
	}

	stagedDB := filepath.Join(stageDir, archiveDBEntryName)
	info, err := os.Stat(stagedDB)
	if err != nil || info.Size() == 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("archive does not contain %s", archiveDBEntryName)
	}
	if err := VerifySQLiteFile(stagedDB); err != nil {
		return nil, fmt.Errorf("database inside archive is corrupt: %w", err)
	}

	// Complete Desktop archives explicitly describe their package set, even
	// when it is empty. Unknown legacy archives without a manifest must not
	// erase a local package directory just because no package was supplied.
	manifestPath := filepath.Join(stageDir, archiveManifestName)
	hasManifest := false
	if manifestInfo, err := os.Stat(manifestPath); err == nil {
		if !manifestInfo.Mode().IsRegular() || manifestInfo.Size() > 8<<10 {
			return nil, errors.New("manifest cadangan tidak valid")
		}
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			return nil, fmt.Errorf("baca manifest cadangan: %w", err)
		}
		var manifest ArchiveManifest
		if json.Unmarshal(data, &manifest) != nil || manifest.FormatVersion != 1 ||
			manifest.SoalFileCount != soalCount || manifest.DatabaseBytes != info.Size() {
			return nil, errors.New("manifest tidak cocok dengan isi cadangan")
		}
		hasManifest = true
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("periksa manifest cadangan: %w", err)
	}

	// The existing exam files must remain recoverable until the DB is replaced.
	var finish func(bool) error
	if strings.TrimSpace(targetSoalDir) != "" && (soalCount > 0 || hasManifest) {
		stagedSoal := filepath.Join(stageDir, "soal")
		if err := os.MkdirAll(stagedSoal, 0700); err != nil {
			return nil, err
		}
		dst, err := filepath.Abs(targetSoalDir)
		if err != nil {
			return nil, err
		}
		for _, file := range []string{targetDBPath, archivePath} {
			absolute, err := filepath.Abs(file)
			if err != nil {
				return nil, err
			}
			if ensureWithinBase(dst, absolute) == nil {
				return nil, errors.New("folder soal tidak boleh berisi basis data tujuan atau arsip pemulihan")
			}
		}
		finish, err = stageSoal(stagedSoal, dst)
		if err != nil {
			return nil, fmt.Errorf("prepare soal directory: %w", err)
		}
	}
	dbRes, err := restoreDatabase(stagedDB, targetDBPath, verifyInstalled)
	if finish != nil {
		// Keep the pre-restore packages until the installed database passes.
		if finalErr := finish(err == nil); finalErr != nil {
			return nil, errors.Join(err, finalErr)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("restore database from archive: %w", err)
	}

	return &ArchiveRestoreResult{
		RestoredFrom:  archivePath,
		TargetDB:      dbRes.TargetPath,
		TargetSoalDir: targetSoalDir,
		SafetyBackup:  dbRes.SafetyBackup,
		SoalFileCount: soalCount,
	}, nil
}

func extractArchiveSafely(archivePath, stageDir string) (int, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return 0, fmt.Errorf("open archive: %w", err)
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return 0, fmt.Errorf("invalid gzip archive: %w", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	soalCount := 0
	var budget archiveBudget

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("read tar entry: %w", err)
		}

		if err := budget.add(hdr.Size); err != nil {
			return 0, err
		}

		cleanName, err := sanitizeTarEntryPath(hdr.Name)
		if err != nil {
			return 0, err
		}

		if cleanName == instanceManifestName {
			return 0, errors.New("ini arsip instans; gunakan restore-instance")
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if stageDir == "" {
				continue
			}
			destDir := filepath.Join(stageDir, filepath.FromSlash(cleanName))
			if err := ensureWithinBase(stageDir, destDir); err != nil {
				return 0, err
			}
			if err := os.MkdirAll(destDir, 0o755); err != nil {
				return 0, fmt.Errorf("create staged dir: %w", err)
			}
		case tar.TypeReg:
			if strings.HasPrefix(cleanName, archiveSoalDirPrefix) {
				soalCount++
			}
			if stageDir == "" {
				if _, err := io.Copy(io.Discard, tr); err != nil {
					return 0, fmt.Errorf("verify %q: %w", cleanName, err)
				}
				continue
			}
			destPath := filepath.Join(stageDir, filepath.FromSlash(cleanName))
			if err := ensureWithinBase(stageDir, destPath); err != nil {
				return 0, err
			}
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				return 0, fmt.Errorf("create parent dir: %w", err)
			}
			if _, err := writeLimitedFile(destPath, tr, hdr.Size); err != nil {
				return 0, fmt.Errorf("extract %q: %w", cleanName, err)
			}
		default:
			return 0, fmt.Errorf("unsupported tar entry type for %q", hdr.Name)
		}
	}

	// tar stops at two zero blocks; drain bounded padding to force
	// gzip to validate its checksum and reject truncated archives.
	const maxTail = 1 << 20
	if n, err := io.Copy(io.Discard, io.LimitReader(gr, maxTail)); err != nil {
		return 0, fmt.Errorf("verify gzip checksum: %w", err)
	} else if n == maxTail {
		return 0, errors.New("padding akhir arsip melebihi batas")
	}
	return soalCount, nil
}

func sanitizeTarEntryPath(name string) (string, error) {
	if strings.ContainsRune(name, '\x00') || strings.Contains(name, `\`) {
		return "", fmt.Errorf("unsafe archive entry path %q", name)
	}
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("absolute path not allowed in archive: %q", name)
	}
	cleaned := path.Clean(name)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("path traversal detected in archive: %q", name)
	}
	return cleaned, nil
}

func ensureWithinBase(baseDir, candidate string) error {
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil {
		return fmt.Errorf("resolve relative path: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("target path escapes staging directory: %q", candidate)
	}
	return nil
}

func writeLimitedFile(destPath string, r io.Reader, remaining int64) (int64, error) {
	out, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(r, remaining+1))
	if err != nil {
		_ = out.Close()
		return n, err
	}
	if n > remaining {
		_ = out.Close()
		return n, errors.New("archive entry exceeds size limit")
	}
	if err := out.Close(); err != nil {
		return n, err
	}
	return n, nil
}

// stageSoal prepares a sibling directory on the destination volume. Its
// finalizer commits or rolls back; never delete a failed rollback.
func stageSoal(srcDir, dstDir string) (func(bool) error, error) {
	parent := filepath.Dir(dstDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, err
	}
	old, err := os.Lstat(dstDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if old != nil && !old.IsDir() {
		return nil, errors.New("tujuan soal bukan folder biasa")
	}
	stage, err := os.MkdirTemp(parent, ".soal-restore-*")
	if err != nil {
		return nil, err
	}
	next, prior := filepath.Join(stage, "new"), filepath.Join(stage, "previous")
	if err := copyDirRecursive(srcDir, next); err != nil {
		_ = os.RemoveAll(stage)
		return nil, err
	}
	if old != nil {
		if err := os.Rename(dstDir, prior); err != nil {
			_ = os.RemoveAll(stage)
			return nil, err
		}
	}
	rollback := func() error {
		if old != nil {
			if err := os.Rename(prior, dstDir); err != nil {
				return fmt.Errorf("gagal mengembalikan folder soal; salinan tersimpan di %s: %w", prior, err)
			}
		}
		return os.RemoveAll(stage)
	}
	if err := os.Rename(next, dstDir); err != nil {
		return nil, errors.Join(err, rollback())
	}
	return func(commit bool) error {
		if commit {
			_ = os.RemoveAll(stage)
			return nil
		}
		if err := os.Rename(dstDir, next); err != nil {
			return fmt.Errorf("gagal membatalkan pemulihan soal; periksa %s: %w", stage, err)
		}
		return rollback()
	}, nil
}

func copyDirRecursive(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFileDurable(p, target)
	})
}

func writeFileToTar(tw *tar.Writer, srcPath, archiveName string, budget *archiveBudget) error {
	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	if err := budget.add(info.Size()); err != nil {
		return err
	}
	hdr := &tar.Header{
		Name:    archiveName,
		Mode:    0o644,
		Size:    info.Size(),
		ModTime: info.ModTime(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = io.Copy(tw, in)
	return err
}

func writeBytesToTar(tw *tar.Writer, archiveName string, data []byte) error {
	hdr := &tar.Header{
		Name:    archiveName,
		Mode:    0o644,
		Size:    int64(len(data)),
		ModTime: time.Now(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}
