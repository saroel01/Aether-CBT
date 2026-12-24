//go:build windows

package sysops

import (
	"context"
	"fmt"
	"strings"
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

	err := asAdmin(ctx, adminTask{Kind: "static", Static: cfg}, func(ctx context.Context) error { return setStaticIP(ctx, cfg) })
	return adminResult(err, fmt.Sprintf("Alamat tetap %s sudah dipakai di %s.", ip, cfg.InterfaceName), "Alamat belum berubah.", manualCmd)
}

func setStaticIP(ctx context.Context, cfg StaticIPConfig) error {
	if err := netsh(ctx, "interface", "ipv4", "set", "address", "name="+cfg.InterfaceName, "source=static",
		"addr="+strings.TrimSpace(cfg.IPv4), "mask="+PrefixToSubnetMask(cfg.PrefixLen),
		"gateway="+strings.TrimSpace(cfg.Gateway), "gwmetric=1"); err != nil {
		return err
	}
	dns1, dns2 := strings.TrimSpace(cfg.DNSPrimary), strings.TrimSpace(cfg.DNSSecondary)
	if dns1 == "" {
		return nil
	}
	// The exam needs no DNS, so trouble here does not undo the address.
	_ = netsh(ctx, "interface", "ipv4", "set", "dnsservers", "name="+cfg.InterfaceName, "source=static",
		"addr="+dns1, "register=primary", "validate=no")
	if dns2 != "" {
		_ = netsh(ctx, "interface", "ipv4", "add", "dnsservers", "name="+cfg.InterfaceName, "addr="+dns2, "index=2", "validate=no")
	}
	return nil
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

	task := adminTask{Kind: "dhcp", Static: StaticIPConfig{InterfaceName: ifaceName}}
	err := asAdmin(ctx, task, func(ctx context.Context) error { return setDHCP(ctx, ifaceName) })
	return adminResult(err, fmt.Sprintf("%s sekarang memakai alamat otomatis dari router.", ifaceName), "Alamat belum berubah.", manualCmd)
}

func setDHCP(ctx context.Context, ifaceName string) error {
	if err := netsh(ctx, "interface", "ipv4", "set", "address", "name="+ifaceName, "source=dhcp"); err != nil {
		return err
	}
	_ = netsh(ctx, "interface", "ipv4", "set", "dnsservers", "name="+ifaceName, "source=dhcp")
	return nil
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
