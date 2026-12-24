package main

import (
	"net"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/desktop/internal/loghub"
	"github.com/saroel01/aether-cbt/desktop/internal/settings"
	"github.com/saroel01/aether-cbt/desktop/internal/sysops"
	"github.com/saroel01/aether-cbt/internal/ops"
	"github.com/saroel01/aether-cbt/internal/server"
)

func newTestDesktopApp(t *testing.T) *App {
	t.Helper()
	tmp := t.TempDir()
	store := settings.NewStore(filepath.Join(tmp, "desktop-config.json"))
	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	cfg.Host = "127.0.0.1"
	cfg.Port = 3000
	cfg.DataDir = filepath.Join(tmp, "data")
	cfg.SoalDir = filepath.Join(tmp, "data", "soal")
	if err := store.Save(cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}
	app := &App{
		store:      store,
		cfg:        cfg,
		engine:     server.NewEngine(),
		logs:       loghub.New(loghub.DefaultCapacity),
		stopTicker: make(chan struct{}),
	}
	// Backups that StopServer starts in the background must end before the folder is removed.
	t.Cleanup(func() { app.waitForBackup(time.Minute) })
	return app
}

func TestApp_ConfigAndQRCode(t *testing.T) {
	app := newTestDesktopApp(t)

	cfg := app.GetConfig()
	if cfg.Port != 3000 {
		t.Fatalf("initial port = %d, want 3000", cfg.Port)
	}

	saved, err := app.SaveConfig(SaveConfigInput{
		Host:    "127.0.0.1",
		Port:    3099,
		DataDir: cfg.DataDir,
		SoalDir: cfg.SoalDir,
		Theme:   "dark",
	})
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if saved.Port != 3099 || saved.Theme != "dark" {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	qr, err := app.GenerateQRDataURL("http://192.168.10.20:3099")
	if err != nil {
		t.Fatalf("GenerateQRDataURL: %v", err)
	}
	if !strings.HasPrefix(qr, "data:image/svg+xml;base64,") {
		t.Fatalf("unexpected QR data URL prefix: %q", qr[:min(32, len(qr))])
	}

	if _, err := app.GenerateQRDataURL("javascript:alert(1)"); err == nil {
		t.Fatal("expected invalid scheme URL to be rejected for QR generation")
	}
}

func TestApp_AdminAndDoctorAndServerLifecycle(t *testing.T) {
	app := newTestDesktopApp(t)

	// Pick an ephemeral free port for reliable test execution.
	cfg := app.GetConfig()
	if _, err := app.SaveConfig(SaveConfigInput{
		Host:    "127.0.0.1",
		Port:    31987,
		DataDir: cfg.DataDir,
		SoalDir: cfg.SoalDir,
		Theme:   "system",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	portRes := app.CheckPort("127.0.0.1", 31987)
	if !portRes.Available {
		t.Fatalf("expected port 31987 available: %+v", portRes)
	}

	adminRes, err := app.SaveAdminAccount(ops.AdminAccountInput{
		Username: "proktor",
		Password: "Sekolah#2026Strong",
		FullName: "Proktor Lab 1",
		Role:     "admin",
	})
	if err != nil {
		t.Fatalf("SaveAdminAccount: %v", err)
	}
	if adminRes.Username != "proktor" {
		t.Fatalf("username = %q, want proktor", adminRes.Username)
	}

	checks := app.RunDoctor()
	if len(checks) < 5 {
		t.Fatalf("expected >=5 doctor checks, got %d", len(checks))
	}

	st, err := app.StartServer()
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	if st.State != server.StateRunning || st.Port != 31987 {
		t.Fatalf("unexpected running status: %+v", st)
	}

	// Self-used port check while running.
	selfCheck := app.CheckPort("127.0.0.1", 31987)
	if !selfCheck.Available || !selfCheck.UsedBySelf {
		t.Fatalf("expected self-used port check to report Available=true, UsedBySelf=true; got %+v", selfCheck)
	}

	st, err = app.StopServer()
	if err != nil {
		t.Fatalf("StopServer: %v", err)
	}
	if st.State != server.StateStopped {
		t.Fatalf("state after StopServer = %q, want stopped", st.State)
	}

	if len(app.GetLogs()) == 0 {
		t.Fatal("expected non-empty desktop logs after server lifecycle")
	}
	app.ClearLogs()
	if len(app.GetLogs()) != 0 {
		t.Fatal("expected 0 logs after ClearLogs")
	}
}

func TestPortalPaths(t *testing.T) {
	for role, want := range map[string]string{
		"teacher": "/teacher/login",
		" Guru ":  "/teacher/login",
		"admin":   "/admin",
		"student": "/student/login",
		"peserta": "/student/login",
		"":        "/",
	} {
		if got := portalPath(role); got != want {
			t.Errorf("portalPath(%q) = %q, want %q", role, got, want)
		}
	}
}

func TestStartsItselfTurnsBothOnTogether(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("writes to the registry of this computer")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := newTestDesktopApp(t)
	for _, on := range []bool{true, false} {
		if got, err := app.SetStartsItself(on); err != nil || got != on {
			t.Fatalf("SetStartsItself(%v) = %v, %v", on, got, err)
		}
		if app.GetStartsItself() != on || app.GetConfig().AutoStartServer != on || sysops.GetAutostartStatus().Enabled != on {
			t.Fatalf("app and server disagree after %v", on)
		}
	}

	// When the setting cannot be saved, the app must not open by itself with the server off.
	app.store = settings.NewStore(filepath.Join(app.cfg.DataDir, "not", "\x00", "x.json"))
	if _, err := app.SetStartsItself(true); err == nil || app.GetStartsItself() || sysops.GetAutostartStatus().Enabled {
		t.Fatal("left half on")
	}
}

func TestStartServerExplainsABusyPort(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	app := newTestDesktopApp(t)
	app.cfg.Port = busy.Addr().(*net.TCPAddr).Port
	status, err := app.StartServer()
	if err == nil || status.State != server.StateError || err.Error() != status.LastError || !strings.Contains(err.Error(), "dipakai aplikasi lain") {
		t.Fatalf("status %+v, error %v", status, err)
	}
	if res := app.CheckPort(app.cfg.Host, app.cfg.Port); res.Available || res.SuggestedPort == 0 {
		t.Fatalf("no other port suggested: %+v", res)
	}
}
