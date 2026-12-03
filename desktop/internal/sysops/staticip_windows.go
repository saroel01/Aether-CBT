//go:build windows

package sysops

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// ApplyStaticIP configures a validated static IPv4 address on a Windows 10/11 adapter
// using hidden netsh invocations (zero console flash, discrete arguments).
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

	mask := PrefixToSubnetMask(cfg.PrefixLen)
	ip := strings.TrimSpace(cfg.IPv4)
	gw := strings.TrimSpace(cfg.Gateway)
	manualCmd := fmt.Sprintf(
		`netsh interface ipv4 set address name="%s" source=static addr=%s mask=%s gateway=%s gwmetric=1`,
		cfg.InterfaceName,
		ip,
		mask,
		gw,
	)

	if !windows.GetCurrentProcessToken().IsElevated() {
		return ActionResult{
			Success:        false,
			NeedsElevation: true,
			Message:        "Diperlukan hak Administrator (UAC) untuk mengubah pengaturan IP Statis di Windows.",
			ManualCommand:  manualCmd,
		}
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	out, err := hiddenCmd(
		cmdCtx,
		"netsh", "interface", "ipv4", "set", "address",
		"name="+cfg.InterfaceName,
		"source=static",
		"addr="+ip,
		"mask="+mask,
		"gateway="+gw,
		"gwmetric=1",
	).CombinedOutput()
	if err != nil {
		return ActionResult{
			Success:       false,
			Message:       fmt.Sprintf("Gagal menerapkan IP statis: %s", strings.TrimSpace(string(out))),
			ManualCommand: manualCmd,
		}
	}

	if dns1 := strings.TrimSpace(cfg.DNSPrimary); dns1 != "" {
		_, _ = hiddenCmd(
			cmdCtx,
			"netsh", "interface", "ipv4", "set", "dnsservers",
			"name="+cfg.InterfaceName,
			"source=static",
			"addr="+dns1,
			"register=primary",
			"validate=no",
		).CombinedOutput()
		if dns2 := strings.TrimSpace(cfg.DNSSecondary); dns2 != "" {
			_, _ = hiddenCmd(
				cmdCtx,
				"netsh", "interface", "ipv4", "add", "dnsservers",
				"name="+cfg.InterfaceName,
				"addr="+dns2,
				"index=2",
				"validate=no",
			).CombinedOutput()
		}
	}

	return ActionResult{
		Success: true,
		Message: fmt.Sprintf("IP statis %s/%d (gateway %s) berhasil diterapkan pada %s.", ip, cfg.PrefixLen, gw, cfg.InterfaceName),
	}
}

// RevertToDHCP restores automatic DHCP IP and DNS configuration on Windows 10/11.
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

	manualCmd := fmt.Sprintf(
		`netsh interface ipv4 set address name="%s" source=dhcp && netsh interface ipv4 set dnsservers name="%s" source=dhcp`,
		ifaceName,
		ifaceName,
	)

	if !windows.GetCurrentProcessToken().IsElevated() {
		return ActionResult{
			Success:        false,
			NeedsElevation: true,
			Message:        "Diperlukan hak Administrator (UAC) untuk mengembalikan adapter ke DHCP.",
			ManualCommand:  manualCmd,
		}
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	out, err := hiddenCmd(
		cmdCtx,
		"netsh", "interface", "ipv4", "set", "address",
		"name="+ifaceName,
		"source=dhcp",
	).CombinedOutput()
	if err != nil {
		return ActionResult{
			Success:       false,
			Message:       fmt.Sprintf("Gagal mengembalikan IP ke DHCP: %s", strings.TrimSpace(string(out))),
			ManualCommand: manualCmd,
		}
	}

	_, _ = hiddenCmd(
		cmdCtx,
		"netsh", "interface", "ipv4", "set", "dnsservers",
		"name="+ifaceName,
		"source=dhcp",
	).CombinedOutput()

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
