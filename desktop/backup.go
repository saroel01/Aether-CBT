package main

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/saroel01/aether-cbt/desktop/internal/settings"
	"github.com/saroel01/aether-cbt/internal/ops"
)

const (
	autoBackupDays     = 7
	autoBackupFirst    = 20 * time.Second
	autoBackupInterval = 10 * time.Minute
	backupCopyInterval = 30 * time.Second
)

// autoBackupName matches only files this panel wrote, so pruning never touches anything else.
var autoBackupName = regexp.MustCompile(`^cadangan-otomatis-(\d{8}-\d{6})\.tar\.gz$`)

// States of the second backup folder, as the panel shows them.
const (
	copyOff     = ""        // no second folder chosen
	copyOK      = "ok"      // the newest backup is there
	copyWaiting = "waiting" // not tried yet
	copyMissing = "missing" // the folder is gone, usually because the drive is unplugged
	copyFailed  = "failed"
)

// dataMark tells whether the exam data changed, without opening the database.
type dataMark struct {
	size    int64
	changed time.Time
	journal uint32 // checksum of the file SQLite writes to first
}

// readDataMark also returns when the data last changed. The journal is compared by content,
// because Windows updates the time of an open file only now and then.
func readDataMark(dbPath string) (mark dataMark, last time.Time, ok bool) {
	info, err := os.Stat(dbPath)
	if err != nil {
		return dataMark{}, time.Time{}, false
	}
	mark = dataMark{size: info.Size(), changed: info.ModTime()}
	last = mark.changed
	journal, err := os.Open(dbPath + "-wal")
	if err != nil {
		return mark, last, true
	}
	defer journal.Close()
	sum := crc32.NewIEEE()
	if n, err := io.Copy(sum, journal); err != nil || n == 0 {
		return mark, last, true // an empty file only means that the database is open
	}
	mark.journal = sum.Sum32()
	if info, err := journal.Stat(); err == nil && info.ModTime().After(last) {
		last = info.ModTime()
	}
	return mark, last, true
}

func (a *App) autoBackupDir() string {
	dbPath, _, _ := a.storagePaths()
	return filepath.Join(filepath.Dir(dbPath), "backups", "otomatis")
}

func (a *App) runAutoBackups(ctx context.Context) {
	backup, copying := time.NewTimer(autoBackupFirst), time.NewTicker(backupCopyInterval)
	defer backup.Stop()
	defer copying.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.stopTicker:
			return
		case <-backup.C:
			a.autoBackup(time.Now())
			backup.Reset(autoBackupInterval)
		case <-copying.C:
			a.copyNewestBackup() // the drive may have been plugged in just now
		}
	}
}

// autoBackup makes a backup when the data changed and no other device is using the exam.
// It holds only backupMu, so the server can start and stop while a backup is running.
func (a *App) autoBackup(now time.Time) {
	a.backupMu.Lock()
	defer a.backupMu.Unlock()

	dbPath, _, soalDir := a.storagePaths()
	dir := a.autoBackupDir()
	mark, last, ok := readDataMark(dbPath)
	if !ok || !a.changedSinceBackup(dbPath, mark, last, dir, now) {
		return
	}
	if a.engine.IsRunning() && othersConnected(a.engine.LANDevices(), ops.LANIPv4Addresses()) {
		return
	}

	path, err := a.writeAutoBackup(dbPath, soalDir, dir, now)
	if err != nil {
		if !a.autoBackupFailed.Swap(true) {
			a.logs.Add("error", "backup", fmt.Sprintf("Cadangan otomatis gagal: %v", err))
		}
		return
	}
	// Making a backup moves the journal into the database, which is not a change of the data.
	if after, _, ok := readDataMark(dbPath); ok && after.journal == mark.journal {
		mark = after
	}
	a.backedUpDB, a.backedUp, a.newestBackup = dbPath, mark, path
	a.autoBackupFailed.Store(false)
	a.logs.Add("info", "backup", "Cadangan otomatis selesai.")
	a.pruneAutoBackups(dir, path)
	a.copyNewestLocked()
}

// changedSinceBackup compares with the backup made in this session, or with the newest file
// after the panel was opened again. A clock that was turned back counts as a change.
func (a *App) changedSinceBackup(dbPath string, mark dataMark, last time.Time, dir string, now time.Time) bool {
	if a.backedUpDB == dbPath {
		return mark != a.backedUp
	}
	backups := listAutoBackups(dir)
	if len(backups) == 0 {
		return true
	}
	newest := backups[len(backups)-1].at
	if info, err := os.Stat(backups[len(backups)-1].path); err == nil && info.ModTime().After(newest) {
		newest = info.ModTime() // when it was finished
	}
	return last.After(newest) || newest.After(now)
}

func (a *App) writeAutoBackup(dbPath, soalDir, dir string, now time.Time) (string, error) {
	if free, total, err := ops.DiskSpace(dir); err == nil && total > 0 && free < lowDiskBytes {
		return "", fmt.Errorf("ruang disk tersisa %d MB", free>>20)
	}
	removeLeftovers(dir, ".archive-*.tmp")
	target := filepath.Join(dir, "cadangan-otomatis-"+now.Format("20060102-150405")+".tar.gz")
	_, err := ops.BackupArchive(dbPath, soalDir, target, AppVersion)
	return target, err
}

// removeLeftovers deletes files cut short when the app closed; they are never finished.
func removeLeftovers(dir, pattern string) {
	if stale, err := filepath.Glob(filepath.Join(dir, pattern)); err == nil {
		for _, path := range stale {
			_ = os.Remove(path)
		}
	}
}

// pruneAutoBackups keeps the newest backup of each of the last seven days with one.
func (a *App) pruneAutoBackups(dir, justWritten string) {
	days := map[string]bool{}
	for _, file := range slices.Backward(listAutoBackups(dir)) {
		day := file.at.Format(time.DateOnly)
		if !days[day] && len(days) < autoBackupDays {
			days[day] = true
			continue
		}
		if file.path == justWritten {
			continue // the clock was turned back, but this is still the newest data
		}
		if err := os.Remove(file.path); err != nil {
			a.logs.Add("warn", "backup", fmt.Sprintf("Cadangan lama tidak dapat dihapus: %v", err))
		}
	}
}

// --- Second folder ---

// SetBackupCopyDir chooses a second place for automatic backups, such as a flash drive or a
// folder that Google Drive keeps in sync. An empty dir stops copying.
func (a *App) SetBackupCopyDir(dir string) (settings.PublicConfig, error) {
	dir = strings.TrimSpace(dir)
	if dir != "" {
		dir = filepath.Clean(dir)
		if err := a.checkBackupCopyDir(dir); err != nil {
			return settings.PublicConfig{}, err
		}
	}
	a.mu.Lock()
	next := a.cfg
	next.BackupCopyDir = dir
	if err := a.store.Save(next); err != nil {
		a.mu.Unlock()
		return settings.PublicConfig{}, err
	}
	a.cfg = next
	pub := a.cfg.ToPublic(a.store.Path())
	a.mu.Unlock()

	if dir == "" {
		a.setCopyState(copyOff)
		a.logs.Add("info", "backup", "Salinan cadangan ke folder kedua dimatikan.")
		return pub, nil
	}
	a.setCopyState(copyWaiting)
	a.logs.Add("info", "backup", "Cadangan otomatis juga disalin ke "+dir)
	a.background.Add(1)
	go func() {
		defer a.background.Done()
		a.copyNewestBackup()
	}()
	return pub, nil
}

func (a *App) checkBackupCopyDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
		return errors.New("folder itu tidak dapat dibuka")
	}
	_, _, soalDir := a.storagePaths()
	if insideDir(soalDir, dir) || insideDir(a.autoBackupDir(), dir) {
		return errors.New("pilih folder di luar folder data ujian, misalnya di flashdisk")
	}
	probe, err := os.CreateTemp(dir, ".salinan-*.tmp")
	if err != nil {
		return errors.New("folder itu tidak dapat ditulisi")
	}
	_ = probe.Close()
	return os.Remove(probe.Name())
}

func insideDir(parent, dir string) bool {
	if resolved, err := filepath.EvalSymlinks(parent); err == nil {
		parent = resolved
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	rel, err := filepath.Rel(parent, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (a *App) copyNewestBackup() {
	a.backupMu.Lock()
	defer a.backupMu.Unlock()
	a.copyNewestLocked()
}

func (a *App) copyNewestLocked() {
	a.mu.RLock()
	target := a.cfg.BackupCopyDir
	a.mu.RUnlock()
	if target == "" {
		return
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		a.setCopyState(copyMissing)
		return
	}
	backups := listAutoBackups(a.autoBackupDir())
	if len(backups) == 0 {
		a.setCopyState(copyWaiting)
		return
	}
	target = filepath.Join(target, backupCopyFolder())
	newest := backups[len(backups)-1].path
	// After the clock was turned back, the backup made last is not the one with the latest name.
	if slices.ContainsFunc(backups, func(file autoBackupFile) bool { return file.path == a.newestBackup }) {
		newest = a.newestBackup
	}
	copied, err := copyBackup(newest, target)
	if err != nil {
		if a.copyState() != copyFailed {
			a.logs.Add("warn", "backup", fmt.Sprintf("Cadangan belum tersalin ke folder kedua: %v", err))
		}
		a.setCopyState(copyFailed)
		return
	}
	a.setCopyState(copyOK)
	if copied {
		a.logs.Add("info", "backup", "Cadangan disalin ke folder kedua.")
		a.pruneAutoBackups(target, filepath.Join(target, filepath.Base(newest)))
	}
}

// backupCopyFolder keeps computers apart that share one flash drive. Otherwise each of them
// would tidy up the backups of the others.
func backupCopyFolder() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "Cadangan Aether CBT"
	}
	return "Cadangan Aether CBT " + strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < ' ' {
			return '-'
		}
		return r
	}, host)
}

// copyBackup copies through a temporary name, so a drive pulled out halfway never leaves a
// broken file that looks complete.
func copyBackup(source, dir string) (copied bool, err error) {
	info, err := os.Stat(source)
	if err != nil {
		return false, err
	}
	target := filepath.Join(dir, filepath.Base(source))
	if existing, err := os.Stat(target); err == nil && existing.Size() == info.Size() {
		return false, nil
	}
	// Only this folder: making its parents too would bring back a drive that was just pulled out,
	// as an ordinary folder on this computer.
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return false, err
	}
	removeLeftovers(dir, ".salinan-*.tmp")
	in, err := os.Open(source)
	if err != nil {
		return false, err
	}
	defer in.Close()
	out, err := os.CreateTemp(dir, ".salinan-*.tmp")
	if err != nil {
		return false, err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync() // the drive may be pulled out right after the panel says it is safe
	}
	err = errors.Join(err, out.Close())
	if err == nil {
		err = os.Rename(out.Name(), target)
	}
	if err != nil {
		_ = os.Remove(out.Name())
		return false, err
	}
	return true, nil
}

func (a *App) copyState() string {
	state, _ := a.backupCopy.Load().(string)
	return state
}

func (a *App) setCopyState(state string) { a.backupCopy.Store(state) }

type autoBackupFile struct {
	path string
	at   time.Time
}

// listAutoBackups returns this panel's automatic backups, oldest first.
func listAutoBackups(dir string) []autoBackupFile {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []autoBackupFile
	for _, entry := range entries {
		match := autoBackupName.FindStringSubmatch(entry.Name())
		if match == nil || !entry.Type().IsRegular() {
			continue
		}
		at, err := time.ParseInLocation("20060102-150405", match[1], time.Local)
		if err != nil {
			continue
		}
		files = append(files, autoBackupFile{path: filepath.Join(dir, entry.Name()), at: at})
	}
	slices.SortFunc(files, func(x, y autoBackupFile) int { return x.at.Compare(y.at) })
	return files
}
