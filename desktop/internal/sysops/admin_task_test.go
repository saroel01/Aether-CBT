package sysops

import (
	"reflect"
	"strings"
	"testing"
)

func TestAdminTaskRoundTripAndChecks(t *testing.T) {
	static := StaticIPConfig{InterfaceName: "Wi-Fi 2", IPv4: "192.168.1.10", PrefixLen: 24, Gateway: "192.168.1.1"}
	for _, task := range []adminTask{{Kind: "allow", Port: 3000}, {Kind: "static", Static: static}, {Kind: "dhcp", Static: StaticIPConfig{InterfaceName: "Ethernet"}}} {
		line, err := task.args()
		if err != nil || strings.ContainsAny(strings.TrimPrefix(line, adminTaskFlag+" "), ` "&|`) {
			t.Fatalf("arguments %q: %v", line, err)
		}
		got, ours, err := parseAdminTask(strings.Split(line, " "))
		if err != nil || !ours || !reflect.DeepEqual(got, task) {
			t.Errorf("got %+v %v %v, want %+v", got, ours, err, task)
		}
	}
	if _, ours, _ := parseAdminTask([]string{"--autostart"}); ours {
		t.Error("a normal start was taken for an admin task")
	}
	for _, bad := range []adminTask{{Kind: "format"}, {Kind: "allow", Port: 22}, {Kind: "static", Static: StaticIPConfig{InterfaceName: `x" & calc`}}} {
		line, _ := bad.args()
		if _, ours, err := parseAdminTask(strings.Split(line, " ")); !ours || err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	if _, ours, err := parseAdminTask([]string{adminTaskFlag, "%%%"}); !ours || err == nil {
		t.Error("damaged content was accepted")
	}
}
