package sysops

import "testing"

func TestValidateStaticIPConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		cfg     StaticIPConfig
		wantErr bool
	}{
		{
			name: "valid lan static ip",
			cfg: StaticIPConfig{
				InterfaceName: "Ethernet",
				IPv4:          "192.168.10.20",
				PrefixLen:     24,
				Gateway:       "192.168.10.1",
				DNSPrimary:    "192.168.10.1",
				DNSSecondary:  "8.8.8.8",
			},
			wantErr: false,
		},
		{
			name: "shell metacharacters in interface rejected",
			cfg: StaticIPConfig{
				InterfaceName: "eth0; rm -rf /",
				IPv4:          "192.168.10.20",
				PrefixLen:     24,
				Gateway:       "192.168.10.1",
			},
			wantErr: true,
		},
		{
			name: "gateway outside subnet rejected",
			cfg: StaticIPConfig{
				InterfaceName: "eth0",
				IPv4:          "192.168.10.20",
				PrefixLen:     24,
				Gateway:       "192.168.20.1",
			},
			wantErr: true,
		},
		{
			name: "ip equals gateway rejected",
			cfg: StaticIPConfig{
				InterfaceName: "eth0",
				IPv4:          "192.168.10.1",
				PrefixLen:     24,
				Gateway:       "192.168.10.1",
			},
			wantErr: true,
		},
		{
			name: "loopback rejected",
			cfg: StaticIPConfig{
				InterfaceName: "eth0",
				IPv4:          "127.0.0.1",
				PrefixLen:     8,
				Gateway:       "127.0.0.2",
			},
			wantErr: true,
		},
		{
			name: "invalid prefix rejected",
			cfg: StaticIPConfig{
				InterfaceName: "eth0",
				IPv4:          "192.168.1.5",
				PrefixLen:     32,
				Gateway:       "192.168.1.1",
			},
			wantErr: true,
		},
		{
			name: "invalid dns rejected",
			cfg: StaticIPConfig{
				InterfaceName: "eth0",
				IPv4:          "192.168.1.5",
				PrefixLen:     24,
				Gateway:       "192.168.1.1",
				DNSPrimary:    "not-an-ip",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateStaticIPConfig(tt.cfg)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateStaticIPConfig() err = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestParseProcNetRoute(t *testing.T) {
	t.Parallel()

	sample := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
enp0s3	00000000	0101A8C0	0003	0	0	100	00000000	0	0	0
enp0s3	0001A8C0	00000000	0001	0	0	100	00FFFFFF	0	0	0
wlan0	00000000	FE00A8C0	0003	0	0	600	00000000	0	0	0
`
	gws := ParseProcNetRoute(sample)
	if gws["enp0s3"] != "192.168.1.1" {
		t.Errorf("enp0s3 gateway = %q, want 192.168.1.1", gws["enp0s3"])
	}
	if gws["wlan0"] != "192.168.0.254" {
		t.Errorf("wlan0 gateway = %q, want 192.168.0.254", gws["wlan0"])
	}
}

func TestParseWindowsNetsh(t *testing.T) {
	t.Parallel()

	addrSample := `
Configuration for interface "Ethernet"
    DHCP enabled:                         Yes
    IP Address:                           192.168.1.25
    Subnet Prefix:                        192.168.1.0/24 (mask 255.255.255.0)
    Default Gateway:                      192.168.1.1
    Gateway Metric:                       0
    InterfaceMetric:                      25

Configuration for interface "Wi-Fi"
    DHCP enabled:                         No
    IP Address:                           10.10.0.5
    Default Gateway:                      10.10.0.1
`
	dnsSample := `
Configuration for interface "Ethernet"
    DNS servers configured through DHCP:  192.168.1.1
                                          8.8.8.8
`
	info := ParseWindowsNetshAddresses(addrSample)
	ParseWindowsNetshDNS(dnsSample, info)

	eth := info["Ethernet"]
	if eth == nil || eth.Gateway != "192.168.1.1" || eth.DHCP != "dhcp" || len(eth.DNS) != 2 {
		t.Fatalf("unexpected Ethernet info: %+v", eth)
	}
	wifi := info["Wi-Fi"]
	if wifi == nil || wifi.Gateway != "10.10.0.1" || wifi.DHCP != "static" {
		t.Fatalf("unexpected Wi-Fi info: %+v", wifi)
	}
}

func TestParsePingLatencyMs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		output string
		want   int64
	}{
		{name: "linux ping", output: "64 bytes from 192.168.1.1: icmp_seq=1 ttl=64 time=1.84 ms", want: 2},
		{name: "windows sub-ms", output: "Reply from 192.168.1.1: bytes=32 time<1ms TTL=64", want: 1},
		{name: "windows 12ms", output: "Reply from 192.168.1.1: bytes=32 time=12ms TTL=64", want: 12},
		{name: "no match", output: "Request timed out.", want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ParsePingLatencyMs(tt.output); got != tt.want {
				t.Errorf("ParsePingLatencyMs() = %d, want %d", got, tt.want)
			}
		})
	}
}
