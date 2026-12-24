//go:build windows

package sysops

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The helper process that the panel starts is this test binary itself.
func TestMain(m *testing.M) {
	if code, ours := RunAdminTask(os.Args[1:]); ours {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func TestReadsThisComputer(t *testing.T) {
	rules, err := readFirewallRules()
	if err != nil || len(rules) == 0 || !strings.Contains(strings.Join(rules, "\n"), "Dir=In") {
		t.Fatalf("%d rules, %v", len(rules), err)
	}
	power := GetPowerStatus()
	if power.OnBattery && !power.HasBattery || power.Percent < 0 || power.Percent > 100 {
		t.Fatalf("power %+v", power)
	}
	t.Logf("%d firewall rules, power %+v", len(rules), power)
}

// Changes the firewall of this computer, so it runs only where that was asked for.
func TestFirewallRulesOfThisProgram(t *testing.T) {
	if os.Getenv("AETHER_TEST_FIREWALL") != "1" {
		t.Skip("set AETHER_TEST_FIREWALL=1 to change this computer's firewall")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("needs administrator rights")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const port = 3000
	t.Cleanup(func() { _ = revokeThisProgram(context.Background(), port) })

	if st := GetFirewallStatus(ctx, port); st.Open || st.Blocked {
		t.Fatalf("before: %+v", st)
	}
	// What Windows makes when somebody cancels its question.
	out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule", "name=aether test", "dir=in",
		"action=block", "program="+exe, "protocol=TCP", "profile=public").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if st := GetFirewallStatus(ctx, port); !st.Blocked || st.Open {
		t.Fatalf("block rule not seen: %+v", st)
	}

	// Through a separate process, as for a proctor without administrator rights.
	args, err := adminTask{Kind: "allow", Port: port}.args()
	if err != nil {
		t.Fatal(err)
	}
	if err := runAsAdmin(exe, args, "open"); err != nil {
		t.Fatal(err)
	}
	if st := GetFirewallStatus(ctx, port); !st.Open || st.Blocked {
		t.Fatalf("after allow: %+v", st)
	}
	if err := runAsAdmin(exe, adminTaskFlag+" rusak", "open"); err == nil {
		t.Fatal("a refused task was reported as done")
	}
	if res := CloseFirewallPort(ctx, port); !res.Success {
		t.Fatalf("%+v", res)
	}
	if st := GetFirewallStatus(ctx, port); st.Open || st.Blocked || st.RuleExists {
		t.Fatalf("after revoke: %+v", st)
	}
}
