package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/ops"
	"github.com/saroel01/aether-cbt/internal/server"
)

func TestAutoBackupOncePerDayKeepsNewest(t *testing.T) {
	app := newTestDesktopApp(t)
	dir := app.autoBackupDir()
	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)

	app.autoBackup(day)
	if len(listAutoBackups(dir)) != 0 {
		t.Fatal("backup made before there was any data")
	}
	if _, err := app.SaveAdminAccount(ops.AdminAccountInput{Username: "admin", Password: "Kata-Sandi-9x", FullName: "Admin", Role: "admin", TenantID: 1}); err != nil {
		t.Fatal(err)
	}

	app.autoBackup(day)
	app.autoBackup(day.Add(3 * time.Hour))
	if got := len(listAutoBackups(dir)); got != 1 {
		t.Fatalf("backups on one day = %d, want 1", got)
	}
	manual := filepath.Join(dir, "milik-sekolah.tar.gz")
	if err := os.WriteFile(manual, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 9; i++ {
		app.autoBackup(day.AddDate(0, 0, i))
	}
	files := listAutoBackups(dir)
	if len(files) != autoBackupKeep || !sameDay(files[len(files)-1].at, day.AddDate(0, 0, 9)) {
		t.Fatalf("kept %d backups: %+v", len(files), files)
	}
	if _, err := os.Stat(manual); err != nil {
		t.Fatalf("pruning removed a file it did not make: %v", err)
	}

	restored := filepath.Join(t.TempDir(), "cbt_aether.db")
	if _, err := ops.RestoreArchive(files[0].path, restored, filepath.Join(filepath.Dir(restored), "soal")); err != nil {
		t.Fatalf("automatic backup cannot be restored: %v", err)
	}
	if status := app.GetSafetyStatus(); status.LastAutoBackup == "" || status.AutoBackupFailed || status.DiskFreeBytes == 0 {
		t.Fatalf("unexpected safety status: %+v", status)
	}
}

func TestCloseIsAllowedWhenServerIsOffOrConfirmed(t *testing.T) {
	app := newTestDesktopApp(t)
	if app.beforeClose(context.Background()) {
		t.Fatal("close blocked while the server is off")
	}
	app.ConfirmQuit()
	if !app.quitConfirmed.Load() || app.beforeClose(context.Background()) {
		t.Fatal("close blocked after confirmation")
	}
}

func TestOthersConnectedIgnoresThisComputer(t *testing.T) {
	if othersConnected([]server.LANDevice{{IP: "127.0.0.1"}, {IP: "::1"}}) {
		t.Fatal("this computer counted as another device")
	}
	if !othersConnected([]server.LANDevice{{IP: "127.0.0.1"}, {IP: "192.168.1.20"}}) {
		t.Fatal("a device on the network was not noticed")
	}
}
