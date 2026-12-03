//go:build linux

package sysops

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ListNetworkInterfaces discovers active IPv4 Ethernet & Wi-Fi interfaces on Linux
// along with subnet masks, default gateways, and DNS servers.
func ListNetworkInterfaces(ctx context.Context) ([]NetworkInterface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []NetworkInterface{}, fmt.Errorf("list network interfaces: %w", err)
	}

	gateways := readLinuxGateways()
	globalDNS := readLinuxResolvConfDNS()
	nmState := readLinuxNMDeviceState(ctx)

	result := make([]NetworkInterface, 0)
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualInterfaceName(iface.Name) {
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
			gw := gateways[iface.Name]
			dhcp := "unknown"
			if st, ok := nmState[iface.Name]; ok && st != "" {
				dhcp = st
			}
			dnsCopy := make([]string, len(globalDNS))
			copy(dnsCopy, globalDNS)

			result = append(result, NetworkInterface{
				Name:           iface.Name,
				Kind:           detectLinuxInterfaceKind(iface.Name),
				IPv4:           v4.String(),
				SubnetMask:     PrefixToSubnetMask(ones),
				PrefixLen:      ones,
				Gateway:        gw,
				DNSServers:     dnsCopy,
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

// TestRouterReachability tests reachability and round-trip latency to gatewayIP with a bounded timeout.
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

	// 1. Prefer ICMP ping via OS binary with discrete validated args.
	if pingBin, lookErr := exec.LookPath("ping"); lookErr == nil {
		start := time.Now()
		cmd := exec.CommandContext(probeCtx, pingBin, "-c", "1", "-W", "2", target)
		out, runErr := cmd.CombinedOutput()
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
	}

	// 2. Fallback TCP dial to common router admin/DNS ports.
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

func readLinuxGateways() map[string]string {
	raw, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return map[string]string{}
	}
	return ParseProcNetRoute(string(raw))
}

func readLinuxResolvConfDNS() []string {
	f, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return []string{}
	}
	defer f.Close()

	dns := []string{}
	seen := map[string]struct{}{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "nameserver") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if addr, err := netip.ParseAddr(fields[1]); err == nil && addr.Is4() {
			s := addr.String()
			if _, dup := seen[s]; !dup {
				seen[s] = struct{}{}
				dns = append(dns, s)
			}
		}
	}
	return dns
}

func readLinuxNMDeviceState(ctx context.Context) map[string]string {
	out := map[string]string{}
	nmcli, err := exec.LookPath("nmcli")
	if err != nil {
		return out
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(cctx, nmcli, "-t", "-f", "DEVICE,UUID", "connection", "show", "--active").Output()
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			continue
		}
		dev, uuid := parts[0], parts[1]
		mRaw, mErr := exec.CommandContext(cctx, nmcli, "-g", "ipv4.method", "connection", "show", uuid).Output()
		if mErr != nil {
			continue
		}
		switch strings.TrimSpace(string(mRaw)) {
		case "auto":
			out[dev] = "dhcp"
		case "manual":
			out[dev] = "static"
		}
	}
	return out
}

func detectLinuxInterfaceKind(name string) string {
	if _, err := os.Stat(filepath.Join("/sys/class/net", name, "wireless")); err == nil {
		return "wifi"
	}
	lower := strings.ToLower(name)
	switch {
	case strings.HasPrefix(lower, "wl"):
		return "wifi"
	case strings.HasPrefix(lower, "en"), strings.HasPrefix(lower, "eth"):
		return "ethernet"
	default:
		return "other"
	}
}

func isVirtualInterfaceName(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range []string{"docker", "br-", "veth", "virbr", "zt", "tailscale", "wg", "tun", "tap"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
