package main

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/server"
)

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

// Nobody can answer a question while the computer is being turned off.
func TestTheComputerTurningOffNeedsNoConfirmation(t *testing.T) {
	app := newTestDesktopApp(t)
	stop := make(chan os.Signal, 1)
	stop <- syscall.SIGTERM
	app.quitWhenTold(stop)
	if !app.quitConfirmed.Load() || app.beforeClose(context.Background()) {
		t.Fatal("the app would stay open until the system kills it")
	}
}

func TestOthersConnectedIgnoresThisComputer(t *testing.T) {
	own := []string{"192.168.1.10"}
	if othersConnected([]server.LANDevice{{IP: "127.0.0.1"}, {IP: "::1"}, {IP: "192.168.1.10"}}, own) {
		t.Fatal("this computer counted as another device")
	}
	if !othersConnected([]server.LANDevice{{IP: "127.0.0.1"}, {IP: "192.168.1.20"}}, own) {
		t.Fatal("a device on the network was not noticed")
	}
}

func TestClockBehindTheLastSavedData(t *testing.T) {
	app := newTestDesktopApp(t)
	addAdmin(t, app, "Kata-Sandi-9x")
	if app.GetSafetyStatus().ClockBehind {
		t.Fatal("a normal clock was called behind")
	}
	dbPath, _, _ := app.storagePaths()
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(dbPath, later, later); err != nil {
		t.Fatal(err)
	}
	if !app.GetSafetyStatus().ClockBehind {
		t.Fatal("a clock behind the saved data was not noticed")
	}
}

var noWindow context.Context // there is no window in tests

func TestAddressChangeForgetsTheProof(t *testing.T) {
	app := newTestDesktopApp(t)
	app.watchNetwork(noWindow)
	if len(app.GetLogs()) != 0 {
		t.Fatal("the first look counted as a change")
	}
	app.otherDeviceSeen.Store(true)
	app.watchNetwork(noWindow)
	if !app.otherDeviceSeen.Load() {
		t.Fatal("proof lost although the address is the same")
	}
	app.addresses = &[]string{"198.51.100.7"}
	app.watchNetwork(noWindow)
	if app.otherDeviceSeen.Load() || len(app.GetLogs()) != 1 {
		t.Fatalf("change not noticed: %+v", app.GetLogs())
	}
}
