//go:build linux

package sysops

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// GetPrivilegeStatus reports whether the process runs as root. Without it, pkexec asks per action.
func GetPrivilegeStatus() PrivilegeStatus {
	return PrivilegeStatus{OS: "linux", IsElevated: os.Geteuid() == 0}
}

// GetFirewallStatus inspects UFW or firewalld on Linux for the configured exam TCP port.
func GetFirewallStatus(ctx context.Context, port int) FirewallStatus {
	if err := ValidatePort(port); err != nil {
		return FirewallStatus{Port: port, Detail: err.Error()}
	}
	ruleName := FirewallRuleName(port)
	portSpec := fmt.Sprintf("%d/tcp", port)

	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	if ufwBin, err := exec.LookPath("ufw"); err == nil {
		st := FirewallStatus{
			Backend:      "ufw",
			Available:    true,
			Port:         port,
			RuleName:     ruleName,
			OpenCommand:  fmt.Sprintf("sudo ufw allow %s comment 'Aether CBT'", portSpec),
			CloseCommand: fmt.Sprintf("sudo ufw delete allow %s", portSpec),
		}
		if !ufwEnabled(ufwConfPath) {
			st.Open = true
			st.Detail = "Firewall komputer ini tidak aktif, jadi HP dan komputer lain boleh membuka ujian."
			return st
		}
		st.Active = true
		// Only root may read the rules; a standard user has to try with a phone.
		out, runErr := exec.CommandContext(probeCtx, ufwBin, "status").CombinedOutput()
		if runErr != nil {
			st.Detail = "Firewall aktif, tetapi izinnya tidak dapat dibaca tanpa kata sandi administrator. Tekan Izinkan, atau pindai kode QR dengan satu HP."
			return st
		}
		st.RuleExists = ufwAllows(string(out), port)
		st.Open = st.RuleExists
		st.Detail = firewallDetail(st.Open)
		return st
	}

	if fwBin, err := exec.LookPath("firewall-cmd"); err == nil {
		st := FirewallStatus{
			Backend:      "firewalld",
			Available:    true,
			Port:         port,
			RuleName:     ruleName,
			OpenCommand:  fmt.Sprintf("sudo firewall-cmd --add-port=%s --permanent && sudo firewall-cmd --reload", portSpec),
			CloseCommand: fmt.Sprintf("sudo firewall-cmd --remove-port=%s --permanent && sudo firewall-cmd --reload", portSpec),
		}
		stateOut, stateErr := exec.CommandContext(probeCtx, fwBin, "--state").CombinedOutput()
		if stateErr != nil || !strings.Contains(strings.ToLower(string(stateOut)), "running") {
			st.Open = true
			st.Detail = "Firewall komputer ini tidak aktif, jadi HP dan komputer lain boleh membuka ujian."
			return st
		}
		st.Active = true
		queryOut, _ := exec.CommandContext(probeCtx, fwBin, "--query-port="+portSpec).CombinedOutput()
		st.RuleExists = strings.TrimSpace(strings.ToLower(string(queryOut))) == "yes"
		st.Open = st.RuleExists
		st.Detail = firewallDetail(st.Open)
		return st
	}

	return FirewallStatus{
		Backend:      "none",
		Open:         true,
		Port:         port,
		RuleName:     ruleName,
		OpenCommand:  fmt.Sprintf("sudo ufw allow %s", portSpec),
		CloseCommand: fmt.Sprintf("sudo ufw delete allow %s", portSpec),
		Detail:       "Komputer ini tidak memakai firewall, jadi HP dan komputer lain boleh membuka ujian.",
	}
}

const ufwConfPath = "/etc/ufw/ufw.conf"

// ufwEnabled reads the setting every user may read. Unsure means enabled, so nobody relies on a guess.
func ufwEnabled(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.EqualFold(key, "ENABLED") {
			return !strings.EqualFold(strings.Trim(value, `"' `), "no")
		}
	}
	return true
}

// ufwAllows looks for "3000/tcp  ALLOW ..." or "3000  ALLOW ..." for any sender.
func ufwAllows(status string, port int) bool {
	for _, line := range strings.Split(status, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && (fields[0] == strconv.Itoa(port) || fields[0] == strconv.Itoa(port)+"/tcp") &&
			fields[1] == "ALLOW" && strings.Contains(line, "Anywhere") {
			return true
		}
	}
	return false
}

func firewallDetail(open bool) string {
	if open {
		return "HP dan komputer lain di jaringan ini boleh membuka ujian."
	}
	return "Firewall belum mengizinkan HP dan komputer lain membuka ujian. Tekan Izinkan."
}

// OpenFirewallPort opens inbound TCP traffic on port using ufw or firewall-cmd via pkexec (or direct root).
func OpenFirewallPort(ctx context.Context, port int) ActionResult {
	return manageLinuxFirewallPort(ctx, port, true)
}

// CloseFirewallPort removes the inbound TCP rule for port.
func CloseFirewallPort(ctx context.Context, port int) ActionResult {
	return manageLinuxFirewallPort(ctx, port, false)
}

func manageLinuxFirewallPort(ctx context.Context, port int, allow bool) ActionResult {
	if err := ValidatePort(port); err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	portSpec := strconv.Itoa(port) + "/tcp"
	st := GetFirewallStatus(ctx, port)
	manual := st.OpenCommand
	if !allow {
		manual = st.CloseCommand
	}

	if !st.Available {
		return ActionResult{
			Success:       false,
			Message:       "Komputer ini tidak memakai firewall, jadi tidak ada izin yang perlu diubah.",
			ManualCommand: manual,
		}
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	switch st.Backend {
	case "ufw":
		var args []string
		if allow {
			args = []string{"ufw", "allow", portSpec, "comment", "Aether CBT"}
		} else {
			args = []string{"ufw", "delete", "allow", portSpec}
		}
		return runPrivilegedLinux(cmdCtx, args, manual, allow, port)
	case "firewalld":
		flag := "--add-port=" + portSpec
		if !allow {
			flag = "--remove-port=" + portSpec
		}
		res1 := runPrivilegedLinux(cmdCtx, []string{"firewall-cmd", "--permanent", flag}, manual, allow, port)
		if !res1.Success {
			return res1
		}
		return runPrivilegedLinux(cmdCtx, []string{"firewall-cmd", "--reload"}, manual, allow, port)
	default:
		return ActionResult{
			Success:       false,
			Message:       "Backend firewall tidak dikenali.",
			ManualCommand: manual,
		}
	}
}

func runPrivilegedLinux(ctx context.Context, args []string, manualCmd string, allow bool, port int) ActionResult {
	if len(args) == 0 {
		return ActionResult{Success: false, Message: "perintah kosong", ManualCommand: manualCmd}
	}

	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.CommandContext(ctx, args[0], args[1:]...)
	} else {
		pkexecBin, err := exec.LookPath("pkexec")
		if err != nil {
			return ActionResult{
				Success:        false,
				NeedsElevation: true,
				Message:        "pkexec tidak tersedia. Jalankan perintah berikut di terminal dengan hak administrator:",
				ManualCommand:  manualCmd,
			}
		}
		cmd = exec.CommandContext(ctx, pkexecBin, args...)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return ActionResult{
			Success:        false,
			NeedsElevation: true,
			Message:        fmt.Sprintf("Izin belum berubah (%s).", msg),
			ManualCommand:  manualCmd,
		}
	}

	message := "HP dan komputer lain sekarang boleh membuka ujian."
	if !allow {
		message = "Izin dicabut. Perangkat lain tidak bisa membuka ujian."
	}
	return ActionResult{Success: true, Message: message}
}
