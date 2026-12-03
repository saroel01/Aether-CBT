package sysops

// NetworkInterface describes an active LAN/Wi-Fi adapter with IPv4 routing info.
type NetworkInterface struct {
	Name           string   `json:"name"`
	Kind           string   `json:"kind"` // "ethernet", "wifi", "other"
	IPv4           string   `json:"ipv4"`
	SubnetMask     string   `json:"subnetMask"`
	PrefixLen      int      `json:"prefixLen"`
	Gateway        string   `json:"gateway"`
	DNSServers     []string `json:"dnsServers"`
	MAC            string   `json:"mac"`
	DHCP           string   `json:"dhcp"` // "dhcp", "static", "unknown"
	IsDefaultRoute bool     `json:"isDefaultRoute"`
}

// RouterTestResult holds the result of a bounded reachability/latency check to a router IP.
type RouterTestResult struct {
	GatewayIP string `json:"gatewayIp"`
	Reachable bool   `json:"reachable"`
	LatencyMs int64  `json:"latencyMs"`
	Method    string `json:"method"`
	Message   string `json:"message"`
}

// PrivilegeStatus reports OS elevation state and privilege escalation capabilities.
type PrivilegeStatus struct {
	OS            string `json:"os"`
	IsElevated    bool   `json:"isElevated"`
	CanElevateGUI bool   `json:"canElevateGui"` // true on Windows (UAC) or Linux with pkexec
	Detail        string `json:"detail"`
}

// FirewallStatus summarizes whether the exam TCP port is open in the OS firewall.
type FirewallStatus struct {
	Backend        string `json:"backend"` // "windows-advfirewall", "ufw", "firewalld", "none"
	Available      bool   `json:"available"`
	Active         bool   `json:"active"`
	Port           int    `json:"port"`
	RuleExists     bool   `json:"ruleExists"`
	RuleName       string `json:"ruleName"`
	NeedsElevation bool   `json:"needsElevation"`
	OpenCommand    string `json:"openCommand"`
	CloseCommand   string `json:"closeCommand"`
	Detail         string `json:"detail"`
}

// ActionResult reports the outcome of a privileged or OS-level action.
type ActionResult struct {
	Success        bool   `json:"success"`
	NeedsElevation bool   `json:"needsElevation"`
	Message        string `json:"message"`
	ManualCommand  string `json:"manualCommand"`
}

// StaticIPConfig holds validated parameters for applying a static IPv4 configuration.
type StaticIPConfig struct {
	InterfaceName string `json:"interfaceName"`
	IPv4          string `json:"ipv4"`
	PrefixLen     int    `json:"prefixLen"`
	Gateway       string `json:"gateway"`
	DNSPrimary    string `json:"dnsPrimary"`
	DNSSecondary  string `json:"dnsSecondary"`
}

// AutostartStatus reports whether the app starts automatically on user login.
type AutostartStatus struct {
	Enabled  bool   `json:"enabled"`
	Location string `json:"location"`
	Detail   string `json:"detail"`
}
