//go:build linux

package sysops

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const xdgDesktopFilename = "aether-cbt-proctor.desktop"

// GetAutostartStatus checks whether the XDG autostart desktop entry exists.
func GetAutostartStatus() AutostartStatus {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return AutostartStatus{Detail: fmt.Sprintf("Gagal membaca direktori konfigurasi: %v", err)}
	}
	return getAutostartStatusInDir(cfgDir)
}

// SetAutostart enables or disables XDG user-level autostart (no root required).
func SetAutostart(enabled bool) (AutostartStatus, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return AutostartStatus{}, fmt.Errorf("resolve user config dir: %w", err)
	}
	exePath, err := os.Executable()
	if err != nil {
		return AutostartStatus{}, fmt.Errorf("resolve executable path: %w", err)
	}
	absExe, err := filepath.Abs(exePath)
	if err == nil {
		exePath = absExe
	}
	return setAutostartInDir(cfgDir, exePath, enabled)
}

func getAutostartStatusInDir(configBaseDir string) AutostartStatus {
	entryPath := filepath.Join(configBaseDir, "autostart", xdgDesktopFilename)
	_, err := os.Stat(entryPath)
	if err == nil {
		return AutostartStatus{
			Enabled:  true,
			Location: entryPath,
			Detail:   "Aktif melalui entri XDG Autostart pengguna (tanpa root).",
		}
	}
	return AutostartStatus{
		Enabled:  false,
		Location: entryPath,
		Detail:   "Nonaktif — aplikasi hanya berjalan saat dibuka manual.",
	}
}

func setAutostartInDir(configBaseDir, exePath string, enabled bool) (AutostartStatus, error) {
	autostartDir := filepath.Join(configBaseDir, "autostart")
	entryPath := filepath.Join(autostartDir, xdgDesktopFilename)

	if !enabled {
		if err := os.Remove(entryPath); err != nil && !os.IsNotExist(err) {
			return AutostartStatus{}, fmt.Errorf("remove autostart entry: %w", err)
		}
		return getAutostartStatusInDir(configBaseDir), nil
	}

	if err := os.MkdirAll(autostartDir, 0o755); err != nil {
		return AutostartStatus{}, fmt.Errorf("create autostart dir: %w", err)
	}

	escapedExe := strings.ReplaceAll(exePath, `"`, `\"`)
	content := strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Version=1.0",
		"Name=Aether CBT Proctor",
		"Comment=Panel Desktop Universal untuk Proktor Aether CBT",
		fmt.Sprintf(`Exec="%s" --autostart`, escapedExe),
		"Terminal=false",
		"X-GNOME-Autostart-enabled=true",
		"",
	}, "\n")

	if err := os.WriteFile(entryPath, []byte(content), 0o644); err != nil {
		return AutostartStatus{}, fmt.Errorf("write autostart entry: %w", err)
	}
	return getAutostartStatusInDir(configBaseDir), nil
}
