//go:build windows

package sysops

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// GetPrivilegeStatus inspects the current Windows process token for Administrator elevation.
func GetPrivilegeStatus() PrivilegeStatus {
	elevated := windows.GetCurrentProcessToken().IsElevated()
	detail := "Berjalan sebagai pengguna standar. Klik tombol Jalankan sebagai Administrator (UAC) untuk mengubah Firewall atau IP Statis."
	if elevated {
		detail = "Berjalan sebagai Administrator (Elevated). Semua aksi Firewall dan IP Statis siap digunakan."
	}
	return PrivilegeStatus{
		OS:            "windows",
		IsElevated:    elevated,
		CanElevateGUI: true,
		Detail:        detail,
	}
}

// RelaunchElevated triggers a Windows UAC elevation prompt to restart the executable as Administrator.
func RelaunchElevated() ActionResult {
	exePath, err := os.Executable()
	if err != nil {
		return ActionResult{
			Success: false,
			Message: fmt.Sprintf("Gagal mendeteksi jalur aplikasi: %v", err),
		}
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	exe, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	args, err := windows.UTF16PtrFromString("--elevated")
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	cwd, _ := os.Getwd()
	dir, _ := windows.UTF16PtrFromString(cwd)

	if err := windows.ShellExecute(0, verb, exe, args, dir, windows.SW_SHOWNORMAL); err != nil {
		return ActionResult{
			Success:        false,
			NeedsElevation: true,
			Message:        fmt.Sprintf("Permintaan UAC dibatalkan atau gagal: %v", err),
		}
	}
	return ActionResult{
		Success: true,
		Message: "Jendela baru dengan hak Administrator sedang dibuka.",
	}
}

// GetFirewallStatus inspects Windows Defender Firewall for our deterministic inbound rule.
func GetFirewallStatus(ctx context.Context, port int) FirewallStatus {
	if err := ValidatePort(port); err != nil {
		return FirewallStatus{Port: port, Detail: err.Error()}
	}
	ruleName := FirewallRuleName(port)
	elevated := windows.GetCurrentProcessToken().IsElevated()
	openCmd := fmt.Sprintf(`netsh advfirewall firewall add rule name="%s" dir=in action=allow protocol=TCP localport=%d profile=any`, ruleName, port)
	closeCmd := fmt.Sprintf(`netsh advfirewall firewall delete rule name="%s"`, ruleName)

	st := FirewallStatus{
		Backend:        "windows-advfirewall",
		Available:      true,
		Active:         true,
		Port:           port,
		RuleName:       ruleName,
		NeedsElevation: !elevated,
		OpenCommand:    openCmd,
		CloseCommand:   closeCmd,
	}

	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	out, err := hiddenCmd(probeCtx, "netsh", "advfirewall", "firewall", "show", "rule", "name="+ruleName).CombinedOutput()
	if err == nil && strings.Contains(strings.ToLower(string(out)), strings.ToLower(ruleName)) {
		st.RuleExists = true
		st.Detail = fmt.Sprintf("Rule Windows Firewall %q sudah aktif untuk port TCP %d.", ruleName, port)
	} else {
		st.RuleExists = false
		st.Detail = fmt.Sprintf("Rule Windows Firewall untuk port TCP %d belum ditemukan. Buka port agar komputer siswa dapat terhubung.", port)
	}
	return st
}

// OpenFirewallPort adds an inbound TCP allow rule in Windows Defender Firewall (hidden console).
func OpenFirewallPort(ctx context.Context, port int) ActionResult {
	if err := ValidatePort(port); err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	ruleName := FirewallRuleName(port)
	manualCmd := fmt.Sprintf(`netsh advfirewall firewall add rule name="%s" dir=in action=allow protocol=TCP localport=%d profile=any`, ruleName, port)

	if !windows.GetCurrentProcessToken().IsElevated() {
		return ActionResult{
			Success:        false,
			NeedsElevation: true,
			Message:        "Diperlukan hak Administrator (UAC) untuk menambahkan aturan Windows Firewall.",
			ManualCommand:  manualCmd,
		}
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	// Remove any stale duplicate rule first (best-effort).
	_, _ = hiddenCmd(cmdCtx, "netsh", "advfirewall", "firewall", "delete", "rule", "name="+ruleName).CombinedOutput()

	out, err := hiddenCmd(
		cmdCtx,
		"netsh", "advfirewall", "firewall", "add", "rule",
		"name="+ruleName,
		"dir=in",
		"action=allow",
		"protocol=TCP",
		"localport="+strconv.Itoa(port),
		"profile=any",
	).CombinedOutput()
	if err != nil {
		return ActionResult{
			Success:       false,
			Message:       fmt.Sprintf("Gagal membuka port di Windows Firewall: %s", strings.TrimSpace(string(out))),
			ManualCommand: manualCmd,
		}
	}

	return ActionResult{
		Success: true,
		Message: fmt.Sprintf("Port TCP %d berhasil dibuka di Windows Firewall (%s).", port, ruleName),
	}
}

// CloseFirewallPort deletes our inbound TCP rule in Windows Defender Firewall.
func CloseFirewallPort(ctx context.Context, port int) ActionResult {
	if err := ValidatePort(port); err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	ruleName := FirewallRuleName(port)
	manualCmd := fmt.Sprintf(`netsh advfirewall firewall delete rule name="%s"`, ruleName)

	if !windows.GetCurrentProcessToken().IsElevated() {
		return ActionResult{
			Success:        false,
			NeedsElevation: true,
			Message:        "Diperlukan hak Administrator (UAC) untuk menghapus aturan Windows Firewall.",
			ManualCommand:  manualCmd,
		}
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	out, err := hiddenCmd(cmdCtx, "netsh", "advfirewall", "firewall", "delete", "rule", "name="+ruleName).CombinedOutput()
	if err != nil {
		return ActionResult{
			Success:       false,
			Message:       fmt.Sprintf("Gagal menghapus rule Windows Firewall: %s", strings.TrimSpace(string(out))),
			ManualCommand: manualCmd,
		}
	}
	return ActionResult{
		Success: true,
		Message: fmt.Sprintf("Rule Windows Firewall untuk port TCP %d berhasil dihapus.", port),
	}
}
