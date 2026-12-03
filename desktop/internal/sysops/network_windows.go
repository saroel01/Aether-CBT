//go:build windows

package sysops

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"time"
)

func hiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

// ListNetworkInterfaces discovers active IPv4 Ethernet & Wi-Fi adapters on Windows 10/11
// using hidden netsh inspection (zero flashing console windows).
func ListNetworkInterfaces(ctx context.Context) ([]NetworkInterface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []NetworkInterface{}, fmt.Errorf("list network interfaces: %w", err)
	}

	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	infoMap := map[string]*NetshInterfaceInfo{}
	if rawAddr, err := hiddenCmd(probeCtx, "netsh", "interface", "ipv4", "show", "addresses").Output(); err == nil {
		infoMap = ParseWindowsNetshAddresses(string(rawAddr))
	}
	if rawDNS, err := hiddenCmd(probeCtx, "netsh", "interface", "ipv4", "show", "dnsservers").Output(); err == nil {
		ParseWindowsNetshDNS(string(rawDNS), infoMap)
	}

	result := make([]NetworkInterface, 0)
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isWindowsVirtualInterface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() {
				continue
			}
			ones, _ := ipNet.Mask.Size()
			gw := ""
			dhcp := "unknown"
			dns := []string{}
			if meta, ok := infoMap[iface.Name]; ok && meta != nil {
				gw = meta.Gateway
				dhcp = meta.DHCP
				if len(meta.DNS) > 0 {
					dns = append(dns, meta.DNS...)
				}
			}
			result = append(result, NetworkInterface{
				Name:           iface.Name,
				Kind:           detectWindowsInterfaceKind(iface.Name),
				IPv4:           v4.String(),
				SubnetMask:     PrefixToSubnetMask(ones),
				PrefixLen:      ones,
				Gateway:        gw,
				DNSServers:     dns,
				MAC:            iface.HardwareAddr.String(),
				DHCP:           dhcp,
				IsDefaultRoute: gw != "",
			})
		}
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].IsDefaultRoute != result[j].IsDefaultRoute {
			return result[i].IsDefaultRoute
		}
		if result[i].Kind != result[j].Kind {
			return result[i].Kind == "ethernet"
		}
		return result[i].Name < result[j].Name
	})

	return result, nil
}

// TestRouterReachability checks ICMP and TCP reachability to gatewayIP on Windows without console flash.
func TestRouterReachability(ctx context.Context, gatewayIP string) RouterTestResult {
	addr, err := ValidateIPv4(gatewayIP)
	if err != nil {
		return RouterTestResult{
			GatewayIP: gatewayIP,
			Reachable: false,
			Message:   err.Error(),
		}
	}
	target := addr.String()

	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	start := time.Now()
	out, runErr := hiddenCmd(probeCtx, "ping", "-n", "1", "-w", "2000", target).CombinedOutput()
	if runErr == nil {
		lat := ParsePingLatencyMs(string(out))
		if lat <= 0 {
			lat = max(1, time.Since(start).Milliseconds())
		}
		return RouterTestResult{
			GatewayIP: target,
			Reachable: true,
			LatencyMs: lat,
			Method:    "ICMP Ping",
			Message:   fmt.Sprintf("Router %s merespons dalam %d ms", target, lat),
		}
	}

	dialer := net.Dialer{Timeout: 1200 * time.Millisecond}
	for _, port := range []string{"80", "443", "53"} {
		start := time.Now()
		conn, dialErr := dialer.DialContext(probeCtx, "tcp", net.JoinHostPort(target, port))
		if dialErr == nil {
			_ = conn.Close()
			lat := max(1, time.Since(start).Milliseconds())
			return RouterTestResult{
				GatewayIP: target,
				Reachable: true,
				LatencyMs: lat,
				Method:    "TCP:" + port,
				Message:   fmt.Sprintf("Router %s terjangkau lewat port %s (%d ms)", target, port, lat),
			}
		}
	}

	return RouterTestResult{
		GatewayIP: target,
		Reachable: false,
		Message:   fmt.Sprintf("Router %s tidak merespons. Periksa kabel LAN, Wi-Fi, atau IP gateway.", target),
	}
}

func detectWindowsInterfaceKind(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "wi-fi") || strings.Contains(lower, "wifi") || strings.Contains(lower, "wireless"):
		return "wifi"
	case strings.Contains(lower, "ethernet") || strings.Contains(lower, "local area"):
		return "ethernet"
	default:
		return "other"
	}
}

func isWindowsVirtualInterface(name string) bool {
	lower := strings.ToLower(name)
	for _, token := range []string{"vethernet", "wsl", "hyper-v", "vmware", "virtualbox", "loopback", "tailscale", "zerotier"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}
