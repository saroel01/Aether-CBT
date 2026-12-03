//go:build linux

package sysops

import (
	"os"
	"strings"
	"testing"
)

func TestAutostartLinuxXDG(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	st := getAutostartStatusInDir(tmp)
	if st.Enabled {
		t.Fatal("expected autostart initially disabled")
	}

	st, err := setAutostartInDir(tmp, "/opt/aether/aether-cbt-proctor", true)
	if err != nil {
		t.Fatalf("enable autostart: %v", err)
	}
	if !st.Enabled {
		t.Fatal("expected autostart enabled")
	}

	content, err := os.ReadFile(st.Location)
	if err != nil {
		t.Fatalf("read desktop entry: %v", err)
	}
	if !strings.Contains(string(content), `Exec="/opt/aether/aether-cbt-proctor" --autostart`) {
		t.Fatalf("unexpected desktop entry content:\n%s", string(content))
	}

	st, err = setAutostartInDir(tmp, "/opt/aether/aether-cbt-proctor", false)
	if err != nil {
		t.Fatalf("disable autostart: %v", err)
	}
	if st.Enabled {
		t.Fatal("expected autostart disabled after removal")
	}
}
