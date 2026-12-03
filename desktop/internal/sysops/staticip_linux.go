//go:build linux

package sysops

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ApplyStaticIP configures a validated static IPv4 address on a Linux NetworkManager device
// using pkexec nmcli (discrete arguments, zero shell interpolation).
func ApplyStaticIP(ctx context.Context, cfg StaticIPConfig) ActionResult {
	if err := ValidateStaticIPConfig(cfg); err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	if !interfaceExists(ctx, cfg.InterfaceName) {
		return ActionResult{
			Success: false,
			Message: fmt.Sprintf("Adapter %q tidak ditemukan pada sistem saat ini.", cfg.InterfaceName),
		}
	}

	cidr := fmt.Sprintf("%s/%d", strings.TrimSpace(cfg.IPv4), cfg.PrefixLen)
	dnsList := buildDNSArg(cfg.DNSPrimary, cfg.DNSSecondary)

	connUUID, err := resolveLinuxNMConnectionUUID(ctx, cfg.InterfaceName)
	if err != nil {
		manual := fmt.Sprintf(
			"sudo nmcli connection modify <nama-koneksi> ipv4.method manual ipv4.addresses %s ipv4.gateway %s",
			cidr,
			strings.TrimSpace(cfg.Gateway),
		)
		if dnsList != "" {
			manual += fmt.Sprintf(` ipv4.dns "%s"`, dnsList)
		}
		return ActionResult{
			Success:       false,
			Message:       err.Error(),
			ManualCommand: manual,
		}
	}

	modifyArgs := []string{
		"nmcli", "connection", "modify", connUUID,
		"ipv4.method", "manual",
		"ipv4.addresses", cidr,
		"ipv4.gateway", strings.TrimSpace(cfg.Gateway),
	}
	if dnsList != "" {
		modifyArgs = append(modifyArgs, "ipv4.dns", dnsList)
	} else {
		modifyArgs = append(modifyArgs, "ipv4.dns", "")
	}

	manual := fmt.Sprintf(
		"sudo nmcli connection modify %s ipv4.method manual ipv4.addresses %s ipv4.gateway %s && sudo nmcli connection up %s",
		connUUID,
		cidr,
		strings.TrimSpace(cfg.Gateway),
		connUUID,
	)

	cmdCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	if res := runPrivilegedNMCLI(cmdCtx, modifyArgs, manual); !res.Success {
		return res
	}
	if res := runPrivilegedNMCLI(cmdCtx, []string{"nmcli", "connection", "up", connUUID}, manual); !res.Success {
		return res
	}

	return ActionResult{
		Success: true,
		Message: fmt.Sprintf("IP statis %s (gateway %s) berhasil diterapkan pada %s.", cidr, cfg.Gateway, cfg.InterfaceName),
	}
}

// RevertToDHCP resets the chosen Linux NetworkManager interface back to automatic DHCP.
func RevertToDHCP(ctx context.Context, ifaceName string) ActionResult {
	if err := ValidateInterfaceName(ifaceName); err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	if !interfaceExists(ctx, ifaceName) {
		return ActionResult{
			Success: false,
			Message: fmt.Sprintf("Adapter %q tidak ditemukan pada sistem saat ini.", ifaceName),
		}
	}

	connUUID, err := resolveLinuxNMConnectionUUID(ctx, ifaceName)
	if err != nil {
		return ActionResult{
			Success:       false,
			Message:       err.Error(),
			ManualCommand: "sudo nmcli connection modify <nama-koneksi> ipv4.method auto ipv4.addresses \"\" ipv4.gateway \"\" ipv4.dns \"\"",
		}
	}

	manual := fmt.Sprintf(
		`sudo nmcli connection modify %s ipv4.method auto ipv4.addresses "" ipv4.gateway "" ipv4.dns "" && sudo nmcli connection up %s`,
		connUUID,
		connUUID,
	)

	cmdCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	modifyArgs := []string{
		"nmcli", "connection", "modify", connUUID,
		"ipv4.method", "auto",
		"ipv4.addresses", "",
		"ipv4.gateway", "",
		"ipv4.dns", "",
	}
	if res := runPrivilegedNMCLI(cmdCtx, modifyArgs, manual); !res.Success {
		return res
	}
	if res := runPrivilegedNMCLI(cmdCtx, []string{"nmcli", "connection", "up", connUUID}, manual); !res.Success {
		return res
	}

	return ActionResult{
		Success: true,
		Message: fmt.Sprintf("Adapter %s berhasil dikembalikan ke DHCP (otomatis).", ifaceName),
	}
}

func interfaceExists(ctx context.Context, name string) bool {
	ifaces, err := ListNetworkInterfaces(ctx)
	if err != nil {
		return false
	}
	for _, it := range ifaces {
		if it.Name == name {
			return true
		}
	}
	return false
}

func resolveLinuxNMConnectionUUID(ctx context.Context, device string) (string, error) {
	nmcli, err := exec.LookPath("nmcli")
	if err != nil {
		return "", fmt.Errorf("NetworkManager (nmcli) tidak ditemukan pada sistem Linux ini")
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, nmcli, "-t", "-f", "DEVICE,UUID", "connection", "show", "--active").Output()
	if err != nil {
		return "", fmt.Errorf("gagal membaca profil koneksi aktif NetworkManager: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) == 2 && parts[0] == device && parts[1] != "" {
			return parts[1], nil
		}
	}
	return "", fmt.Errorf("tidak ada profil koneksi NetworkManager aktif untuk adapter %q", device)
}

func runPrivilegedNMCLI(ctx context.Context, args []string, manualCmd string) ActionResult {
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.CommandContext(ctx, args[0], args[1:]...)
	} else {
		pkexecBin, err := exec.LookPath("pkexec")
		if err != nil {
			return ActionResult{
				Success:        false,
				NeedsElevation: true,
				Message:        "pkexec tidak tersedia. Jalankan perintah berikut di terminal:",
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
			Message:        fmt.Sprintf("Gagal mengubah pengaturan IP (%s).", msg),
			ManualCommand:  manualCmd,
		}
	}
	return ActionResult{Success: true}
}

func buildDNSArg(primary, secondary string) string {
	list := []string{}
	if p := strings.TrimSpace(primary); p != "" {
		list = append(list, p)
	}
	if s := strings.TrimSpace(secondary); s != "" {
		list = append(list, s)
	}
	return strings.Join(list, " ")
}
