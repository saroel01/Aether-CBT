package sysops

import (
	"path/filepath"
	"strconv"
	"strings"
)

// FirewallAppRuleName names the inbound rule for this program. The Windows installer uses the same name.
const FirewallAppRuleName = "Aether CBT Proctor"

// evaluateFirewallRules reads Windows Firewall rules as the registry stores them, for example
// "v2.31|Action=Allow|Active=TRUE|Dir=In|Protocol=6|App=C:\...\aether.exe|Name=...|".
// Unlike netsh output this is the same in every display language, and a standard user may read it.
//
// blocked matters as much as allowed: Windows adds block rules when somebody cancels its question
// about the first network use, or has no administrator rights, and a block rule beats an allow rule.
func evaluateFirewallRules(rules []string, exe string, port int, expand func(string) string) (allowed, blocked bool) {
	allowedOn := map[string]bool{}
	for _, raw := range rules {
		rule := map[string][]string{}
		for _, part := range strings.Split(raw, "|") {
			if key, value, ok := strings.Cut(part, "="); ok {
				rule[key] = append(rule[key], value)
			}
		}
		first := func(key string) string {
			if values := rule[key]; len(values) > 0 {
				return values[0]
			}
			return ""
		}
		if !strings.EqualFold(first("Active"), "TRUE") || !strings.EqualFold(first("Dir"), "In") {
			continue
		}
		if protocol := first("Protocol"); protocol != "" && protocol != "6" {
			continue
		}
		app, ports := first("App"), rule["LPort"]
		ranges := rule["LPort2_10"]
		if app != "" {
			if !strings.EqualFold(filepath.Clean(expand(app)), filepath.Clean(exe)) {
				continue
			}
		} else if len(ports) == 0 && len(ranges) == 0 || first("Svc") != "" {
			continue // a rule about something else entirely
		}
		if (len(ports) > 0 || len(ranges) > 0) && !portListed(ports, ranges, port) {
			continue
		}

		if strings.EqualFold(first("Action"), "Block") {
			blocked = true
			continue
		}
		if !strings.EqualFold(first("Action"), "Allow") || limitedToSomeDevices(rule) {
			continue
		}
		profiles := rule["Profile"]
		if len(profiles) == 0 {
			profiles = []string{"Private", "Public"}
		}
		for _, profile := range profiles {
			allowedOn[strings.ToLower(profile)] = true
		}
	}
	// School Wi-Fi is often marked public, so a rule for private networks alone proves nothing.
	return allowedOn["private"] && allowedOn["public"], blocked
}

func portListed(ports, ranges []string, port int) bool {
	for _, value := range ports {
		if value == strconv.Itoa(port) {
			return true
		}
	}
	for _, value := range ranges {
		low, high, _ := strings.Cut(value, "-")
		from, errFrom := strconv.Atoi(low)
		to, errTo := strconv.Atoi(high)
		if errFrom == nil && errTo == nil && from <= port && port <= to {
			return true
		}
	}
	return false
}

func limitedToSomeDevices(rule map[string][]string) bool {
	for key := range rule {
		if strings.HasPrefix(key, "RA4") || strings.HasPrefix(key, "LA4") || key == "IF" || key == "RPort" {
			return true
		}
	}
	return false
}
