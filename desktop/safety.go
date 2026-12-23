package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/saroel01/aether-cbt/internal/ops"
	"github.com/saroel01/aether-cbt/internal/server"
)

const (
	autoBackupKeep     = 7
	autoBackupFirst    = 20 * time.Second
	autoBackupInterval = 10 * time.Minute
	// lowDiskBytes is when the panel starts warning; answers can no longer be stored at zero.
	lowDiskBytes = 1 << 30
)

// autoBackupName matches only files this panel wrote, so pruning never touches anything else.
var autoBackupName = regexp.MustCompile(`^cadangan-otomatis-(\d{8}-\d{6})\.tar\.gz$`)

// SafetyStatus is what the panel shows about free disk space and automatic backups.
type SafetyStatus struct {
	DiskFreeBytes    uint64 `json:"diskFreeBytes"`
	DiskLow          bool   `json:"diskLow"`
	LastAutoBackup   string `json:"lastAutoBackup"` // RFC 3339, empty when there is none
	AutoBackupDir    string `json:"autoBackupDir"`
	AutoBackupFailed bool   `json:"autoBackupFailed"`
}

// beforeClose keeps the window open while the server runs, until the proctor confirms.
func (a *App) beforeClose(ctx context.Context) bool {
	if a.quitConfirmed.Load() || !a.engine.IsRunning() {
		return false
	}
	wailsRuntime.WindowUnminimise(ctx)
	wailsRuntime.WindowShow(ctx)
	wailsRuntime.EventsEmit(ctx, "app:close-requested")
	return true
}

// ConfirmQuit closes the app after the proctor agreed that the server will stop.
func (a *App) ConfirmQuit() {
	a.quitConfirmed.Store(true)
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

// keepAwake follows the server state and logs a failure once, not on every heartbeat.
func (a *App) keepAwake() {
	err := a.awake.Set(a.engine.IsRunning())
	if err != nil && !a.awakeFailed {
		a.logs.Add("warn", "system", fmt.Sprintf("Komputer masih bisa tidur saat server menyala. Matikan mode tidur di pengaturan komputer. (%v)", err))
	}
	a.awakeFailed = err != nil
}

func (a *App) autoBackupDir() string {
	dbPath, _, _ := a.storagePaths()
	return filepath.Join(filepath.Dir(dbPath), "backups", "otomatis")
}

func (a *App) GetSafetyStatus() SafetyStatus {
	dir := a.autoBackupDir()
	status := SafetyStatus{AutoBackupDir: dir, AutoBackupFailed: a.autoBackupFailed.Load()}
	if free, total, err := ops.DiskSpace(dir); err == nil && total > 0 {
		status.DiskFreeBytes = free
		status.DiskLow = free < lowDiskBytes
	}
	if backups := listAutoBackups(dir); len(backups) > 0 {
		status.LastAutoBackup = backups[len(backups)-1].at.Format(time.RFC3339)
	}
	return status
}

func (a *App) runAutoBackups(ctx context.Context) {
	timer := time.NewTimer(autoBackupFirst)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.stopTicker:
			return
		case <-timer.C:
			a.autoBackup(time.Now())
			timer.Reset(autoBackupInterval)
		}
	}
}

// autoBackup writes at most one backup a day, and waits while devices are using the exam.
func (a *App) autoBackup(now time.Time) {
	// A read lock keeps the folders and the server state in place without blocking the panel.
	a.operations.RLock()
	defer a.operations.RUnlock()

	dbPath, _, soalDir := a.storagePaths()
	if _, err := os.Stat(dbPath); err != nil {
		return
	}
	dir := a.autoBackupDir()
	backups := listAutoBackups(dir)
	if n := len(backups); n > 0 && sameDay(backups[n-1].at, now) {
		return
	}
	if a.engine.IsRunning() && othersConnected(a.engine.ConnectedClients().LANDevices) {
		return
	}

	err := a.writeAutoBackup(dbPath, soalDir, dir, now)
	if err != nil {
		if !a.autoBackupFailed.Swap(true) {
			a.logs.Add("error", "backup", fmt.Sprintf("Cadangan otomatis gagal: %v", err))
		}
		return
	}
	a.autoBackupFailed.Store(false)
	a.logs.Add("info", "backup", "Cadangan otomatis hari ini selesai.")

	backups = listAutoBackups(dir)
	for _, old := range backups[:max(0, len(backups)-autoBackupKeep)] {
		if err := os.Remove(old.path); err != nil {
			a.logs.Add("warn", "backup", fmt.Sprintf("Cadangan lama tidak dapat dihapus: %v", err))
		}
	}
}

// othersConnected ignores this computer itself, where an admin page may stay open all day.
func othersConnected(devices []server.LANDevice) bool {
	return slices.ContainsFunc(devices, func(device server.LANDevice) bool {
		ip := net.ParseIP(device.IP)
		return ip == nil || !ip.IsLoopback()
	})
}

func (a *App) writeAutoBackup(dbPath, soalDir, dir string, now time.Time) error {
	if free, total, err := ops.DiskSpace(dir); err == nil && total > 0 && free < lowDiskBytes {
		return fmt.Errorf("ruang disk tersisa %d MB", free>>20)
	}
	// Archives cut short when the app closed are never finished.
	if stale, err := filepath.Glob(filepath.Join(dir, ".archive-*.tmp")); err == nil {
		for _, path := range stale {
			_ = os.Remove(path)
		}
	}
	target := filepath.Join(dir, "cadangan-otomatis-"+now.Format("20060102-150405")+".tar.gz")
	_, err := ops.BackupArchive(dbPath, soalDir, target, AppVersion)
	return err
}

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
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	return files
}

func sameDay(a, b time.Time) bool {
	return a.Format(time.DateOnly) == b.Format(time.DateOnly)
}
