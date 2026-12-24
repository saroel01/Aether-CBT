package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"
)

// One phone with a hanging connection must never keep the exam server off.
func TestRestartWithHangingConnections(t *testing.T) {
	for name, opening := range map[string]string{
		"opened but never used": "",
		"half a request": "POST /api/exam/submit HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n" +
			"Content-Length: 6000\r\n\r\n{\"attempt",
	} {
		t.Run(name, func(t *testing.T) {
			eng := NewEngine()
			cfg := testServerConfig(t, "0")
			opts := Options{Config: cfg, DesktopMode: true}
			if err := eng.Start(t.Context(), opts); err != nil {
				t.Fatal(err)
			}
			defer eng.Stop(context.Background())
			port := eng.Status().Port
			cfg.Port = strconv.Itoa(port)

			for range 3 {
				conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				if _, err := conn.Write([]byte(opening)); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(100 * time.Millisecond)

			began := time.Now()
			if err := eng.Restart(t.Context(), opts); err != nil {
				t.Fatalf("restart: %v", err)
			}
			if took := time.Since(began); took > 5*time.Second {
				t.Errorf("restart took %v", took)
			}
			resp, err := (&http.Client{Timeout: 2 * time.Second}).Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
			if err != nil {
				t.Fatalf("server is off after a restart: %v", err)
			}
			resp.Body.Close()
		})
	}
}

// Even a stop that reports trouble leaves the port free, so the restart has to go on.
func TestRestartGoesOnWhenStopTimesOut(t *testing.T) {
	eng := NewEngine()
	cfg := testServerConfig(t, "0")
	opts := Options{Config: cfg, DesktopMode: true}
	if err := eng.Start(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	defer eng.Stop(context.Background())
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", eng.Status().Port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "POST /api/exam/submit HTTP/1.1\r\nHost: x\r\nContent-Length: 60\r\n\r\n{")
	time.Sleep(100 * time.Millisecond)
	cfg.Port = strconv.Itoa(eng.Status().Port)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := eng.Restart(ctx, opts); err != nil || !eng.IsRunning() {
		t.Fatalf("restart: %v, state %s", err, eng.Status().State)
	}
}
