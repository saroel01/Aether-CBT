//go:build linux

package sysops

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPowerStatus(t *testing.T) {
	root := t.TempDir()
	if got := readPowerStatus(root); got != (PowerStatus{}) {
		t.Errorf("computer without a battery: %+v", got)
	}
	write(t, root+"/AC/type", "Mains\n")
	write(t, root+"/hidpp_battery_0/type", "Battery\n")
	write(t, root+"/hidpp_battery_0/scope", "Device\n")
	write(t, root+"/hidpp_battery_0/status", "Discharging\n")
	if got := readPowerStatus(root); got.HasBattery {
		t.Errorf("the mouse battery was taken for the laptop's: %+v", got)
	}
	write(t, root+"/BAT0/type", "Battery\n")
	write(t, root+"/BAT0/capacity", "64\n")
	write(t, root+"/BAT0/status", "Discharging\n")
	if got := readPowerStatus(root); got != (PowerStatus{HasBattery: true, OnBattery: true, Percent: 64}) {
		t.Errorf("laptop on battery: %+v", got)
	}
	write(t, root+"/BAT0/status", "Charging\n")
	if got := readPowerStatus(root); got.OnBattery {
		t.Errorf("laptop on the charger: %+v", got)
	}
}

func TestUFW(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "ufw.conf")
	for content, want := range map[string]bool{"# x\nENABLED=no\nLOGLEVEL=low\n": false, "ENABLED=yes\n": true, "": true} {
		write(t, conf, content)
		if got := ufwEnabled(conf); got != want {
			t.Errorf("%q: enabled %v", content, got)
		}
	}
	if !ufwEnabled(conf + ".missing") {
		t.Error("an unreadable setting must not count as off")
	}

	status := "Status: active\n\nTo                         Action      From\n--                         ------      ----\n" +
		"3000/tcp                   ALLOW       Anywhere                   # Aether CBT\n" +
		"8080                       ALLOW       192.168.1.5\n13001/tcp                  ALLOW       Anywhere\n"
	for port, want := range map[int]bool{3000: true, 8080: false, 3001: false} {
		if got := ufwAllows(status, port); got != want {
			t.Errorf("port %d: %v", port, got)
		}
	}
}
