//go:build windows

package sysops

import (
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	firewallPolicyKey = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy`
	firewallRulesKey  = firewallPolicyKey + `\FirewallRules`
)

// GetPrivilegeStatus inspects the current Windows process token for administrator rights.
func GetPrivilegeStatus() PrivilegeStatus {
	return PrivilegeStatus{OS: "windows", IsElevated: windows.GetCurrentProcessToken().IsElevated()}
}

// GetFirewallStatus tells whether Windows Defender Firewall lets other devices reach this program.
func GetFirewallStatus(_ context.Context, port int) FirewallStatus {
	if err := ValidatePort(port); err != nil {
		return FirewallStatus{Port: port, Detail: err.Error()}
	}
	st := FirewallStatus{
		Backend: "windows-advfirewall", Available: true, Active: true, Port: port, RuleName: FirewallAppRuleName,
		OpenCommand: openCommandText(port), CloseCommand: closeCommandText(),
	}
	exe, exeErr := thisProgram()
	rules, err := readFirewallRules()
	if exeErr != nil || err != nil {
		st.Detail = "Izin di Windows tidak dapat dibaca. Pindai kode QR dengan satu HP untuk memastikan."
		return st
	}
	st.RuleExists, st.Blocked = evaluateFirewallRules(rules, exe, port, func(path string) string {
		if expanded, err := registry.ExpandString(path); err == nil {
			path = expanded
		}
		return longPath(path)
	})
	st.Open = st.RuleExists && !st.Blocked
	off, blocksAll := firewallSwitches()
	switch {
	case off:
		st.Active, st.Open, st.Blocked = false, true, false
		st.Detail = "Firewall Windows tidak aktif, jadi HP dan komputer lain boleh membuka ujian."
	case blocksAll:
		st.Open, st.Blocked = false, true
		st.Detail = "Windows diatur memblokir semua sambungan masuk. Di Keamanan Windows, buka Firewall dan matikan pilihan itu."
	case st.Blocked:
		st.Detail = "Windows memblokir aplikasi ini, jadi HP siswa tidak bisa masuk. Tekan Izinkan."
	case st.Open:
		st.Detail = "HP dan komputer lain di jaringan ini boleh membuka ujian."
	default:
		st.Detail = "Windows belum mengizinkan HP dan komputer lain membuka ujian. Tekan Izinkan."
	}
	return st
}

// firewallSwitches tells whether the firewall is off for home and public networks, and whether
// either of them refuses every connection, also those with an allow rule.
func firewallSwitches() (off, blocksAll bool) {
	off = true
	for _, profile := range []string{"StandardProfile", "PublicProfile"} {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, firewallPolicyKey+`\`+profile, registry.QUERY_VALUE)
		if err != nil {
			return false, false
		}
		enabled, _, enabledErr := key.GetIntegerValue("EnableFirewall")
		noExceptions, _, _ := key.GetIntegerValue("DoNotAllowExceptions")
		key.Close()
		if enabledErr != nil || enabled != 0 {
			off = false
			blocksAll = blocksAll || noExceptions == 1
		}
	}
	return off, blocksAll
}

func readFirewallRules() ([]string, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, firewallRulesKey, registry.QUERY_VALUE)
	if err != nil {
		return nil, fmt.Errorf("open firewall rules: %w", err)
	}
	defer key.Close()
	names, err := key.ReadValueNames(-1)
	if err != nil {
		return nil, fmt.Errorf("list firewall rules: %w", err)
	}
	rules := make([]string, 0, len(names))
	for _, name := range names {
		if value, _, err := key.GetStringValue(name); err == nil {
			rules = append(rules, value)
		}
	}
	return rules, nil
}

// OpenFirewallPort lets other devices reach this program, on whatever port it uses.
func OpenFirewallPort(ctx context.Context, port int) ActionResult {
	if err := ValidatePort(port); err != nil {
		return ActionResult{Message: err.Error()}
	}
	err := asAdmin(ctx, adminTask{Kind: "allow", Port: port}, func(ctx context.Context) error { return allowThisProgram(ctx, port) })
	return adminResult(err, "HP dan komputer lain sekarang boleh membuka ujian.", "Izin belum berubah.", openCommandText(port))
}

// CloseFirewallPort takes the permission back.
func CloseFirewallPort(ctx context.Context, port int) ActionResult {
	if err := ValidatePort(port); err != nil {
		return ActionResult{Message: err.Error()}
	}
	err := asAdmin(ctx, adminTask{Kind: "revoke", Port: port}, func(ctx context.Context) error { return revokeThisProgram(ctx, port) })
	return adminResult(err, "Izin dicabut. Perangkat lain tidak bisa membuka ujian.", "Izin belum berubah.", closeCommandText())
}

// allowThisProgram replaces every inbound rule of this program, block rules included, with one allow rule.
func allowThisProgram(ctx context.Context, port int) error {
	exe, err := thisProgram()
	if err != nil {
		return err
	}
	if err := revokeThisProgram(ctx, port); err != nil {
		return err
	}
	return netsh(ctx, "advfirewall", "firewall", "add", "rule", "name="+FirewallAppRuleName,
		"dir=in", "action=allow", "program="+exe, "protocol=TCP", "profile=any", "enable=yes")
}

func revokeThisProgram(ctx context.Context, port int) error {
	exe, err := thisProgram()
	if err != nil {
		return err
	}
	// netsh reports a failure when there is nothing to delete, which is fine here.
	_ = netsh(ctx, "advfirewall", "firewall", "delete", "rule", "name=all", "dir=in", "program="+exe)
	_ = netsh(ctx, "advfirewall", "firewall", "delete", "rule", "name="+FirewallRuleName(port), "dir=in")
	return ctx.Err()
}

// thisProgram returns the full path. The firewall refuses short names such as RUNNER~1.
func thisProgram() (string, error) {
	exe, err := os.Executable()
	return longPath(exe), err
}

func longPath(path string) string {
	in, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return path // the file may be gone
	}
	return windows.UTF16ToString(buf[:n])
}

func openCommandText(port int) string {
	return fmt.Sprintf(`netsh advfirewall firewall add rule name="%s" dir=in action=allow protocol=TCP localport=%d profile=any`, FirewallRuleName(port), port)
}

func closeCommandText() string {
	return fmt.Sprintf(`netsh advfirewall firewall delete rule name="%s"`, FirewallAppRuleName)
}

func netsh(ctx context.Context, args ...string) error {
	out, err := hiddenCmd(ctx, "netsh", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
