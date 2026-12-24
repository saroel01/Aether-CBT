//go:build linux

package sysops

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// GetPowerStatus reads the batteries that power the computer itself.
func GetPowerStatus() PowerStatus { return readPowerStatus("/sys/class/power_supply") }

func readPowerStatus(root string) PowerStatus {
	var status PowerStatus
	supplies, _ := os.ReadDir(root)
	for _, supply := range supplies {
		read := func(name string) string {
			raw, _ := os.ReadFile(filepath.Join(root, supply.Name(), name))
			return strings.TrimSpace(string(raw))
		}
		// Scope "Device" is the battery of a wireless mouse or keyboard.
		if read("type") != "Battery" || read("scope") == "Device" || read("present") == "0" {
			continue
		}
		status.HasBattery = true
		status.OnBattery = status.OnBattery || read("status") == "Discharging"
		if percent, err := strconv.Atoi(read("capacity")); err == nil {
			status.Percent = max(status.Percent, percent)
		}
	}
	return status
}
