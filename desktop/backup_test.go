package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ops"
)

func addAdmin(t *testing.T, app *App, password string) {
	t.Helper()
	if _, err := app.SaveAdminAccount(ops.AdminAccountInput{Username: "admin", Password: password, FullName: "Admin", Force: true}); err != nil {
		t.Fatal(err)
	}
}

// touchData changes the exam data the way the server does, leaving the database open.
func touchData(t *testing.T, conn *sql.DB, name string) {
	t.Helper()
	if _, err := conn.Exec(`UPDATE users SET full_name = ?`, name); err != nil {
		t.Fatal(err)
	}
}

func TestAutoBackupFollowsChanges(t *testing.T) {
	app := newTestDesktopApp(t)
	dir := app.autoBackupDir()
	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)

	app.autoBackup(day)
	if len(listAutoBackups(dir)) != 0 {
		t.Fatal("backup made before there was any data")
	}
	addAdmin(t, app, "Kata-Sandi-9x")
	dbPath, _, _ := app.storagePaths()
	conn, err := sql.Open("sqlite", db.DSN(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	last := func() time.Time {
		files := listAutoBackups(dir)
		if len(files) == 0 {
			return time.Time{}
		}
		return files[len(files)-1].at
	}
	touchData(t, conn, "Pagi")
	app.autoBackup(day)
	if !last().Equal(day) {
		t.Fatalf("no first backup: %v", last())
	}
	app.autoBackup(day.Add(10 * time.Minute))
	if !last().Equal(day) {
		t.Fatal("unchanged data was backed up again")
	}

	// The same number of bytes, written to the open journal: only the content differs.
	for i, name := range []string{"Siang", "Sorea"} {
		touchData(t, conn, name)
		at := day.Add(time.Duration(i+1) * time.Hour)
		app.autoBackup(at)
		if !last().Equal(at) {
			t.Fatalf("change %q was not backed up", name)
		}
	}
	files := listAutoBackups(dir)
	if len(files) != 1 {
		t.Fatalf("%d backups of one day, want the newest", len(files))
	}

	restored := filepath.Join(t.TempDir(), "cbt_aether.db")
	if _, err := ops.RestoreArchive(files[0].path, restored, filepath.Join(filepath.Dir(restored), "soal")); err != nil {
		t.Fatalf("automatic backup cannot be restored: %v", err)
	}
	again, err := sql.Open("sqlite", db.DSN(restored))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var name string
	if err := again.QueryRow(`SELECT full_name FROM users`).Scan(&name); err != nil || name != "Sorea" {
		t.Fatalf("the backup holds %q, %v", name, err)
	}
	if status := app.GetSafetyStatus(); status.LastAutoBackup == "" || status.AutoBackupFailed || status.DiskFreeBytes == 0 {
		t.Fatalf("unexpected safety status: %+v", status)
	}
}

func TestAutoBackupKeepsSevenDays(t *testing.T) {
	app := newTestDesktopApp(t)
	dir := app.autoBackupDir()
	addAdmin(t, app, "Kata-Sandi-9x")
	manual := filepath.Join(dir, "milik-sekolah.tar.gz")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manual, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	day := time.Now().AddDate(0, 0, 1)
	for i := range 9 {
		app.backedUpDB = "" // as if the panel was opened again on a new day with new data
		dbPath, _, _ := app.storagePaths()
		at := day.AddDate(0, 0, i)
		if err := os.Chtimes(dbPath, at, at); err != nil {
			t.Fatal(err)
		}
		app.autoBackup(at.Add(-time.Second))
	}
	files := listAutoBackups(dir)
	if len(files) != autoBackupDays || files[6].at.Format(time.DateOnly) != day.AddDate(0, 0, 8).Format(time.DateOnly) {
		t.Fatalf("kept %d backups: %+v", len(files), files)
	}
	if _, err := os.Stat(manual); err != nil {
		t.Fatalf("pruning removed a file it did not make: %v", err)
	}

	// The clock jumps back a month: the new backup is the oldest by name and must stay.
	app.backedUpDB = ""
	back := day.AddDate(0, -1, 0)
	app.autoBackup(back)
	if kept := listAutoBackups(dir); kept[0].at.Format(time.DateOnly) != back.Format(time.DateOnly) {
		t.Fatalf("the backup made last was deleted: %+v", kept)
	}
	target := t.TempDir()
	app.cfg.BackupCopyDir = target
	app.copyNewestBackup()
	if copies := listAutoBackups(filepath.Join(target, backupCopyFolder())); len(copies) != 1 || copies[0].at.Format(time.DateOnly) != back.Format(time.DateOnly) {
		t.Fatalf("copied %+v, want the backup made last", copies)
	}
}

func TestAutoBackupAfterReopeningThePanel(t *testing.T) {
	app := newTestDesktopApp(t)
	addAdmin(t, app, "Kata-Sandi-9x")
	at := time.Now().Add(2 * time.Second)
	app.autoBackup(at)
	app.backedUpDB = ""
	app.autoBackup(at.Add(time.Minute))
	if files := listAutoBackups(app.autoBackupDir()); len(files) != 1 || !files[0].at.Equal(at.Truncate(time.Second)) {
		t.Fatalf("unchanged data was backed up again after reopening: %+v", files)
	}
}

func TestSecondBackupFolder(t *testing.T) {
	app := newTestDesktopApp(t)
	addAdmin(t, app, "Kata-Sandi-9x")
	_, _, soalDir := app.storagePaths()
	for _, bad := range []string{filepath.Join(t.TempDir(), "tidak-ada"), soalDir, app.autoBackupDir()} {
		if bad != "" && filepath.Base(bad) != "tidak-ada" {
			if err := os.MkdirAll(bad, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := app.SetBackupCopyDir(bad); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}

	drive := filepath.Join(t.TempDir(), "flashdisk")
	if err := os.Mkdir(drive, 0o755); err != nil {
		t.Fatal(err)
	}
	copies := filepath.Join(drive, backupCopyFolder())
	other := filepath.Join(drive, "Cadangan Aether CBT LAB-2", "cadangan-otomatis-20260101-080000.tar.gz")
	for _, dir := range []string{copies, filepath.Dir(other)} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(other, []byte("komputer lain"), 0o600); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(copies, ".salinan-1.tmp")
	if err := os.WriteFile(leftover, []byte("terpotong"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := app.SetBackupCopyDir(drive); err != nil || cfg.BackupCopyDir != drive {
		t.Fatalf("%+v %v", cfg, err)
	}
	app.waitForBackup(time.Minute)

	app.autoBackup(time.Now())
	if len(listAutoBackups(copies)) != 1 || app.copyState() != copyOK {
		t.Fatalf("not copied, state %q", app.copyState())
	}
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Error("the cut short copy is still there")
	}

	// Pulled out: the main backup goes on, and the copy follows once the drive is back.
	away := drive + "-dicabut"
	if err := os.Rename(drive, away); err != nil {
		t.Fatal(err)
	}
	addAdmin(t, app, "Kata-Sandi-10x")
	app.autoBackup(time.Now().Add(time.Hour))
	if app.copyState() != copyMissing || app.autoBackupFailed.Load() {
		t.Fatalf("state %q, main backup failed %v", app.copyState(), app.autoBackupFailed.Load())
	}
	if err := os.Rename(away, drive); err != nil {
		t.Fatal(err)
	}
	app.copyNewestBackup()
	mine, copied := listAutoBackups(app.autoBackupDir()), listAutoBackups(copies)
	if app.copyState() != copyOK || filepath.Base(copied[len(copied)-1].path) != filepath.Base(mine[len(mine)-1].path) {
		t.Fatalf("state %q, copies %+v, own %+v", app.copyState(), copied, mine)
	}

	if _, err := os.Stat(other); err != nil {
		t.Fatal("the backup of another computer was removed")
	}
	if _, err := app.SetBackupCopyDir(""); err != nil || app.copyState() != copyOff {
		t.Fatalf("still copying: %v", err)
	}
}

func TestCopyNeverBringsBackAPulledOutDrive(t *testing.T) {
	source := filepath.Join(t.TempDir(), "cadangan-otomatis-20260101-080000.tar.gz")
	if err := os.WriteFile(source, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	drive := filepath.Join(t.TempDir(), "flashdisk")
	if copied, err := copyBackup(source, filepath.Join(drive, "salinan")); err == nil || copied {
		t.Fatal("copied to a drive that is not there")
	}
	if _, err := os.Stat(drive); !os.IsNotExist(err) {
		t.Fatal("the drive came back as a folder on this computer")
	}
}
