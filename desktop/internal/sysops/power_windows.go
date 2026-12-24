//go:build windows

package sysops

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var getSystemPowerStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

// systemPowerStatus mirrors SYSTEM_POWER_STATUS.
type systemPowerStatus struct {
	acLine, batteryFlag, percent, saver byte
	lifeTime, fullLifeTime              uint32
}

// GetPowerStatus reads the battery and the charger.
func GetPowerStatus() PowerStatus {
	var raw systemPowerStatus
	if ok, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&raw))); ok == 0 {
		return PowerStatus{}
	}
	const noBattery, unknown = 128, 255
	if raw.batteryFlag == unknown || raw.batteryFlag&noBattery != 0 {
		return PowerStatus{}
	}
	status := PowerStatus{HasBattery: true, OnBattery: raw.acLine == 0}
	if raw.percent <= 100 {
		status.Percent = int(raw.percent)
	}
	return status
}
