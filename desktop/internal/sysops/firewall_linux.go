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

// GetPrivilegeStatus inspects whether the process runs as root and whether pkexec is available.
func GetPrivilegeStatus() PrivilegeStatus {
	elevated := os.Geteuid() == 0
	_, pkexecErr := exec.LookPath("pkexec")
	hasPkexec := pkexecErr == nil

	detail := "Berjalan sebagai pengguna standar (non-root). Aksi firewall & IP statis akan meminta otorisasi sistem (pkexec)."
	if elevated {
		detail = "Berjalan dengan hak akses root."
	} else if !hasPkexec {
		detail = "Berjalan sebagai pengguna standar dan pkexec tidak ditemukan. Gunakan perintah manual yang disediakan."
	}
	return PrivilegeStatus{
		OS:            "linux",
		IsElevated:    elevated,
		CanElevateGUI: hasPkexec,
		Detail:        detail,
	}
}

// RelaunchElevated is a no-op helper on Linux where pkexec handles per-action elevation cleanly.
func RelaunchElevated() ActionResult {
	return ActionResult{
		Success: false,
		Message: "Di Linux, aplikasi tidak perlu dijalankan penuh sebagai root; izin diminta otomatis per aksi melalui dialog sistem (pkexec).",
	}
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
		out, runErr := exec.CommandContext(probeCtx, ufwBin, "status").CombinedOutput()
		text := string(out)
		lower := strings.ToLower(text)
		switch {
		case runErr != nil && (strings.Contains(lower, "root") || strings.Contains(lower, "permission")):
			st.NeedsElevation = true
			st.Detail = "UFW terdeteksi. Status detail memerlukan otorisasi administrator saat membuka/menutup port."
		case strings.Contains(lower, "status: inactive"):
			st.Active = false
			st.Detail = "Firewall UFW tidak aktif — port ujian dapat diakses dari jaringan LAN."
		case strings.Contains(lower, "status: active"):
			st.Active = true
			if strings.Contains(lower, portSpec) && strings.Contains(lower, "allow") {
				st.RuleExists = true
				st.Detail = fmt.Sprintf("UFW aktif dan port %d/tcp sudah diizinkan.", port)
			} else {
				st.Detail = fmt.Sprintf("UFW aktif dan port %d/tcp belum memiliki aturan izin.", port)
			}
		default:
			st.Detail = "UFW terdeteksi. Klik Buka Port untuk memastikan akses LAN peserta terbuka."
		}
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
			st.Active = false
			st.Detail = "Firewalld terpasang tetapi tidak sedang aktif."
			return st
		}
		st.Active = true
		queryOut, _ := exec.CommandContext(probeCtx, fwBin, "--query-port="+portSpec).CombinedOutput()
		if strings.TrimSpace(strings.ToLower(string(queryOut))) == "yes" {
			st.RuleExists = true
			st.Detail = fmt.Sprintf("Firewalld aktif dan port %d/tcp sudah terbuka.", port)
		} else {
			st.Detail = fmt.Sprintf("Firewalld aktif dan port %d/tcp belum terbuka.", port)
		}
		return st
	}

	return FirewallStatus{
		Backend:      "none",
		Available:    false,
		Active:       false,
		Port:         port,
		RuleName:     ruleName,
		OpenCommand:  fmt.Sprintf("sudo ufw allow %s", portSpec),
		CloseCommand: fmt.Sprintf("sudo ufw delete allow %s", portSpec),
		Detail:       "Tidak ada firewall UFW/firewalld aktif yang terdeteksi.",
	}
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
			Message:       "Firewall UFW atau firewalld tidak terpasang di sistem ini.",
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
			Message:        fmt.Sprintf("Gagal memperbarui aturan firewall (%s). Anda dapat menyalin perintah manual di bawah.", msg),
			ManualCommand:  manualCmd,
		}
	}

	verb := "dibuka"
	if !allow {
		verb = "ditutup"
	}
	return ActionResult{
		Success: true,
		Message: fmt.Sprintf("Port %d/tcp berhasil %s pada firewall.", port, verb),
	}
}
