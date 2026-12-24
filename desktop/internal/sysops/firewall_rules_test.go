package sysops

import (
	"strings"
	"testing"
)

func TestEvaluateFirewallRules(t *testing.T) {
	const exe = "/apps/Aether CBT/aether-cbt-proctor.exe"
	expand := func(s string) string { return strings.ReplaceAll(s, "%ProgramFiles%", "/apps") }
	const (
		ours     = `v2.31|Action=Allow|Active=TRUE|Dir=In|Protocol=6|App=%ProgramFiles%/Aether CBT/AETHER-cbt-proctor.exe|Name=Aether CBT Proctor|`
		oldPort  = `v2.31|Action=Allow|Active=TRUE|Dir=In|Protocol=6|LPort=3000|Name=Aether CBT (Port 3000)|`
		canceled = `v2.31|Action=Block|Active=TRUE|Dir=In|Protocol=6|Profile=Public|App=/apps/Aether CBT/aether-cbt-proctor.exe|Name=aether-cbt-proctor.exe|`
	)
	for name, tc := range map[string]struct {
		rules            []string
		allowed, blocked bool
	}{
		"no rules":                          {nil, false, false},
		"rule from the installer":           {[]string{ours}, true, false},
		"port rule of an older version":     {[]string{oldPort}, true, false},
		"question from Windows canceled":    {[]string{ours, canceled}, true, true},
		"rule turned off":                   {[]string{strings.Replace(ours, "TRUE", "FALSE", 1)}, false, false},
		"rule for outgoing traffic":         {[]string{strings.Replace(ours, "Dir=In", "Dir=Out", 1)}, false, false},
		"UDP block does not matter":         {[]string{ours, strings.Replace(canceled, "Protocol=6", "Protocol=17", 1)}, true, false},
		"another program on the same port":  {[]string{`v2.31|Action=Allow|Active=TRUE|Dir=In|Protocol=6|LPort=3000|App=/apps/lain.exe|`}, false, false},
		"another program is blocked":        {[]string{`v2.31|Action=Block|Active=TRUE|Dir=In|Protocol=6|App=/apps/lain.exe|`}, false, false},
		"another port":                      {[]string{strings.Replace(oldPort, "LPort=3000", "LPort=3001", 1)}, false, false},
		"port inside a range":               {[]string{strings.Replace(oldPort, "LPort=3000", "LPort2_10=2990-3010", 1)}, true, false},
		"private networks only":             {[]string{ours[:len(ours)-1] + "|Profile=Private|"}, false, false},
		"private and public in two rules":   {[]string{ours + "Profile=Private|", ours + "Profile=Public|"}, true, false},
		"allowed for a single device":       {[]string{ours + "RA4=192.168.1.5|"}, false, false},
		"allow everything for some service": {[]string{`v2.31|Action=Allow|Active=TRUE|Dir=In|Protocol=6|LPort=3000|Svc=iphlpsvc|`}, false, false},
	} {
		allowed, blocked := evaluateFirewallRules(tc.rules, exe, 3000, expand)
		if allowed != tc.allowed || blocked != tc.blocked {
			t.Errorf("%s: allowed %v blocked %v, want %v %v", name, allowed, blocked, tc.allowed, tc.blocked)
		}
	}
}
