//go:build windows

package sysops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const (
	windowsRunKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	windowsRunValueName = "AetherCBTProctor"
)

// GetAutostartStatus checks HKCU\...\Run for AetherCBTProctor (no admin required).
func GetAutostartStatus() AutostartStatus {
	location := `HKCU\` + windowsRunKeyPath + `\` + windowsRunValueName
	k, err := registry.OpenKey(registry.CURRENT_USER, windowsRunKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return AutostartStatus{
			Enabled:  false,
			Location: location,
			Detail:   "Nonaktif — aplikasi hanya berjalan saat dibuka manual.",
		}
	}
	defer k.Close()

	val, _, err := k.GetStringValue(windowsRunValueName)
	if err != nil || val == "" {
		return AutostartStatus{
			Enabled:  false,
			Location: location,
			Detail:   "Nonaktif — aplikasi hanya berjalan saat dibuka manual.",
		}
	}
	return AutostartStatus{
		Enabled:  true,
		Location: location,
		Detail:   "Aktif melalui Windows Registry pengguna (tanpa hak Administrator).",
	}
}

// SetAutostart registers or removes the current executable under HKCU\...\Run.
func SetAutostart(enabled bool) (AutostartStatus, error) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, windowsRunKeyPath, registry.SET_VALUE)
	if err != nil {
		return AutostartStatus{}, fmt.Errorf("open registry run key: %w", err)
	}
	defer k.Close()

	if !enabled {
		if err := k.DeleteValue(windowsRunValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return AutostartStatus{}, fmt.Errorf("delete registry run value: %w", err)
		}
		return GetAutostartStatus(), nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return AutostartStatus{}, fmt.Errorf("resolve executable path: %w", err)
	}
	if abs, absErr := filepath.Abs(exePath); absErr == nil {
		exePath = abs
	}
	cmdLine := fmt.Sprintf(`"%s" --autostart`, exePath)
	if err := k.SetStringValue(windowsRunValueName, cmdLine); err != nil {
		return AutostartStatus{}, fmt.Errorf("write registry run value: %w", err)
	}
	return GetAutostartStatus(), nil
}
