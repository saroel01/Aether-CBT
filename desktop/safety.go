package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/saroel01/aether-cbt/desktop/internal/sysops"
	"github.com/saroel01/aether-cbt/internal/ops"
	"github.com/saroel01/aether-cbt/internal/server"
)

const (
	// lowDiskBytes is when the panel starts warning; answers can no longer be stored at zero.
	lowDiskBytes = 1 << 30
	// clockSlack is how far the clock may lie behind the last saved data before the panel asks.
	clockSlack = 10 * time.Minute
)

// SafetyStatus is what the panel shows about this computer and its backups.
type SafetyStatus struct {
	DiskFreeBytes    uint64 `json:"diskFreeBytes"`
	DiskLow          bool   `json:"diskLow"`
	LastAutoBackup   string `json:"lastAutoBackup"` // RFC 3339, empty when there is none
	AutoBackupDir    string `json:"autoBackupDir"`
	AutoBackupFailed bool   `json:"autoBackupFailed"`
	BackupCopyState  string `json:"backupCopyState"` // see the copy… constants

	OtherDeviceSeen bool               `json:"otherDeviceSeen"` // a phone or another computer opened the exam
	Power           sysops.PowerStatus `json:"power"`
	CanSleep        bool               `json:"canSleep"` // the computer may go to sleep although the server is on
	Now             string             `json:"now"`      // RFC 3339, this computer's clock
	ClockBehind     bool               `json:"clockBehind"`
	LogFile         string             `json:"logFile"`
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

// ConfirmQuit closes the app after the proctor agreed that the server will stop. The last
// backup is made first, while the window still shows what is happening.
func (a *App) ConfirmQuit() {
	a.background.Add(1) // the app may already be closing, and waits for this backup
	a.quitConfirmed.Store(true)
	if a.engine.IsRunning() {
		if _, err := a.stopServer(); err != nil {
			a.logs.Add("warn", "server", fmt.Sprintf("Server dimatikan dengan kendala: %v", err))
		}
	}
	a.autoBackup(time.Now())
	a.background.Done()
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

// quitWhenTold closes the app in order when the system tells it to stop, as Linux does when the
// computer is turned off or somebody logs out. The question about the server would only wait
// until the system kills the app.
func (a *App) quitWhenTold(stop <-chan os.Signal) {
	<-stop
	a.ConfirmQuit()
}

// backupSoon makes a backup in the background, if one is needed.
func (a *App) backupSoon() {
	a.background.Add(1)
	go func() {
		defer a.background.Done()
		a.autoBackup(time.Now())
	}()
}

// waitForBackup lets a running backup finish, so closing the app does not cut it short.
func (a *App) waitForBackup(limit time.Duration) {
	done := make(chan struct{})
	go func() {
		a.background.Wait()
		a.backupMu.Lock()
		defer a.backupMu.Unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

// keepAwake follows the server state and logs a failure once, not on every heartbeat.
func (a *App) keepAwake() {
	err := a.awake.Set(a.engine.IsRunning())
	if err != nil && !a.awakeFailed.Swap(true) {
		a.logs.Add("warn", "system", fmt.Sprintf("Komputer masih bisa tidur saat server menyala. Matikan mode tidur di pengaturan komputer. (%v)", err))
	}
	if err == nil {
		a.awakeFailed.Store(false)
	}
}

// noteOtherDevices remembers that a phone or another computer reached this server. That proves
// more about the network than any setting that can be read here.
func (a *App) noteOtherDevices() {
	if a.otherDeviceSeen.Load() || !a.engine.IsRunning() {
		return
	}
	since := a.provenSince.Load()
	recent := slices.DeleteFunc(a.engine.LANDevices(), func(device server.LANDevice) bool { return device.LastSeenUnix < since })
	if othersConnected(recent, ops.LANIPv4Addresses()) {
		a.otherDeviceSeen.Store(true)
	}
}

// forgetOtherDevices starts over, because the server or the network is not the same any more.
func (a *App) forgetOtherDevices(now time.Time) {
	a.provenSince.Store(now.Unix() + 1)
	a.otherDeviceSeen.Store(false)
}

// watchNetwork tells the window when this computer got another address.
func (a *App) watchNetwork(ctx context.Context) {
	current := ops.LANIPv4Addresses()
	if a.addresses != nil && slices.Equal(current, *a.addresses) {
		return
	}
	first := a.addresses == nil
	a.addresses = &current
	if first {
		return
	}
	a.forgetOtherDevices(time.Now())
	if len(current) == 0 {
		a.logs.Add("warn", "network", "Komputer ini terputus dari jaringan.")
	} else {
		a.logs.Add("warn", "network", "Alamat komputer ini berubah menjadi "+strings.Join(current, ", ")+".")
	}
	if ctx != nil {
		wailsRuntime.EventsEmit(ctx, "network:changed")
	}
}

func (a *App) GetSafetyStatus() SafetyStatus {
	now := time.Now()
	dir := a.autoBackupDir()
	status := SafetyStatus{
		AutoBackupDir: dir, AutoBackupFailed: a.autoBackupFailed.Load(), BackupCopyState: a.copyState(),
		OtherDeviceSeen: a.otherDeviceSeen.Load(), Power: sysops.GetPowerStatus(), CanSleep: a.awakeFailed.Load(),
		Now: now.Format(time.RFC3339),
	}
	if a.daily != nil {
		status.LogFile = a.daily.Path(now)
	}
	if free, total, err := ops.DiskSpace(dir); err == nil && total > 0 {
		status.DiskFreeBytes = free
		status.DiskLow = free < lowDiskBytes
	}
	dbPath, _, _ := a.storagePaths()
	var newest time.Time
	if info, err := os.Stat(dbPath); err == nil {
		newest = info.ModTime()
	}
	if backups := listAutoBackups(dir); len(backups) > 0 {
		last := backups[len(backups)-1].at
		status.LastAutoBackup = last.Format(time.RFC3339)
		if last.After(newest) {
			newest = last
		}
	}
	status.ClockBehind = newest.Sub(now) > clockSlack
	return status
}

// othersConnected ignores this computer itself, where an admin page may stay open all day,
// also when that page uses this computer's own address on the network.
func othersConnected(devices []server.LANDevice, own []string) bool {
	return slices.ContainsFunc(devices, func(device server.LANDevice) bool {
		ip := net.ParseIP(device.IP)
		return ip == nil || !ip.IsLoopback() && !slices.Contains(own, ip.String())
	})
}
