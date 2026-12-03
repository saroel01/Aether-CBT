package sysops

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// ValidatePort validates TCP ports allowed for exam hosting and firewall rules.
func ValidatePort(port int) error {
	if port == 80 || port == 443 {
		return nil
	}
	if port < 1024 || port > 65535 {
		return fmt.Errorf("port %d tidak valid (gunakan 80, 443, atau 1024..65535)", port)
	}
	return nil
}

// ValidateInterfaceName rejects empty names, overly long strings, or shell metacharacters.
func ValidateInterfaceName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return errors.New("nama adapter jaringan wajib dipilih")
	}
	if len(trimmed) > 64 {
		return errors.New("nama adapter jaringan terlalu panjang")
	}
	for _, r := range trimmed {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == ' ' || r == '-' || r == '_' || r == '.' || r == '(' || r == ')' || r == '*':
		default:
			return fmt.Errorf("nama adapter %q mengandung karakter tidak diizinkan", name)
		}
	}
	return nil
}

// ValidateIPv4 validates that raw is a clean unicast IPv4 address (not loopback/unspecified/multicast).
func ValidateIPv4(raw string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !addr.Is4() {
		return netip.Addr{}, fmt.Errorf("alamat IPv4 %q tidak valid", raw)
	}
	if addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() {
		return netip.Addr{}, fmt.Errorf("alamat IPv4 %q tidak dapat digunakan untuk jaringan LAN", raw)
	}
	return addr, nil
}

// ValidateStaticIPConfig performs strict validation on static IPv4 settings including
// checking that the gateway lies inside the configured IPv4 subnet.
func ValidateStaticIPConfig(cfg StaticIPConfig) error {
	if err := ValidateInterfaceName(cfg.InterfaceName); err != nil {
		return err
	}
	ip, err := ValidateIPv4(cfg.IPv4)
	if err != nil {
		return fmt.Errorf("IP statis tidak valid: %w", err)
	}
	if cfg.PrefixLen < 8 || cfg.PrefixLen > 30 {
		return fmt.Errorf("panjang prefix /%d tidak valid (harus antara /8 hingga /30)", cfg.PrefixLen)
	}
	gw, err := ValidateIPv4(cfg.Gateway)
	if err != nil {
		return fmt.Errorf("gateway (IP router) tidak valid: %w", err)
	}
	if ip == gw {
		return errors.New("alamat IP statis tidak boleh sama dengan IP gateway/router")
	}
	prefix := netip.PrefixFrom(ip, cfg.PrefixLen).Masked()
	if !prefix.Contains(gw) {
		return fmt.Errorf("gateway %s tidak berada dalam subnet yang sama dengan %s/%d", gw.String(), ip.String(), cfg.PrefixLen)
	}
	if strings.TrimSpace(cfg.DNSPrimary) != "" {
		if _, err := ValidateIPv4(cfg.DNSPrimary); err != nil {
			return fmt.Errorf("DNS utama tidak valid: %w", err)
		}
	}
	if strings.TrimSpace(cfg.DNSSecondary) != "" {
		if _, err := ValidateIPv4(cfg.DNSSecondary); err != nil {
			return fmt.Errorf("DNS sekunder tidak valid: %w", err)
		}
	}
	return nil
}

// PrefixToSubnetMask converts a CIDR prefix length (e.g. 24) to dotted IPv4 mask ("255.255.255.0").
func PrefixToSubnetMask(prefixLen int) string {
	mask := net.CIDRMask(prefixLen, 32)
	if len(mask) != 4 {
		return "255.255.255.0"
	}
	return fmt.Sprintf("%d.%d.%d.%d", mask[0], mask[1], mask[2], mask[3])
}

// FirewallRuleName returns the deterministic Windows/Linux rule display name for a port.
func FirewallRuleName(port int) string {
	return fmt.Sprintf("Aether CBT (Port %d)", port)
}

// ParseProcNetRoute extracts default gateway IPv4 per interface from Linux /proc/net/route content.
func ParseProcNetRoute(content string) map[string]string {
	gateways := make(map[string]string)
	scanner := bufio.NewScanner(strings.NewReader(content))
	first := true
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if first {
			first = false
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		iface := fields[0]
		dest := fields[1]
		gwHex := fields[2]
		flagsHex := fields[3]
		if dest != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(flagsHex, 16, 32)
		if err != nil || flags&0x2 == 0 { // RTF_GATEWAY
			continue
		}
		gwIP, ok := decodeLittleEndianHexIPv4(gwHex)
		if ok {
			if _, exists := gateways[iface]; !exists {
				gateways[iface] = gwIP
			}
		}
	}
	return gateways
}

func decodeLittleEndianHexIPv4(hexStr string) (string, bool) {
	if len(hexStr) != 8 {
		return "", false
	}
	raw, err := hex.DecodeString(hexStr)
	if err != nil || len(raw) != 4 {
		return "", false
	}
	// /proc/net/route stores IPv4 addresses in host byte order (little-endian on x86_64/arm64).
	return fmt.Sprintf("%d.%d.%d.%d", raw[3], raw[2], raw[1], raw[0]), true
}

// NetshInterfaceInfo holds gateway, DHCP state, and DNS parsed from Windows netsh output.
type NetshInterfaceInfo struct {
	Gateway string
	DHCP    string
	DNS     []string
}

// ParseWindowsNetshAddresses parses `netsh interface ipv4 show addresses` output.
func ParseWindowsNetshAddresses(content string) map[string]*NetshInterfaceInfo {
	result := make(map[string]*NetshInterfaceInfo)
	var current *NetshInterfaceInfo

	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		// Matches English "Configuration for interface \"Ethernet\"" or localized variants containing quotes.
		if idx := strings.Index(line, `"`); idx >= 0 {
			if end := strings.LastIndex(line, `"`); end > idx {
				ifaceName := strings.TrimSpace(line[idx+1 : end])
				if ifaceName != "" {
					info := &NetshInterfaceInfo{
						DHCP: "unknown",
						DNS:  []string{},
					}
					result[ifaceName] = info
					current = info
					continue
				}
			}
		}
		if current == nil {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "dhcp") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				val := strings.ToLower(strings.TrimSpace(parts[1]))
				if val == "yes" || val == "ya" || val == "true" {
					current.DHCP = "dhcp"
				} else if val == "no" || val == "tidak" || val == "false" {
					current.DHCP = "static"
				}
			}
		}
		if strings.Contains(lower, "gateway") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				candidate := strings.TrimSpace(parts[1])
				if addr, err := netip.ParseAddr(candidate); err == nil && addr.Is4() {
					current.Gateway = addr.String()
				}
			}
		}
	}
	return result
}

// ParseWindowsNetshDNS parses `netsh interface ipv4 show dnsservers` output and merges into infoMap.
func ParseWindowsNetshDNS(content string, infoMap map[string]*NetshInterfaceInfo) {
	var current *NetshInterfaceInfo
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if idx := strings.Index(line, `"`); idx >= 0 {
			if end := strings.LastIndex(line, `"`); end > idx {
				ifaceName := strings.TrimSpace(line[idx+1 : end])
				if ifaceName != "" {
					info, ok := infoMap[ifaceName]
					if !ok {
						info = &NetshInterfaceInfo{DHCP: "unknown", DNS: []string{}}
						infoMap[ifaceName] = info
					}
					current = info
					continue
				}
			}
		}
		if current == nil {
			continue
		}
		// Extract any IPv4 address from either "key: 8.8.8.8" or continuation lines "1.1.1.1".
		candidate := line
		if parts := strings.SplitN(line, ":", 2); len(parts) == 2 {
			candidate = strings.TrimSpace(parts[1])
		}
		if addr, err := netip.ParseAddr(candidate); err == nil && addr.Is4() {
			current.DNS = append(current.DNS, addr.String())
		}
	}
}

// ParsePingLatencyMs extracts the round-trip latency in ms from Linux/Windows ping output.
func ParsePingLatencyMs(output string) int64 {
	lower := strings.ToLower(output)
	for _, token := range []string{"time=", "time<", "waktu=", "waktu<"} {
		idx := strings.Index(lower, token)
		if idx < 0 {
			continue
		}
		rest := lower[idx+len(token):]
		var numBuf strings.Builder
		for _, r := range rest {
			if (r >= '0' && r <= '9') || r == '.' {
				numBuf.WriteRune(r)
				continue
			}
			break
		}
		if val, err := strconv.ParseFloat(numBuf.String(), 64); err == nil {
			if val < 1 {
				return 1
			}
			return int64(val + 0.5)
		}
	}
	return 0
}
