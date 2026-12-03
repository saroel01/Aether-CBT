package ops

import (
	"net"
	"sort"
)

// LANIPv4Addresses returns sorted non-loopback, non-link-local IPv4 addresses
// of active network interfaces across Windows, Linux, and macOS.
func LANIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			v4 := ip.To4()
			if v4 == nil {
				continue
			}
			s := v4.String()
			if _, dup := seen[s]; !dup {
				seen[s] = struct{}{}
				ips = append(ips, s)
			}
		}
	}
	sort.Strings(ips)
	return ips
}
