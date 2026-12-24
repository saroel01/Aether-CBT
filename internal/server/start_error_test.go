package server

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestStartErrorsSayWhatHelps(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := strconv.Itoa(busy.Addr().(*net.TCPAddr).Port)

	for _, tc := range []struct{ host, port, want string }{
		{"127.0.0.1", port, "Port " + port + " sedang dipakai aplikasi lain."},
		{"203.0.113.9", "0", "Alamat 203.0.113.9 tidak ada lagi di komputer ini."},
	} {
		eng := NewEngine()
		cfg := testServerConfig(t, tc.port)
		cfg.Host = tc.host
		if err := eng.Start(t.Context(), Options{Config: cfg, DesktopMode: true}); err == nil {
			t.Fatalf("%s:%s started", tc.host, tc.port)
		}
		if got := eng.Status().LastError; !strings.HasPrefix(got, tc.want) {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}

	denied := listenError(80, &net.OpError{Err: syscall.EACCES})
	if !errors.Is(denied, ErrPortNotAllowed) || errors.Is(denied, ErrPortInUse) {
		t.Errorf("a port without rights was reported as %v", denied)
	}
}
